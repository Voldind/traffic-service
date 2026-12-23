package service_test

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"traffic-service/internal/domain"
	"traffic-service/internal/security"
	"traffic-service/internal/service"
)

type stubAnomalyRepo struct {
	items map[uuid.UUID]domain.Anomaly
}

func (s *stubAnomalyRepo) List(_ context.Context, status domain.AnomalyStatus, _ int) ([]domain.Anomaly, error) {
	var out []domain.Anomaly
	for _, a := range s.items {
		if status == "" || a.Status == status {
			out = append(out, a)
		}
	}
	return out, nil
}

func (s *stubAnomalyRepo) UpdateStatus(_ context.Context, id uuid.UUID, status domain.AnomalyStatus) error {
	a, ok := s.items[id]
	if !ok {
		return domain.ErrNotFound
	}
	a.Status = status
	s.items[id] = a
	return nil
}

func TestAnomalyServiceListAndUpdateStatus(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	alertID := uuid.New()
	repo := &stubAnomalyRepo{
		items: map[uuid.UUID]domain.Anomaly{
			alertID: {
				ID:          alertID,
				ConsumerID:  uuid.New(),
				AnomalyType: domain.AnomalyTrafficSpike,
				Severity:    domain.SeverityHigh,
				Status:      domain.AnomalyOpen,
			},
		},
	}
	svc := service.NewAnomalyService(repo)
	opSess := security.Session{UserID: uuid.New(), Username: "op1", Role: domain.RoleOperator}

	// Оператор может смотреть и подтверждать алерты.
	list, err := svc.List(ctx, opSess, domain.AnomalyOpen, 50)
	if err != nil {
		t.Fatalf("List() error = %v", err)
	}
	if len(list) != 1 {
		t.Fatalf("List() len = %d, want 1", len(list))
	}

	if err := svc.UpdateStatus(ctx, opSess, alertID, domain.AnomalyAcknowledged); err != nil {
		t.Fatalf("UpdateStatus() error = %v", err)
	}
	if repo.items[alertID].Status != domain.AnomalyAcknowledged {
		t.Errorf("status = %s, want acknowledged", repo.items[alertID].Status)
	}

	// Невалидный статус -> ErrInvalidInput; пустая роль -> ErrUnauthorized.
	if err := svc.UpdateStatus(ctx, opSess, alertID, domain.AnomalyStatus("bad")); !errors.Is(err, domain.ErrInvalidInput) {
		t.Errorf("invalid status error = %v, want ErrInvalidInput", err)
	}
	if _, err := svc.List(ctx, security.Session{}, "", 10); !errors.Is(err, domain.ErrUnauthorized) {
		t.Errorf("empty session error = %v, want ErrUnauthorized", err)
	}
}
