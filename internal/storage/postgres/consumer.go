package postgres

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"traffic-service/internal/domain"
)

// ConsumerFilter задаёт параметры фильтрации и сортировки списка потребителей.
type ConsumerFilter struct {
	ConsumerType domain.ConsumerType
	Query        string
	SortBy       string // Допустимые значения: "name", "type", "address", "created_at"
	Desc         bool
}

// ConsumerRepository управляет таблицей consumers.
type ConsumerRepository struct {
	pool *pgxpool.Pool
}

// NewConsumerRepository создаёт репозиторий потребителей.
func NewConsumerRepository(pool *pgxpool.Pool) *ConsumerRepository {
	return &ConsumerRepository{pool: pool}
}

// Create добавляет нового потребителя.
func (r *ConsumerRepository) Create(ctx context.Context, c domain.Consumer) (domain.Consumer, error) {
	if c.ID == uuid.Nil {
		c.ID = uuid.New()
	}

	const q = `
		INSERT INTO consumers (id, consumer_type, name, address, tariff_id, is_active)
		VALUES ($1, $2, $3, $4, $5, $6)
		RETURNING id, consumer_type, name, address, tariff_id, is_active, created_at, updated_at`

	var created domain.Consumer
	err := r.pool.QueryRow(ctx, q,
		c.ID, c.ConsumerType, c.Name, c.Address, c.TariffID, c.IsActive,
	).Scan(
		&created.ID,
		&created.ConsumerType,
		&created.Name,
		&created.Address,
		&created.TariffID,
		&created.IsActive,
		&created.CreatedAt,
		&created.UpdatedAt,
	)
	if err != nil {
		return domain.Consumer{}, mapPGError(err, "create consumer")
	}

	return created, nil
}

// GetByID возвращает потребителя по его UUID.
func (r *ConsumerRepository) GetByID(ctx context.Context, id uuid.UUID) (domain.Consumer, error) {
	const q = `
		SELECT id, consumer_type, name, address, tariff_id, is_active, created_at, updated_at
		FROM consumers
		WHERE id = $1`

	var c domain.Consumer
	err := r.pool.QueryRow(ctx, q, id).Scan(
		&c.ID,
		&c.ConsumerType,
		&c.Name,
		&c.Address,
		&c.TariffID,
		&c.IsActive,
		&c.CreatedAt,
		&c.UpdatedAt,
	)
	if err != nil {
		return domain.Consumer{}, mapPGError(err, "get consumer by id")
	}

	return c, nil
}

// Update обновляет данные потребителя.
func (r *ConsumerRepository) Update(ctx context.Context, c domain.Consumer) (domain.Consumer, error) {
	const q = `
		UPDATE consumers
		SET consumer_type = $2,
		    name = $3,
		    address = $4,
		    tariff_id = $5,
		    is_active = $6,
		    updated_at = now()
		WHERE id = $1
		RETURNING id, consumer_type, name, address, tariff_id, is_active, created_at, updated_at`

	var updated domain.Consumer
	err := r.pool.QueryRow(ctx, q,
		c.ID, c.ConsumerType, c.Name, c.Address, c.TariffID, c.IsActive,
	).Scan(
		&updated.ID,
		&updated.ConsumerType,
		&updated.Name,
		&updated.Address,
		&updated.TariffID,
		&updated.IsActive,
		&updated.CreatedAt,
		&updated.UpdatedAt,
	)
	if err != nil {
		return domain.Consumer{}, mapPGError(err, "update consumer")
	}

	return updated, nil
}

// Delete удаляет потребителя по UUID.
func (r *ConsumerRepository) Delete(ctx context.Context, id uuid.UUID) error {
	const q = `DELETE FROM consumers WHERE id = $1`

	tag, err := r.pool.Exec(ctx, q, id)
	if err != nil {
		return mapPGError(err, "delete consumer")
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}

const consumerListBase = `
	SELECT id, consumer_type, name, address, tariff_id, is_active, created_at, updated_at
	FROM consumers
	WHERE ($1 = '' OR consumer_type = $1)
	  AND ($2 = '' OR name ILIKE '%' || $2 || '%' OR address ILIKE '%' || $2 || '%')`

// consumerListQuery выбирает готовую SQL-константу по белому списку полей ORDER BY.
func consumerListQuery(sortBy string, desc bool) string {
	switch sortBy {
	case "name":
		if desc {
			return consumerListBase + " ORDER BY name DESC, id ASC"
		}
		return consumerListBase + " ORDER BY name ASC, id ASC"
	case "type":
		if desc {
			return consumerListBase + " ORDER BY consumer_type DESC, name ASC"
		}
		return consumerListBase + " ORDER BY consumer_type ASC, name ASC"
	case "address":
		if desc {
			return consumerListBase + " ORDER BY address DESC, name ASC"
		}
		return consumerListBase + " ORDER BY address ASC, name ASC"
	case "created_at":
		if desc {
			return consumerListBase + " ORDER BY created_at DESC, id ASC"
		}
		return consumerListBase + " ORDER BY created_at ASC, id ASC"
	default:
		// Неизвестное значение сортировки сбрасывается в безопасный дефолт.
		return consumerListBase + " ORDER BY created_at DESC, id ASC"
	}
}

// List возвращает потребителей с безопасной фильтрацией и whitelist-сортировкой.
func (r *ConsumerRepository) List(ctx context.Context, filter ConsumerFilter) ([]domain.Consumer, error) {
	q := consumerListQuery(filter.SortBy, filter.Desc)

	rows, err := r.pool.Query(ctx, q, string(filter.ConsumerType), filter.Query)
	if err != nil {
		return nil, mapPGError(err, "list consumers")
	}
	defer rows.Close()

	var result []domain.Consumer
	for rows.Next() {
		var c domain.Consumer
		if err := rows.Scan(
			&c.ID,
			&c.ConsumerType,
			&c.Name,
			&c.Address,
			&c.TariffID,
			&c.IsActive,
			&c.CreatedAt,
			&c.UpdatedAt,
		); err != nil {
			return nil, mapPGError(err, "scan consumer")
		}
		result = append(result, c)
	}
	if err := rows.Err(); err != nil {
		return nil, mapPGError(err, "iterate consumers")
	}

	return result, nil
}

// UpdateAddressByType массово меняет адрес всем потребителям заданного типа (операция варианта №60).
func (r *ConsumerRepository) UpdateAddressByType(ctx context.Context, consumerType domain.ConsumerType, newAddress string) (int64, error) {
	const q = `
		UPDATE consumers
		SET address = $2, updated_at = now()
		WHERE consumer_type = $1`

	tag, err := r.pool.Exec(ctx, q, consumerType, newAddress)
	if err != nil {
		return 0, mapPGError(err, "update addresses by consumer type")
	}
	return tag.RowsAffected(), nil
}

// DeleteCompaniesByNames удаляет указанные юридические лица по списку наименований (операция варианта №60).
func (r *ConsumerRepository) DeleteCompaniesByNames(ctx context.Context, names []string) (int64, error) {
	if len(names) == 0 {
		return 0, nil
	}

	const q = `
		DELETE FROM consumers
		WHERE consumer_type = 'legal'
		  AND name = ANY($1)`

	tag, err := r.pool.Exec(ctx, q, names)
	if err != nil {
		return 0, mapPGError(err, "delete companies by names")
	}
	return tag.RowsAffected(), nil
}