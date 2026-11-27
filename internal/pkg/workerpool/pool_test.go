package workerpool

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"
)

func TestProcessAllItems(t *testing.T) {
	items := make([]int, 100)
	want := make([]int, 100)
	for i := range items {
		items[i] = i + 1
		want[i] = (i + 1) * 10
	}

	got, err := Process(context.Background(), 8, items, func(_ context.Context, v int) (int, error) {
		return v * 10, nil
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !slices.Equal(got, want) {
		t.Fatalf("result mismatch: got len %d, want len %d", len(got), len(want))
	}
}

func TestProcessEdgeCases(t *testing.T) {
	t.Run("empty input", func(t *testing.T) {
		got, err := Process(context.Background(), 4, []int{}, func(_ context.Context, v int) (int, error) {
			return v, nil
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(got) != 0 {
			t.Fatalf("got %v, want empty slice", got)
		}
	})

	t.Run("non-positive workers fallback", func(t *testing.T) {
		got, err := Process(context.Background(), 0, []int{1, 2, 3}, func(_ context.Context, v int) (int, error) {
			return v + 1, nil
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !slices.Equal(got, []int{2, 3, 4}) {
			t.Fatalf("got %v, want [2 3 4]", got)
		}
	})

	t.Run("worker returns error", func(t *testing.T) {
		boom := errors.New("processing failed")
		_, err := Process(context.Background(), 4, []int{1, 2, 3, 4, 5}, func(_ context.Context, v int) (int, error) {
			if v == 3 {
				return 0, boom
			}
			return v, nil
		})
		if !errors.Is(err, boom) {
			t.Fatalf("err = %v, want %v", err, boom)
		}
	})
}

func TestProcessContextCancellation(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()

	items := make([]int, 50)
	start := time.Now()

	_, err := Process(ctx, 4, items, func(ctx context.Context, v int) (int, error) {
		select {
		case <-time.After(500 * time.Millisecond):
			return v, nil
		case <-ctx.Done():
			return 0, ctx.Err()
		}
	})

	elapsed := time.Since(start)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err = %v, want context.DeadlineExceeded", err)
	}
	if elapsed > 200*time.Millisecond {
		t.Fatalf("cancellation took too long: %v", elapsed)
	}
}

func BenchmarkProcess(b *testing.B) {
	items := make([]int, 1000)
	for i := range items {
		items[i] = i
	}

	for b.Loop() {
		_, err := Process(context.Background(), 4, items, func(_ context.Context, v int) (int, error) {
			return v * v, nil
		})
		if err != nil {
			b.Fatal(err)
		}
	}
}
