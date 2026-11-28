package web

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"

	"traffic-coursework/internal/domain"
	"traffic-coursework/internal/security"
	"traffic-coursework/internal/service"
	"traffic-coursework/internal/storage/binary"
)

func newTestServer(t *testing.T) *Server {
	t.Helper()
	dir := t.TempDir()

	trafficRepo := binary.NewRepo[domain.TrafficRecord](filepath.Join(dir, "traffic.bin"))
	reportRepo := binary.NewRepo[domain.IndividualReportRecord](filepath.Join(dir, "individuals_report.bin"))
	userRepo := binary.NewRepo[domain.User](filepath.Join(dir, "users.bin"))

	hasher := security.NewBcryptHasher(bcrypt.MinCost)
	sessions := security.NewSessionManager(time.Hour)

	authSvc := service.NewAuthService(userRepo, hasher, sessions)
	trafficSvc := service.NewTrafficService(trafficRepo)
	analyticsSvc := service.NewAnalyticsService(trafficRepo, reportRepo, 2)

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	srv, err := NewServer(authSvc, trafficSvc, analyticsSvc, logger)
	if err != nil {
		t.Fatalf("NewServer() error = %v", err)
	}
	return srv
}

func TestProtectedRoutesRedirectWithoutSession(t *testing.T) {
	srv := newTestServer(t)

	for _, path := range []string{"/", "/traffic", "/reports/legal", "/reports/individuals", "/profile"} {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		rec := httptest.NewRecorder()

		srv.Handler().ServeHTTP(rec, req)

		if rec.Code != http.StatusSeeOther {
			t.Errorf("GET %s status = %d, want %d", path, rec.Code, http.StatusSeeOther)
		}
		if loc := rec.Header().Get("Location"); loc != "/login" {
			t.Errorf("GET %s Location = %q, want /login", path, loc)
		}
	}
}

func TestAuthAndTrafficWorkflowHTTP(t *testing.T) {
	srv := newTestServer(t)

	// 1. Регистрация пользователя.
	regForm := url.Values{
		"username":         {"student"},
		"password":         {"secret123"},
		"confirm_password": {"secret123"},
	}
	req := httptest.NewRequest(http.MethodPost, "/register", strings.NewReader(regForm.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusSeeOther || !strings.HasPrefix(rec.Header().Get("Location"), "/login") {
		t.Fatalf("POST /register status=%d location=%q", rec.Code, rec.Header().Get("Location"))
	}

	// 2. Вход и проверка HttpOnly-куки.
	loginForm := url.Values{"username": {"student"}, "password": {"secret123"}}
	req = httptest.NewRequest(http.MethodPost, "/login", strings.NewReader(loginForm.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec = httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/" {
		t.Fatalf("POST /login status=%d location=%q", rec.Code, rec.Header().Get("Location"))
	}

	var sessionCookie *http.Cookie
	for _, c := range rec.Result().Cookies() {
		if c.Name == sessionCookieName {
			sessionCookie = c
		}
	}
	if sessionCookie == nil || !sessionCookie.HttpOnly {
		t.Fatalf("expected HttpOnly session cookie, got %+v", sessionCookie)
	}

	// 3. Доступ к главной странице с кукой.
	req = httptest.NewRequest(http.MethodGet, "/", nil)
	req.AddCookie(sessionCookie)
	rec = httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET / status = %d, want 200", rec.Code)
	}

	// 4. Добавление записи (Оп. 6) и проверка невалидного ввода (не должно быть 500).
	addForm := url.Values{
		"type":    {"legal"},
		"name":    {"ООО Альфа"},
		"address": {"ул. Ленина, 1"},
		"year":    {"2025"},
		"m1":      {"100"},
	}
	req = httptest.NewRequest(http.MethodPost, "/traffic/add", strings.NewReader(addForm.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.AddCookie(sessionCookie)
	rec = httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("POST /traffic/add status = %d, want 303", rec.Code)
	}

	badForm := url.Values{"type": {"invalid"}, "name": {""}, "year": {"abc"}}
	req = httptest.NewRequest(http.MethodPost, "/traffic/add", strings.NewReader(badForm.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.AddCookie(sessionCookie)
	rec = httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code == http.StatusInternalServerError {
		t.Fatalf("invalid form caused 500 Internal Server Error")
	}

	// 5. Автоматическое формирование и чтение отчёта по физ. лицам (Оп. 4 и 5).
	req = httptest.NewRequest(http.MethodGet, "/reports/individuals", nil)
	req.AddCookie(sessionCookie)
	rec = httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /reports/individuals status = %d, want 200", rec.Code)
	}

	// 6. Удаление предприятия (Оп. 7) и удаление физ. лица.
	delForm := url.Values{"companies": {"ООО Альфа"}}
	req = httptest.NewRequest(http.MethodPost, "/traffic/delete-companies", strings.NewReader(delForm.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.AddCookie(sessionCookie)
	rec = httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("POST /traffic/delete-companies status = %d, want 303", rec.Code)
	}

	delIndForm := url.Values{"individuals": {"Иванов И. И."}}
	req = httptest.NewRequest(http.MethodPost, "/traffic/delete-individuals", strings.NewReader(delIndForm.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.AddCookie(sessionCookie)
	rec = httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("POST /traffic/delete-individuals status = %d, want 303", rec.Code)
	}
}

func TestRecoverMiddlewareCatchesPanic(t *testing.T) {
	srv := newTestServer(t)

	panickingHandler := srv.RecoverMiddleware(http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {
		panic("simulated panic")
	}))

	req := httptest.NewRequest(http.MethodGet, "/boom", nil)
	rec := httptest.NewRecorder()

	panickingHandler.ServeHTTP(rec, req)

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500", rec.Code)
	}
}
