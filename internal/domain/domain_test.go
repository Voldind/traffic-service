package domain_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"traffic-service/internal/domain"
)

func TestTariffValidate(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name      string
		tariff    domain.Tariff
		wantErr   bool
		wantField string
	}{
		{
			name: "valid individual tariff",
			tariff: domain.Tariff{
				ID:                uuid.New(),
				Name:              "Домашний Базовый",
				ConsumerType:      domain.ConsumerIndividual,
				MonthlyLimitGB:    decimal.NewFromInt(100),
				BasePrice:         decimal.NewFromInt(500),
				OveragePricePerGB: decimal.NewFromInt(15),
			},
			wantErr: false,
		},
		{
			name: "valid zero prices",
			tariff: domain.Tariff{
				Name:              "Льготный",
				ConsumerType:      domain.ConsumerLegal,
				MonthlyLimitGB:    decimal.RequireFromString("0.50"),
				BasePrice:         decimal.Zero,
				OveragePricePerGB: decimal.Zero,
			},
			wantErr: false,
		},
		{
			name: "empty name",
			tariff: domain.Tariff{
				Name:              "   ",
				ConsumerType:      domain.ConsumerIndividual,
				MonthlyLimitGB:    decimal.NewFromInt(100),
				BasePrice:         decimal.NewFromInt(500),
				OveragePricePerGB: decimal.NewFromInt(10),
			},
			wantErr:   true,
			wantField: "name",
		},
		{
			name: "invalid consumer type",
			tariff: domain.Tariff{
				Name:              "Unknown",
				ConsumerType:      domain.ConsumerType("vip"),
				MonthlyLimitGB:    decimal.NewFromInt(100),
				BasePrice:         decimal.NewFromInt(500),
				OveragePricePerGB: decimal.NewFromInt(10),
			},
			wantErr:   true,
			wantField: "consumer_type",
		},
		{
			name: "zero monthly limit",
			tariff: domain.Tariff{
				Name:              "Zero Limit",
				ConsumerType:      domain.ConsumerIndividual,
				MonthlyLimitGB:    decimal.Zero,
				BasePrice:         decimal.NewFromInt(500),
				OveragePricePerGB: decimal.NewFromInt(10),
			},
			wantErr:   true,
			wantField: "monthly_limit_gb",
		},
		{
			name: "negative base price",
			tariff: domain.Tariff{
				Name:              "Negative Price",
				ConsumerType:      domain.ConsumerIndividual,
				MonthlyLimitGB:    decimal.NewFromInt(100),
				BasePrice:         decimal.NewFromInt(-1),
				OveragePricePerGB: decimal.NewFromInt(10),
			},
			wantErr:   true,
			wantField: "base_price",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			err := tc.tariff.Validate()
			assertValidationResult(t, err, tc.wantErr, tc.wantField)
		})
	}
}

func TestConsumerValidate(t *testing.T) {
	t.Parallel()

	validTariffID := uuid.New()
	cases := []struct {
		name      string
		consumer  domain.Consumer
		wantErr   bool
		wantField string
	}{
		{
			name: "valid legal consumer",
			consumer: domain.Consumer{
				ID:           uuid.New(),
				ConsumerType: domain.ConsumerLegal,
				Name:         "ООО Вектор",
				Address:      "г. Новосибирск, пр. Карла Маркса, 20",
				TariffID:     validTariffID,
				IsActive:     true,
			},
			wantErr: false,
		},
		{
			name: "missing tariff id",
			consumer: domain.Consumer{
				ConsumerType: domain.ConsumerIndividual,
				Name:         "Иванов И.И.",
				Address:      "ул. Ленина, 1",
				TariffID:     uuid.Nil,
			},
			wantErr:   true,
			wantField: "tariff_id",
		},
		{
			name: "empty address",
			consumer: domain.Consumer{
				ConsumerType: domain.ConsumerIndividual,
				Name:         "Иванов И.И.",
				Address:      "",
				TariffID:     validTariffID,
			},
			wantErr:   true,
			wantField: "address",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			err := tc.consumer.Validate()
			assertValidationResult(t, err, tc.wantErr, tc.wantField)
		})
	}
}

func TestTrafficEventValidateAndTotalBytes(t *testing.T) {
	t.Parallel()

	now := time.Now().UTC()
	valid := domain.TrafficEvent{
		EventID:    uuid.New(),
		ConsumerID: uuid.New(),
		EventTime:  now,
		BytesIn:    1024,
		BytesOut:   2048,
		SourceNode: "router-nsk-01",
	}
	if err := valid.Validate(); err != nil {
		t.Fatalf("valid TrafficEvent returned error: %v", err)
	}
	if got := valid.TotalBytes(); got != 3072 {
		t.Errorf("TotalBytes() = %d, want 3072", got)
	}

	// Проверяем сбор нескольких ошибок одновременно через errors.Join.
	broken := domain.TrafficEvent{
		BytesIn:  -10,
		BytesOut: -5,
	}
	err := broken.Validate()
	if !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatalf("expected errors.Is(err, ErrInvalidInput), got %v", err)
	}
	for _, field := range []string{"event_id", "consumer_id", "event_time", "bytes_in", "bytes_out", "source_node"} {
		if !strings.Contains(err.Error(), field) {
			t.Errorf("combined error %q does not mention field %q", err.Error(), field)
		}
	}
}

func TestAnomalyValidate(t *testing.T) {
	t.Parallel()

	z := 4.25
	eventID := uuid.New()
	cases := []struct {
		name      string
		anomaly   domain.Anomaly
		wantErr   bool
		wantField string
	}{
		{
			name: "valid spike anomaly",
			anomaly: domain.Anomaly{
				ID:          uuid.New(),
				ConsumerID:  uuid.New(),
				EventID:     &eventID,
				AnomalyType: domain.AnomalyTrafficSpike,
				Severity:    domain.SeverityHigh,
				ZScore:      &z,
				Details:     "Z-score exceeded threshold 3.0",
				Status:      domain.AnomalyOpen,
			},
			wantErr: false,
		},
		{
			name: "invalid status",
			anomaly: domain.Anomaly{
				ConsumerID:  uuid.New(),
				AnomalyType: domain.AnomalyQuotaExceeded,
				Severity:    domain.SeverityMedium,
				Details:     "Quota reached",
				Status:      domain.AnomalyStatus("closed"),
			},
			wantErr:   true,
			wantField: "status",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			err := tc.anomaly.Validate()
			assertValidationResult(t, err, tc.wantErr, tc.wantField)
		})
	}
}

func TestInvoiceValidate(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name      string
		invoice   domain.Invoice
		wantErr   bool
		wantField string
	}{
		{
			name: "valid invoice",
			invoice: domain.Invoice{
				ID:          uuid.New(),
				ConsumerID:  uuid.New(),
				PeriodMonth: time.Date(2026, time.November, 1, 0, 0, 0, 0, time.UTC),
				TotalGB:     decimal.RequireFromString("120.5000"),
				OverageGB:   decimal.RequireFromString("20.5000"),
				TotalAmount: decimal.RequireFromString("807.50"),
			},
			wantErr: false,
		},
		{
			name: "period month not first day",
			invoice: domain.Invoice{
				ConsumerID:  uuid.New(),
				PeriodMonth: time.Date(2026, time.November, 15, 0, 0, 0, 0, time.UTC),
				TotalGB:     decimal.NewFromInt(10),
				OverageGB:   decimal.Zero,
				TotalAmount: decimal.NewFromInt(500),
			},
			wantErr:   true,
			wantField: "period_month",
		},
		{
			name: "negative total amount",
			invoice: domain.Invoice{
				ConsumerID:  uuid.New(),
				PeriodMonth: time.Date(2026, time.November, 1, 0, 0, 0, 0, time.UTC),
				TotalGB:     decimal.NewFromInt(10),
				OverageGB:   decimal.Zero,
				TotalAmount: decimal.NewFromInt(-10),
			},
			wantErr:   true,
			wantField: "total_amount",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			err := tc.invoice.Validate()
			assertValidationResult(t, err, tc.wantErr, tc.wantField)
		})
	}
}

func TestUserValidate(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name      string
		user      domain.User
		wantErr   bool
		wantField string
	}{
		{
			name: "valid admin",
			user: domain.User{
				ID:           uuid.New(),
				Username:     "admin",
				PasswordHash: "$2a$10$examplehash",
				Role:         domain.RoleAdmin,
			},
			wantErr: false,
		},
		{
			name: "short username",
			user: domain.User{
				Username:     "ab",
				PasswordHash: "$2a$10$examplehash",
				Role:         domain.RoleOperator,
			},
			wantErr:   true,
			wantField: "username",
		},
		{
			name: "whitespace in username",
			user: domain.User{
				Username:     "bad user",
				PasswordHash: "$2a$10$examplehash",
				Role:         domain.RoleOperator,
			},
			wantErr:   true,
			wantField: "username",
		},
		{
			name: "invalid role",
			user: domain.User{
				Username:     "viewer",
				PasswordHash: "$2a$10$examplehash",
				Role:         domain.UserRole("guest"),
			},
			wantErr:   true,
			wantField: "role",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			err := tc.user.Validate()
			assertValidationResult(t, err, tc.wantErr, tc.wantField)
		})
	}
}

func assertValidationResult(t *testing.T, err error, wantErr bool, wantField string) {
	t.Helper()

	if !wantErr {
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		return
	}

	if err == nil {
		t.Fatalf("expected validation error for field %q, got nil", wantField)
	}
	if !errors.Is(err, domain.ErrInvalidInput) {
		t.Errorf("errors.Is(err, ErrInvalidInput) = false, err = %v", err)
	}

	var valErr domain.ValidationError
	if !errors.As(err, &valErr) {
		t.Fatalf("errors.As(err, &ValidationError) = false, err = %v", err)
	}
	if wantField != "" && valErr.Field != wantField {
		t.Errorf("ValidationError.Field = %q, want %q", valErr.Field, wantField)
	}
}
