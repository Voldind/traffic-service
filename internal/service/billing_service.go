package service

import (
	"context"
	"encoding/csv"
	"fmt"
	"io"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"traffic-service/internal/domain"
	"traffic-service/internal/security"
	"traffic-service/internal/storage/postgres"
)

const (
	minReportYear = 2000
	maxReportYear = 2100
)

var bytesPerGiB = decimal.NewFromInt(1024 * 1024 * 1024)

// BillingStore описывает контракт хранилища для биллинга и аналитических отчётов.
type BillingStore interface {
	DeleteInvoice(ctx context.Context, id uuid.UUID) error
	GenerateMonthlyInvoices(ctx context.Context, periodMonth time.Time, calc postgres.InvoiceCalculator) ([]domain.Invoice, error)
	ListInvoiceViews(ctx context.Context, limit int) ([]domain.InvoiceView, error)
	LegalAnnualReport(ctx context.Context, year int) ([]domain.LegalAnnualReportRow, error)
	IndividualExportReport(ctx context.Context, year int) ([]domain.IndividualExportRow, error)
	DashboardStats(ctx context.Context) (domain.DashboardStats, error)
	MonthlyTrafficByYear(ctx context.Context, year int) ([]domain.MonthlyTrafficPoint, error)
}

// BillingService отвечает за расчёт счетов, отчёты и выгрузку по физ. лицам.
type BillingService struct {
	store BillingStore
}

// NewBillingService создаёт сервис биллинга и отчётности.
func NewBillingService(store BillingStore) *BillingService {
	return &BillingService{store: store}
}

// CalculateInvoiceAmounts рассчитывает объём трафика в ГБ, перерасход и итоговую сумму счёта
// строго через shopspring/decimal по формуле: абонентская плата + перерасход * цена за ГБ.
func CalculateInvoiceAmounts(tariff domain.Tariff, totalBytes int64) (totalGB, overageGB, totalAmount decimal.Decimal) {
	if totalBytes < 0 {
		totalBytes = 0
	}

	totalGB = decimal.NewFromInt(totalBytes).Div(bytesPerGiB).Round(4)

	overageGB = totalGB.Sub(tariff.MonthlyLimitGB)
	if overageGB.IsNegative() {
		overageGB = decimal.Zero
	}
	overageGB = overageGB.Round(4)

	overageCost := overageGB.Mul(tariff.OveragePricePerGB)
	totalAmount = tariff.BasePrice.Add(overageCost).Round(2)

	return totalGB, overageGB, totalAmount
}

// GenerateMonthlyInvoices запускает расчёт и выставление счетов за указанный месяц (только admin).
func (s *BillingService) GenerateMonthlyInvoices(ctx context.Context, actor security.Session, year int, month time.Month) ([]domain.Invoice, error) {
	if err := checkAdminActor(actor); err != nil {
		return nil, err
	}
	if err := validateYear(year); err != nil {
		return nil, err
	}
	if month < time.January || month > time.December {
		return nil, fmt.Errorf("invalid month %d: %w", month, domain.ErrInvalidInput)
	}

	period := time.Date(year, month, 1, 0, 0, 0, 0, time.UTC)
	invoices, err := s.store.GenerateMonthlyInvoices(ctx, period, CalculateInvoiceAmounts)
	if err != nil {
		return nil, fmt.Errorf("generate invoices for %s: %w", period.Format("2006-01"), err)
	}
	return invoices, nil
}

// ListInvoices возвращает список выставленных счетов (operator и admin).
func (s *BillingService) ListInvoices(ctx context.Context, actor security.Session, limit int) ([]domain.InvoiceView, error) {
	if !actor.Role.Valid() {
		return nil, domain.ErrUnauthorized
	}
	items, err := s.store.ListInvoiceViews(ctx, limit)
	if err != nil {
		return nil, fmt.Errorf("list invoices: %w", err)
	}
	return items, nil
}

// LegalAnnualReport возвращает годовой отчёт по юридическим лицам (operator и admin).
func (s *BillingService) LegalAnnualReport(ctx context.Context, actor security.Session, year int) ([]domain.LegalAnnualReportRow, error) {
	if !actor.Role.Valid() {
		return nil, domain.ErrUnauthorized
	}
	if err := validateYear(year); err != nil {
		return nil, err
	}
	rows, err := s.store.LegalAnnualReport(ctx, year)
	if err != nil {
		return nil, fmt.Errorf("legal annual report for %d: %w", year, err)
	}
	return rows, nil
}

// IndividualExportReport возвращает годовые данные по физ. лицам для просмотра на экране.
func (s *BillingService) IndividualExportReport(ctx context.Context, actor security.Session, year int) ([]domain.IndividualExportRow, error) {
	if !actor.Role.Valid() {
		return nil, domain.ErrUnauthorized
	}
	if err := validateYear(year); err != nil {
		return nil, err
	}
	rows, err := s.store.IndividualExportReport(ctx, year)
	if err != nil {
		return nil, fmt.Errorf("individual export report for %d: %w", year, err)
	}
	return rows, nil
}

// WriteIndividualsCSV формирует CSV-файл выгрузки по физическим лицам за год (UTF-8 с BOM для Excel).
func (s *BillingService) WriteIndividualsCSV(ctx context.Context, actor security.Session, year int, w io.Writer) error {
	rows, err := s.IndividualExportReport(ctx, actor, year)
	if err != nil {
		return err
	}

	// UTF-8 BOM, чтобы кириллица корректно открывалась в Excel.
	if _, err := w.Write([]byte("\ufeff")); err != nil {
		return fmt.Errorf("write csv bom: %w", err)
	}

	cw := csv.NewWriter(w)
	cw.Comma = ';'

	if err := cw.Write([]string{"ФИО", "Адрес", "Тариф", "Трафик за год (ГБ)"}); err != nil {
		return fmt.Errorf("write csv header: %w", err)
	}

	for _, r := range rows {
		if err := cw.Write([]string{
			r.Name,
			r.Address,
			r.TariffName,
			r.TotalGB.StringFixed(4),
		}); err != nil {
			return fmt.Errorf("write csv row for %q: %w", r.Name, err)
		}
	}

	cw.Flush()
	if err := cw.Error(); err != nil {
		return fmt.Errorf("flush csv writer: %w", err)
	}
	return nil
}

// DashboardStats возвращает сводные KPI-показатели для главной страницы.
func (s *BillingService) DashboardStats(ctx context.Context, actor security.Session) (domain.DashboardStats, error) {
	if !actor.Role.Valid() {
		return domain.DashboardStats{}, domain.ErrUnauthorized
	}
	stats, err := s.store.DashboardStats(ctx)
	if err != nil {
		return domain.DashboardStats{}, fmt.Errorf("dashboard stats: %w", err)
	}
	return stats, nil
}

// DeleteInvoice удаляет счёт (используется при подтверждении или отмене счёта, только admin).
func (s *BillingService) DeleteInvoice(ctx context.Context, actor security.Session, id uuid.UUID) error {
	if err := checkAdminActor(actor); err != nil {
		return err
	}
	if id == uuid.Nil {
		return fmt.Errorf("invoice id must not be nil: %w", domain.ErrInvalidInput)
	}
	if err := s.store.DeleteInvoice(ctx, id); err != nil {
		return fmt.Errorf("delete invoice %s: %w", id, err)
	}
	return nil
}

func validateYear(year int) error {
	if year < minReportYear || year > maxReportYear {
		return fmt.Errorf("year %d out of range [%d..%d]: %w", year, minReportYear, maxReportYear, domain.ErrInvalidInput)
	}
	return nil
}

// MonthlyTrafficByYear возвращает помесячную динамику трафика за указанный год (operator и admin).
func (s *BillingService) MonthlyTrafficByYear(ctx context.Context, actor security.Session, year int) ([]domain.MonthlyTrafficPoint, error) {
	if !actor.Role.Valid() {
		return nil, domain.ErrUnauthorized
	}
	if err := validateYear(year); err != nil {
		return nil, err
	}
	points, err := s.store.MonthlyTrafficByYear(ctx, year)
	if err != nil {
		return nil, fmt.Errorf("monthly traffic for %d: %w", year, err)
	}
	return points, nil
}

// WriteLegalCSV формирует CSV-файл выгрузки по юридическим лицам за год (UTF-8 с BOM для Excel).
func (s *BillingService) WriteLegalCSV(ctx context.Context, actor security.Session, year int, w io.Writer) error {
	rows, err := s.LegalAnnualReport(ctx, actor, year)
	if err != nil {
		return err
	}

	if _, err := w.Write([]byte("\ufeff")); err != nil {
		return fmt.Errorf("write csv bom: %w", err)
	}

	cw := csv.NewWriter(w)
	cw.Comma = ';'

	if err := cw.Write([]string{"Место", "Предприятие", "Адрес", "Тариф", "Трафик за год (ГБ)", "Доля (%)"}); err != nil {
		return fmt.Errorf("write legal csv header: %w", err)
	}

	for _, r := range rows {
		if err := cw.Write([]string{
			fmt.Sprintf("%d", r.TrafficRank),
			r.Name,
			r.Address,
			r.TariffName,
			r.TotalGB.StringFixed(4),
			r.SharePercent.StringFixed(2),
		}); err != nil {
			return fmt.Errorf("write legal csv row for %q: %w", r.Name, err)
		}
	}

	cw.Flush()
	if err := cw.Error(); err != nil {
		return fmt.Errorf("flush legal csv writer: %w", err)
	}
	return nil
}

// BuildAnnualSummary вычисляет годовые KPI по таблицам отчётов и помесячной динамике.
func BuildAnnualSummary(
	legal []domain.LegalAnnualReportRow,
	individuals []domain.IndividualExportRow,
	monthly []domain.MonthlyTrafficPoint,
) domain.AnnualSummary {
	var summary domain.AnnualSummary
	summary.ConsumersCount = len(legal) + len(individuals)

	for _, r := range legal {
		summary.LegalGB = summary.LegalGB.Add(r.TotalGB)
		if r.TotalGB.GreaterThan(summary.TopConsumerGB) {
			summary.TopConsumerGB = r.TotalGB
			summary.TopConsumerName = r.Name
		}
	}

	for _, r := range individuals {
		summary.IndividualGB = summary.IndividualGB.Add(r.TotalGB)
		if r.TotalGB.GreaterThan(summary.TopConsumerGB) {
			summary.TopConsumerGB = r.TotalGB
			summary.TopConsumerName = r.Name
		}
	}

	summary.TotalGB = summary.LegalGB.Add(summary.IndividualGB)
	if summary.TotalGB.IsPositive() {
		hundred := decimal.NewFromInt(100)
		summary.LegalSharePct = summary.LegalGB.Mul(hundred).Div(summary.TotalGB).Round(1)
		summary.IndivSharePct = hundred.Sub(summary.LegalSharePct).Round(1)
	}

	for _, m := range monthly {
		if m.TotalGB.GreaterThan(summary.PeakMonthGB) {
			summary.PeakMonthGB = m.TotalGB
			summary.PeakMonth = m.Month
		}
	}

	return summary
}
