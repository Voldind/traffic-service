package domain

import (
	"fmt"
	"strings"
)

// Role определяет уровень прав пользователя в системе.
type Role string

const (
	// RoleAdmin предоставляет полный доступ к управлению системой.
	RoleAdmin Role = "admin"
	// RoleOperator предоставляет стандартный доступ к работе с данными трафика.
	RoleOperator Role = "operator"
)

// IsValid проверяет корректность роли пользователя.
func (r Role) IsValid() bool {
	return r == RoleAdmin || r == RoleOperator
}

// User представляет учётную запись пользователя (хранится в users.bin).
type User struct {
	BaseEntity
	Username     string
	PasswordHash string
	Role         Role
}

// NewUser создаёт и валидирует новую учётную запись пользователя.
func NewUser(id, username, passwordHash string, role Role) (User, error) {
	u := User{
		BaseEntity:   NewBaseEntity(id),
		Username:     strings.TrimSpace(username),
		PasswordHash: passwordHash,
		Role:         role,
	}

	if err := u.Validate(); err != nil {
		return User{}, err
	}

	return u, nil
}

// Validate проверяет корректность полей пользователя.
func (u User) Validate() error {
	if strings.TrimSpace(u.Username) == "" {
		return fmt.Errorf("%w: username must not be empty", ErrInvalidInput)
	}
	if strings.TrimSpace(u.PasswordHash) == "" {
		return fmt.Errorf("%w: password hash must not be empty", ErrInvalidInput)
	}
	if !u.Role.IsValid() {
		return fmt.Errorf("%w: invalid user role %q", ErrInvalidInput, u.Role)
	}
	return nil
}
