package stats_test

import (
	"math"
	"testing"

	"traffic-service/internal/pkg/stats"
)

func TestRollingWindowZScore(t *testing.T) {
	t.Parallel()

	w := stats.NewRollingWindow(10)

	// Пока точек меньше minSamples, ZScore возвращает ok=false.
	for _, v := range []float64{100, 102, 98} {
		w.Add(v)
	}
	if _, ok := w.ZScore(500, 5); ok {
		t.Fatal("expected ok=false when Count < minSamples")
	}

	// Добираем стабильную базу вокруг ~100.
	for _, v := range []float64{101, 99, 100, 103, 97} {
		w.Add(v)
	}

	zNormal, ok := w.ZScore(102, 5)
	if !ok {
		t.Fatal("expected ok=true for normal sample")
	}
	if math.Abs(zNormal) > 2.0 {
		t.Errorf("normal sample z = %.2f, want |z| <= 2.0", zNormal)
	}

	zSpike, ok := w.ZScore(250, 5)
	if !ok {
		t.Fatal("expected ok=true for spike sample")
	}
	if zSpike <= 3.0 {
		t.Errorf("spike sample z = %.2f, want > 3.0", zSpike)
	}
}

func TestRollingWindowZeroStdDevAndWrapAround(t *testing.T) {
	t.Parallel()

	w := stats.NewRollingWindow(3)
	w.Add(50)
	w.Add(50)
	w.Add(50)

	if _, ok := w.ZScore(100, 3); ok {
		t.Fatal("expected ok=false when stdDev == 0")
	}

	// Перезаписываем окно новыми значениями (проверка кольцевого сдвига).
	w.Add(10)
	w.Add(20)
	w.Add(30)

	mean, stdDev := w.MeanAndStdDev()
	if math.Abs(mean-20.0) > 1e-9 {
		t.Errorf("mean = %f, want 20.0", mean)
	}
	if math.Abs(stdDev-10.0) > 1e-9 {
		t.Errorf("stdDev = %f, want 10.0", stdDev)
	}
}
