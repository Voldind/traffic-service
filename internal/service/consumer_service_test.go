package service_test

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"traffic-service/internal/domain"
	"traffic-service/internal/security"
	"traffic-service/internal/service"
	"traffic-service/internal/storage/postgres"
)

type stubConsumerStore struct {
	items map[uuid.UUID]domain.Consumer
}

func (s *stubConsumerStore) Create(_ context.Context, c domain.Consumer) (domain.Consumer, error) {
	if c.ID == uuid.Nil {
		c.ID = uuid.New()
	}
	s.items[c.ID] = c
	return c, nil
}
func (s *stubConsumerStore) GetByID(_ context.Context, id uuid.UUID) (domain.Consumer, error) {
	c, ok := s.items[id]
	if !ok {
		return domain.Consumer{}, domain.ErrNotFound
	}
	return c, nil
}
func (s *stubConsumerStore) Update(_ context.Context, c domain.Consumer) (domain.Consumer, error) {
	if _, ok := s.items[c.ID]; !ok {
		return domain.Consumer{}, domain.ErrNotFound
	}
	s.items[c.ID] = c
	return c, nil
}
func (s *stubConsumerStore) Delete(_ context.Context, id uuid.UUID) error {
	delete(s.items, id)
	return nil
}
func (s *stubConsumerStore) List(_ context.Context, _ postgres.ConsumerFilter) ([]domain.Consumer, error) {
	out := make([]domain.Consumer, 0, len(s.items))
	for _, c := range s.items {
		out = append(out, c)
	}
	return out, nil
}

type stubTariffStore struct {
	items map[uuid.UUID]domain.Tariff
}

func (s *stubTariffStore) Create(_ context.Context, t domain.Tariff) (domain.Tariff, error) {
	if t.ID == uuid.Nil {
		t.ID = uuid.New()
	}
	s.items[t.ID] = t
	return t, nil
}
func (s *stubTariffStore) GetByID(_ context.Context, id uuid.UUID) (domain.Tariff, error) {
	t, ok := s.items[id]
	if !ok {
		return domain.Tariff{}, domain.ErrNotFound
	}
	return t, nil
}
func (s *stubTariffStore) Update(_ context.Context, t domain.Tariff) (domain.Tariff, error) {
	if _, ok := s.items[t.ID]; !ok {
		return domain.Tariff{}, domain.ErrNotFound
	}
	s.items[t.ID] = t
	return t, nil
}
func (s *stubTariffStore) List(_ context.Context) ([]domain.Tariff, error) {
	out := make([]domain.Tariff, 0, len(s.items))
	for _, t := range s.items {
		out = append(out, t)
	}
	return out, nil
}
func (s *stubTariffStore) Delete(_ context.Context, id uuid.UUID) error {
	if _, ok := s.items[id]; !ok {
		return domain.ErrNotFound
	}
	delete(s.items, id)
	return nil
}

func TestConsumerAndTariffUpdateDeleteRBAC(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	cStore := &stubConsumerStore{items: make(map[uuid.UUID]domain.Consumer)}
	tStore := &stubTariffStore{items: make(map[uuid.UUID]domain.Tariff)}
	svc := service.NewConsumerService(cStore, tStore)

	admin := security.Session{UserID: uuid.New(), Username: "admin", Role: domain.RoleAdmin}
	op := security.Session{UserID: uuid.New(), Username: "op", Role: domain.RoleOperator}

	// Создаём тариф и проверяем его обновление.
	tariff, err := svc.CreateTariff(ctx, admin, domain.Tariff{
		Name:              "Базовый",
		ConsumerType:      domain.ConsumerIndividual,
		MonthlyLimitGB:    decimal.NewFromInt(100),
		BasePrice:         decimal.NewFromInt(500),
		OveragePricePerGB: decimal.NewFromInt(15),
	})
	if err != nil {
		t.Fatalf("CreateTariff() error = %v", err)
	}

	if _, err := svc.UpdateTariff(ctx, op, tariff); !errors.Is(err, domain.ErrForbidden) {
		t.Errorf("operator UpdateTariff error = %v, want ErrForbidden", err)
	}

	updatedTariff, err := svc.UpdateTariff(ctx, admin, domain.Tariff{
		ID:                tariff.ID,
		Name:              "Базовый 2026",
		ConsumerType:      domain.ConsumerLegal, // должно проигнорироваться и остаться individual
		MonthlyLimitGB:    decimal.NewFromInt(200),
		BasePrice:         decimal.NewFromInt(600),
		OveragePricePerGB: decimal.NewFromInt(10),
	})
	if err != nil {
		t.Fatalf("UpdateTariff() error = %v", err)
	}
	if updatedTariff.ConsumerType != domain.ConsumerIndividual || updatedTariff.Name != "Базовый 2026" {
		t.Errorf("unexpected updated tariff: %+v", updatedTariff)
	}

	// Создаём и обновляем абонента.
	consumer, err := svc.CreateConsumer(ctx, admin, domain.Consumer{
		ConsumerType: domain.ConsumerIndividual,
		Name:         "Петров П.П.",
		Address:      "ул. Мира, 1",
		TariffID:     tariff.ID,
	})
	if err != nil {
		t.Fatalf("CreateConsumer() error = %v", err)
	}

	if _, err := svc.UpdateConsumer(ctx, op, consumer); !errors.Is(err, domain.ErrForbidden) {
		t.Errorf("operator UpdateConsumer error = %v, want ErrForbidden", err)
	}

	consumer.Address = "ул. Мира, 25"
	consumer.IsActive = false
	updatedConsumer, err := svc.UpdateConsumer(ctx, admin, consumer)
	if err != nil {
		t.Fatalf("UpdateConsumer() error = %v", err)
	}
	if updatedConsumer.Address != "ул. Мира, 25" || updatedConsumer.IsActive {
		t.Errorf("unexpected updated consumer: %+v", updatedConsumer)
	}

	// Удаление тарифа: оператору нельзя, админу можно.
	if err := svc.DeleteTariff(ctx, op, tariff.ID); !errors.Is(err, domain.ErrForbidden) {
		t.Errorf("operator DeleteTariff error = %v, want ErrForbidden", err)
	}
	if err := svc.DeleteTariff(ctx, admin, tariff.ID); err != nil {
		t.Fatalf("admin DeleteTariff error = %v", err)
	}
}
