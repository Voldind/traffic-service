package service_test

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"traffic-service/internal/domain"
	"traffic-service/internal/security"
	"traffic-service/internal/service"
	"traffic-service/internal/storage/postgres"
)

func TestCalculateInvoiceAmountsTable(t *testing.T) {
	t.Parallel()

	const gib int64 = 1024 * 1024 * 1024

	standardTariff := domain.Tariff{
		Name:              "Домашний Базовый",
		ConsumerType:      domain.ConsumerIndividual,
		MonthlyLimitGB:    decimal.RequireFromString("100.00"),
		BasePrice:         decimal.RequireFromString("500.00"),
		OveragePricePerGB: decimal.RequireFromString("15.00"),
	}

	cases := []struct {
		name        string
		tariff      domain.Tariff
		totalBytes  int64
		wantTotalGB string
		wantOverGB  string
		wantAmount  string
	}{
		{
			name:        "zero traffic pays base price only",
			tariff:      standardTariff,
			totalBytes:  0,
			wantTotalGB: "0.0000",
			wantOverGB:  "0.0000",
			wantAmount:  "500.00",
		},
		{
			name:        "under monthly limit pays base price only",
			tariff:      standardTariff,
			totalBytes:  42 * gib,
			wantTotalGB: "42.0000",
			wantOverGB:  "0.0000",
			wantAmount:  "500.00",
		},
		{
			name:        "exact monthly limit has zero overage",
			tariff:      standardTariff,
			totalBytes:  100 * gib,
			wantTotalGB: "100.0000",
			wantOverGB:  "0.0000",
			wantAmount:  "500.00",
		},
		{
			name:        "overage 25.5 GiB adds exact decimal surcharge",
			tariff:      standardTariff,
			totalBytes:  125*gib + gib/2,
			wantTotalGB: "125.5000",
			wantOverGB:  "25.5000",
			wantAmount:  "882.50", // 500 + 25.5 * 15 = 882.50
		},
		{
			name: "fractional overage rounds money to 2 decimals",
			tariff: domain.Tariff{
				MonthlyLimitGB:    decimal.RequireFromString("10.00"),
				BasePrice:         decimal.RequireFromString("300.00"),
				OveragePricePerGB: decimal.RequireFromString("7.33"),
			},
			totalBytes:  10*gib + gib/3, // 10.3333 GiB -> overage 0.3333 * 7.33 = 2.443089 -> 2.44
			wantTotalGB: "10.3333",
			wantOverGB:  "0.3333",
			wantAmount:  "302.44",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			gotTotal, gotOver, gotAmount := service.CalculateInvoiceAmounts(tc.tariff, tc.totalBytes)
			if gotTotal.StringFixed(4) != tc.wantTotalGB {
				t.Errorf("totalGB = %s, want %s", gotTotal.StringFixed(4), tc.wantTotalGB)
			}
			if gotOver.StringFixed(4) != tc.wantOverGB {
				t.Errorf("overageGB = %s, want %s", gotOver.StringFixed(4), tc.wantOverGB)
			}
			if gotAmount.StringFixed(2) != tc.wantAmount {
				t.Errorf("totalAmount = %s, want %s", gotAmount.StringFixed(2), tc.wantAmount)
			}
		})
	}
}

type stubBillingStore struct {
	generated   []domain.Invoice
	individuals []domain.IndividualExportRow
	conflict    bool
}

func (s *stubBillingStore) GenerateMonthlyInvoices(_ context.Context, period time.Time, _ postgres.InvoiceCalculator) ([]domain.Invoice, error) {
	if s.conflict {
		return nil, domain.ErrConflict
	}
	inv := domain.Invoice{
		ID:          uuid.New(),
		ConsumerID:  uuid.New(),
		PeriodMonth: period,
		TotalGB:     decimal.NewFromInt(120),
		OverageGB:   decimal.NewFromInt(20),
		TotalAmount: decimal.NewFromInt(800),
	}
	s.generated = append(s.generated, inv)
	return []domain.Invoice{inv}, nil
}

func (s *stubBillingStore) ListInvoiceViews(_ context.Context, _ int) ([]domain.InvoiceView, error) {
	return nil, nil
}

func (s *stubBillingStore) LegalAnnualReport(_ context.Context, _ int) ([]domain.LegalAnnualReportRow, error) {
	return nil, nil
}

func (s *stubBillingStore) IndividualExportReport(_ context.Context, _ int) ([]domain.IndividualExportRow, error) {
	return s.individuals, nil
}

func (s *stubBillingStore) DashboardStats(_ context.Context) (domain.DashboardStats, error) {
	return domain.DashboardStats{}, nil
}

func (s *stubBillingStore) DeleteInvoice(_ context.Context, _ uuid.UUID) error {
	return nil
}

func TestBillingServiceRBACAndIndividualsCSV(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	store := &stubBillingStore{
		individuals: []domain.IndividualExportRow{
			{
				ConsumerID: uuid.New(),
				Name:       "Иванов Иван Иванович",
				Address:    "г. Новосибирск, ул. Ленина, 10",
				TariffName: "Домашний Базовый",
				TotalGB:    decimal.RequireFromString("84.2500"),
			},
		},
	}
	svc := service.NewBillingService(store)

	adminSess := security.Session{UserID: uuid.New(), Username: "admin", Role: domain.RoleAdmin}
	opSess := security.Session{UserID: uuid.New(), Username: "op", Role: domain.RoleOperator}

	// Оператор не может запускать расчёт счетов -> ErrForbidden.
	if _, err := svc.GenerateMonthlyInvoices(ctx, opSess, 2026, time.December); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("operator GenerateMonthlyInvoices error = %v, want ErrForbidden", err)
	}

	// Админ успешно выставляет счета.
	invoices, err := svc.GenerateMonthlyInvoices(ctx, adminSess, 2026, time.December)
	if err != nil {
		t.Fatalf("admin GenerateMonthlyInvoices error = %v", err)
	}
	if len(invoices) != 1 {
		t.Fatalf("generated invoices = %d, want 1", len(invoices))
	}

	// Повторный запуск за тот же период -> ErrConflict.
	store.conflict = true
	if _, err := svc.GenerateMonthlyInvoices(ctx, adminSess, 2026, time.December); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("duplicate period error = %v, want ErrConflict", err)
	}

	// Оператор может выгрузить CSV по физ. лицам.
	var buf bytes.Buffer
	if err := svc.WriteIndividualsCSV(ctx, opSess, 2026, &buf); err != nil {
		t.Fatalf("WriteIndividualsCSV() error = %v", err)
	}
	csvText := buf.String()
	if !strings.Contains(csvText, "Иванов Иван Иванович") || !strings.Contains(csvText, "84.2500") {
		t.Errorf("unexpected CSV output: %q", csvText)
	}

	// Проверка прав на удаление счёта. 
	if err := svc.DeleteInvoice(ctx, opSess, uuid.New()); !errors.Is(err, domain.ErrForbidden) {
		t.Errorf("operator DeleteInvoice error = %v, want ErrForbidden", err)
	}
	if err := svc.DeleteInvoice(ctx, adminSess, uuid.New()); err != nil {
		t.Errorf("admin DeleteInvoice error = %v", err)
	}
}