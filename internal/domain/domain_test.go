package domain

import (
	"errors"
	"math"
	"testing"
	"time"
)

func almostEqual(a, b float64) bool {
	return math.Abs(a-b) < 1e-9
}

func TestConsumerType(t *testing.T) {
	tests := []struct {
		name    string
		ct      ConsumerType
		wantStr string
		wantOK  bool
	}{
		{"individual", ConsumerIndividual, "Физ. лицо", true},
		{"legal", ConsumerLegal, "Юр. лицо", true},
		{"unknown zero", ConsumerUnknown, "Неизвестно", false},
		{"out of range", ConsumerType(99), "Неизвестно", false},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.ct.String(); got != tc.wantStr {
				t.Errorf("String() = %q, want %q", got, tc.wantStr)
			}
			if got := tc.ct.IsValid(); got != tc.wantOK {
				t.Errorf("IsValid() = %v, want %v", got, tc.wantOK)
			}
		})
	}
}

func TestParseConsumerType(t *testing.T) {
	tests := []struct {
		raw     string
		want    ConsumerType
		wantErr bool
	}{
		{"individual", ConsumerIndividual, false},
		{"  LEGAL  ", ConsumerLegal, false},
		{"unknown", ConsumerUnknown, true},
		{"", ConsumerUnknown, true},
	}

	for _, tc := range tests {
		t.Run(tc.raw, func(t *testing.T) {
			got, err := ParseConsumerType(tc.raw)
			if tc.wantErr {
				if !errors.Is(err, ErrInvalidInput) {
					t.Fatalf("error = %v, want ErrInvalidInput", err)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got != tc.want {
				t.Errorf("ParseConsumerType(%q) = %v, want %v", tc.raw, got, tc.want)
			}
		})
	}
}

func TestNewTrafficRecordValidation(t *testing.T) {
	validTraffic := [MonthsInYear]float64{10, 20, 30, 40, 50, 60, 70, 80, 90, 100, 110, 120}

	negTraffic := validTraffic
	negTraffic[5] = -0.1

	nanTraffic := validTraffic
	nanTraffic[2] = math.NaN()

	posInfTraffic := validTraffic
	posInfTraffic[11] = math.Inf(1)

	negInfTraffic := validTraffic
	negInfTraffic[0] = math.Inf(-1)

	tests := []struct {
		name    string
		cType   ConsumerType
		cName   string
		addr    string
		year    int
		traffic [MonthsInYear]float64
		wantErr bool
	}{
		{"valid individual", ConsumerIndividual, "Иванов И.И.", "ул. Ленина, 1", 2025, validTraffic, false},
		{"valid legal", ConsumerLegal, "ООО Вектор", "пр. Маркса, 20", 2026, [MonthsInYear]float64{}, false},
		{"empty name", ConsumerIndividual, "   ", "ул. Ленина, 1", 2025, validTraffic, true},
		{"empty address", ConsumerIndividual, "Иванов И.И.", "", 2025, validTraffic, true},
		{"unknown consumer type", ConsumerUnknown, "Иванов И.И.", "ул. Ленина, 1", 2025, validTraffic, true},
		{"out of range type", ConsumerType(42), "Иванов И.И.", "ул. Ленина, 1", 2025, validTraffic, true},
		{"year too small", ConsumerIndividual, "Иванов И.И.", "ул. Ленина, 1", 1900, validTraffic, true},
		{"year too large", ConsumerIndividual, "Иванов И.И.", "ул. Ленина, 1", 2200, validTraffic, true},
		{"negative traffic", ConsumerIndividual, "Иванов И.И.", "ул. Ленина, 1", 2025, negTraffic, true},
		{"NaN traffic", ConsumerIndividual, "Иванов И.И.", "ул. Ленина, 1", 2025, nanTraffic, true},
		{"+Inf traffic", ConsumerIndividual, "Иванов И.И.", "ул. Ленина, 1", 2025, posInfTraffic, true},
		{"-Inf traffic", ConsumerIndividual, "Иванов И.И.", "ул. Ленина, 1", 2025, negInfTraffic, true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			rec, err := NewTrafficRecord("id-1", tc.cType, tc.cName, tc.addr, tc.year, tc.traffic)
			if tc.wantErr {
				if !errors.Is(err, ErrInvalidInput) {
					t.Fatalf("err = %v, want ErrInvalidInput", err)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if rec.GetID() != "id-1" {
				t.Errorf("GetID() = %q, want %q", rec.GetID(), "id-1")
			}
			prevUpdated := rec.UpdatedAt
			rec.Touch()
			if rec.UpdatedAt.Before(prevUpdated) {
				t.Errorf("UpdatedAt moved backwards")
			}
		})
	}
}

func TestTrafficRecordCalculations(t *testing.T) {
	tests := []struct {
		name          string
		traffic       [MonthsInYear]float64
		wantTotal     float64
		wantAvg       float64
		wantPeakMonth time.Month
		wantPeakVal   float64
	}{
		{
			name:          "standard year",
			traffic:       [MonthsInYear]float64{10, 20, 30, 40, 50, 60, 120, 80, 90, 100, 110, 10},
			wantTotal:     720,
			wantAvg:       60,
			wantPeakMonth: time.July,
			wantPeakVal:   120,
		},
		{
			name:          "all zeros",
			traffic:       [MonthsInYear]float64{},
			wantTotal:     0,
			wantAvg:       0,
			wantPeakMonth: time.January,
			wantPeakVal:   0,
		},
		{
			name:          "equal maximums pick earliest month",
			traffic:       [MonthsInYear]float64{5, 50, 10, 50, 50, 0, 0, 0, 0, 0, 0, 0},
			wantTotal:     165,
			wantAvg:       13.75,
			wantPeakMonth: time.February,
			wantPeakVal:   50,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			rec, err := NewTrafficRecord("id-calc", ConsumerIndividual, "Петров П.П.", "ул. Мира, 5", 2025, tc.traffic)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got := rec.TotalTraffic(); !almostEqual(got, tc.wantTotal) {
				t.Errorf("TotalTraffic() = %v, want %v", got, tc.wantTotal)
			}
			if got := rec.AverageTraffic(); !almostEqual(got, tc.wantAvg) {
				t.Errorf("AverageTraffic() = %v, want %v", got, tc.wantAvg)
			}
			gotMonth, gotVal := rec.PeakMonth()
			if gotMonth != tc.wantPeakMonth || !almostEqual(gotVal, tc.wantPeakVal) {
				t.Errorf("PeakMonth() = (%v, %v), want (%v, %v)", gotMonth, gotVal, tc.wantPeakMonth, tc.wantPeakVal)
			}
		})
	}
}

func TestReports(t *testing.T) {
	traffic := [MonthsInYear]float64{12, 12, 12, 12, 12, 12, 12, 12, 12, 12, 12, 24}

	legalRec, err := NewTrafficRecord("l-1", ConsumerLegal, "ООО Альфа", "ул. Советская, 10", 2025, traffic)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	summary := NewLegalTrafficSummary(legalRec)
	if summary.ID != "l-1" || summary.CompanyName != "ООО Альфа" || !almostEqual(summary.AnnualGB, 156) {
		t.Errorf("unexpected LegalTrafficSummary: %+v", summary)
	}

	indRec, err := NewTrafficRecord("i-1", ConsumerIndividual, "Сидоров С.С.", "ул. Кирова, 3", 2025, traffic)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	report := NewIndividualReportRecord("rep-1", indRec)
	if report.GetID() != "rep-1" || report.FullName != "Сидоров С.С." || !almostEqual(report.TotalGB, 156) || !almostEqual(report.AverageGB, 13) || report.PeakMonth != time.December {
		t.Errorf("unexpected IndividualReportRecord: %+v", report)
	}
}

func TestNewUser(t *testing.T) {
	tests := []struct {
		name    string
		user    string
		hash    string
		role    Role
		wantErr bool
	}{
		{"valid admin", "admin", "bcrypt-hash", RoleAdmin, false},
		{"valid operator", "operator1", "bcrypt-hash", RoleOperator, false},
		{"empty username", " ", "bcrypt-hash", RoleOperator, true},
		{"empty hash", "admin", "", RoleAdmin, true},
		{"invalid role", "admin", "bcrypt-hash", Role("guest"), true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			u, err := NewUser("u-1", tc.user, tc.hash, tc.role)
			if tc.wantErr {
				if !errors.Is(err, ErrInvalidInput) {
					t.Fatalf("err = %v, want ErrInvalidInput", err)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if u.GetID() != "u-1" {
				t.Errorf("GetID() = %q, want %q", u.GetID(), "u-1")
			}
		})
	}
}
