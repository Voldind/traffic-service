package web_test

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"traffic-service/internal/domain"
	"traffic-service/internal/pipeline"
	"traffic-service/internal/security"
	"traffic-service/internal/service"
	"traffic-service/internal/storage/postgres"
	"traffic-service/internal/transport/web"
)

type memUserStore struct {
	users map[uuid.UUID]domain.User
}

func (m *memUserStore) Create(_ context.Context, u domain.User) (domain.User, error) {
	if u.ID == uuid.Nil {
		u.ID = uuid.New()
	}
	m.users[u.ID] = u
	return u, nil
}
func (m *memUserStore) GetByID(_ context.Context, id uuid.UUID) (domain.User, error) {
	u, ok := m.users[id]
	if !ok {
		return domain.User{}, domain.ErrNotFound
	}
	return u, nil
}
func (m *memUserStore) GetByUsername(_ context.Context, username string) (domain.User, error) {
	for _, u := range m.users {
		if u.Username == username {
			return u, nil
		}
	}
	return domain.User{}, domain.ErrNotFound
}
func (m *memUserStore) UpdatePasswordHash(_ context.Context, id uuid.UUID, hash string) error {
	u, ok := m.users[id]
	if !ok {
		return domain.ErrNotFound
	}
	u.PasswordHash = hash
	m.users[id] = u
	return nil
}
func (m *memUserStore) List(_ context.Context) ([]domain.User, error) {
	out := make([]domain.User, 0, len(m.users))
	for _, u := range m.users {
		out = append(out, u)
	}
	return out, nil
}
func (m *memUserStore) Delete(_ context.Context, id uuid.UUID) error {
	delete(m.users, id)
	return nil
}
func (m *memUserStore) UpdateUsername(_ context.Context, id uuid.UUID, username string) (domain.User, error) {
	u, ok := m.users[id]
	if !ok {
		return domain.User{}, domain.ErrNotFound
	}
	u.Username = username
	m.users[id] = u
	return u, nil
}

type memConsumerStore struct{}

func (memConsumerStore) Create(_ context.Context, c domain.Consumer) (domain.Consumer, error) {
	return c, nil
}
func (memConsumerStore) GetByID(_ context.Context, _ uuid.UUID) (domain.Consumer, error) {
	return domain.Consumer{}, domain.ErrNotFound
}
func (memConsumerStore) Update(_ context.Context, c domain.Consumer) (domain.Consumer, error) {
	return c, nil
}
func (memConsumerStore) Delete(_ context.Context, _ uuid.UUID) error { return nil }
func (memConsumerStore) List(_ context.Context, _ postgres.ConsumerFilter) ([]domain.Consumer, error) {
	return nil, nil
}

type memTariffStore struct{}

func (memTariffStore) Create(_ context.Context, t domain.Tariff) (domain.Tariff, error) {
	return t, nil
}
func (memTariffStore) GetByID(_ context.Context, _ uuid.UUID) (domain.Tariff, error) {
	return domain.Tariff{}, domain.ErrNotFound
}
func (memTariffStore) List(_ context.Context) ([]domain.Tariff, error) { return nil, nil }
func (memTariffStore) Delete(_ context.Context, _ uuid.UUID) error     { return nil }

type memBillingStore struct{}

func (memBillingStore) GenerateMonthlyInvoices(_ context.Context, _ time.Time, _ postgres.InvoiceCalculator) ([]domain.Invoice, error) {
	return nil, nil
}
func (memBillingStore) ListInvoiceViews(_ context.Context, _ int) ([]domain.InvoiceView, error) {
	return nil, nil
}
func (memBillingStore) LegalAnnualReport(_ context.Context, _ int) ([]domain.LegalAnnualReportRow, error) {
	return nil, nil
}
func (memBillingStore) IndividualExportReport(_ context.Context, _ int) ([]domain.IndividualExportRow, error) {
	return nil, nil
}
func (memBillingStore) DashboardStats(_ context.Context) (domain.DashboardStats, error) {
	return domain.DashboardStats{}, nil
}
func (memBillingStore) DeleteInvoice(_ context.Context, _ uuid.UUID) error { return nil }
func (memBillingStore) MonthlyTrafficByYear(_ context.Context, _ int) ([]domain.MonthlyTrafficPoint, error) {
	return nil, nil
}

type memAnomalyRepo struct{}

func (memAnomalyRepo) List(_ context.Context, _ domain.AnomalyStatus, _ int) ([]domain.Anomaly, error) {
	return nil, nil
}
func (memAnomalyRepo) UpdateStatus(_ context.Context, _ uuid.UUID, _ domain.AnomalyStatus) error {
	return nil
}

type noopEnqueuer struct{}

func (noopEnqueuer) Enqueue(_ domain.TrafficEvent) error { return nil }

type noopDLQ struct{}

func (noopDLQ) InsertRejected(_ context.Context, _, _ string) (int64, error) { return 1, nil }
func (memTariffStore) Update(_ context.Context, t domain.Tariff) (domain.Tariff, error) {
	return t, nil
}
func newTestWebHandler(t *testing.T) (http.Handler, *security.SessionManager, *pipeline.SSEBroker, *memUserStore) {
	t.Helper()

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	sessions := security.NewSessionManager(time.Hour, false)
	broker := pipeline.NewSSEBroker()
	t.Cleanup(broker.Close)

	users := &memUserStore{users: make(map[uuid.UUID]domain.User)}

	srv, err := web.NewServer(web.Deps{
		Auth:      service.NewAuthService(users, sessions),
		Sessions:  sessions,
		Consumers: service.NewConsumerService(memConsumerStore{}, memTariffStore{}),
		Billing:   service.NewBillingService(memBillingStore{}),
		Anomalies: service.NewAnomalyService(memAnomalyRepo{}),
		Import:    service.NewImportService(noopEnqueuer{}, noopDLQ{}, 1<<20, logger),
		SSE:       broker,
		Logger:    logger,
	})
	if err != nil {
		t.Fatalf("web.NewServer() error = %v", err)
	}

	return srv.Handler(), sessions, broker, users
}

func TestWebRBACAccessControl(t *testing.T) {
	t.Parallel()

	handler, sessions, _, _ := newTestWebHandler(t)

	opSess, err := sessions.Create(domain.User{ID: uuid.New(), Username: "op", Role: domain.RoleOperator})
	if err != nil {
		t.Fatalf("create operator session: %v", err)
	}
	adminSess, err := sessions.Create(domain.User{ID: uuid.New(), Username: "admin", Role: domain.RoleAdmin})
	if err != nil {
		t.Fatalf("create admin session: %v", err)
	}

	opCookie := &http.Cookie{Name: security.SessionCookieName, Value: opSess.Token}
	adminCookie := &http.Cookie{Name: security.SessionCookieName, Value: adminSess.Token}

	cases := []struct {
		name       string
		method     string
		path       string
		cookie     *http.Cookie
		wantStatus int
	}{
		{name: "operator downloads legal csv", method: http.MethodGet, path: "/reports/legal.csv", cookie: opCookie, wantStatus: http.StatusOK},
		{name: "operator forbidden on consumer update", method: http.MethodPost, path: "/consumers/" + uuid.NewString() + "/update", cookie: opCookie, wantStatus: http.StatusForbidden},
		{name: "operator forbidden on tariff update", method: http.MethodPost, path: "/tariffs/" + uuid.NewString() + "/update", cookie: opCookie, wantStatus: http.StatusForbidden},
		{name: "operator forbidden on tariff delete", method: http.MethodPost, path: "/tariffs/" + uuid.NewString() + "/delete", cookie: opCookie, wantStatus: http.StatusForbidden},
		{name: "guest redirected from dashboard", method: http.MethodGet, path: "/", cookie: nil, wantStatus: http.StatusSeeOther},
		{name: "guest gets 401 on SSE", method: http.MethodGet, path: "/api/v1/anomalies/stream", cookie: nil, wantStatus: http.StatusUnauthorized},
		{name: "operator views dashboard", method: http.MethodGet, path: "/", cookie: opCookie, wantStatus: http.StatusOK},
		{name: "operator views reports", method: http.MethodGet, path: "/reports", cookie: opCookie, wantStatus: http.StatusOK},
		{name: "operator downloads individuals csv", method: http.MethodGet, path: "/reports/individuals.csv", cookie: opCookie, wantStatus: http.StatusOK},
		{name: "operator forbidden on import page", method: http.MethodGet, path: "/import", cookie: opCookie, wantStatus: http.StatusForbidden},
		{name: "operator forbidden on users page", method: http.MethodGet, path: "/users", cookie: opCookie, wantStatus: http.StatusForbidden},
		{name: "operator forbidden on billing generate", method: http.MethodPost, path: "/billing/generate", cookie: opCookie, wantStatus: http.StatusForbidden},
		{name: "operator forbidden on invoice confirm", method: http.MethodPost, path: "/billing/" + uuid.NewString() + "/confirm", cookie: opCookie, wantStatus: http.StatusForbidden},
		{name: "operator forbidden on invoice cancel", method: http.MethodPost, path: "/billing/" + uuid.NewString() + "/cancel", cookie: opCookie, wantStatus: http.StatusForbidden},
		{name: "admin opens import page", method: http.MethodGet, path: "/import", cookie: adminCookie, wantStatus: http.StatusOK},
		{name: "admin opens users page", method: http.MethodGet, path: "/users", cookie: adminCookie, wantStatus: http.StatusOK},
		{name: "admin confirms invoice", method: http.MethodPost, path: "/billing/" + uuid.NewString() + "/confirm", cookie: adminCookie, wantStatus: http.StatusSeeOther},
		{name: "admin cancels invoice", method: http.MethodPost, path: "/billing/" + uuid.NewString() + "/cancel", cookie: adminCookie, wantStatus: http.StatusSeeOther},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			req := httptest.NewRequest(tc.method, tc.path, nil)
			if tc.cookie != nil {
				req.AddCookie(tc.cookie)
			}
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)

			if rec.Code != tc.wantStatus {
				t.Errorf("%s %s status = %d, want %d", tc.method, tc.path, rec.Code, tc.wantStatus)
			}
		})
	}
}

func TestWebAnomaliesSSEStreamRussianLabels(t *testing.T) {
	t.Parallel()

	handler, sessions, broker, _ := newTestWebHandler(t)
	opSess, err := sessions.Create(domain.User{ID: uuid.New(), Username: "op", Role: domain.RoleOperator})
	if err != nil {
		t.Fatalf("create operator session: %v", err)
	}

	req := httptest.NewRequest(http.MethodGet, "/api/v1/anomalies/stream", nil)
	req.AddCookie(&http.Cookie{Name: security.SessionCookieName, Value: opSess.Token})
	rec := httptest.NewRecorder()

	done := make(chan struct{})
	go func() {
		defer close(done)
		handler.ServeHTTP(rec, req)
	}()

	time.Sleep(30 * time.Millisecond)
	broker.Publish(domain.Anomaly{
		ID:          uuid.New(),
		ConsumerID:  uuid.New(),
		DetectedAt:  time.Now().UTC(),
		AnomalyType: domain.AnomalyTrafficSpike,
		Severity:    domain.SeverityHigh,
		Details:     "Z-score spike",
		Status:      domain.AnomalyOpen,
	})
	time.Sleep(30 * time.Millisecond)
	broker.Close()

	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("SSE handler did not exit after broker.Close()")
	}

	body := rec.Body.String()
	for _, want := range []string{"event: anomaly", "Всплеск трафика", "Высокий", "Открыт"} {
		if !strings.Contains(body, want) {
			t.Errorf("SSE stream body %q missing %q", body, want)
		}
	}
}

func TestWebProfilePasswordChange(t *testing.T) {
	t.Parallel()

	handler, sessions, _, users := newTestWebHandler(t)
	hash, err := security.HashPassword("correct-old-pass")
	if err != nil {
		t.Fatalf("HashPassword() error = %v", err)
	}
	u := domain.User{ID: uuid.New(), Username: "op", PasswordHash: hash, Role: domain.RoleOperator}
	users.users[u.ID] = u

	opSess, err := sessions.Create(u)
	if err != nil {
		t.Fatalf("create operator session: %v", err)
	}
	cookie := &http.Cookie{Name: security.SessionCookieName, Value: opSess.Token}

	reqGet := httptest.NewRequest(http.MethodGet, "/profile", nil)
	reqGet.AddCookie(cookie)
	recGet := httptest.NewRecorder()
	handler.ServeHTTP(recGet, reqGet)
	if recGet.Code != http.StatusOK {
		t.Fatalf("GET /profile status = %d, want 200", recGet.Code)
	}

	formMismatch := strings.NewReader("current_password=correct-old-pass&new_password=new-pass-123&confirm_password=other-pass-123")
	reqMismatch := httptest.NewRequest(http.MethodPost, "/profile/password", formMismatch)
	reqMismatch.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	reqMismatch.AddCookie(cookie)
	recMismatch := httptest.NewRecorder()
	handler.ServeHTTP(recMismatch, reqMismatch)
	if recMismatch.Code != http.StatusSeeOther || !strings.HasPrefix(recMismatch.Header().Get("Location"), "/profile?err=") {
		t.Errorf("mismatch redirect = %d %q, want 303 /profile?err=...", recMismatch.Code, recMismatch.Header().Get("Location"))
	}

	formOK := strings.NewReader("current_password=correct-old-pass&new_password=new-pass-123&confirm_password=new-pass-123")
	reqOK := httptest.NewRequest(http.MethodPost, "/profile/password", formOK)
	reqOK.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	reqOK.AddCookie(cookie)
	recOK := httptest.NewRecorder()
	handler.ServeHTTP(recOK, reqOK)
	if recOK.Code != http.StatusSeeOther || !strings.HasPrefix(recOK.Header().Get("Location"), "/login?msg=") {
		t.Errorf("success redirect = %d %q, want 303 /login?msg=...", recOK.Code, recOK.Header().Get("Location"))
	}
}

func TestWebUsersManagement(t *testing.T) {
	t.Parallel()

	handler, sessions, _, users := newTestWebHandler(t)

	admin := domain.User{ID: uuid.New(), Username: "root_admin", PasswordHash: "h", Role: domain.RoleAdmin}
	op := domain.User{ID: uuid.New(), Username: "shift_op", PasswordHash: "h", Role: domain.RoleOperator}
	users.users[admin.ID] = admin
	users.users[op.ID] = op

	adminSess, err := sessions.Create(admin)
	if err != nil {
		t.Fatalf("create admin session: %v", err)
	}
	cookie := &http.Cookie{Name: security.SessionCookieName, Value: adminSess.Token}

	// 1. В списке пользователей админ не видит сам себя, но видит оператора.
	reqList := httptest.NewRequest(http.MethodGet, "/users", nil)
	reqList.AddCookie(cookie)
	recList := httptest.NewRecorder()
	handler.ServeHTTP(recList, reqList)
	if recList.Code != http.StatusOK {
		t.Fatalf("GET /users status = %d, want 200", recList.Code)
	}
	body := recList.Body.String()
	if strings.Contains(body, `data-username="root_admin"`) {
		t.Error("users table must not list the currently logged-in admin")
	}
	if !strings.Contains(body, `data-username="shift_op"`) {
		t.Error("users table must list other users")
	}

	// 2. Создание пользователя с несовпадающими паролями -> редирект с ошибкой.
	reqBadCreate := httptest.NewRequest(http.MethodPost, "/users",
		strings.NewReader("username=newop&password=password123&confirm_password=different123&role=operator"))
	reqBadCreate.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	reqBadCreate.AddCookie(cookie)
	recBadCreate := httptest.NewRecorder()
	handler.ServeHTTP(recBadCreate, reqBadCreate)
	if !strings.HasPrefix(recBadCreate.Header().Get("Location"), "/users?err=") {
		t.Errorf("mismatched create redirect = %q, want /users?err=...", recBadCreate.Header().Get("Location"))
	}

	// 3. Смена имени и пароля оператора через модальные маршруты.
	reqRename := httptest.NewRequest(http.MethodPost, "/users/"+op.ID.String()+"/username",
		strings.NewReader("username=shift_op_2"))
	reqRename.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	reqRename.AddCookie(cookie)
	recRename := httptest.NewRecorder()
	handler.ServeHTTP(recRename, reqRename)
	if !strings.HasPrefix(recRename.Header().Get("Location"), "/users?msg=") {
		t.Errorf("rename redirect = %q, want /users?msg=...", recRename.Header().Get("Location"))
	}

	reqPass := httptest.NewRequest(http.MethodPost, "/users/"+op.ID.String()+"/password",
		strings.NewReader("new_password=new-strong-pass&confirm_password=new-strong-pass"))
	reqPass.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	reqPass.AddCookie(cookie)
	recPass := httptest.NewRecorder()
	handler.ServeHTTP(recPass, reqPass)
	if !strings.HasPrefix(recPass.Header().Get("Location"), "/users?msg=") {
		t.Errorf("password reset redirect = %q, want /users?msg=...", recPass.Header().Get("Location"))
	}
}
