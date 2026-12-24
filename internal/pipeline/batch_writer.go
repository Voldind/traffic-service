package pipeline

import (
	"context"
	"log/slog"
	"time"

	"traffic-service/internal/domain"
)

const defaultFlushTimeout = 5 * time.Second

// BatchStore описывает контракт пакетной записи событий трафика в хранилище.
type BatchStore interface {
	InsertBatch(ctx context.Context, events []domain.TrafficEvent) (int64, error)
}

// BatchWriter собирает события в пачки и записывает их в хранилище по размеру или таймеру.
type BatchWriter struct {
	store         BatchStore
	batchSize     int
	flushInterval time.Duration
	flushTimeout  time.Duration
	logger        *slog.Logger
}

// NewBatchWriter создаёт экземпляр BatchWriter.
func NewBatchWriter(store BatchStore, batchSize int, flushInterval time.Duration, logger *slog.Logger) *BatchWriter {
	if batchSize <= 0 {
		batchSize = 100
	}
	if flushInterval <= 0 {
		flushInterval = time.Second
	}
	if logger == nil {
		logger = slog.Default()
	}

	return &BatchWriter{
		store:         store,
		batchSize:     batchSize,
		flushInterval: flushInterval,
		flushTimeout:  defaultFlushTimeout,
		logger:        logger,
	}
}

// Run читает события из канала in до его закрытия и сбрасывает пачки в хранилище.
// При закрытии канала in записывает остаток буфера перед выходом.
func (w *BatchWriter) Run(ctx context.Context, in <-chan domain.TrafficEvent) {
	ticker := time.NewTicker(w.flushInterval)
	defer ticker.Stop()

	buf := make([]domain.TrafficEvent, 0, w.batchSize)

	flush := func() {
		if len(buf) == 0 {
			return
		}
		// Копируем срез перед сбросом, чтобы избежать алиасинга с buf[:0].
		batch := make([]domain.TrafficEvent, len(buf))
		copy(batch, buf)
		buf = buf[:0]

		// Используем WithoutCancel, чтобы при Graceful Shutdown остаток пачки
		// успел записаться в БД в пределах flushTimeout.
		writeCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), w.flushTimeout)
		defer cancel()

		inserted, err := w.store.InsertBatch(writeCtx, batch)
		if err != nil {
			w.logger.Error("batch writer insert failed",
				slog.Int("batch_size", len(batch)),
				slog.Any("error", err),
			)
			return
		}

		w.logger.Debug("batch written",
			slog.Int("received", len(batch)),
			slog.Int64("inserted", inserted),
		)
	}

	for {
		select {
		case ev, ok := <-in:
			if !ok {
				flush()
				return
			}
			buf = append(buf, ev)
			if len(buf) >= w.batchSize {
				flush()
			}
		case <-ticker.C:
			flush()
		}
	}
}
