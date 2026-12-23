package pipeline_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"

	"traffic-service/internal/domain"
	"traffic-service/internal/pipeline"
)

type stubBatchStore struct {
	mu      sync.Mutex
	batches [][]domain.TrafficEvent
	seen    map[uuid.UUID]struct{}
}

func newStubBatchStore() *stubBatchStore {
	return &stubBatchStore{
		seen: make(map[uuid.UUID]struct{}),
	}
}

func (s *stubBatchStore) InsertBatch(_ context.Context, events []domain.TrafficEvent) (int64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	cp := make([]domain.TrafficEvent, len(events))
	copy(cp, events)
	s.batches = append(s.batches, cp)

	var inserted int64
	for _, ev := range events {
		if _, exists := s.seen[ev.EventID]; !exists {
			s.seen[ev.EventID] = struct{}{}
			inserted++
		}
	}
	return inserted, nil
}

func (s *stubBatchStore) uniqueCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.seen)
}

func (s *stubBatchStore) batchCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.batches)
}

type countingProcessor struct {
	count atomic.Int64
}

func (p *countingProcessor) Process(_ context.Context, _ domain.TrafficEvent) {
	p.count.Add(1)
}

func discardLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

func sampleEvent() domain.TrafficEvent {
	return domain.TrafficEvent{
		EventID:    uuid.New(),
		ConsumerID: uuid.New(),
		EventTime:  time.Now().UTC(),
		BytesIn:    1024,
		BytesOut:   512,
		SourceNode: "router-test-01",
	}
}

func TestIngestPipelineFanOutAndGracefulDrain(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithCancel(context.Background())
	store := newStubBatchStore()
	proc := &countingProcessor{}

	p := pipeline.NewIngestPipeline(pipeline.Config{
		BufferSize:    32,
		BatchSize:     4,
		FlushInterval: 10 * time.Second, // большой интервал — проверяем сброс по размеру + при Close()
	}, store, proc, discardLogger())

	p.Start(ctx)

	// Отправляем 10 событий (2 полные пачки по 4 + 2 события в остатке).
	const total = 10
	for range total {
		if err := p.Enqueue(sampleEvent()); err != nil {
			t.Fatalf("Enqueue() unexpected error: %v", err)
		}
	}

	// Отменяем родительский контекст до Close(), чтобы убедиться,
	// что остаток буфера всё равно допишется при Graceful Shutdown.
	cancel()
	p.Close()
	// Повторный Close() должен быть безопасным (sync.Once).
	p.Close()

	if got := store.uniqueCount(); got != total {
		t.Errorf("BatchStore unique events = %d, want %d", got, total)
	}
	if got := proc.count.Load(); got != total {
		t.Errorf("EventProcessor handled = %d, want %d", got, total)
	}
}

func TestIngestPipelineTickerFlush(t *testing.T) {
	t.Parallel()

	store := newStubBatchStore()
	p := pipeline.NewIngestPipeline(pipeline.Config{
		BufferSize:    16,
		BatchSize:     100, // пачка не наберётся
		FlushInterval: 25 * time.Millisecond,
	}, store, nil, discardLogger())

	p.Start(context.Background())
	defer p.Close()

	if err := p.Enqueue(sampleEvent()); err != nil {
		t.Fatalf("Enqueue() error = %v", err)
	}

	deadline := time.Now().Add(500 * time.Millisecond)
	for time.Now().Before(deadline) {
		if store.uniqueCount() == 1 && store.batchCount() >= 1 {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}

	t.Fatalf("expected ticker to flush 1 event, got unique=%d batches=%d", store.uniqueCount(), store.batchCount())
}

func TestIngestPipelineBackpressure(t *testing.T) {
	t.Parallel()

	// Не вызываем Start(), чтобы потребители не вычитывали ingestCh —
	// буфер размером 2 гарантированно переполнится на 3-м событии.
	p := pipeline.NewIngestPipeline(pipeline.Config{
		BufferSize:    2,
		BatchSize:     2,
		FlushInterval: time.Second,
	}, newStubBatchStore(), nil, discardLogger())

	if err := p.Enqueue(sampleEvent()); err != nil {
		t.Fatalf("Enqueue(1) error = %v", err)
	}
	if err := p.Enqueue(sampleEvent()); err != nil {
		t.Fatalf("Enqueue(2) error = %v", err)
	}
	if err := p.Enqueue(sampleEvent()); !errors.Is(err, pipeline.ErrBufferFull) {
		t.Fatalf("Enqueue(3) error = %v, want pipeline.ErrBufferFull", err)
	}
}
