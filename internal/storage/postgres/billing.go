package postgres

import (
	"context"
	_ "embed"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shopspring/decimal"

	"traffic-service/internal/domain"
)

var (
	//go:embed queries/billing/monthly_usage.sql
	queryMonthlyUsage string

	//go:embed queries/billing/insert_invoice.sql
	queryInsertInvoice string

	//go:embed queries/billing/list_invoice_views.sql
	queryListInvoiceViews string

	//go:embed queries/billing/legal_annual_report.sql
	queryLegalAnnualReport string

	//go:embed queries/billing/individual_export_report.sql
	queryIndividualExportReport string

	//go:embed queries/billing/dashboard_stats.sql
	queryDashboardStats string

	//go:embed queries/billing/delete_invoice.sql
	queryDeleteInvoice string

	//go:embed queries/billing/monthly_traffic_by_year.sql
	queryMonthlyTrafficByYear string
)

// InvoiceCalculator вычисляет показатели счёта по тарифу и объёму трафика в байтах.
type InvoiceCalculator func(tariff domain.Tariff, totalBytes int64) (totalGB, overageGB, totalAmount decimal.Decimal)

// BillingRepository выполняет транзакционный биллинг и аналитические SQL-отчёты.
type BillingRepository struct {
	pool *pgxpool.Pool
}

// NewBillingRepository создаёт репозиторий биллинга и аналитики.
func NewBillingRepository(pool *pgxpool.Pool) *BillingRepository {
	return &BillingRepository{pool: pool}
}

// GenerateMonthlyInvoices рассчитывает и сохраняет счета всем активным потребителям за период
// в рамках одной ACID-транзакции. При повторном запуске за тот же месяц возвращает domain.ErrConflict.
func (r *BillingRepository) GenerateMonthlyInvoices(
	ctx context.Context,
	periodMonth time.Time,
	calc InvoiceCalculator,
) ([]domain.Invoice, error) {
	periodStart := time.Date(periodMonth.Year(), periodMonth.Month(), 1, 0, 0, 0, 0, time.UTC)
	periodEnd := periodStart.AddDate(0, 1, 0)

	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return nil, mapPGError(err, "begin billing transaction")
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	rows, err := tx.Query(ctx, queryMonthlyUsage, periodStart, periodEnd)
	if err != nil {
		return nil, mapPGError(err, "query monthly traffic usage")
	}

	var usages []domain.ConsumerBillingUsage
	for rows.Next() {
		var u domain.ConsumerBillingUsage
		u.Period = periodStart
		if scanErr := rows.Scan(
			&u.Consumer.ID,
			&u.Tariff.ID,
			&u.Tariff.Name,
			&u.Tariff.ConsumerType,
			&u.Tariff.MonthlyLimitGB,
			&u.Tariff.BasePrice,
			&u.Tariff.OveragePricePerGB,
			&u.TotalBytes,
		); scanErr != nil {
			rows.Close()
			return nil, mapPGError(scanErr, "scan monthly traffic usage")
		}
		usages = append(usages, u)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, mapPGError(err, "iterate monthly traffic usage")
	}
	rows.Close()

	created := make([]domain.Invoice, 0, len(usages))
	for _, u := range usages {
		totalGB, overageGB, totalAmount := calc(u.Tariff, u.TotalBytes)

		var inv domain.Invoice
		err := tx.QueryRow(ctx, queryInsertInvoice,
			uuid.New(), u.Consumer.ID, periodStart, totalGB, overageGB, totalAmount,
		).Scan(
			&inv.ID,
			&inv.ConsumerID,
			&inv.PeriodMonth,
			&inv.TotalGB,
			&inv.OverageGB,
			&inv.TotalAmount,
			&inv.GeneratedAt,
		)
		if err != nil {
			return nil, mapPGError(err, fmt.Sprintf("insert invoice for consumer %s", u.Consumer.ID))
		}
		created = append(created, inv)
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, mapPGError(err, "commit billing transaction")
	}

	return created, nil
}

// ListInvoiceViews возвращает последние выставленные счета вместе с именами потребителей и тарифов.
func (r *BillingRepository) ListInvoiceViews(ctx context.Context, limit int) ([]domain.InvoiceView, error) {
	if limit <= 0 {
		limit = 200
	}

	rows, err := r.pool.Query(ctx, queryListInvoiceViews, limit)
	if err != nil {
		return nil, mapPGError(err, "list invoice views")
	}
	defer rows.Close()

	var result []domain.InvoiceView
	for rows.Next() {
		var v domain.InvoiceView
		if err := rows.Scan(
			&v.ID,
			&v.ConsumerID,
			&v.PeriodMonth,
			&v.TotalGB,
			&v.OverageGB,
			&v.TotalAmount,
			&v.GeneratedAt,
			&v.ConsumerName,
			&v.ConsumerType,
			&v.TariffName,
		); err != nil {
			return nil, mapPGError(err, "scan invoice view")
		}
		result = append(result, v)
	}
	if err := rows.Err(); err != nil {
		return nil, mapPGError(err, "iterate invoice views")
	}
	return result, nil
}

// LegalAnnualReport формирует годовой отчёт по юридическим лицам с рейтингом и долей трафика (оконные функции).
func (r *BillingRepository) LegalAnnualReport(ctx context.Context, year int) ([]domain.LegalAnnualReportRow, error) {
	yearStart := time.Date(year, time.January, 1, 0, 0, 0, 0, time.UTC)
	yearEnd := yearStart.AddDate(1, 0, 0)

	rows, err := r.pool.Query(ctx, queryLegalAnnualReport, yearStart, yearEnd)
	if err != nil {
		return nil, mapPGError(err, "query legal annual report")
	}
	defer rows.Close()

	var result []domain.LegalAnnualReportRow
	for rows.Next() {
		var row domain.LegalAnnualReportRow
		if err := rows.Scan(
			&row.ConsumerID,
			&row.Name,
			&row.Address,
			&row.TariffName,
			&row.TotalGB,
			&row.TrafficRank,
			&row.SharePercent,
		); err != nil {
			return nil, mapPGError(err, "scan legal annual report row")
		}
		result = append(result, row)
	}
	if err := rows.Err(); err != nil {
		return nil, mapPGError(err, "iterate legal annual report")
	}
	return result, nil
}

// IndividualExportReport возвращает годовую сводку по физическим лицам для выгрузки в файл.
func (r *BillingRepository) IndividualExportReport(ctx context.Context, year int) ([]domain.IndividualExportRow, error) {
	yearStart := time.Date(year, time.January, 1, 0, 0, 0, 0, time.UTC)
	yearEnd := yearStart.AddDate(1, 0, 0)

	rows, err := r.pool.Query(ctx, queryIndividualExportReport, yearStart, yearEnd)
	if err != nil {
		return nil, mapPGError(err, "query individual export report")
	}
	defer rows.Close()

	var result []domain.IndividualExportRow
	for rows.Next() {
		var row domain.IndividualExportRow
		if err := rows.Scan(
			&row.ConsumerID,
			&row.Name,
			&row.Address,
			&row.TariffName,
			&row.TotalGB,
		); err != nil {
			return nil, mapPGError(err, "scan individual export row")
		}
		result = append(result, row)
	}
	if err := rows.Err(); err != nil {
		return nil, mapPGError(err, "iterate individual export rows")
	}
	return result, nil
}

// DashboardStats собирает сводные KPI-метрики системы одним SQL-запросом.
func (r *BillingRepository) DashboardStats(ctx context.Context) (domain.DashboardStats, error) {
	var stats domain.DashboardStats
	if err := r.pool.QueryRow(ctx, queryDashboardStats).Scan(
		&stats.ConsumersCount,
		&stats.EventsCount,
		&stats.OpenAnomaliesCount,
		&stats.InvoicesCount,
		&stats.TotalTrafficGB,
		&stats.RejectedCount,
	); err != nil {
		return domain.DashboardStats{}, mapPGError(err, "query dashboard stats")
	}
	return stats, nil
}

// DeleteInvoice удаляет выставленный счёт по его UUID.
func (r *BillingRepository) DeleteInvoice(ctx context.Context, id uuid.UUID) error {
	tag, err := r.pool.Exec(ctx, queryDeleteInvoice, id)
	if err != nil {
		return mapPGError(err, "delete invoice")
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}

// MonthlyTrafficByYear возвращает помесячное распределение трафика (1..12) за год с разбивкой по типам абонентов.
func (r *BillingRepository) MonthlyTrafficByYear(ctx context.Context, year int) ([]domain.MonthlyTrafficPoint, error) {
	yearStart := time.Date(year, time.January, 1, 0, 0, 0, 0, time.UTC)
	yearEnd := yearStart.AddDate(1, 0, 0)

	rows, err := r.pool.Query(ctx, queryMonthlyTrafficByYear, yearStart, yearEnd)
	if err != nil {
		return nil, mapPGError(err, "query monthly traffic by year")
	}
	defer rows.Close()

	result := make([]domain.MonthlyTrafficPoint, 0, 12)
	for rows.Next() {
		var p domain.MonthlyTrafficPoint
		if err := rows.Scan(&p.Month, &p.LegalGB, &p.IndividualGB, &p.TotalGB); err != nil {
			return nil, mapPGError(err, "scan monthly traffic point")
		}
		result = append(result, p)
	}
	if err := rows.Err(); err != nil {
		return nil, mapPGError(err, "iterate monthly traffic points")
	}
	return result, nil
}
