package service_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"traffic-service/internal/domain"
	"traffic-service/internal/security"
	"traffic-service/internal/service"
)

type stubUserStore struct {
	mu    sync.RWMutex
	users map[uuid.UUID]domain.User
}

func newStubUserStore() *stubUserStore {
	return &stubUserStore{users: make(map[uuid.UUID]domain.User)}
}

func (s *stubUserStore) Create(_ context.Context, u domain.User) (domain.User, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	for _, existing := range s.users {
		if existing.Username == u.Username {
			return domain.User{}, domain.ErrConflict
		}
	}
	if u.ID == uuid.Nil {
		u.ID = uuid.New()
	}
	s.users[u.ID] = u
	return u, nil
}

func (s *stubUserStore) GetByID(_ context.Context, id uuid.UUID) (domain.User, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	u, ok := s.users[id]
	if !ok {
		return domain.User{}, domain.ErrNotFound
	}
	return u, nil
}

func (s *stubUserStore) GetByUsername(_ context.Context, username string) (domain.User, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	for _, u := range s.users {
		if u.Username == username {
			return u, nil
		}
	}
	return domain.User{}, domain.ErrNotFound
}

func (s *stubUserStore) UpdatePasswordHash(_ context.Context, id uuid.UUID, passwordHash string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	u, ok := s.users[id]
	if !ok {
		return domain.ErrNotFound
	}
	u.PasswordHash = passwordHash
	s.users[id] = u
	return nil
}

func (s *stubUserStore) List(_ context.Context) ([]domain.User, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	out := make([]domain.User, 0, len(s.users))
	for _, u := range s.users {
		out = append(out, u)
	}
	return out, nil
}

func (s *stubUserStore) Delete(_ context.Context, id uuid.UUID) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if _, ok := s.users[id]; !ok {
		return domain.ErrNotFound
	}
	delete(s.users, id)
	return nil
}

func TestAuthServiceRBACAndLifecycle(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	store := newStubUserStore()
	sessions := security.NewSessionManager(time.Hour, false)
	auth := service.NewAuthService(store, sessions)

	// 1. Сидирование дефолтного администратора (идемпотентно).
	if err := auth.EnsureDefaultAdmin(ctx, "admin", "admin-secret-123"); err != nil {
		t.Fatalf("EnsureDefaultAdmin(1) error = %v", err)
	}
	if err := auth.EnsureDefaultAdmin(ctx, "admin", "admin-secret-123"); err != nil {
		t.Fatalf("EnsureDefaultAdmin(2) error = %v", err)
	}

	// 2. Вход с неверным паролем и неизвестным логином -> ErrUnauthorized.
	if _, err := auth.Login(ctx, "admin", "wrong-pass"); !errors.Is(err, domain.ErrUnauthorized) {
		t.Fatalf("Login(wrong pass) error = %v, want ErrUnauthorized", err)
	}
	if _, err := auth.Login(ctx, "ghost", "any-pass"); !errors.Is(err, domain.ErrUnauthorized) {
		t.Fatalf("Login(unknown user) error = %v, want ErrUnauthorized", err)
	}

	// 3. Успешный вход администратора и создание оператора.
	adminSess, err := auth.Login(ctx, "admin", "admin-secret-123")
	if err != nil {
		t.Fatalf("Login(admin) error = %v", err)
	}

	opUser, err := auth.CreateUser(ctx, adminSess, "operator1", "operator-pass-123", domain.RoleOperator)
	if err != nil {
		t.Fatalf("CreateUser(operator1) error = %v", err)
	}

	opSess, err := auth.Login(ctx, "operator1", "operator-pass-123")
	if err != nil {
		t.Fatalf("Login(operator1) error = %v", err)
	}

	// 4. Проверка RBAC: оператор не может создавать, просматривать список и удалять пользователей.
	if _, err := auth.CreateUser(ctx, opSess, "hacker", "password-123", domain.RoleAdmin); !errors.Is(err, domain.ErrForbidden) {
		t.Errorf("operator CreateUser error = %v, want ErrForbidden", err)
	}
	if _, err := auth.ListUsers(ctx, opSess); !errors.Is(err, domain.ErrForbidden) {
		t.Errorf("operator ListUsers error = %v, want ErrForbidden", err)
	}
	if err := auth.DeleteUser(ctx, opSess, adminSess.UserID); !errors.Is(err, domain.ErrForbidden) {
		t.Errorf("operator DeleteUser error = %v, want ErrForbidden", err)
	}
	if err := auth.ChangePassword(ctx, opSess, adminSess.UserID, "new-password-123"); !errors.Is(err, domain.ErrForbidden) {
		t.Errorf("operator ChangePassword(other) error = %v, want ErrForbidden", err)
	}

	// 5. Оператор может сменить свой пароль; после смены старая сессия отзывается.
	if err := auth.ChangePassword(ctx, opSess, opUser.ID, "new-operator-pass"); err != nil {
		t.Fatalf("operator ChangePassword(self) error = %v", err)
	}
	if _, err := auth.Authenticate(opSess.Token); !errors.Is(err, domain.ErrUnauthorized) {
		t.Errorf("old session after password change error = %v, want ErrUnauthorized", err)
	}

	// 6. Админ не может удалить самого себя, но может удалить оператора.
	if err := auth.DeleteUser(ctx, adminSess, adminSess.UserID); !errors.Is(err, domain.ErrInvalidInput) {
		t.Errorf("admin DeleteUser(self) error = %v, want ErrInvalidInput", err)
	}
	if err := auth.DeleteUser(ctx, adminSess, opUser.ID); err != nil {
		t.Fatalf("admin DeleteUser(operator) error = %v", err)
	}

	// 7. Logout отзывает токен.
	auth.Logout(adminSess.Token)
	if _, err := auth.Authenticate(adminSess.Token); !errors.Is(err, domain.ErrUnauthorized) {
		t.Errorf("Authenticate after Logout error = %v, want ErrUnauthorized", err)
	}
}

func TestAuthServiceChangeOwnPassword(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	store := newStubUserStore()
	sessions := security.NewSessionManager(time.Hour, false)
	auth := service.NewAuthService(store, sessions)

	if err := auth.EnsureDefaultAdmin(ctx, "admin", "old-password-123"); err != nil {
		t.Fatalf("EnsureDefaultAdmin() error = %v", err)
	}

	sess, err := auth.Login(ctx, "admin", "old-password-123")
	if err != nil {
		t.Fatalf("Login() error = %v", err)
	}

	// Неверный текущий пароль -> ErrUnauthorized.
	if err := auth.ChangeOwnPassword(ctx, sess, "wrong-old-pass", "new-password-456"); !errors.Is(err, domain.ErrUnauthorized) {
		t.Fatalf("ChangeOwnPassword(wrong old) error = %v, want ErrUnauthorized", err)
	}

	// Верный текущий пароль -> смена успешна, старая сессия отозвана.
	if err := auth.ChangeOwnPassword(ctx, sess, "old-password-123", "new-password-456"); err != nil {
		t.Fatalf("ChangeOwnPassword() error = %v", err)
	}
	if _, err := auth.Authenticate(sess.Token); !errors.Is(err, domain.ErrUnauthorized) {
		t.Errorf("old session must be revoked, got err = %v", err)
	}
	if _, err := auth.Login(ctx, "admin", "new-password-456"); err != nil {
		t.Errorf("Login(new password) error = %v", err)
	}
}

func (s *stubUserStore) UpdateUsername(_ context.Context, id uuid.UUID, username string) (domain.User, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	for otherID, existing := range s.users {
		if otherID != id && existing.Username == username {
			return domain.User{}, domain.ErrConflict
		}
	}
	u, ok := s.users[id]
	if !ok {
		return domain.User{}, domain.ErrNotFound
	}
	u.Username = username
	s.users[id] = u
	return u, nil
}

func TestAuthServiceUpdateUsername(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	store := newStubUserStore()
	sessions := security.NewSessionManager(time.Hour, false)
	auth := service.NewAuthService(store, sessions)

	if err := auth.EnsureDefaultAdmin(ctx, "admin", "admin-pass-123"); err != nil {
		t.Fatalf("EnsureDefaultAdmin() error = %v", err)
	}
	adminSess, err := auth.Login(ctx, "admin", "admin-pass-123")
	if err != nil {
		t.Fatalf("Login(admin) error = %v", err)
	}

	op, err := auth.CreateUser(ctx, adminSess, "operator1", "op-pass-123", domain.RoleOperator)
	if err != nil {
		t.Fatalf("CreateUser() error = %v", err)
	}
	opSess, err := auth.Login(ctx, "operator1", "op-pass-123")
	if err != nil {
		t.Fatalf("Login(op) error = %v", err)
	}

	// Оператор не может менять логины -> ErrForbidden.
	if _, err := auth.UpdateUsername(ctx, opSess, op.ID, "newop"); !errors.Is(err, domain.ErrForbidden) {
		t.Errorf("operator UpdateUsername error = %v, want ErrForbidden", err)
	}

	// Занятый логин -> ErrConflict.
	if _, err := auth.UpdateUsername(ctx, adminSess, op.ID, "admin"); !errors.Is(err, domain.ErrConflict) {
		t.Errorf("duplicate UpdateUsername error = %v, want ErrConflict", err)
	}

	// Успешная смена логина отзывает старую сессию пользователя.
	updated, err := auth.UpdateUsername(ctx, adminSess, op.ID, "operator_new")
	if err != nil {
		t.Fatalf("UpdateUsername() error = %v", err)
	}
	if updated.Username != "operator_new" {
		t.Errorf("Username = %q, want operator_new", updated.Username)
	}
	if _, err := auth.Authenticate(opSess.Token); !errors.Is(err, domain.ErrUnauthorized) {
		t.Errorf("old operator session must be revoked, got err = %v", err)
	}
}
