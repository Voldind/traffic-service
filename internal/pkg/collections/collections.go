// Package collections предоставляет обобщённые функции для работы со срезами.
package collections

import "slices"

// Number ограничивает числовые типы, поддерживающие операцию сложения.
type Number interface {
	~int | ~int8 | ~int16 | ~int32 | ~int64 |
		~uint | ~uint8 | ~uint16 | ~uint32 | ~uint64 | ~uintptr |
		~float32 | ~float64
}

// Filter возвращает новый срез, содержащий только элементы, для которых predicate вернул true.
func Filter[T any](items []T, predicate func(T) bool) []T {
	result := make([]T, 0)
	for _, item := range items {
		if predicate(item) {
			result = append(result, item)
		}
	}
	return result
}

// Map преобразует каждый элемент среза items с помощью функции transform.
func Map[T, R any](items []T, transform func(T) R) []R {
	result := make([]R, len(items))
	for i, item := range items {
		result[i] = transform(item)
	}
	return result
}

// SumBy суммирует числовые значения, извлекаемые из элементов среза функцией selector.
func SumBy[T any, N Number](items []T, selector func(T) N) N {
	var total N
	for _, item := range items {
		total += selector(item)
	}
	return total
}

// SortBy возвращает новую стабильно отсортированную копию среза items по компаратору cmp.
// Компаратор должен возвращать отрицательное число при a < b, 0 при a == b и положительное при a > b.
func SortBy[T any](items []T, cmp func(a, b T) int) []T {
	out := slices.Clone(items)
	if out == nil {
		return []T{}
	}
	slices.SortStableFunc(out, cmp)
	return out
}
