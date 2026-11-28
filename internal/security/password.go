// Package security реализует компоненты информационной безопасности:
// хэширование паролей и управление пользовательскими сессиями.
package security

import (
	"fmt"
	"strings"

	"golang.org/x/crypto/bcrypt"

	"traffic-coursework/internal/domain"
)

// BcryptHasher выполняет хэширование и верификацию паролей с помощью алгоритма bcrypt.
type BcryptHasher struct {
	cost int
}

// NewBcryptHasher создаёт новый хэшер с указанной стоимостью вычислений.
// Если cost выходит за допустимые пределы, используется bcrypt.DefaultCost.
func NewBcryptHasher(cost int) *BcryptHasher {
	if cost < bcrypt.MinCost || cost > bcrypt.MaxCost {
		cost = bcrypt.DefaultCost
	}
	return &BcryptHasher{cost: cost}
}

// Hash возвращает bcrypt-хэш для переданного пароля.
func (h *BcryptHasher) Hash(password string) (string, error) {
	if strings.TrimSpace(password) == "" {
		return "", fmt.Errorf("%w: password must not be empty", domain.ErrInvalidInput)
	}

	hashed, err := bcrypt.GenerateFromPassword([]byte(password), h.cost)
	if err != nil {
		return "", fmt.Errorf("hash password: %w", err)
	}

	return string(hashed), nil
}

// Verify сверяет открытый пароль с его bcrypt-хэшем.
func (h *BcryptHasher) Verify(hash, password string) bool {
	if hash == "" || password == "" {
		return false
	}
	return bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)) == nil
}
