package postgres

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"traffic-service/internal/domain"
)

// UserRepository управляет таблицей users (закрытый периметр веб-панели).
type UserRepository struct {
	pool *pgxpool.Pool
}

// NewUserRepository создаёт репозиторий пользователей.
func NewUserRepository(pool *pgxpool.Pool) *UserRepository {
	return &UserRepository{pool: pool}
}

// Create создаёт новую учётную запись пользователя.
func (r *UserRepository) Create(ctx context.Context, u domain.User) (domain.User, error) {
	if u.ID == uuid.Nil {
		u.ID = uuid.New()
	}

	const q = `
		INSERT INTO users (id, username, password_hash, role)
		VALUES ($1, $2, $3, $4)
		RETURNING id, username, password_hash, role, created_at, updated_at`

	var created domain.User
	err := r.pool.QueryRow(ctx, q, u.ID, u.Username, u.PasswordHash, u.Role).Scan(
		&created.ID,
		&created.Username,
		&created.PasswordHash,
		&created.Role,
		&created.CreatedAt,
		&created.UpdatedAt,
	)
	if err != nil {
		return domain.User{}, mapPGError(err, "create user")
	}

	return created, nil
}

// GetByID возвращает пользователя по UUID.
func (r *UserRepository) GetByID(ctx context.Context, id uuid.UUID) (domain.User, error) {
	const q = `
		SELECT id, username, password_hash, role, created_at, updated_at
		FROM users
		WHERE id = $1`

	var u domain.User
	err := r.pool.QueryRow(ctx, q, id).Scan(
		&u.ID, &u.Username, &u.PasswordHash, &u.Role, &u.CreatedAt, &u.UpdatedAt,
	)
	if err != nil {
		return domain.User{}, mapPGError(err, "get user by id")
	}
	return u, nil
}

// GetByUsername возвращает пользователя по логину.
func (r *UserRepository) GetByUsername(ctx context.Context, username string) (domain.User, error) {
	const q = `
		SELECT id, username, password_hash, role, created_at, updated_at
		FROM users
		WHERE username = $1`

	var u domain.User
	err := r.pool.QueryRow(ctx, q, username).Scan(
		&u.ID, &u.Username, &u.PasswordHash, &u.Role, &u.CreatedAt, &u.UpdatedAt,
	)
	if err != nil {
		return domain.User{}, mapPGError(err, "get user by username")
	}
	return u, nil
}

// UpdatePasswordHash обновляет bcrypt-хэш пароля пользователя.
func (r *UserRepository) UpdatePasswordHash(ctx context.Context, id uuid.UUID, passwordHash string) error {
	const q = `
		UPDATE users
		SET password_hash = $2, updated_at = now()
		WHERE id = $1`

	tag, err := r.pool.Exec(ctx, q, id, passwordHash)
	if err != nil {
		return mapPGError(err, "update user password hash")
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}

// List возвращает всех пользователей, отсортированных по логину.
func (r *UserRepository) List(ctx context.Context) ([]domain.User, error) {
	const q = `
		SELECT id, username, password_hash, role, created_at, updated_at
		FROM users
		ORDER BY username ASC`

	rows, err := r.pool.Query(ctx, q)
	if err != nil {
		return nil, mapPGError(err, "list users")
	}
	defer rows.Close()

	var result []domain.User
	for rows.Next() {
		var u domain.User
		if err := rows.Scan(
			&u.ID, &u.Username, &u.PasswordHash, &u.Role, &u.CreatedAt, &u.UpdatedAt,
		); err != nil {
			return nil, mapPGError(err, "scan user")
		}
		result = append(result, u)
	}
	if err := rows.Err(); err != nil {
		return nil, mapPGError(err, "iterate users")
	}
	return result, nil
}

// Delete удаляет пользователя по UUID.
func (r *UserRepository) Delete(ctx context.Context, id uuid.UUID) error {
	const q = `DELETE FROM users WHERE id = $1`

	tag, err := r.pool.Exec(ctx, q, id)
	if err != nil {
		return mapPGError(err, "delete user")
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}

// UpdateUsername меняет логин пользователя. При совпадении с уже занятым логином возвращает domain.ErrConflict.
func (r *UserRepository) UpdateUsername(ctx context.Context, id uuid.UUID, username string) (domain.User, error) {
	const q = `
		UPDATE users
		SET username = $2, updated_at = now()
		WHERE id = $1
		RETURNING id, username, password_hash, role, created_at, updated_at`

	var updated domain.User
	err := r.pool.QueryRow(ctx, q, id, username).Scan(
		&updated.ID,
		&updated.Username,
		&updated.PasswordHash,
		&updated.Role,
		&updated.CreatedAt,
		&updated.UpdatedAt,
	)
	if err != nil {
		return domain.User{}, mapPGError(err, "update username")
	}
	return updated, nil
}
