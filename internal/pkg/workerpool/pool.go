// Package workerpool реализует обобщённый пул воркеров по паттерну Fan-Out / Fan-In.
package workerpool

import (
	"context"
	"sync"
)

type job[In any] struct {
	idx  int
	item In
}

type result[Out any] struct {
	idx int
	val Out
	err error
}

// Process параллельно обрабатывает срез items с помощью заданного числа воркеров.
// Порядок элементов в возвращаемом срезе соответствует порядку входного среза.
// При отмене ctx или ошибке в fn обработка немедленно прекращается.
func Process[In, Out any](
	ctx context.Context,
	workers int,
	items []In,
	fn func(context.Context, In) (Out, error),
) ([]Out, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if len(items) == 0 {
		return []Out{}, nil
	}
	if workers <= 0 {
		workers = 1
	}
	if workers > len(items) {
		workers = len(items)
	}

	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	jobs := make(chan job[In], workers)
	results := make(chan result[Out], workers)

	var wg sync.WaitGroup
	wg.Add(workers)
	for range workers {
		go func() {
			defer wg.Done()
			for j := range jobs {
				if runCtx.Err() != nil {
					return
				}
				val, err := fn(runCtx, j.item)
				select {
				case results <- result[Out]{idx: j.idx, val: val, err: err}:
				case <-runCtx.Done():
					return
				}
			}
		}()
	}

	go func() {
		defer close(jobs)
		for i, item := range items {
			select {
			case jobs <- job[In]{idx: i, item: item}:
			case <-runCtx.Done():
				return
			}
		}
	}()

	go func() {
		wg.Wait()
		close(results)
	}()

	out := make([]Out, len(items))
	var firstErr error
	processed := 0

	for res := range results {
		if res.err != nil {
			if firstErr == nil {
				firstErr = res.err
				cancel()
			}
			continue
		}
		out[res.idx] = res.val
		processed++
	}

	if firstErr != nil {
		return nil, firstErr
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if processed != len(items) {
		return nil, context.Canceled
	}

	return out, nil
}
