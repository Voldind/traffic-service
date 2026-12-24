package pipeline_test

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"traffic-service/internal/domain"
	"traffic-service/internal/pipeline"
)

type stubConsumerGetter struct {
	items map[uuid.UUID]domain.Consumer
}

func (s *stubConsumerGetter) GetByID(_ context.Context, id uuid.UUID) (domain.Consumer, error) {
	c, ok := s.items[id]
	if !ok {
		return domain.Consumer{}, domain.ErrNotFound
	}
	return c, nil
}

type stubTariffGetter struct {
	items map[uuid.UUID]domain.Tariff
}

func (s *stubTariffGetter) GetByID(_ context.Context, id uuid.UUID) (domain.Tariff, error) {
	t, ok := s.items[id]
	if !ok {
		return domain.Tariff{}, domain.ErrNotFound
	}
	return t, nil
}

type stubAnomalyStore struct {
	mu    sync.Mutex
	items []domain.Anomaly
}

func (s *stubAnomalyStore) Create(_ context.Context, a domain.Anomaly) (domain.Anomaly, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if a.DetectedAt.IsZero() {
		a.DetectedAt = time.Now().UTC()
	}
	s.items = append(s.items, a)
	return a, nil
}

func (s *stubAnomalyStore) list() []domain.Anomaly {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]domain.Anomaly, len(s.items))
	copy(out, s.items)
	return out
}

func TestAnomalyDetectorRulesTable(t *testing.T) {
	t.Parallel()

	const gib = int64(1024 * 1024 * 1024)

	dayTime := time.Date(2026, time.December, 15, 14, 0, 0, 0, time.UTC)
	nightTime := time.Date(2026, time.December, 15, 2, 30, 0, 0, time.UTC)

	cases := []struct {
		name         string
		consumerType domain.ConsumerType
		limitGB      string
		events       []struct {
			at    time.Time
			bytes int64
		}
		wantTypes []domain.AnomalyType
	}{
		{
			name:         "rule 1: traffic_spike via Z-score",
			consumerType: domain.ConsumerIndividual,
			limitGB:      "1000.00",
			events: []struct {
				at    time.Time
				bytes int64
			}{
				{at: dayTime, bytes: 1000},
				{at: dayTime, bytes: 1020},
				{at: dayTime, bytes: 980},
				{at: dayTime, bytes: 1010},
				{at: dayTime, bytes: 990},
				{at: dayTime, bytes: 50000}, // резкий всплеск
			},
			wantTypes: []domain.AnomalyType{domain.AnomalyTrafficSpike},
		},
		{
			name:         "rule 2: night_legal_activity triggers for legal consumer at 02:30 UTC",
			consumerType: domain.ConsumerLegal,
			limitGB:      "1000.00",
			events: []struct {
				at    time.Time
				bytes int64
			}{
				{at: nightTime, bytes: 2048},
			},
			wantTypes: []domain.AnomalyType{domain.AnomalyNightLegalActivity},
		},
		{
			name:         "rule 2 negative: night activity for individual is normal",
			consumerType: domain.ConsumerIndividual,
			limitGB:      "1000.00",
			events: []struct {
				at    time.Time
				bytes int64
			}{
				{at: nightTime, bytes: 2048},
			},
			wantTypes: nil,
		},
		{
			name:         "rule 3: quota_exceeded triggers once per month",
			consumerType: domain.ConsumerIndividual,
			limitGB:      "1.00",
			events: []struct {
				at    time.Time
				bytes int64
			}{
				{at: dayTime, bytes: 700 * 1024 * 1024},
				{at: dayTime, bytes: 500 * 1024 * 1024}, // 1.17 GiB > 1.00 GiB -> алерт
				{at: dayTime, bytes: gib},               // повторно в том же месяце не спамит
			},
			wantTypes: []domain.AnomalyType{domain.AnomalyQuotaExceeded},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			tariffID := uuid.New()
			consumerID := uuid.New()

			consumers := &stubConsumerGetter{
				items: map[uuid.UUID]domain.Consumer{
					consumerID: {
						ID:           consumerID,
						ConsumerType: tc.consumerType,
						Name:         "Test Consumer",
						TariffID:     tariffID,
					},
				},
			}
			tariffs := &stubTariffGetter{
				items: map[uuid.UUID]domain.Tariff{
					tariffID: {
						ID:             tariffID,
						Name:           "Test Tariff",
						ConsumerType:   tc.consumerType,
						MonthlyLimitGB: decimal.RequireFromString(tc.limitGB),
					},
				},
			}
			store := &stubAnomalyStore{}
			broker := pipeline.NewSSEBroker()
			defer broker.Close()

			subCh, unsub := broker.Subscribe()
			defer unsub()

			detector := pipeline.NewAnomalyDetector(
				pipeline.DetectorConfig{
					WindowSize:      10,
					MinSamples:      5,
					ZScoreThreshold: 3.0,
					NightStartHour:  0,
					NightEndHour:    6,
				},
				consumers,
				tariffs,
				store,
				broker,
				discardLogger(),
			)

			for _, e := range tc.events {
				detector.Process(context.Background(), domain.TrafficEvent{
					EventID:    uuid.New(),
					ConsumerID: consumerID,
					EventTime:  e.at,
					BytesIn:    e.bytes,
					BytesOut:   0,
					SourceNode: "router-01",
				})
			}

			got := store.list()
			if len(got) != len(tc.wantTypes) {
				t.Fatalf("detected %d anomalies (%+v), want %d (%+v)", len(got), got, len(tc.wantTypes), tc.wantTypes)
			}
			for i, wantType := range tc.wantTypes {
				if got[i].AnomalyType != wantType {
					t.Errorf("anomaly[%d].Type = %s, want %s", i, got[i].AnomalyType, wantType)
				}
				// Проверяем, что алерт также дошёл до SSE-подписчика.
				select {
				case streamed := <-subCh:
					if streamed.AnomalyType != wantType {
						t.Errorf("SSE anomaly[%d].Type = %s, want %s", i, streamed.AnomalyType, wantType)
					}
				case <-time.After(time.Second):
					t.Fatalf("timed out waiting for SSE anomaly %s", wantType)
				}
			}
		})
	}
}

func TestPipelineWithAnomalyDetectorAndSSEBrokerShutdown(t *testing.T) {
	t.Parallel()

	tariffID := uuid.New()
	consumerID := uuid.New()

	consumers := &stubConsumerGetter{
		items: map[uuid.UUID]domain.Consumer{
			consumerID: {
				ID:           consumerID,
				ConsumerType: domain.ConsumerLegal,
				Name:         "ООО Ночной Трафик",
				TariffID:     tariffID,
			},
		},
	}
	tariffs := &stubTariffGetter{
		items: map[uuid.UUID]domain.Tariff{
			tariffID: {
				ID:             tariffID,
				Name:           "Бизнес",
				ConsumerType:   domain.ConsumerLegal,
				MonthlyLimitGB: decimal.NewFromInt(100),
			},
		},
	}

	batchStore := newStubBatchStore()
	anomalyStore := &stubAnomalyStore{}
	broker := pipeline.NewSSEBroker()
	subCh, _ := broker.Subscribe()

	detector := pipeline.NewAnomalyDetector(
		pipeline.DetectorConfig{},
		consumers,
		tariffs,
		anomalyStore,
		broker,
		discardLogger(),
	)

	p := pipeline.NewIngestPipeline(pipeline.Config{
		BufferSize:    16,
		BatchSize:     8,
		FlushInterval: time.Second,
	}, batchStore, detector, discardLogger())

	p.Start(context.Background())

	if err := p.Enqueue(domain.TrafficEvent{
		EventID:    uuid.New(),
		ConsumerID: consumerID,
		EventTime:  time.Date(2026, time.December, 20, 3, 15, 0, 0, time.UTC),
		BytesIn:    4096,
		BytesOut:   1024,
		SourceNode: "edge-01",
	}); err != nil {
		t.Fatalf("Enqueue() error = %v", err)
	}

	// Строгий порядок Graceful Shutdown: сначала конвейер, затем SSE Broker.
	p.Close()
	broker.Close()

	if got := batchStore.uniqueCount(); got != 1 {
		t.Errorf("batchStore unique events = %d, want 1", got)
	}
	if got := len(anomalyStore.list()); got != 1 {
		t.Errorf("anomalyStore count = %d, want 1", got)
	}

	// Читаем доставленный алерт и убеждаемся, что канал подписчика закрыт после broker.Close().
	var received int
	for range subCh {
		received++
	}
	if received != 1 {
		t.Errorf("SSE subscriber received %d events before close, want 1", received)
	}
}
