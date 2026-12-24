package pipeline

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"time"

	"traffic-service/internal/domain"
)

// ErrBufferFull возвращается при переполнении буфера конвейера (сигнал для HTTP 429).
var ErrBufferFull = errors.New("ingest buffer is full")

// EventProcessor обрабатывает поток событий параллельно с пакетной записью (например, AnomalyDetector).
type EventProcessor interface {
	Process(ctx context.Context, event domain.TrafficEvent)
}

// Config задаёт параметры буферизации и пакетной записи конвейера.
type Config struct {
	BufferSize    int
	BatchSize     int
	FlushInterval time.Duration
}

// IngestPipeline управляет буферизованным приёмом событий, Fan-Out, BatchWriter и обработчиком аномалий.
type IngestPipeline struct {
	ingestCh  chan domain.TrafficEvent
	batchCh   chan domain.TrafficEvent
	anomalyCh chan domain.TrafficEvent

	writer    *BatchWriter
	processor EventProcessor

	wg        sync.WaitGroup
	closeOnce sync.Once
}

// NewIngestPipeline создаёт конвейер. Параметр processor опционален (может быть nil).
func NewIngestPipeline(cfg Config, store BatchStore, processor EventProcessor, logger *slog.Logger) *IngestPipeline {
	bufSize := cfg.BufferSize
	if bufSize <= 0 {
		bufSize = 1024
	}

	p := &IngestPipeline{
		ingestCh:  make(chan domain.TrafficEvent, bufSize),
		batchCh:   make(chan domain.TrafficEvent, bufSize),
		writer:    NewBatchWriter(store, cfg.BatchSize, cfg.FlushInterval, logger),
		processor: processor,
	}
	if processor != nil {
		p.anomalyCh = make(chan domain.TrafficEvent, bufSize)
	}

	return p
}

// Start запускает фоновые горутины Fan-Out, BatchWriter и (если задан) обработчик аномалий.
func (p *IngestPipeline) Start(ctx context.Context) {
	// 1. BatchWriter читает из batchCh и сбрасывает пачки в PostgreSQL.
	p.wg.Add(1)
	go func() {
		defer p.wg.Done()
		p.writer.Run(ctx, p.batchCh)
	}()

	// 2. Детектор аномалий (если подключён) читает из anomalyCh.
	if p.processor != nil {
		p.wg.Add(1)
		go func() {
			defer p.wg.Done()
			for ev := range p.anomalyCh {
				p.processor.Process(ctx, ev)
			}
		}()
	}

	// 3. Fan-Out распределяет события из ingestCh в batchCh и anomalyCh.
	// Закрывает дочерние каналы строго после полного исчерпания ingestCh.
	p.wg.Add(1)
	go func() {
		defer p.wg.Done()
		defer close(p.batchCh)
		if p.anomalyCh != nil {
			defer close(p.anomalyCh)
		}

		for ev := range p.ingestCh {
			p.batchCh <- ev
			if p.anomalyCh != nil {
				p.anomalyCh <- ev
			}
		}
	}()
}

// Enqueue неблокирующе помещает событие в буфер конвейера.
// При заполнении буфера немедленно возвращает ErrBufferFull (Backpressure).
// Нельзя вызывать после Close (httpServer.Shutdown вызывается раньше).
func (p *IngestPipeline) Enqueue(event domain.TrafficEvent) error {
	select {
	case p.ingestCh <- event:
		return nil
	default:
		return ErrBufferFull
	}
}

// Close инициирует Graceful Shutdown конвейера: закрывает ingestCh и ждёт,
// пока BatchWriter и обработчик аномалий полностью дообработают буфер.
func (p *IngestPipeline) Close() {
	p.closeOnce.Do(func() {
		close(p.ingestCh)
	})
	p.wg.Wait()
}
