package service

import (
	"context"
	"fmt"

	"github.com/google/uuid"

	"traffic-service/internal/domain"
	"traffic-service/internal/security"
)

// AnomalyRepository описывает контракт хранилища аномалий для AnomalyService.
type AnomalyRepository interface {
	List(ctx context.Context, status domain.AnomalyStatus, limit int) ([]domain.Anomaly, error)
	UpdateStatus(ctx context.Context, id uuid.UUID, status domain.AnomalyStatus) error
}

// AnomalyService предоставляет операции просмотра и обработки алертов ИБ.
type AnomalyService struct {
	repo AnomalyRepository
}

// NewAnomalyService создаёт сервис управления алертами.
func NewAnomalyService(repo AnomalyRepository) *AnomalyService {
	return &AnomalyService{repo: repo}
}

// List возвращает список аномалий (опционально фильтруя по статусу).
func (s *AnomalyService) List(ctx context.Context, actor security.Session, status domain.AnomalyStatus, limit int) ([]domain.Anomaly, error) {
	if !actor.Role.Valid() {
		return nil, domain.ErrUnauthorized
	}
	if status != "" && !status.Valid() {
		return nil, fmt.Errorf("invalid anomaly status %q: %w", status, domain.ErrInvalidInput)
	}

	items, err := s.repo.List(ctx, status, limit)
	if err != nil {
		return nil, fmt.Errorf("list anomalies: %w", err)
	}
	return items, nil
}

// UpdateStatus переводит алерт в новый статус (доступно operator и admin).
func (s *AnomalyService) UpdateStatus(ctx context.Context, actor security.Session, id uuid.UUID, status domain.AnomalyStatus) error {
	if !actor.Role.Valid() {
		return domain.ErrUnauthorized
	}
	if id == uuid.Nil {
		return fmt.Errorf("anomaly id must not be nil: %w", domain.ErrInvalidInput)
	}
	if !status.Valid() {
		return fmt.Errorf("invalid anomaly status %q: %w", status, domain.ErrInvalidInput)
	}

	if err := s.repo.UpdateStatus(ctx, id, status); err != nil {
		return fmt.Errorf("update anomaly %s status to %s: %w", id, status, err)
	}
	return nil
}
