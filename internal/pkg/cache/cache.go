// Package cache реализует потокобезопасный обобщённый кэш в памяти.
package cache

import "sync"

// Cache хранит пары ключ-значение в памяти с синхронизацией через sync.RWMutex.
type Cache[K comparable, V any] struct {
	mu    sync.RWMutex
	items map[K]V
}

// New создаёт новый пустой экземпляр кэша.
func New[K comparable, V any]() *Cache[K, V] {
	return &Cache[K, V]{
		items: make(map[K]V),
	}
}

// Get возвращает значение по ключу и флаг его наличия в кэше.
func (c *Cache[K, V]) Get(key K) (V, bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()

	val, ok := c.items[key]
	return val, ok
}

// Set сохраняет или перезаписывает значение по ключу.
func (c *Cache[K, V]) Set(key K, val V) {
	c.mu.Lock()
	defer c.mu.Unlock()

	c.items[key] = val
}

// Delete удаляет запись по ключу из кэша.
func (c *Cache[K, V]) Delete(key K) {
	c.mu.Lock()
	defer c.mu.Unlock()

	delete(c.items, key)
}

// InvalidateAll полностью очищает кэш.
func (c *Cache[K, V]) InvalidateAll() {
	c.mu.Lock()
	defer c.mu.Unlock()

	clear(c.items)
}
