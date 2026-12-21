package domain

import (
	"errors"
	"fmt"
)

// Базовые sentinel-ошибки домена.
var (
	ErrNotFound     = errors.New("resource not found")
	ErrConflict     = errors.New("resource conflict")
	ErrInvalidInput = errors.New("invalid input")
	ErrUnauthorized = errors.New("unauthorized")
	ErrForbidden    = errors.New("forbidden")
)

// ValidationError описывает нарушение инварианта конкретного поля сущности.
type ValidationError struct {
	Field   string
	Message string
}

func (e ValidationError) Error() string {
	return fmt.Sprintf("validation error on field %q: %s", e.Field, e.Message)
}

// Unwrap связывает ValidationError с sentinel-ошибкой ErrInvalidInput для errors.Is.
func (e ValidationError) Unwrap() error {
	return ErrInvalidInput
}
