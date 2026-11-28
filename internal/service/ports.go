// Package service содержит бизнес-логику приложения и определяет порты для адаптеров.
package service

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"

	"traffic-coursework/internal/domain"
	"traffic-coursework/internal/security"
)

// RecordRepository описывает хранилище записей исходного файла «Трафик».
type RecordRepository interface {
	InitEmpty() error
	GetAll() ([]domain.TrafficRecord, error)
	GetByID(id string) (domain.TrafficRecord, error)
	Create(item domain.TrafficRecord) error
	Update(item domain.TrafficRecord) error
	Delete(id string) error
	ReplaceAll(items []domain.TrafficRecord) error
}

// ReportRepository описывает хранилище отчётного файла по физическим лицам.
type ReportRepository interface {
	InitEmpty() error
	GetAll() ([]domain.IndividualReportRecord, error)
	ReplaceAll(items []domain.IndividualReportRecord) error
}

// UserRepository описывает хранилище учётных записей пользователей.
type UserRepository interface {
	GetAll() ([]domain.User, error)
	GetByID(id string) (domain.User, error)
	Create(item domain.User) error
	Update(item domain.User) error
}

// PasswordHasher описывает хэширование и проверку паролей.
type PasswordHasher interface {
	Hash(password string) (string, error)
	Verify(hash, password string) bool
}

// SessionManager описывает управление пользовательскими сессиями.
type SessionManager interface {
	Create(userID, username string, role domain.Role) (security.Session, error)
	Get(token string) (security.Session, bool)
	Delete(token string)
}

func newID() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", fmt.Errorf("generate id: %w", err)
	}
	return hex.EncodeToString(b[:]), nil
}
