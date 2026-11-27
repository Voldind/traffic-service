package cache

import (
	"fmt"
	"sync"
	"testing"
)

func TestCacheBasicOperations(t *testing.T) {
	c := New[string, int]()

	if _, ok := c.Get("missing"); ok {
		t.Fatal("expected cache miss for missing key")
	}

	c.Set("a", 1)
	c.Set("b", 2)

	if val, ok := c.Get("a"); !ok || val != 1 {
		t.Fatalf("Get(a) = (%d, %v), want (1, true)", val, ok)
	}

	c.Delete("a")
	if _, ok := c.Get("a"); ok {
		t.Fatal("expected cache miss after Delete")
	}

	c.InvalidateAll()
	if _, ok := c.Get("b"); ok {
		t.Fatal("expected cache miss after InvalidateAll")
	}
}

func TestCacheConcurrentAccess(t *testing.T) {
	c := New[string, int]()
	const goroutines = 64
	const opsPerGoroutine = 200

	var wg sync.WaitGroup
	wg.Add(goroutines)

	for g := range goroutines {
		go func(id int) {
			defer wg.Done()
			for i := range opsPerGoroutine {
				key := fmt.Sprintf("key-%d", i%16)
				switch i % 4 {
				case 0:
					c.Set(key, id*1000+i)
				case 1:
					_, _ = c.Get(key)
				case 2:
					c.Delete(key)
				case 3:
					if i%20 == 0 {
						c.InvalidateAll()
					}
				}
			}
		}(g)
	}

	wg.Wait()
}
