package service

import (
	"fmt"
	"strings"

	"traffic-coursework/internal/domain"
	"traffic-coursework/internal/security"
)

// AuthService отвечает за регистрацию, аутентификацию, смену пароля и управление сессиями.
type AuthService struct {
	users    UserRepository
	hasher   PasswordHasher
	sessions SessionManager
}

// NewAuthService создаёт новый экземпляр AuthService.
func NewAuthService(users UserRepository, hasher PasswordHasher, sessions SessionManager) *AuthService {
	return &AuthService{
		users:    users,
		hasher:   hasher,
		sessions: sessions,
	}
}

// EnsureDefaultAdmin создаёт учётную запись администратора по умолчанию, если users.bin пуст.
func (s *AuthService) EnsureDefaultAdmin(username, password string) error {
	all, err := s.users.GetAll()
	if err != nil {
		return fmt.Errorf("load users: %w", err)
	}
	if len(all) > 0 {
		return nil
	}

	_, err = s.Register(username, password, domain.RoleAdmin)
	return err
}

// Register регистрирует нового пользователя с проверкой уникальности логина.
func (s *AuthService) Register(username, password string, role domain.Role) (domain.User, error) {
	login := strings.TrimSpace(username)
	if login == "" {
		return domain.User{}, fmt.Errorf("%w: username must not be empty", domain.ErrInvalidInput)
	}

	existing, err := s.users.GetAll()
	if err != nil {
		return domain.User{}, fmt.Errorf("list users: %w", err)
	}
	for _, u := range existing {
		if strings.EqualFold(u.Username, login) {
			return domain.User{}, fmt.Errorf("%w: user %q already exists", domain.ErrDuplicateName, login)
		}
	}

	hash, err := s.hasher.Hash(password)
	if err != nil {
		return domain.User{}, err
	}

	id, err := newID()
	if err != nil {
		return domain.User{}, err
	}

	user, err := domain.NewUser(id, login, hash, role)
	if err != nil {
		return domain.User{}, err
	}

	if err := s.users.Create(user); err != nil {
		return domain.User{}, fmt.Errorf("save user: %w", err)
	}

	return user, nil
}

// Login проверяет учётные данные пользователя и создаёт новую сессию.
func (s *AuthService) Login(username, password string) (security.Session, domain.User, error) {
	login := strings.TrimSpace(username)
	if login == "" || password == "" {
		return security.Session{}, domain.User{}, domain.ErrUnauthorized
	}

	all, err := s.users.GetAll()
	if err != nil {
		return security.Session{}, domain.User{}, fmt.Errorf("list users: %w", err)
	}

	for _, u := range all {
		if strings.EqualFold(u.Username, login) {
			if !s.hasher.Verify(u.PasswordHash, password) {
				return security.Session{}, domain.User{}, domain.ErrUnauthorized
			}
			sess, sessErr := s.sessions.Create(u.ID, u.Username, u.Role)
			if sessErr != nil {
				return security.Session{}, domain.User{}, sessErr
			}
			return sess, u, nil
		}
	}

	return security.Session{}, domain.User{}, domain.ErrUnauthorized
}

// Logout завершает активную сессию по токену.
func (s *AuthService) Logout(token string) {
	s.sessions.Delete(token)
}

// Authenticate возвращает активную сессию по токену или domain.ErrUnauthorized.
func (s *AuthService) Authenticate(token string) (security.Session, error) {
	sess, ok := s.sessions.Get(token)
	if !ok {
		return security.Session{}, domain.ErrUnauthorized
	}
	return sess, nil
}

// ChangePassword проверяет текущий пароль пользователя и обновляет его хэш.
func (s *AuthService) ChangePassword(userID, oldPassword, newPassword string) error {
	user, err := s.users.GetByID(userID)
	if err != nil {
		return err
	}

	if !s.hasher.Verify(user.PasswordHash, oldPassword) {
		return domain.ErrUnauthorized
	}

	newHash, err := s.hasher.Hash(newPassword)
	if err != nil {
		return err
	}

	user.PasswordHash = newHash
	user.Touch()

	if err := s.users.Update(user); err != nil {
		return fmt.Errorf("update password: %w", err)
	}
	return nil
}
