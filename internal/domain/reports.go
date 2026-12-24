package domain

import (
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"
)

// InvoiceView представляет выставленный счёт вместе с данными потребителя и тарифа для отображения.
type InvoiceView struct {
	Invoice
	ConsumerName string
	ConsumerType ConsumerType
	TariffName   string
}

// LegalAnnualReportRow — строка годового отчёта по юридическим лицам (с оконными функциями SQL).
type LegalAnnualReportRow struct {
	ConsumerID   uuid.UUID
	Name         string
	Address      string
	TariffName   string
	TotalGB      decimal.Decimal
	TrafficRank  int64
	SharePercent decimal.Decimal
}

// IndividualExportRow — строка выгрузки по физическим лицам за год.
type IndividualExportRow struct {
	ConsumerID uuid.UUID
	Name       string
	Address    string
	TariffName string
	TotalGB    decimal.Decimal
}

// DashboardStats содержит сводные KPI-показатели для главной страницы дашборда.
type DashboardStats struct {
	ConsumersCount     int64
	EventsCount        int64
	OpenAnomaliesCount int64
	InvoicesCount      int64
	TotalTrafficGB     decimal.Decimal
	RejectedCount      int64
}

// ConsumerBillingUsage хранит агрегированный объём трафика потребителя за месяц для расчёта счёта.
type ConsumerBillingUsage struct {
	Consumer   Consumer
	Tariff     Tariff
	TotalBytes int64
	Period     time.Time
}

// MonthlyTrafficPoint хранит объём трафика (ГБ) за один месяц выбранного года.
type MonthlyTrafficPoint struct {
	Month        int // 1..12
	LegalGB      decimal.Decimal
	IndividualGB decimal.Decimal
	TotalGB      decimal.Decimal
}

// AnnualSummary содержит сводные показатели отчёта за год.
type AnnualSummary struct {
	TotalGB         decimal.Decimal
	LegalGB         decimal.Decimal
	IndividualGB    decimal.Decimal
	LegalSharePct   decimal.Decimal
	IndivSharePct   decimal.Decimal
	PeakMonth       int // 1..12, 0 если трафика за год нет
	PeakMonthGB     decimal.Decimal
	TopConsumerName string
	TopConsumerGB   decimal.Decimal
	ConsumersCount  int
}
