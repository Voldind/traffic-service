package pipeline

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"traffic-service/internal/domain"
	"traffic-service/internal/pkg/stats"
)

const (
	defaultWindowSize     = 20
	defaultMinSamples     = 5
	defaultZScoreThresh   = 3.0
	defaultCriticalZScore = 5.0
	defaultNightStartHour = 0
	defaultNightEndHour   = 6
	defaultPersistTimeout = 5 * time.Second
)

var bytesPerGB = decimal.NewFromInt(1024 * 1024 * 1024)

// ConsumerGetter загружает данные потребителя по UUID.
type ConsumerGetter interface {
	GetByID(ctx context.Context, id uuid.UUID) (domain.Consumer, error)
}

// TariffGetter загружает тарифный план по UUID.
type TariffGetter interface {
	GetByID(ctx context.Context, id uuid.UUID) (domain.Tariff, error)
}

// AnomalyStore сохраняет выявленную аномалию в БД.
type AnomalyStore interface {
	Create(ctx context.Context, a domain.Anomaly) (domain.Anomaly, error)
}

// AnomalyPublisher рассылает выявленную аномалию подписчикам (SSEBroker).
type AnomalyPublisher interface {
	Publish(a domain.Anomaly)
}

// DetectorConfig задаёт пороги правил детектора аномалий ИБ.
type DetectorConfig struct {
	WindowSize      int
	MinSamples      int
	ZScoreThreshold float64
	NightStartHour  int // включительно, по UTC (по умолчанию 0)
	NightEndHour    int // исключительно, по UTC (по умолчанию 6)
}

type consumerMonthKey struct {
	consumerID uuid.UUID
	year       int
	month      time.Month
}

type quotaState struct {
	totalBytes int64
	alerted    bool
}

// AnomalyDetector анализирует поток событий трафика по 3 правилам ИБ,
// сохраняет алерты в PostgreSQL и публикует их в SSEBroker.
type AnomalyDetector struct {
	cfg       DetectorConfig
	consumers ConsumerGetter
	tariffs   TariffGetter
	anomalies AnomalyStore
	publisher AnomalyPublisher
	logger    *slog.Logger

	mu      sync.Mutex
	windows map[uuid.UUID]*stats.RollingWindow
	quotas  map[consumerMonthKey]*quotaState
}

// NewAnomalyDetector создаёт детектор аномалий с безопасными дефолтами порогов.
func NewAnomalyDetector(
	cfg DetectorConfig,
	consumers ConsumerGetter,
	tariffs TariffGetter,
	anomalies AnomalyStore,
	publisher AnomalyPublisher,
	logger *slog.Logger,
) *AnomalyDetector {
	if cfg.WindowSize <= 0 {
		cfg.WindowSize = defaultWindowSize
	}
	if cfg.MinSamples <= 0 {
		cfg.MinSamples = defaultMinSamples
	}
	if cfg.ZScoreThreshold <= 0 {
		cfg.ZScoreThreshold = defaultZScoreThresh
	}
	if cfg.NightStartHour == 0 && cfg.NightEndHour == 0 {
		cfg.NightStartHour = defaultNightStartHour
		cfg.NightEndHour = defaultNightEndHour
	}
	if logger == nil {
		logger = slog.Default()
	}

	return &AnomalyDetector{
		cfg:       cfg,
		consumers: consumers,
		tariffs:   tariffs,
		anomalies: anomalies,
		publisher: publisher,
		logger:    logger,
		windows:   make(map[uuid.UUID]*stats.RollingWindow),
		quotas:    make(map[consumerMonthKey]*quotaState),
	}
}

// Process проверяет одно событие телеметрии по всем 3 правилам детектора.
func (d *AnomalyDetector) Process(ctx context.Context, ev domain.TrafficEvent) {
	opCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), defaultPersistTimeout)
	defer cancel()

	consumer, err := d.consumers.GetByID(opCtx, ev.ConsumerID)
	if err != nil {
		d.logger.Warn("anomaly detector: failed to load consumer",
			slog.String("consumer_id", ev.ConsumerID.String()),
			slog.Any("error", err),
		)
		return
	}

	tariff, err := d.tariffs.GetByID(opCtx, consumer.TariffID)
	if err != nil {
		d.logger.Warn("anomaly detector: failed to load tariff",
			slog.String("tariff_id", consumer.TariffID.String()),
			slog.Any("error", err),
		)
		return
	}

	detected := d.evaluate(ev, consumer, tariff)
	for _, a := range detected {
		saved, saveErr := d.persistAnomaly(opCtx, a)
		if saveErr != nil {
			d.logger.Error("anomaly detector: failed to persist anomaly",
				slog.String("anomaly_type", string(a.AnomalyType)),
				slog.String("consumer_id", a.ConsumerID.String()),
				slog.Any("error", saveErr),
			)
			continue
		}
		if d.publisher != nil {
			d.publisher.Publish(saved)
		}
	}
}

func (d *AnomalyDetector) evaluate(ev domain.TrafficEvent, consumer domain.Consumer, tariff domain.Tariff) []domain.Anomaly {
	var found []domain.Anomaly
	totalBytes := ev.TotalBytes()
	eventID := ev.EventID

	d.mu.Lock()
	defer d.mu.Unlock()

	// Правило 1: Всплеск трафика по Z-score.
	win, ok := d.windows[ev.ConsumerID]
	if !ok {
		win = stats.NewRollingWindow(d.cfg.WindowSize)
		d.windows[ev.ConsumerID] = win
	}
	if z, valid := win.ZScore(float64(totalBytes), d.cfg.MinSamples); valid && z > d.cfg.ZScoreThreshold {
		zVal := z
		sev := domain.SeverityHigh
		if z >= defaultCriticalZScore {
			sev = domain.SeverityCritical
		}
		found = append(found, domain.Anomaly{
			ID:          uuid.New(),
			ConsumerID:  ev.ConsumerID,
			EventID:     &eventID,
			AnomalyType: domain.AnomalyTrafficSpike,
			Severity:    sev,
			ZScore:      &zVal,
			Details:     fmt.Sprintf("Всплеск трафика: %d байт (Z-score = %.2f > %.2f)", totalBytes, z, d.cfg.ZScoreThreshold),
			Status:      domain.AnomalyOpen,
		})
	}
	// Добавляем текущее наблюдение после расчёта Z-score.
	win.Add(float64(totalBytes))

	// Правило 2: Ночная активность юридических лиц.
	hour := ev.EventTime.UTC().Hour()
	if consumer.ConsumerType == domain.ConsumerLegal && totalBytes > 0 && d.isNightHour(hour) {
		found = append(found, domain.Anomaly{
			ID:          uuid.New(),
			ConsumerID:  ev.ConsumerID,
			EventID:     &eventID,
			AnomalyType: domain.AnomalyNightLegalActivity,
			Severity:    domain.SeverityMedium,
			Details:     fmt.Sprintf("Ночная активность юр. лица %q в %s UTC (%d байт)", consumer.Name, ev.EventTime.UTC().Format("15:04"), totalBytes),
			Status:      domain.AnomalyOpen,
		})
	}

	// Правило 3: Превышение месячной квоты тарифа.
	qKey := consumerMonthKey{
		consumerID: ev.ConsumerID,
		year:       ev.EventTime.UTC().Year(),
		month:      ev.EventTime.UTC().Month(),
	}
	qs, ok := d.quotas[qKey]
	if !ok {
		qs = &quotaState{}
		d.quotas[qKey] = qs
	}
	qs.totalBytes += totalBytes

	if !qs.alerted {
		usedGB := decimal.NewFromInt(qs.totalBytes).Div(bytesPerGB)
		if usedGB.GreaterThan(tariff.MonthlyLimitGB) {
			qs.alerted = true
			found = append(found, domain.Anomaly{
				ID:          uuid.New(),
				ConsumerID:  ev.ConsumerID,
				EventID:     &eventID,
				AnomalyType: domain.AnomalyQuotaExceeded,
				Severity:    domain.SeverityHigh,
				Details:     fmt.Sprintf("Превышена месячная квота тарифа %q: %s ГБ > %s ГБ", tariff.Name, usedGB.StringFixed(2), tariff.MonthlyLimitGB.StringFixed(2)),
				Status:      domain.AnomalyOpen,
			})
		}
	}

	return found
}

func (d *AnomalyDetector) isNightHour(hour int) bool {
	if d.cfg.NightStartHour < d.cfg.NightEndHour {
		return hour >= d.cfg.NightStartHour && hour < d.cfg.NightEndHour
	}
	// Поддержка интервала через полночь (например, 22..6).
	return hour >= d.cfg.NightStartHour || hour < d.cfg.NightEndHour
}

func (d *AnomalyDetector) persistAnomaly(ctx context.Context, a domain.Anomaly) (domain.Anomaly, error) {
	saved, err := d.anomalies.Create(ctx, a)
	if err == nil {
		return saved, nil
	}
	// Если BatchWriter ещё не успел сбросить event_id в traffic_events,
	// сохраняем алерт без привязки к event_id, чтобы инцидент не пропал.
	if a.EventID != nil && errors.Is(err, domain.ErrConflict) {
		a.EventID = nil
		return d.anomalies.Create(ctx, a)
	}
	return domain.Anomaly{}, err
}
