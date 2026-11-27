package domain

import "time"

// LegalTrafficSummary представляет сводку по юридическому лицу.
type LegalTrafficSummary struct {
	ID          string
	CompanyName string
	Address     string
	AnnualGB    float64
}

// NewLegalTrafficSummary формирует сводку по юридическому лицу из записи TrafficRecord.
func NewLegalTrafficSummary(rec TrafficRecord) LegalTrafficSummary {
	return LegalTrafficSummary{
		ID:          rec.ID,
		CompanyName: rec.Name,
		Address:     rec.Address,
		AnnualGB:    rec.TotalTraffic(),
	}
}

// IndividualReportRecord представляет запись нового бинарного файла по физ. лицам.
type IndividualReportRecord struct {
	BaseEntity
	FullName  string
	TotalGB   float64
	AverageGB float64
	PeakMonth time.Month
}

// NewIndividualReportRecord формирует отчётную запись физического лица из TrafficRecord.
func NewIndividualReportRecord(id string, rec TrafficRecord) IndividualReportRecord {
	peakMonth, _ := rec.PeakMonth()
	return IndividualReportRecord{
		BaseEntity: NewBaseEntity(id),
		FullName:   rec.Name,
		TotalGB:    rec.TotalTraffic(),
		AverageGB:  rec.AverageTraffic(),
		PeakMonth:  peakMonth,
	}
}
