package service

import (
	"context"
	"fmt"
	"strings"

	"github.com/google/uuid"

	"traffic-service/internal/domain"
	"traffic-service/internal/security"
	"traffic-service/internal/storage/postgres"
)

// ConsumerStore описывает контракт хранилища потребителей.
type ConsumerStore interface {
	Create(ctx context.Context, c domain.Consumer) (domain.Consumer, error)
	GetByID(ctx context.Context, id uuid.UUID) (domain.Consumer, error)
	Update(ctx context.Context, c domain.Consumer) (domain.Consumer, error)
	Delete(ctx context.Context, id uuid.UUID) error
	List(ctx context.Context, filter postgres.ConsumerFilter) ([]domain.Consumer, error)
}

// TariffStore описывает контракт хранилища тарифных планов.
type TariffStore interface {
	Create(ctx context.Context, t domain.Tariff) (domain.Tariff, error)
	GetByID(ctx context.Context, id uuid.UUID) (domain.Tariff, error)
	Update(ctx context.Context, t domain.Tariff) (domain.Tariff, error)
	List(ctx context.Context) ([]domain.Tariff, error)
	Delete(ctx context.Context, id uuid.UUID) error
}

// ConsumerService управляет абонентами и тарифными планами.
type ConsumerService struct {
	consumers ConsumerStore
	tariffs   TariffStore
}

// NewConsumerService создаёт сервис управления абонентами и тарифами.
func NewConsumerService(consumers ConsumerStore, tariffs TariffStore) *ConsumerService {
	return &ConsumerService{
		consumers: consumers,
		tariffs:   tariffs,
	}
}

// ListTariffs возвращает список тарифных планов (доступно operator и admin).
func (s *ConsumerService) ListTariffs(ctx context.Context, actor security.Session) ([]domain.Tariff, error) {
	if !actor.Role.Valid() {
		return nil, domain.ErrUnauthorized
	}
	items, err := s.tariffs.List(ctx)
	if err != nil {
		return nil, fmt.Errorf("list tariffs: %w", err)
	}
	return items, nil
}

// CreateTariff создаёт новый тарифный план (только admin).
func (s *ConsumerService) CreateTariff(ctx context.Context, actor security.Session, t domain.Tariff) (domain.Tariff, error) {
	if err := checkAdminActor(actor); err != nil {
		return domain.Tariff{}, err
	}
	t.Name = strings.TrimSpace(t.Name)
	if err := t.Validate(); err != nil {
		return domain.Tariff{}, err
	}
	created, err := s.tariffs.Create(ctx, t)
	if err != nil {
		return domain.Tariff{}, fmt.Errorf("create tariff %q: %w", t.Name, err)
	}
	return created, nil
}

// UpdateTariff обновляет параметры существующего тарифа, сохраняя его тип потребителя (только admin).
func (s *ConsumerService) UpdateTariff(ctx context.Context, actor security.Session, t domain.Tariff) (domain.Tariff, error) {
	if err := checkAdminActor(actor); err != nil {
		return domain.Tariff{}, err
	}
	if t.ID == uuid.Nil {
		return domain.Tariff{}, fmt.Errorf("tariff id must not be nil: %w", domain.ErrInvalidInput)
	}

	existing, err := s.tariffs.GetByID(ctx, t.ID)
	if err != nil {
		return domain.Tariff{}, fmt.Errorf("load tariff %s: %w", t.ID, err)
	}

	t.Name = strings.TrimSpace(t.Name)
	t.ConsumerType = existing.ConsumerType
	if err := t.Validate(); err != nil {
		return domain.Tariff{}, err
	}

	updated, err := s.tariffs.Update(ctx, t)
	if err != nil {
		return domain.Tariff{}, fmt.Errorf("update tariff %s: %w", t.ID, err)
	}
	return updated, nil
}

// DeleteTariff удаляет тарифный план, если к нему не привязаны абоненты (только admin).
func (s *ConsumerService) DeleteTariff(ctx context.Context, actor security.Session, id uuid.UUID) error {
	if err := checkAdminActor(actor); err != nil {
		return err
	}
	if id == uuid.Nil {
		return fmt.Errorf("tariff id must not be nil: %w", domain.ErrInvalidInput)
	}
	if err := s.tariffs.Delete(ctx, id); err != nil {
		return fmt.Errorf("delete tariff %s: %w", id, err)
	}
	return nil
}

// ListConsumers возвращает отфильтрованный и отсортированный список абонентов (operator и admin).
func (s *ConsumerService) ListConsumers(ctx context.Context, actor security.Session, filter postgres.ConsumerFilter) ([]domain.Consumer, error) {
	if !actor.Role.Valid() {
		return nil, domain.ErrUnauthorized
	}
	if filter.ConsumerType != "" && !filter.ConsumerType.Valid() {
		return nil, fmt.Errorf("invalid consumer_type filter %q: %w", filter.ConsumerType, domain.ErrInvalidInput)
	}
	items, err := s.consumers.List(ctx, filter)
	if err != nil {
		return nil, fmt.Errorf("list consumers: %w", err)
	}
	return items, nil
}

// CreateConsumer добавляет нового абонента и проверяет соответствие типа тарифа (только admin).
func (s *ConsumerService) CreateConsumer(ctx context.Context, actor security.Session, c domain.Consumer) (domain.Consumer, error) {
	if err := checkAdminActor(actor); err != nil {
		return domain.Consumer{}, err
	}
	c.Name = strings.TrimSpace(c.Name)
	c.Address = strings.TrimSpace(c.Address)
	c.IsActive = true
	if err := c.Validate(); err != nil {
		return domain.Consumer{}, err
	}

	if err := s.verifyTariffMatchesConsumer(ctx, c.TariffID, c.ConsumerType); err != nil {
		return domain.Consumer{}, err
	}

	created, err := s.consumers.Create(ctx, c)
	if err != nil {
		return domain.Consumer{}, fmt.Errorf("create consumer %q: %w", c.Name, err)
	}
	return created, nil
}

// UpdateConsumer изменяет данные абонента и проверяет соответствие типа тарифа (только admin).
func (s *ConsumerService) UpdateConsumer(ctx context.Context, actor security.Session, c domain.Consumer) (domain.Consumer, error) {
	if err := checkAdminActor(actor); err != nil {
		return domain.Consumer{}, err
	}
	if c.ID == uuid.Nil {
		return domain.Consumer{}, fmt.Errorf("consumer id must not be nil: %w", domain.ErrInvalidInput)
	}

	c.Name = strings.TrimSpace(c.Name)
	c.Address = strings.TrimSpace(c.Address)
	if err := c.Validate(); err != nil {
		return domain.Consumer{}, err
	}

	if err := s.verifyTariffMatchesConsumer(ctx, c.TariffID, c.ConsumerType); err != nil {
		return domain.Consumer{}, err
	}

	updated, err := s.consumers.Update(ctx, c)
	if err != nil {
		return domain.Consumer{}, fmt.Errorf("update consumer %s: %w", c.ID, err)
	}
	return updated, nil
}

// DeleteConsumer удаляет абонента по UUID (только admin).
func (s *ConsumerService) DeleteConsumer(ctx context.Context, actor security.Session, id uuid.UUID) error {
	if err := checkAdminActor(actor); err != nil {
		return err
	}
	if id == uuid.Nil {
		return fmt.Errorf("consumer id must not be nil: %w", domain.ErrInvalidInput)
	}
	if err := s.consumers.Delete(ctx, id); err != nil {
		return fmt.Errorf("delete consumer %s: %w", id, err)
	}
	return nil
}

func (s *ConsumerService) verifyTariffMatchesConsumer(ctx context.Context, tariffID uuid.UUID, consumerType domain.ConsumerType) error {
	tariff, err := s.tariffs.GetByID(ctx, tariffID)
	if err != nil {
		return fmt.Errorf("verify tariff %s: %w", tariffID, err)
	}
	if tariff.ConsumerType != consumerType {
		return fmt.Errorf("tariff type %q does not match consumer type %q: %w", tariff.ConsumerType, consumerType, domain.ErrInvalidInput)
	}
	return nil
}
