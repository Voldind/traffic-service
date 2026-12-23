package postgres

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"traffic-service/internal/domain"
)

// InvoiceRepository управляет таблицей invoices.
type InvoiceRepository struct {
	pool *pgxpool.Pool
}

// NewInvoiceRepository создаёт репозиторий счетов.
func NewInvoiceRepository(pool *pgxpool.Pool) *InvoiceRepository {
	return &InvoiceRepository{pool: pool}
}

// Create выставляет новый счёт за расчётный месяц.
// При повторном выставлении за тот же (consumer_id, period_month) возвращает domain.ErrConflict.
func (r *InvoiceRepository) Create(ctx context.Context, inv domain.Invoice) (domain.Invoice, error) {
	if inv.ID == uuid.Nil {
		inv.ID = uuid.New()
	}

	const q = `
		INSERT INTO invoices (id, consumer_id, period_month, total_gb, overage_gb, total_amount)
		VALUES ($1, $2, $3, $4, $5, $6)
		RETURNING id, consumer_id, period_month, total_gb, overage_gb, total_amount, generated_at`

	var created domain.Invoice
	err := r.pool.QueryRow(ctx, q,
		inv.ID, inv.ConsumerID, inv.PeriodMonth, inv.TotalGB, inv.OverageGB, inv.TotalAmount,
	).Scan(
		&created.ID,
		&created.ConsumerID,
		&created.PeriodMonth,
		&created.TotalGB,
		&created.OverageGB,
		&created.TotalAmount,
		&created.GeneratedAt,
	)
	if err != nil {
		return domain.Invoice{}, mapPGError(err, "create invoice")
	}
	return created, nil
}

// ListByConsumer возвращает историю счетов потребителя, начиная с самого свежего периода.
func (r *InvoiceRepository) ListByConsumer(ctx context.Context, consumerID uuid.UUID) ([]domain.Invoice, error) {
	const q = `
		SELECT id, consumer_id, period_month, total_gb, overage_gb, total_amount, generated_at
		FROM invoices
		WHERE consumer_id = $1
		ORDER BY period_month DESC`

	rows, err := r.pool.Query(ctx, q, consumerID)
	if err != nil {
		return nil, mapPGError(err, "list invoices by consumer")
	}
	defer rows.Close()

	var result []domain.Invoice
	for rows.Next() {
		var inv domain.Invoice
		if err := rows.Scan(
			&inv.ID,
			&inv.ConsumerID,
			&inv.PeriodMonth,
			&inv.TotalGB,
			&inv.OverageGB,
			&inv.TotalAmount,
			&inv.GeneratedAt,
		); err != nil {
			return nil, mapPGError(err, "scan invoice")
		}
		result = append(result, inv)
	}
	if err := rows.Err(); err != nil {
		return nil, mapPGError(err, "iterate invoices")
	}
	return result, nil
}

// Delete удаляет счёт по UUID (используется для очистки в тестах).
func (r *InvoiceRepository) Delete(ctx context.Context, id uuid.UUID) error {
	const q = `DELETE FROM invoices WHERE id = $1`

	tag, err := r.pool.Exec(ctx, q, id)
	if err != nil {
		return mapPGError(err, "delete invoice")
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}
