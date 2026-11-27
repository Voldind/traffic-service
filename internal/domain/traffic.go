package domain

import (
	"fmt"
	"math"
	"strings"
	"time"
)

const (
	// MonthsInYear — количество месяцев в году.
	MonthsInYear = 12
	minValidYear = 1970
	maxValidYear = 2100
)

// ConsumerType определяет тип потребителя интернет-трафика.
type ConsumerType uint8

const (
	// ConsumerUnknown обозначает неинициализированный или неизвестный тип потребителя.
	ConsumerUnknown ConsumerType = 0
	// ConsumerIndividual обозначает физическое лицо.
	ConsumerIndividual ConsumerType = 1
	// ConsumerLegal обозначает юридическое лицо (предприятие).
	ConsumerLegal ConsumerType = 2
)

// String возвращает человекочитаемое название типа потребителя.
func (t ConsumerType) String() string {
	switch t {
	case ConsumerIndividual:
		return "Физ. лицо"
	case ConsumerLegal:
		return "Юр. лицо"
	default:
		return "Неизвестно"
	}
}

// IsValid проверяет, относится ли значение к допустимым типам потребителей.
func (t ConsumerType) IsValid() bool {
	return t == ConsumerIndividual || t == ConsumerLegal
}

// ParseConsumerType преобразует строковый код ("individual", "legal") в ConsumerType.
func ParseConsumerType(raw string) (ConsumerType, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "individual":
		return ConsumerIndividual, nil
	case "legal":
		return ConsumerLegal, nil
	default:
		return ConsumerUnknown, fmt.Errorf("%w: unknown consumer type %q", ErrInvalidInput, raw)
	}
}

// TrafficRecord представляет запись исходного бинарного файла «Трафик».
type TrafficRecord struct {
	BaseEntity
	Type           ConsumerType
	Name           string
	Address        string
	Year           int
	MonthlyTraffic [MonthsInYear]float64
}

// NewTrafficRecord создаёт и валидирует новую запись о потреблённом трафике.
func NewTrafficRecord(
	id string,
	consumerType ConsumerType,
	name string,
	address string,
	year int,
	monthly [MonthsInYear]float64,
) (TrafficRecord, error) {
	rec := TrafficRecord{
		BaseEntity:     NewBaseEntity(id),
		Type:           consumerType,
		Name:           strings.TrimSpace(name),
		Address:        strings.TrimSpace(address),
		Year:           year,
		MonthlyTraffic: monthly,
	}

	if err := rec.Validate(); err != nil {
		return TrafficRecord{}, err
	}

	return rec, nil
}

// Validate проверяет соблюдение всех бизнес-инвариантов записи.
func (r TrafficRecord) Validate() error {
	if !r.Type.IsValid() {
		return fmt.Errorf("%w: invalid consumer type %d", ErrInvalidInput, r.Type)
	}
	if strings.TrimSpace(r.Name) == "" {
		return fmt.Errorf("%w: consumer name must not be empty", ErrInvalidInput)
	}
	if strings.TrimSpace(r.Address) == "" {
		return fmt.Errorf("%w: address must not be empty", ErrInvalidInput)
	}
	if r.Year < minValidYear || r.Year > maxValidYear {
		return fmt.Errorf("%w: year %d out of range [%d, %d]", ErrInvalidInput, r.Year, minValidYear, maxValidYear)
	}
	for i, gb := range r.MonthlyTraffic {
		if math.IsNaN(gb) || math.IsInf(gb, 0) || gb < 0 {
			return fmt.Errorf("%w: invalid traffic value %v for month %d", ErrInvalidInput, gb, i+1)
		}
	}
	return nil
}

// TotalTraffic возвращает суммарный трафик потребителя за год (в Гб).
func (r TrafficRecord) TotalTraffic() float64 {
	var total float64
	for _, gb := range r.MonthlyTraffic {
		total += gb
	}
	return total
}

// AverageTraffic возвращает среднемесячный трафик за год (в Гб).
func (r TrafficRecord) AverageTraffic() float64 {
	return r.TotalTraffic() / float64(MonthsInYear)
}

// PeakMonth возвращает месяц с максимальным потреблением трафика и его значение.
// При равных максимумах возвращается первый по календарю месяц.
func (r TrafficRecord) PeakMonth() (time.Month, float64) {
	peakIdx := 0
	peakVal := r.MonthlyTraffic[0]

	for i := 1; i < MonthsInYear; i++ {
		if r.MonthlyTraffic[i] > peakVal {
			peakVal = r.MonthlyTraffic[i]
			peakIdx = i
		}
	}

	return time.Month(peakIdx + 1), peakVal
}
