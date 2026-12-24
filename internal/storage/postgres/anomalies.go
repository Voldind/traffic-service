package postgres

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"traffic-service/internal/domain"
)

// AnomalyRepository управляет таблицей anomalies.
type AnomalyRepository struct {
	pool *pgxpool.Pool
}

// NewAnomalyRepository создаёт репозиторий аномалий ИБ.
func NewAnomalyRepository(pool *pgxpool.Pool) *AnomalyRepository {
	return &AnomalyRepository{pool: pool}
}

// Create сохраняет выявленную аномалию.
func (r *AnomalyRepository) Create(ctx context.Context, a domain.Anomaly) (domain.Anomaly, error) {
	if a.ID == uuid.Nil {
		a.ID = uuid.New()
	}
	if a.Status == "" {
		a.Status = domain.AnomalyOpen
	}

	const q = `
		INSERT INTO anomalies (id, consumer_id, event_id, anomaly_type, severity, z_score, details, status)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
		RETURNING id, consumer_id, event_id, detected_at, anomaly_type, severity, z_score, details, status`

	var created domain.Anomaly
	err := r.pool.QueryRow(ctx, q,
		a.ID, a.ConsumerID, a.EventID, a.AnomalyType, a.Severity, a.ZScore, a.Details, a.Status,
	).Scan(
		&created.ID,
		&created.ConsumerID,
		&created.EventID,
		&created.DetectedAt,
		&created.AnomalyType,
		&created.Severity,
		&created.ZScore,
		&created.Details,
		&created.Status,
	)
	if err != nil {
		return domain.Anomaly{}, mapPGError(err, "create anomaly")
	}
	return created, nil
}

// List возвращает список аномалий с опциональной фильтрацией по статусу.
func (r *AnomalyRepository) List(ctx context.Context, status domain.AnomalyStatus, limit int) ([]domain.Anomaly, error) {
	if limit <= 0 {
		limit = 100
	}

	const q = `
		SELECT id, consumer_id, event_id, detected_at, anomaly_type, severity, z_score, details, status
		FROM anomalies
		WHERE ($1 = '' OR status = $1)
		ORDER BY detected_at DESC
		LIMIT $2`

	rows, err := r.pool.Query(ctx, q, string(status), limit)
	if err != nil {
		return nil, mapPGError(err, "list anomalies")
	}
	defer rows.Close()

	var result []domain.Anomaly
	for rows.Next() {
		var a domain.Anomaly
		if err := rows.Scan(
			&a.ID,
			&a.ConsumerID,
			&a.EventID,
			&a.DetectedAt,
			&a.AnomalyType,
			&a.Severity,
			&a.ZScore,
			&a.Details,
			&a.Status,
		); err != nil {
			return nil, mapPGError(err, "scan anomaly")
		}
		result = append(result, a)
	}
	if err := rows.Err(); err != nil {
		return nil, mapPGError(err, "iterate anomalies")
	}

	return result, nil
}

// UpdateStatus меняет статус алерта (open -> acknowledged -> resolved).
func (r *AnomalyRepository) UpdateStatus(ctx context.Context, id uuid.UUID, status domain.AnomalyStatus) error {
	const q = `UPDATE anomalies SET status = $2 WHERE id = $1`

	tag, err := r.pool.Exec(ctx, q, id, status)
	if err != nil {
		return mapPGError(err, "update anomaly status")
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}
