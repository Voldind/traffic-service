package pipeline

import (
	"sync"

	"traffic-service/internal/domain"
)

const defaultSubscriberBuffer = 32

// SSEBroker рассылает выявленные аномалии всем активным SSE-подписчикам.
type SSEBroker struct {
	mu          sync.RWMutex
	subscribers map[uint64]chan domain.Anomaly
	nextID      uint64
	closed      bool
	closeOnce   sync.Once
}

// NewSSEBroker создаёт новый брокер для потоковой доставки алертов в браузер.
func NewSSEBroker() *SSEBroker {
	return &SSEBroker{
		subscribers: make(map[uint64]chan domain.Anomaly),
	}
}

// Subscribe регистрирует нового подписчика и возвращает канал алертов и функцию отписки.
// Если брокер уже закрыт, возвращает сразу закрытый канал.
func (b *SSEBroker) Subscribe() (<-chan domain.Anomaly, func()) {
	b.mu.Lock()
	defer b.mu.Unlock()

	ch := make(chan domain.Anomaly, defaultSubscriberBuffer)
	if b.closed {
		close(ch)
		return ch, func() {}
	}

	b.nextID++
	id := b.nextID
	b.subscribers[id] = ch

	var unsubOnce sync.Once
	unsubscribe := func() {
		unsubOnce.Do(func() {
			b.mu.Lock()
			defer b.mu.Unlock()
			if sub, ok := b.subscribers[id]; ok {
				delete(b.subscribers, id)
				close(sub)
			}
		})
	}

	return ch, unsubscribe
}

// Publish неблокирующе доставляет аномалию всем активным подписчикам.
func (b *SSEBroker) Publish(a domain.Anomaly) {
	b.mu.RLock()
	defer b.mu.RUnlock()

	if b.closed {
		return
	}

	for _, ch := range b.subscribers {
		select {
		case ch <- a:
		default:
			// Медленный клиент не должен блокировать конвейер обработки.
		}
	}
}

// Close закрывает брокер и корректно завершает все открытые потоки клиентов (шаг 4 Graceful Shutdown).
func (b *SSEBroker) Close() {
	b.closeOnce.Do(func() {
		b.mu.Lock()
		defer b.mu.Unlock()

		b.closed = true
		for id, ch := range b.subscribers {
			delete(b.subscribers, id)
			close(ch)
		}
	})
}
