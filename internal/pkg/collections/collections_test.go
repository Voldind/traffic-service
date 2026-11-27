package collections

import (
	"cmp"
	"slices"
	"testing"
)

func TestFilter(t *testing.T) {
	tests := []struct {
		name  string
		input []int
		want  []int
	}{
		{"nil slice", nil, []int{}},
		{"empty slice", []int{}, []int{}},
		{"single matching", []int{4}, []int{4}},
		{"single non-matching", []int{3}, []int{}},
		{"mixed values", []int{1, 2, 3, 4, 5, 6}, []int{2, 4, 6}},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := Filter(tc.input, func(v int) bool { return v%2 == 0 })
			if !slices.Equal(got, tc.want) {
				t.Errorf("Filter() = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestMap(t *testing.T) {
	tests := []struct {
		name  string
		input []int
		want  []int
	}{
		{"empty", []int{}, []int{}},
		{"single", []int{5}, []int{10}},
		{"multiple", []int{1, 2, 3}, []int{2, 4, 6}},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := Map(tc.input, func(v int) int { return v * 2 })
			if !slices.Equal(got, tc.want) {
				t.Errorf("Map() = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestSumBy(t *testing.T) {
	type item struct {
		val float64
	}

	if got := SumBy([]item{}, func(i item) float64 { return i.val }); got != 0 {
		t.Errorf("SumBy(empty) = %v, want 0", got)
	}
	if got := SumBy([]item{{12.5}}, func(i item) float64 { return i.val }); got != 12.5 {
		t.Errorf("SumBy(single) = %v, want 12.5", got)
	}
	if got := SumBy([]item{{1.5}, {2.5}, {3.0}}, func(i item) float64 { return i.val }); got != 7.0 {
		t.Errorf("SumBy(multiple) = %v, want 7.0", got)
	}
}

func TestSortBy(t *testing.T) {
	if got := SortBy[int](nil, cmp.Compare); len(got) != 0 {
		t.Errorf("SortBy(nil) = %v, want empty slice", got)
	}

	orig := []int{3, 1, 2}
	sorted := SortBy(orig, cmp.Compare)

	if !slices.Equal(sorted, []int{1, 2, 3}) {
		t.Errorf("SortBy() = %v, want [1 2 3]", sorted)
	}
	if !slices.Equal(orig, []int{3, 1, 2}) {
		t.Errorf("SortBy() mutated original slice: %v", orig)
	}
}
