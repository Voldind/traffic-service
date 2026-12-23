//go:build integration

package postgres_test

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shopspring/decimal"

	"traffic-service/internal/config"
	"traffic-service/internal/domain"
	"traffic-service/internal/storage/postgres"
)

func openTestPool(t *testing.T) *pgxpool.Pool {
	t.Helper()

	cfg, err := config.Load(nil)
	if err != nil {
		t.Fatalf("config.Load() failed (run via `make integration` so .env is exported): %v", err)
	}

	pool, err := postgres.NewPool(context.Background(), cfg.DatabaseURL())
	if err != nil {
		t.Fatalf("postgres.NewPool() failed: %v", err)
	}
	t.Cleanup(pool.Close)
	return pool
}

func TestNewPoolFailFastInvalidPort(t *testing.T) {
	ctx := context.Background()
	_, err := postgres.NewPool(ctx, "postgres://bad:bad@127.0.0.1:1/nodb?sslmode=disable")
	if err == nil {
		t.Fatal("expected error when connecting to unavailable PostgreSQL port, got nil")
	}
}

func TestFullCRUDAndIdempotency(t *testing.T) {
	ctx := context.Background()
	pool := openTestPool(t)

	tariffRepo := postgres.NewTariffRepository(pool)
	consumerRepo := postgres.NewConsumerRepository(pool)
	userRepo := postgres.NewUserRepository(pool)
	eventRepo := postgres.NewTrafficEventRepository(pool)
	anomalyRepo := postgres.NewAnomalyRepository(pool)
	invoiceRepo := postgres.NewInvoiceRepository(pool)

	suffix := uuid.NewString()[:8]

	// 1. Тариф: Create + Duplicate Conflict + GetByID.
	tariff, err := tariffRepo.Create(ctx, domain.Tariff{
		Name:              "Test-Tariff-" + suffix,
		ConsumerType:      domain.ConsumerLegal,
		MonthlyLimitGB:    decimal.RequireFromString("500.00"),
		BasePrice:         decimal.RequireFromString("2500.00"),
		OveragePricePerGB: decimal.RequireFromString("12.50"),
	})
	if err != nil {
		t.Fatalf("tariffRepo.Create() error = %v", err)
	}
	t.Cleanup(func() { _ = tariffRepo.Delete(context.Background(), tariff.ID) })

	if _, dupErr := tariffRepo.Create(ctx, domain.Tariff{
		Name:              tariff.Name,
		ConsumerType:      domain.ConsumerLegal,
		MonthlyLimitGB:    decimal.NewFromInt(100),
		BasePrice:         decimal.NewFromInt(1000),
		OveragePricePerGB: decimal.NewFromInt(10),
	}); !errors.Is(dupErr, domain.ErrConflict) {
		t.Fatalf("duplicate tariff error = %v, want domain.ErrConflict", dupErr)
	}

	gotTariff, err := tariffRepo.GetByID(ctx, tariff.ID)
	if err != nil {
		t.Fatalf("tariffRepo.GetByID() error = %v", err)
	}
	if !gotTariff.BasePrice.Equal(decimal.RequireFromString("2500.00")) {
		t.Errorf("BasePrice = %s, want 2500.00", gotTariff.BasePrice)
	}

	// 2. Потребитель: Create + Update + GetByID.
	consumer, err := consumerRepo.Create(ctx, domain.Consumer{
		ConsumerType: domain.ConsumerLegal,
		Name:         "ООО Тест-" + suffix,
		Address:      "г. Новосибирск, ул. Тестовая, 1",
		TariffID:     tariff.ID,
		IsActive:     true,
	})
	if err != nil {
		t.Fatalf("consumerRepo.Create() error = %v", err)
	}
	t.Cleanup(func() { _ = consumerRepo.Delete(context.Background(), consumer.ID) })

	consumer.Address = "г. Новосибирск, ул. Обновлённая, 2"
	updatedConsumer, err := consumerRepo.Update(ctx, consumer)
	if err != nil {
		t.Fatalf("consumerRepo.Update() error = %v", err)
	}
	if updatedConsumer.Address != consumer.Address {
		t.Errorf("Address = %q, want %q", updatedConsumer.Address, consumer.Address)
	}

	// 3. Пользователь: Create + GetByUsername + UpdatePasswordHash.
	user, err := userRepo.Create(ctx, domain.User{
		Username:     "test_op_" + suffix,
		PasswordHash: "$2a$10$initialhash",
		Role:         domain.RoleOperator,
	})
	if err != nil {
		t.Fatalf("userRepo.Create() error = %v", err)
	}
	t.Cleanup(func() { _ = userRepo.Delete(context.Background(), user.ID) })

	if err := userRepo.UpdatePasswordHash(ctx, user.ID, "$2a$10$updatedhash"); err != nil {
		t.Fatalf("userRepo.UpdatePasswordHash() error = %v", err)
	}
	gotUser, err := userRepo.GetByUsername(ctx, user.Username)
	if err != nil {
		t.Fatalf("userRepo.GetByUsername() error = %v", err)
	}
	if gotUser.PasswordHash != "$2a$10$updatedhash" {
		t.Errorf("PasswordHash = %q, want updated hash", gotUser.PasswordHash)
	}

	// 4. События трафика: Batch Insert + идемпотентность дубликата + DLQ.
	evID := uuid.New()
	ev := domain.TrafficEvent{
		EventID:    evID,
		ConsumerID: consumer.ID,
		EventTime:  time.Now().UTC().Truncate(time.Microsecond),
		BytesIn:    1024 * 1024,
		BytesOut:   512 * 1024,
		SourceNode: "edge-nsk-01",
	}

	inserted1, err := eventRepo.InsertBatch(ctx, []domain.TrafficEvent{ev, ev})
	if err != nil {
		t.Fatalf("InsertBatch(first) error = %v", err)
	}
	if inserted1 != 1 {
		t.Errorf("InsertBatch(duplicate in same batch) inserted = %d, want 1", inserted1)
	}

	inserted2, err := eventRepo.InsertBatch(ctx, []domain.TrafficEvent{ev})
	if err != nil {
		t.Fatalf("InsertBatch(second) error = %v", err)
	}
	if inserted2 != 0 {
		t.Errorf("InsertBatch(repeat event_id) inserted = %d, want 0", inserted2)
	}

	dlqID, err := eventRepo.InsertRejected(ctx, `{"bad": true}`, "missing consumer_id")
	if err != nil {
		t.Fatalf("InsertRejected() error = %v", err)
	}
	t.Cleanup(func() { _ = eventRepo.DeleteRejected(context.Background(), dlqID) })

	// 5. Аномалии: Create + UpdateStatus.
	z := 3.75
	anomaly, err := anomalyRepo.Create(ctx, domain.Anomaly{
		ConsumerID:  consumer.ID,
		EventID:     &evID,
		AnomalyType: domain.AnomalyTrafficSpike,
		Severity:    domain.SeverityHigh,
		ZScore:      &z,
		Details:     "Traffic spike detected",
		Status:      domain.AnomalyOpen,
	})
	if err != nil {
		t.Fatalf("anomalyRepo.Create() error = %v", err)
	}
	if err := anomalyRepo.UpdateStatus(ctx, anomaly.ID, domain.AnomalyAcknowledged); err != nil {
		t.Fatalf("anomalyRepo.UpdateStatus() error = %v", err)
	}

	// 6. Счета: Create + защита от дубля (UNIQUE -> ErrConflict).
	period := time.Date(2026, time.November, 1, 0, 0, 0, 0, time.UTC)
	inv, err := invoiceRepo.Create(ctx, domain.Invoice{
		ConsumerID:  consumer.ID,
		PeriodMonth: period,
		TotalGB:     decimal.RequireFromString("550.0000"),
		OverageGB:   decimal.RequireFromString("50.0000"),
		TotalAmount: decimal.RequireFromString("3125.00"),
	})
	if err != nil {
		t.Fatalf("invoiceRepo.Create() error = %v", err)
	}
	// Счёт удаляем раньше потребителя (ON DELETE RESTRICT).
	t.Cleanup(func() { _ = invoiceRepo.Delete(context.Background(), inv.ID) })

	if _, dupInvErr := invoiceRepo.Create(ctx, domain.Invoice{
		ConsumerID:  consumer.ID,
		PeriodMonth: period,
		TotalGB:     decimal.RequireFromString("550.0000"),
		OverageGB:   decimal.RequireFromString("50.0000"),
		TotalAmount: decimal.RequireFromString("3125.00"),
	}); !errors.Is(dupInvErr, domain.ErrConflict) {
		t.Fatalf("duplicate invoice error = %v, want domain.ErrConflict", dupInvErr)
	}
}

func TestSQLInjectionAndOrderByWhitelistSafety(t *testing.T) {
	ctx := context.Background()
	pool := openTestPool(t)

	tariffRepo := postgres.NewTariffRepository(pool)
	consumerRepo := postgres.NewConsumerRepository(pool)

	suffix := uuid.NewString()[:8]
	tariff, err := tariffRepo.Create(ctx, domain.Tariff{
		Name:              "SQLi-Tariff-" + suffix,
		ConsumerType:      domain.ConsumerIndividual,
		MonthlyLimitGB:    decimal.NewFromInt(100),
		BasePrice:         decimal.NewFromInt(500),
		OveragePricePerGB: decimal.NewFromInt(15),
	})
	if err != nil {
		t.Fatalf("tariffRepo.Create() error = %v", err)
	}
	t.Cleanup(func() { _ = tariffRepo.Delete(context.Background(), tariff.ID) })

	consumer, err := consumerRepo.Create(ctx, domain.Consumer{
		ConsumerType: domain.ConsumerIndividual,
		Name:         "Иванов Иван " + suffix,
		Address:      "ул. Ленина, 10",
		TariffID:     tariff.ID,
		IsActive:     true,
	})
	if err != nil {
		t.Fatalf("consumerRepo.Create() error = %v", err)
	}
	t.Cleanup(func() { _ = consumerRepo.Delete(context.Background(), consumer.ID) })

	// Атака 1: классическая SQL-инъекция в строке поиска + инъекция в ORDER BY.
	injected, err := consumerRepo.List(ctx, postgres.ConsumerFilter{
		Query:  "' OR 1=1 --",
		SortBy: "name; DROP TABLE consumers; --",
		Desc:   true,
	})
	if err != nil {
		t.Fatalf("List(SQLi payload) returned error: %v", err)
	}
	if len(injected) != 0 {
		t.Fatalf("List(\"' OR 1=1 --\") returned %d rows, want 0", len(injected))
	}

	// Убеждаемся, что таблица consumers цела и наша запись на месте.
	found, err := consumerRepo.List(ctx, postgres.ConsumerFilter{
		Query:  suffix,
		SortBy: "name",
		Desc:   false,
	})
	if err != nil {
		t.Fatalf("List(normal) after SQLi attempt failed: %v", err)
	}
	if len(found) != 1 || found[0].ID != consumer.ID {
		t.Fatalf("expected consumer %s to remain intact, got %+v", consumer.ID, found)
	}
}

func TestConcurrentRepositoryAccessRace(t *testing.T) {
	ctx := context.Background()
	pool := openTestPool(t)
	tariffRepo := postgres.NewTariffRepository(pool)

	const workers = 12
	var wg sync.WaitGroup
	errCh := make(chan error, workers)

	for i := range workers {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			tariffs, err := tariffRepo.List(ctx)
			if err != nil {
				errCh <- fmt.Errorf("worker %d List(): %w", idx, err)
				return
			}
			if len(tariffs) == 0 {
				errCh <- fmt.Errorf("worker %d: expected seeded tariffs, got 0", idx)
			}
		}(i)
	}

	wg.Wait()
	close(errCh)

	for err := range errCh {
		t.Error(err)
	}
}
