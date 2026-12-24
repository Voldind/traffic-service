package postgres

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"traffic-service/internal/domain"
)

// TariffRepository управляет таблицей tariffs.
type TariffRepository struct {
	pool *pgxpool.Pool
}

// NewTariffRepository создаёт репозиторий тарифов.
func NewTariffRepository(pool *pgxpool.Pool) *TariffRepository {
	return &TariffRepository{pool: pool}
}

// Create добавляет новый тарифный план.
func (r *TariffRepository) Create(ctx context.Context, t domain.Tariff) (domain.Tariff, error) {
	if t.ID == uuid.Nil {
		t.ID = uuid.New()
	}

	const q = `
		INSERT INTO tariffs (id, name, consumer_type, monthly_limit_gb, base_price, overage_price_per_gb)
		VALUES ($1, $2, $3, $4, $5, $6)
		RETURNING id, name, consumer_type, monthly_limit_gb, base_price, overage_price_per_gb, created_at`

	var created domain.Tariff
	err := r.pool.QueryRow(ctx, q,
		t.ID, t.Name, t.ConsumerType, t.MonthlyLimitGB, t.BasePrice, t.OveragePricePerGB,
	).Scan(
		&created.ID,
		&created.Name,
		&created.ConsumerType,
		&created.MonthlyLimitGB,
		&created.BasePrice,
		&created.OveragePricePerGB,
		&created.CreatedAt,
	)
	if err != nil {
		return domain.Tariff{}, mapPGError(err, "create tariff")
	}

	return created, nil
}

// GetByID возвращает тариф по его UUID.
func (r *TariffRepository) GetByID(ctx context.Context, id uuid.UUID) (domain.Tariff, error) {
	const q = `
		SELECT id, name, consumer_type, monthly_limit_gb, base_price, overage_price_per_gb, created_at
		FROM tariffs
		WHERE id = $1`

	var t domain.Tariff
	err := r.pool.QueryRow(ctx, q, id).Scan(
		&t.ID,
		&t.Name,
		&t.ConsumerType,
		&t.MonthlyLimitGB,
		&t.BasePrice,
		&t.OveragePricePerGB,
		&t.CreatedAt,
	)
	if err != nil {
		return domain.Tariff{}, mapPGError(err, "get tariff by id")
	}

	return t, nil
}

// List возвращает все тарифные планы, отсортированные по типу потребителя и базовой цене.
func (r *TariffRepository) List(ctx context.Context) ([]domain.Tariff, error) {
	const q = `
		SELECT id, name, consumer_type, monthly_limit_gb, base_price, overage_price_per_gb, created_at
		FROM tariffs
		ORDER BY consumer_type ASC, base_price ASC`

	rows, err := r.pool.Query(ctx, q)
	if err != nil {
		return nil, mapPGError(err, "list tariffs")
	}
	defer rows.Close()

	var result []domain.Tariff
	for rows.Next() {
		var t domain.Tariff
		if err := rows.Scan(
			&t.ID,
			&t.Name,
			&t.ConsumerType,
			&t.MonthlyLimitGB,
			&t.BasePrice,
			&t.OveragePricePerGB,
			&t.CreatedAt,
		); err != nil {
			return nil, mapPGError(err, "scan tariff")
		}
		result = append(result, t)
	}
	if err := rows.Err(); err != nil {
		return nil, mapPGError(err, "iterate tariffs")
	}

	return result, nil
}

// Delete удаляет тариф по UUID.
func (r *TariffRepository) Delete(ctx context.Context, id uuid.UUID) error {
	const q = `DELETE FROM tariffs WHERE id = $1`

	tag, err := r.pool.Exec(ctx, q, id)
	if err != nil {
		return mapPGError(err, "delete tariff")
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}

// Update обновляет название, лимит и расценки существующего тарифного плана.
func (r *TariffRepository) Update(ctx context.Context, t domain.Tariff) (domain.Tariff, error) {
	const q = `
		UPDATE tariffs
		SET name = $2,
		    monthly_limit_gb = $3,
		    base_price = $4,
		    overage_price_per_gb = $5
		WHERE id = $1
		RETURNING id, name, consumer_type, monthly_limit_gb, base_price, overage_price_per_gb, created_at`

	var updated domain.Tariff
	err := r.pool.QueryRow(ctx, q,
		t.ID, t.Name, t.MonthlyLimitGB, t.BasePrice, t.OveragePricePerGB,
	).Scan(
		&updated.ID,
		&updated.Name,
		&updated.ConsumerType,
		&updated.MonthlyLimitGB,
		&updated.BasePrice,
		&updated.OveragePricePerGB,
		&updated.CreatedAt,
	)
	if err != nil {
		return domain.Tariff{}, mapPGError(err, "update tariff")
	}

	return updated, nil
}
