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

type stubAuth struct {
	sessions *security.SessionManager
}

func (a *stubAuth) Login(_ context.Context, username, _ string) (security.Session, error) {
	role := domain.RoleOperator
	if username == "admin" {
		role = domain.RoleAdmin
	}
	return a.sessions.Create(domain.User{ID: uuid.New(), Username: username, Role: role})
}

func (a *stubAuth) Logout(token string) { a.sessions.Delete(token) }

func (a *stubAuth) Authenticate(token string) (security.Session, error) {
	return a.sessions.Get(token)
}

func (a *stubAuth) CreateUser(_ context.Context, _ security.Session, u, _ string, r domain.UserRole) (domain.User, error) {
	return domain.User{ID: uuid.New(), Username: u, Role: r}, nil
}

func (a *stubAuth) ListUsers(_ context.Context, _ security.Session) ([]domain.User, error) {
	return nil, nil
}

func (a *stubAuth) DeleteUser(_ context.Context, _ security.Session, _ uuid.UUID) error {
	return nil
}

type stubConsumers struct{}

func (stubConsumers) ListTariffs(_ context.Context, _ security.Session) ([]domain.Tariff, error) {
	return nil, nil
}
func (stubConsumers) CreateTariff(_ context.Context, _ security.Session, t domain.Tariff) (domain.Tariff, error) {
	return t, nil
}
func (stubConsumers) ListConsumers(_ context.Context, _ security.Session, _ postgres.ConsumerFilter) ([]domain.Consumer, error) {
	return nil, nil
}
func (stubConsumers) CreateConsumer(_ context.Context, _ security.Session, c domain.Consumer) (domain.Consumer, error) {
	return c, nil
}
func (stubConsumers) DeleteConsumer(_ context.Context, _ security.Session, _ uuid.UUID) error {
	return nil
}
func (stubConsumers) UpdateAddressByType(_ context.Context, _ security.Session, _ domain.ConsumerType, _ string) (int64, error) {
	return 1, nil
}
func (stubConsumers) DeleteCompaniesByNames(_ context.Context, _ security.Session, _ []string) (int64, error) {
	return 1, nil
}

type stubBilling struct{}

func (stubBilling) GenerateMonthlyInvoices(_ context.Context, _ security.Session, _ int, _ time.Month) ([]domain.Invoice, error) {
	return nil, nil
}
func (stubBilling) ListInvoices(_ context.Context, _ security.Session, _ int) ([]domain.InvoiceView, error) {
	return nil, nil
}
func (stubBilling) LegalAnnualReport(_ context.Context, _ security.Session, _ int) ([]domain.LegalAnnualReportRow, error) {
	return nil, nil
}
func (stubBilling) IndividualExportReport(_ context.Context, _ security.Session, _ int) ([]domain.IndividualExportRow, error) {
	return nil, nil
}
func (stubBilling) WriteIndividualsCSV(_ context.Context, _ security.Session, _ int, w io.Writer) error {
	_, err := w.Write([]byte("ФИО;Адрес\n"))
	return err
}
func (stubBilling) DashboardStats(_ context.Context, _ security.Session) (domain.DashboardStats, error) {
	return domain.DashboardStats{}, nil
}

type stubAnomalies struct{}

func (stubAnomalies) List(_ context.Context, _ security.Session, _ domain.AnomalyStatus, _ int) ([]domain.Anomaly, error) {
	return nil, nil
}
func (stubAnomalies) UpdateStatus(_ context.Context, _ security.Session, _ uuid.UUID, _ domain.AnomalyStatus) error {
	return nil
}

type stubImport struct{}

func (stubImport) ImportJSONL(_ context.Context, _ security.Session, _ io.Reader) (service.ImportReport, error) {
	return service.ImportReport{}, nil
}
func (stubImport) ImportCSV(_ context.Context, _ security.Session, _ io.Reader) (service.ImportReport, error) {
	return service.ImportReport{}, nil
}

func (a *stubAuth) ChangePassword(_ context.Context, _ security.Session, _ uuid.UUID, _ string) error {
	return nil
}

func (a *stubAuth) ChangeOwnPassword(_ context.Context, _ security.Session, oldPass, _ string) error {
	if oldPass != "correct-old-pass" {
		return domain.ErrUnauthorized
	}
	return nil
}

func (stubBilling) DeleteInvoice(_ context.Context, _ security.Session, _ uuid.UUID) error {
	return nil
}

func newTestWebHandler(t *testing.T) (http.Handler, *security.SessionManager, *pipeline.SSEBroker) {
	t.Helper()

	sessions := security.NewSessionManager(time.Hour, false)
	broker := pipeline.NewSSEBroker()
	t.Cleanup(broker.Close)

	srv, err := web.NewServer(web.Deps{
		Auth:      &stubAuth{sessions: sessions},
		Sessions:  sessions,
		Consumers: stubConsumers{},
		Billing:   stubBilling{},
		Anomalies: stubAnomalies{},
		Import:    stubImport{},
		SSE:       broker,
		Logger:    slog.New(slog.NewTextHandler(io.Discard, nil)),
	})
	if err != nil {
		t.Fatalf("web.NewServer() error = %v", err)
	}

	return srv.Handler(), sessions, broker
}

func TestWebRBACAccessControl(t *testing.T) {
	t.Parallel()

	handler, sessions, _ := newTestWebHandler(t)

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
		{name: "operator forbidden on invoice confirm", method: http.MethodPost, path: "/billing/" + uuid.NewString() + "/confirm", cookie: opCookie, wantStatus: http.StatusForbidden},
		{name: "operator forbidden on invoice cancel", method: http.MethodPost, path: "/billing/" + uuid.NewString() + "/cancel", cookie: opCookie, wantStatus: http.StatusForbidden},
		{name: "admin confirms invoice", method: http.MethodPost, path: "/billing/" + uuid.NewString() + "/confirm", cookie: adminCookie, wantStatus: http.StatusSeeOther},
		{name: "admin cancels invoice", method: http.MethodPost, path: "/billing/" + uuid.NewString() + "/cancel", cookie: adminCookie, wantStatus: http.StatusSeeOther},
		{name: "guest redirected from dashboard", method: http.MethodGet, path: "/", cookie: nil, wantStatus: http.StatusSeeOther},
		{name: "guest gets 401 on SSE", method: http.MethodGet, path: "/api/v1/anomalies/stream", cookie: nil, wantStatus: http.StatusUnauthorized},
		{name: "operator views dashboard", method: http.MethodGet, path: "/", cookie: opCookie, wantStatus: http.StatusOK},
		{name: "operator views reports", method: http.MethodGet, path: "/reports", cookie: opCookie, wantStatus: http.StatusOK},
		{name: "operator downloads individuals csv", method: http.MethodGet, path: "/reports/individuals.csv", cookie: opCookie, wantStatus: http.StatusOK},
		{name: "operator forbidden on import page", method: http.MethodGet, path: "/import", cookie: opCookie, wantStatus: http.StatusForbidden},
		{name: "operator forbidden on users page", method: http.MethodGet, path: "/users", cookie: opCookie, wantStatus: http.StatusForbidden},
		{name: "operator forbidden on billing generate", method: http.MethodPost, path: "/billing/generate", cookie: opCookie, wantStatus: http.StatusForbidden},
		{name: "operator forbidden on bulk address update", method: http.MethodPost, path: "/consumers/addresses", cookie: opCookie, wantStatus: http.StatusForbidden},
		{name: "admin opens import page", method: http.MethodGet, path: "/import", cookie: adminCookie, wantStatus: http.StatusOK},
		{name: "admin opens users page", method: http.MethodGet, path: "/users", cookie: adminCookie, wantStatus: http.StatusOK},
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

func TestWebAnomaliesSSEStream(t *testing.T) {
	t.Parallel()

	handler, sessions, broker := newTestWebHandler(t)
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

	// Даём хендлеру время подписаться, публикуем алерт и закрываем брокер.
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
	if !strings.Contains(body, "event: anomaly") || !strings.Contains(body, "Z-score spike") {
		t.Errorf("unexpected SSE stream body: %q", body)
	}
}

func TestWebProfilePasswordChange(t *testing.T) {
	t.Parallel()

	handler, sessions, _ := newTestWebHandler(t)
	opSess, err := sessions.Create(domain.User{ID: uuid.New(), Username: "op", Role: domain.RoleOperator})
	if err != nil {
		t.Fatalf("create operator session: %v", err)
	}
	cookie := &http.Cookie{Name: security.SessionCookieName, Value: opSess.Token}

	// 1. Страница профиля открывается у оператора.
	reqGet := httptest.NewRequest(http.MethodGet, "/profile", nil)
	reqGet.AddCookie(cookie)
	recGet := httptest.NewRecorder()
	handler.ServeHTTP(recGet, reqGet)
	if recGet.Code != http.StatusOK {
		t.Fatalf("GET /profile status = %d, want 200", recGet.Code)
	}

	// 2. Новые пароли не совпадают -> редирект обратно на /profile с ошибкой.
	formMismatch := strings.NewReader("current_password=correct-old-pass&new_password=new-pass-123&confirm_password=other-pass-123")
	reqMismatch := httptest.NewRequest(http.MethodPost, "/profile/password", formMismatch)
	reqMismatch.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	reqMismatch.AddCookie(cookie)
	recMismatch := httptest.NewRecorder()
	handler.ServeHTTP(recMismatch, reqMismatch)
	if recMismatch.Code != http.StatusSeeOther || !strings.HasPrefix(recMismatch.Header().Get("Location"), "/profile?err=") {
		t.Errorf("mismatch redirect = %d %q, want 303 /profile?err=...", recMismatch.Code, recMismatch.Header().Get("Location"))
	}

	// 3. Корректный старый пароль + совпадающий новый -> редирект на /login.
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