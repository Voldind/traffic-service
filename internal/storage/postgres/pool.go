package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"traffic-service/internal/domain"
)

const pingTimeout = 5 * time.Second

// Коды ошибок PostgreSQL (SQLSTATE).
const (
	pgErrUniqueViolation     = "23505"
	pgErrForeignKeyViolation = "23503"
	pgErrRestrictViolation   = "23001"
	pgErrCheckViolation      = "23514"
)

// NewPool создаёт пул соединений pgxpool и сразу проверяет доступность БД (Fail Fast).
func NewPool(ctx context.Context, dsn string) (*pgxpool.Pool, error) {
	poolCfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		return nil, fmt.Errorf("parse postgres DSN: %w", err)
	}

	pool, err := pgxpool.NewWithConfig(ctx, poolCfg)
	if err != nil {
		return nil, fmt.Errorf("create postgres pool: %w", err)
	}

	pingCtx, cancel := context.WithTimeout(ctx, pingTimeout)
	defer cancel()

	if err := pool.Ping(pingCtx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("postgres ping failed (check container is running and .env credentials are valid): %w", err)
	}

	return pool, nil
}

// mapPGError преобразует ошибки pgx/PostgreSQL в доменные ошибки с сохранением цепочки %w.
func mapPGError(err error, op string) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return fmt.Errorf("%s: %w", op, domain.ErrNotFound)
	}

	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		switch pgErr.Code {
		case pgErrUniqueViolation:
			return fmt.Errorf("%s (%s): %w", op, pgErr.ConstraintName, domain.ErrConflict)
		case pgErrForeignKeyViolation, pgErrRestrictViolation:
			return fmt.Errorf("%s (%s): %w", op, pgErr.ConstraintName, domain.ErrConflict)
		case pgErrCheckViolation:
			return fmt.Errorf("%s (%s): %w", op, pgErr.ConstraintName, domain.ErrInvalidInput)
		}
	}

	return fmt.Errorf("%s: %w", op, err)
}
