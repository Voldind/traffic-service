package postgres

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"traffic-service/internal/domain"
)

// TrafficEventRepository управляет таблицами traffic_events и rejected_events (DLQ).
type TrafficEventRepository struct {
	pool *pgxpool.Pool
}

// NewTrafficEventRepository создаёт репозиторий событий телеметрии.
func NewTrafficEventRepository(pool *pgxpool.Pool) *TrafficEventRepository {
	return &TrafficEventRepository{pool: pool}
}

// InsertBatch записывает пачку событий через pgx.Batch с идемпотентной дедупликацией по event_id.
// Возвращает количество фактически вставленных новых строк (дубликаты игнорируются).
func (r *TrafficEventRepository) InsertBatch(ctx context.Context, events []domain.TrafficEvent) (int64, error) {
	if len(events) == 0 {
		return 0, nil
	}

	const q = `
		INSERT INTO traffic_events (event_id, consumer_id, event_time, bytes_in, bytes_out, source_node)
		VALUES ($1, $2, $3, $4, $5, $6)
		ON CONFLICT (event_id) DO NOTHING`

	batch := &pgx.Batch{}
	for _, ev := range events {
		batch.Queue(q, ev.EventID, ev.ConsumerID, ev.EventTime, ev.BytesIn, ev.BytesOut, ev.SourceNode)
	}

	br := r.pool.SendBatch(ctx, batch)
	defer func() {
		_ = br.Close()
	}()

	var inserted int64
	for i := range events {
		tag, err := br.Exec()
		if err != nil {
			return inserted, mapPGError(err, fmt.Sprintf("insert traffic event batch item %d", i))
		}
		inserted += tag.RowsAffected()
	}

	if err := br.Close(); err != nil {
		return inserted, mapPGError(err, "close traffic event batch")
	}

	return inserted, nil
}

// ListByConsumer возвращает последние события потребителя (сортировка по event_time DESC).
func (r *TrafficEventRepository) ListByConsumer(ctx context.Context, consumerID uuid.UUID, limit int) ([]domain.TrafficEvent, error) {
	if limit <= 0 {
		limit = 100
	}

	const q = `
		SELECT event_id, consumer_id, event_time, received_at, bytes_in, bytes_out, source_node
		FROM traffic_events
		WHERE consumer_id = $1
		ORDER BY event_time DESC
		LIMIT $2`

	rows, err := r.pool.Query(ctx, q, consumerID, limit)
	if err != nil {
		return nil, mapPGError(err, "list traffic events by consumer")
	}
	defer rows.Close()

	var result []domain.TrafficEvent
	for rows.Next() {
		var ev domain.TrafficEvent
		if err := rows.Scan(
			&ev.EventID,
			&ev.ConsumerID,
			&ev.EventTime,
			&ev.ReceivedAt,
			&ev.BytesIn,
			&ev.BytesOut,
			&ev.SourceNode,
		); err != nil {
			return nil, mapPGError(err, "scan traffic event")
		}
		result = append(result, ev)
	}
	if err := rows.Err(); err != nil {
		return nil, mapPGError(err, "iterate traffic events")
	}

	return result, nil
}

// InsertRejected сохраняет битый/невалидный пакет в Dead Letter Queue (rejected_events).
func (r *TrafficEventRepository) InsertRejected(ctx context.Context, rawPayload, errorReason string) (int64, error) {
	const q = `
		INSERT INTO rejected_events (raw_payload, error_reason)
		VALUES ($1, $2)
		RETURNING id`

	var id int64
	if err := r.pool.QueryRow(ctx, q, rawPayload, errorReason).Scan(&id); err != nil {
		return 0, mapPGError(err, "insert rejected event")
	}
	return id, nil
}

// DeleteRejected удаляет запись из DLQ по идентификатору (удобно для очистки в тестах).
func (r *TrafficEventRepository) DeleteRejected(ctx context.Context, id int64) error {
	const q = `DELETE FROM rejected_events WHERE id = $1`

	tag, err := r.pool.Exec(ctx, q, id)
	if err != nil {
		return mapPGError(err, "delete rejected event")
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}
