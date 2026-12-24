// Package stats реализует потоковые статистические расчёты (скользящее среднее,
// стандартное отклонение и Z-score) для выявления аномальных всплесков трафика.
package stats

import "math"

// RollingWindow хранит фиксированное окно последних наблюдений (кольцевой буфер).
type RollingWindow struct {
	values []float64
	size   int
	pos    int
	full   bool
}

// NewRollingWindow создаёт скользящее окно заданного размера.
func NewRollingWindow(size int) *RollingWindow {
	if size <= 0 {
		size = 20
	}
	return &RollingWindow{
		values: make([]float64, size),
		size:   size,
	}
}

// Add добавляет новое наблюдение в окно, вытесняя самое старое при заполнении.
func (w *RollingWindow) Add(v float64) {
	w.values[w.pos] = v
	w.pos++
	if w.pos == w.size {
		w.pos = 0
		w.full = true
	}
}

// Count возвращает текущее количество накопленных наблюдений.
func (w *RollingWindow) Count() int {
	if w.full {
		return w.size
	}
	return w.pos
}

// MeanAndStdDev вычисляет выборочное среднее и стандартное отклонение по текущему окну.
func (w *RollingWindow) MeanAndStdDev() (mean, stdDev float64) {
	n := w.Count()
	if n == 0 {
		return 0, 0
	}

	var sum float64
	for i := range n {
		sum += w.values[i]
	}
	mean = sum / float64(n)

	if n < 2 {
		return mean, 0
	}

	var sqDiffSum float64
	for i := range n {
		d := w.values[i] - mean
		sqDiffSum += d * d
	}
	// Несмещённая оценка дисперсии (n - 1).
	stdDev = math.Sqrt(sqDiffSum / float64(n-1))
	return mean, stdDev
}

// ZScore вычисляет Z-оценку значения v относительно текущего окна.
// Возвращает ok=false, если наблюдений меньше minSamples или стандартное отклонение равно 0.
func (w *RollingWindow) ZScore(v float64, minSamples int) (z float64, ok bool) {
	if minSamples < 2 {
		minSamples = 2
	}
	if w.Count() < minSamples {
		return 0, false
	}

	mean, stdDev := w.MeanAndStdDev()
	if stdDev == 0 {
		return 0, false
	}

	return (v - mean) / stdDev, true
}
