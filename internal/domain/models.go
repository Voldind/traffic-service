package domain

import (
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"
)

// ConsumerType задаёт категорию потребителя (физ. лицо или юр. лицо).
type ConsumerType string

const (
	ConsumerIndividual ConsumerType = "individual"
	ConsumerLegal      ConsumerType = "legal"
)

func (t ConsumerType) Valid() bool {
	return t == ConsumerIndividual || t == ConsumerLegal
}

// AnomalyType задаёт тип выявленной аномалии
type AnomalyType string

const (
	AnomalyTrafficSpike       AnomalyType = "traffic_spike"
	AnomalyNightLegalActivity AnomalyType = "night_legal_activity"
	AnomalyQuotaExceeded      AnomalyType = "quota_exceeded"
)

func (t AnomalyType) Valid() bool {
	switch t {
	case AnomalyTrafficSpike, AnomalyNightLegalActivity, AnomalyQuotaExceeded:
		return true
	default:
		return false
	}
}

// AnomalySeverity задаёт уровень критичности инцидента.
type AnomalySeverity string

const (
	SeverityLow      AnomalySeverity = "low"
	SeverityMedium   AnomalySeverity = "medium"
	SeverityHigh     AnomalySeverity = "high"
	SeverityCritical AnomalySeverity = "critical"
)

func (s AnomalySeverity) Valid() bool {
	switch s {
	case SeverityLow, SeverityMedium, SeverityHigh, SeverityCritical:
		return true
	default:
		return false
	}
}

// AnomalyStatus задаёт жизненный цикл алерта.
type AnomalyStatus string

const (
	AnomalyOpen         AnomalyStatus = "open"
	AnomalyAcknowledged AnomalyStatus = "acknowledged"
	AnomalyResolved     AnomalyStatus = "resolved"
)

func (s AnomalyStatus) Valid() bool {
	switch s {
	case AnomalyOpen, AnomalyAcknowledged, AnomalyResolved:
		return true
	default:
		return false
	}
}

// UserRole задаёт роль пользователя в закрытом веб-периметре.
type UserRole string

const (
	RoleAdmin    UserRole = "admin"
	RoleOperator UserRole = "operator"
)

func (r UserRole) Valid() bool {
	return r == RoleAdmin || r == RoleOperator
}

// Tariff описывает тарифный план.
type Tariff struct {
	ID                uuid.UUID
	Name              string
	ConsumerType      ConsumerType
	MonthlyLimitGB    decimal.Decimal
	BasePrice         decimal.Decimal
	OveragePricePerGB decimal.Decimal
	CreatedAt         time.Time
}

func (t Tariff) Validate() error {
	var errs []error

	if strings.TrimSpace(t.Name) == "" {
		errs = append(errs, ValidationError{Field: "name", Message: "must not be empty"})
	}
	if !t.ConsumerType.Valid() {
		errs = append(errs, ValidationError{Field: "consumer_type", Message: "must be 'individual' or 'legal'"})
	}
	if !t.MonthlyLimitGB.IsPositive() {
		errs = append(errs, ValidationError{Field: "monthly_limit_gb", Message: "must be > 0"})
	}
	if t.BasePrice.IsNegative() {
		errs = append(errs, ValidationError{Field: "base_price", Message: "must be >= 0"})
	}
	if t.OveragePricePerGB.IsNegative() {
		errs = append(errs, ValidationError{Field: "overage_price_per_gb", Message: "must be >= 0"})
	}

	return errors.Join(errs...)
}

// Consumer описывает потребителя (физ. лицо или предприятие).
type Consumer struct {
	ID           uuid.UUID
	ConsumerType ConsumerType
	Name         string
	Address      string
	TariffID     uuid.UUID
	IsActive     bool
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

func (c Consumer) Validate() error {
	var errs []error

	if !c.ConsumerType.Valid() {
		errs = append(errs, ValidationError{Field: "consumer_type", Message: "must be 'individual' or 'legal'"})
	}
	if strings.TrimSpace(c.Name) == "" {
		errs = append(errs, ValidationError{Field: "name", Message: "must not be empty"})
	}
	if strings.TrimSpace(c.Address) == "" {
		errs = append(errs, ValidationError{Field: "address", Message: "must not be empty"})
	}
	if c.TariffID == uuid.Nil {
		errs = append(errs, ValidationError{Field: "tariff_id", Message: "must be a valid UUID"})
	}

	return errors.Join(errs...)
}

// TrafficEvent описывает единичное событие телеметрии трафика.
type TrafficEvent struct {
	EventID    uuid.UUID
	ConsumerID uuid.UUID
	EventTime  time.Time
	ReceivedAt time.Time
	BytesIn    int64
	BytesOut   int64
	SourceNode string
}

// TotalBytes возвращает суммарный объём входящего и исходящего трафика в байтах.
func (e TrafficEvent) TotalBytes() int64 {
	return e.BytesIn + e.BytesOut
}

func (e TrafficEvent) Validate() error {
	var errs []error

	if e.EventID == uuid.Nil {
		errs = append(errs, ValidationError{Field: "event_id", Message: "must be a valid UUID"})
	}
	if e.ConsumerID == uuid.Nil {
		errs = append(errs, ValidationError{Field: "consumer_id", Message: "must be a valid UUID"})
	}
	if e.EventTime.IsZero() {
		errs = append(errs, ValidationError{Field: "event_time", Message: "must not be zero"})
	}
	if e.BytesIn < 0 {
		errs = append(errs, ValidationError{Field: "bytes_in", Message: "must be >= 0"})
	}
	if e.BytesOut < 0 {
		errs = append(errs, ValidationError{Field: "bytes_out", Message: "must be >= 0"})
	}
	if strings.TrimSpace(e.SourceNode) == "" {
		errs = append(errs, ValidationError{Field: "source_node", Message: "must not be empty"})
	}

	return errors.Join(errs...)
}

// Anomaly описывает выявленную аномалию
type Anomaly struct {
	ID          uuid.UUID
	ConsumerID  uuid.UUID
	EventID     *uuid.UUID
	DetectedAt  time.Time
	AnomalyType AnomalyType
	Severity    AnomalySeverity
	ZScore      *float64
	Details     string
	Status      AnomalyStatus
}

func (a Anomaly) Validate() error {
	var errs []error

	if a.ConsumerID == uuid.Nil {
		errs = append(errs, ValidationError{Field: "consumer_id", Message: "must be a valid UUID"})
	}
	if !a.AnomalyType.Valid() {
		errs = append(errs, ValidationError{Field: "anomaly_type", Message: "unsupported anomaly type"})
	}
	if !a.Severity.Valid() {
		errs = append(errs, ValidationError{Field: "severity", Message: "unsupported severity"})
	}
	if strings.TrimSpace(a.Details) == "" {
		errs = append(errs, ValidationError{Field: "details", Message: "must not be empty"})
	}
	if !a.Status.Valid() {
		errs = append(errs, ValidationError{Field: "status", Message: "unsupported status"})
	}

	return errors.Join(errs...)
}

// Invoice описывает выставленный счёт потребителя за расчётный месяц.
type Invoice struct {
	ID          uuid.UUID
	ConsumerID  uuid.UUID
	PeriodMonth time.Time // Первое число месяца (YYYY-MM-01)
	TotalGB     decimal.Decimal
	OverageGB   decimal.Decimal
	TotalAmount decimal.Decimal
	GeneratedAt time.Time
}

func (inv Invoice) Validate() error {
	var errs []error

	if inv.ConsumerID == uuid.Nil {
		errs = append(errs, ValidationError{Field: "consumer_id", Message: "must be a valid UUID"})
	}
	if inv.PeriodMonth.IsZero() {
		errs = append(errs, ValidationError{Field: "period_month", Message: "must not be zero"})
	} else if inv.PeriodMonth.Day() != 1 {
		errs = append(errs, ValidationError{Field: "period_month", Message: "must be the first day of the month"})
	}
	if inv.TotalGB.IsNegative() {
		errs = append(errs, ValidationError{Field: "total_gb", Message: "must be >= 0"})
	}
	if inv.OverageGB.IsNegative() {
		errs = append(errs, ValidationError{Field: "overage_gb", Message: "must be >= 0"})
	}
	if inv.TotalAmount.IsNegative() {
		errs = append(errs, ValidationError{Field: "total_amount", Message: "must be >= 0"})
	}

	return errors.Join(errs...)
}

// RejectedEvent описывает запись Dead Letter Queue (таблица rejected_events).
type RejectedEvent struct {
	ID          int64
	ReceivedAt  time.Time
	RawPayload  string
	ErrorReason string
}

// User описывает учётную запись оператора или администратора.
type User struct {
	ID           uuid.UUID
	Username     string
	PasswordHash string
	Role         UserRole
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

func (u User) Validate() error {
	var errs []error

	trimmed := strings.TrimSpace(u.Username)
	if len(trimmed) < 3 {
		errs = append(errs, ValidationError{Field: "username", Message: "must be at least 3 characters"})
	}
	if strings.ContainsAny(trimmed, " \t\r\n") {
		errs = append(errs, ValidationError{Field: "username", Message: "must not contain whitespace"})
	}
	if strings.TrimSpace(u.PasswordHash) == "" {
		errs = append(errs, ValidationError{Field: "password_hash", Message: "must not be empty"})
	}
	if !u.Role.Valid() {
		errs = append(errs, ValidationError{Field: "role", Message: "must be 'admin' or 'operator'"})
	}

	return errors.Join(errs...)
}
