package service

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"

	"traffic-service/internal/domain"
	"traffic-service/internal/security"
)

// UserStore описывает минимальный контракт хранилища пользователей для AuthService.
type UserStore interface {
	Create(ctx context.Context, u domain.User) (domain.User, error)
	GetByID(ctx context.Context, id uuid.UUID) (domain.User, error)
	GetByUsername(ctx context.Context, username string) (domain.User, error)
	UpdatePasswordHash(ctx context.Context, id uuid.UUID, passwordHash string) error
	UpdateUsername(ctx context.Context, id uuid.UUID, username string) (domain.User, error)
	List(ctx context.Context) ([]domain.User, error)
	Delete(ctx context.Context, id uuid.UUID) error
}

// AuthService управляет аутентификацией, сессиями и RBAC-операциями над пользователями.
type AuthService struct {
	users    UserStore
	sessions *security.SessionManager
}

// NewAuthService создаёт сервис аутентификации и управления пользователями.
func NewAuthService(users UserStore, sessions *security.SessionManager) *AuthService {
	return &AuthService{
		users:    users,
		sessions: sessions,
	}
}

// EnsureDefaultAdmin создаёт начального администратора при старте сервиса.
func (s *AuthService) EnsureDefaultAdmin(ctx context.Context, username, plainPassword string) error {
	username = strings.TrimSpace(username)
	if _, err := s.users.GetByUsername(ctx, username); err == nil {
		return nil
	} else if !errors.Is(err, domain.ErrNotFound) {
		return fmt.Errorf("check default admin %q: %w", username, err)
	}

	hash, err := security.HashPassword(plainPassword)
	if err != nil {
		return fmt.Errorf("hash default admin password: %w", err)
	}

	admin := domain.User{
		ID:           uuid.New(),
		Username:     username,
		PasswordHash: hash,
		Role:         domain.RoleAdmin,
	}
	if err := admin.Validate(); err != nil {
		return fmt.Errorf("validate default admin: %w", err)
	}

	if _, err := s.users.Create(ctx, admin); err != nil && !errors.Is(err, domain.ErrConflict) {
		return fmt.Errorf("create default admin: %w", err)
	}
	return nil
}

// Login проверяет учётные данные и создаёт новую сессию.
// Не раскрывает, существует ли логин: и неизвестный пользователь, и неверный пароль возвращают ErrUnauthorized.
func (s *AuthService) Login(ctx context.Context, username, plainPassword string) (security.Session, error) {
	u, err := s.users.GetByUsername(ctx, strings.TrimSpace(username))
	if err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			return security.Session{}, domain.ErrUnauthorized
		}
		return security.Session{}, fmt.Errorf("load user %q: %w", username, err)
	}

	if err := security.VerifyPassword(u.PasswordHash, plainPassword); err != nil {
		return security.Session{}, err
	}

	sess, err := s.sessions.Create(u)
	if err != nil {
		return security.Session{}, fmt.Errorf("create session for %q: %w", u.Username, err)
	}
	return sess, nil
}

// Logout завершает текущую сессию по токену.
func (s *AuthService) Logout(token string) {
	s.sessions.Delete(token)
}

// Authenticate проверяет токен сессии и возвращает активную сессию пользователя.
func (s *AuthService) Authenticate(token string) (security.Session, error) {
	return s.sessions.Get(token)
}

// CreateUser создаёт новую учётную запись (только для роли admin).
func (s *AuthService) CreateUser(ctx context.Context, actor security.Session, username, plainPassword string, role domain.UserRole) (domain.User, error) {
	if actor.Role != domain.RoleAdmin {
		return domain.User{}, domain.ErrForbidden
	}

	hash, err := security.HashPassword(plainPassword)
	if err != nil {
		return domain.User{}, err
	}

	u := domain.User{
		ID:           uuid.New(),
		Username:     strings.TrimSpace(username),
		PasswordHash: hash,
		Role:         role,
	}
	if err := u.Validate(); err != nil {
		return domain.User{}, err
	}

	created, err := s.users.Create(ctx, u)
	if err != nil {
		return domain.User{}, fmt.Errorf("create user %q: %w", u.Username, err)
	}
	return created, nil
}

// ListUsers возвращает список всех учётных записей (только для роли admin).
func (s *AuthService) ListUsers(ctx context.Context, actor security.Session) ([]domain.User, error) {
	if actor.Role != domain.RoleAdmin {
		return nil, domain.ErrForbidden
	}

	users, err := s.users.List(ctx)
	if err != nil {
		return nil, fmt.Errorf("list users: %w", err)
	}
	return users, nil
}

// DeleteUser удаляет учётную запись (только для роли admin; удалить самого себя нельзя).
func (s *AuthService) DeleteUser(ctx context.Context, actor security.Session, targetID uuid.UUID) error {
	if actor.Role != domain.RoleAdmin {
		return domain.ErrForbidden
	}
	if actor.UserID == targetID {
		return fmt.Errorf("admin cannot delete own account: %w", domain.ErrInvalidInput)
	}

	if err := s.users.Delete(ctx, targetID); err != nil {
		return fmt.Errorf("delete user %s: %w", targetID, err)
	}
	s.sessions.DeleteByUserID(targetID)
	return nil
}

// ChangePassword меняет пароль пользователя.
// Администратор может сменить пароль любому пользователю, оператор — только себе.
func (s *AuthService) ChangePassword(ctx context.Context, actor security.Session, targetID uuid.UUID, newPlainPassword string) error {
	if actor.Role != domain.RoleAdmin && actor.UserID != targetID {
		return domain.ErrForbidden
	}

	hash, err := security.HashPassword(newPlainPassword)
	if err != nil {
		return err
	}

	if err := s.users.UpdatePasswordHash(ctx, targetID, hash); err != nil {
		return fmt.Errorf("update password for user %s: %w", targetID, err)
	}

	s.sessions.DeleteByUserID(targetID)
	return nil
}

// ChangeOwnPassword меняет пароль текущего пользователя после проверки старого пароля
// и отзывает все его активные сессии.
func (s *AuthService) ChangeOwnPassword(ctx context.Context, actor security.Session, oldPlainPassword, newPlainPassword string) error {
	if !actor.Role.Valid() {
		return domain.ErrUnauthorized
	}

	u, err := s.users.GetByID(ctx, actor.UserID)
	if err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			return domain.ErrUnauthorized
		}
		return fmt.Errorf("load user %s: %w", actor.UserID, err)
	}

	if err := security.VerifyPassword(u.PasswordHash, oldPlainPassword); err != nil {
		return err
	}

	hash, err := security.HashPassword(newPlainPassword)
	if err != nil {
		return err
	}

	if err := s.users.UpdatePasswordHash(ctx, actor.UserID, hash); err != nil {
		return fmt.Errorf("update password for user %s: %w", actor.UserID, err)
	}

	s.sessions.DeleteByUserID(actor.UserID)
	return nil
}

// UpdateUsername изменяет логин указанного пользователя (только для роли admin).
func (s *AuthService) UpdateUsername(ctx context.Context, actor security.Session, targetID uuid.UUID, newUsername string) (domain.User, error) {
	if actor.Role != domain.RoleAdmin {
		return domain.User{}, domain.ErrForbidden
	}
	if targetID == uuid.Nil {
		return domain.User{}, fmt.Errorf("user id must not be nil: %w", domain.ErrInvalidInput)
	}

	trimmed := strings.TrimSpace(newUsername)
	checkUser := domain.User{
		Username:     trimmed,
		PasswordHash: "placeholder",
		Role:         domain.RoleOperator,
	}
	if err := checkUser.Validate(); err != nil {
		return domain.User{}, err
	}

	updated, err := s.users.UpdateUsername(ctx, targetID, trimmed)
	if err != nil {
		return domain.User{}, fmt.Errorf("update username for user %s: %w", targetID, err)
	}

	s.sessions.DeleteByUserID(targetID)
	return updated, nil
}
