package security

import (
	"errors"
	"fmt"

	"golang.org/x/crypto/bcrypt"

	"traffic-service/internal/domain"
)

const (
	minPasswordLen = 8
	maxPasswordLen = 72 // ограничение алгоритма bcrypt
)

// HashPassword проверяет длину пароля и возвращает его bcrypt-хэш.
func HashPassword(plain string) (string, error) {
	if len(plain) < minPasswordLen {
		return "", fmt.Errorf("password must be at least %d characters: %w", minPasswordLen, domain.ErrInvalidInput)
	}
	if len(plain) > maxPasswordLen {
		return "", fmt.Errorf("password must be at most %d bytes: %w", maxPasswordLen, domain.ErrInvalidInput)
	}

	hash, err := bcrypt.GenerateFromPassword([]byte(plain), bcrypt.DefaultCost)
	if err != nil {
		return "", fmt.Errorf("generate bcrypt hash: %w", err)
	}
	return string(hash), nil
}

// VerifyPassword сравнивает открытый пароль с bcrypt-хэшем.
// При несовпадении возвращает domain.ErrUnauthorized.
func VerifyPassword(hash, plain string) error {
	err := bcrypt.CompareHashAndPassword([]byte(hash), []byte(plain))
	if err == nil {
		return nil
	}
	if errors.Is(err, bcrypt.ErrMismatchedHashAndPassword) {
		return domain.ErrUnauthorized
	}
	return fmt.Errorf("verify bcrypt password: %w", err)
}
