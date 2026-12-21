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
	UpdateAddressByType(ctx context.Context, consumerType domain.ConsumerType, newAddress string) (int64, error)
	DeleteCompaniesByNames(ctx context.Context, names []string) (int64, error)
}

// TariffStore описывает контракт хранилища тарифных планов.
type TariffStore interface {
	Create(ctx context.Context, t domain.Tariff) (domain.Tariff, error)
	GetByID(ctx context.Context, id uuid.UUID) (domain.Tariff, error)
	List(ctx context.Context) ([]domain.Tariff, error)
	Delete(ctx context.Context, id uuid.UUID) error
}

// ConsumerService управляет потребителями, тарифами и групповыми операциями варианта №60.
type ConsumerService struct {
	consumers ConsumerStore
	tariffs   TariffStore
}

// NewConsumerService создаёт сервис управления потребителями и тарифами.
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

// ListConsumers возвращает отфильтрованный и отсортированный список потребителей (operator и admin).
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

// CreateConsumer добавляет нового потребителя и проверяет соответствие типа тарифа (только admin).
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

	tariff, err := s.tariffs.GetByID(ctx, c.TariffID)
	if err != nil {
		return domain.Consumer{}, fmt.Errorf("verify tariff %s: %w", c.TariffID, err)
	}
	if tariff.ConsumerType != c.ConsumerType {
		return domain.Consumer{}, fmt.Errorf("tariff type %q does not match consumer type %q: %w", tariff.ConsumerType, c.ConsumerType, domain.ErrInvalidInput)
	}

	created, err := s.consumers.Create(ctx, c)
	if err != nil {
		return domain.Consumer{}, fmt.Errorf("create consumer %q: %w", c.Name, err)
	}
	return created, nil
}

// DeleteConsumer удаляет потребителя по UUID (только admin).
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

// UpdateAddressByType массово обновляет адрес всем потребителям заданного типа (только admin).
func (s *ConsumerService) UpdateAddressByType(ctx context.Context, actor security.Session, consumerType domain.ConsumerType, newAddress string) (int64, error) {
	if err := checkAdminActor(actor); err != nil {
		return 0, err
	}
	if !consumerType.Valid() {
		return 0, fmt.Errorf("invalid consumer type %q: %w", consumerType, domain.ErrInvalidInput)
	}
	newAddress = strings.TrimSpace(newAddress)
	if newAddress == "" {
		return 0, domain.ValidationError{Field: "address", Message: "must not be empty"}
	}

	affected, err := s.consumers.UpdateAddressByType(ctx, consumerType, newAddress)
	if err != nil {
		return 0, fmt.Errorf("update address by type %s: %w", consumerType, err)
	}
	return affected, nil
}

// DeleteCompaniesByNames удаляет указанные юридические лица по списку наименований (только admin).
func (s *ConsumerService) DeleteCompaniesByNames(ctx context.Context, actor security.Session, rawNames []string) (int64, error) {
	if err := checkAdminActor(actor); err != nil {
		return 0, err
	}

	cleaned := make([]string, 0, len(rawNames))
	for _, name := range rawNames {
		trimmed := strings.TrimSpace(name)
		if trimmed != "" {
			cleaned = append(cleaned, trimmed)
		}
	}
	if len(cleaned) == 0 {
		return 0, domain.ValidationError{Field: "names", Message: "at least one company name is required"}
	}

	deleted, err := s.consumers.DeleteCompaniesByNames(ctx, cleaned)
	if err != nil {
		return 0, fmt.Errorf("delete companies by names: %w", err)
	}
	return deleted, nil
}