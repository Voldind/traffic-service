package security_test

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"traffic-service/internal/domain"
	"traffic-service/internal/security"
)

func TestPasswordHashAndVerify(t *testing.T) {
	t.Parallel()

	hash, err := security.HashPassword("strong-pass-2026")
	if err != nil {
		t.Fatalf("HashPassword() error = %v", err)
	}

	if err := security.VerifyPassword(hash, "strong-pass-2026"); err != nil {
		t.Fatalf("VerifyPassword(correct) error = %v", err)
	}
	if err := security.VerifyPassword(hash, "wrong-password"); !errors.Is(err, domain.ErrUnauthorized) {
		t.Fatalf("VerifyPassword(wrong) error = %v, want ErrUnauthorized", err)
	}
	if _, err := security.HashPassword("short"); !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatalf("HashPassword(short) error = %v, want ErrInvalidInput", err)
	}
}

func TestSessionManagerLifecycleAndCookies(t *testing.T) {
	t.Parallel()

	mgr := security.NewSessionManager(50*time.Millisecond, true)
	u := domain.User{
		ID:       uuid.New(),
		Username: "admin",
		Role:     domain.RoleAdmin,
	}

	sess, err := mgr.Create(u)
	if err != nil {
		t.Fatalf("Create() error = %v", err)
	}
	if len(sess.Token) != 64 {
		t.Errorf("token length = %d, want 64 hex chars (32 random bytes)", len(sess.Token))
	}

	got, err := mgr.Get(sess.Token)
	if err != nil {
		t.Fatalf("Get() error = %v", err)
	}
	if got.UserID != u.ID || got.Role != domain.RoleAdmin {
		t.Errorf("unexpected session payload: %+v", got)
	}

	// Проверяем флаги куки.
	rec := httptest.NewRecorder()
	mgr.SetCookie(rec, sess)
	cookies := rec.Result().Cookies()
	if len(cookies) != 1 {
		t.Fatalf("expected 1 cookie, got %d", len(cookies))
	}
	c := cookies[0]
	if !c.HttpOnly || !c.Secure || c.SameSite != http.SameSiteLaxMode || c.Name != security.SessionCookieName {
		t.Errorf("unexpected cookie attributes: %+v", c)
	}

	// Проверяем истечение TTL.
	time.Sleep(60 * time.Millisecond)
	if _, err := mgr.Get(sess.Token); !errors.Is(err, domain.ErrUnauthorized) {
		t.Fatalf("Get(expired) error = %v, want ErrUnauthorized", err)
	}
}

func TestSessionManagerConcurrentRace(t *testing.T) {
	t.Parallel()

	mgr := security.NewSessionManager(time.Minute, false)
	const workers = 16

	var wg sync.WaitGroup
	for range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			u := domain.User{ID: uuid.New(), Username: "op", Role: domain.RoleOperator}
			sess, err := mgr.Create(u)
			if err != nil {
				t.Errorf("Create() error = %v", err)
				return
			}
			if _, err := mgr.Get(sess.Token); err != nil {
				t.Errorf("Get() error = %v", err)
			}
			mgr.DeleteByUserID(u.ID)
		}()
	}
	wg.Wait()
}

func TestAPIKeyMiddleware(t *testing.T) {
	t.Parallel()

	okHandler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusAccepted)
	})
	handler := security.APIKeyMiddleware("super-secret-ingest-key")(okHandler)

	cases := []struct {
		name       string
		headerKey  string
		wantStatus int
	}{
		{name: "valid key", headerKey: "super-secret-ingest-key", wantStatus: http.StatusAccepted},
		{name: "wrong key same len", headerKey: "super-secret-ingest-XXX", wantStatus: http.StatusUnauthorized},
		{name: "wrong key diff len", headerKey: "short", wantStatus: http.StatusUnauthorized},
		{name: "missing key", headerKey: "", wantStatus: http.StatusUnauthorized},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			req := httptest.NewRequest(http.MethodPost, "/api/v1/ingest", nil)
			if tc.headerKey != "" {
				req.Header.Set(security.APIKeyHeader, tc.headerKey)
			}
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)

			if rec.Code != tc.wantStatus {
				t.Errorf("status = %d, want %d", rec.Code, tc.wantStatus)
			}
		})
	}
}

func TestRequireRoleMiddleware(t *testing.T) {
	t.Parallel()

	okHandler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	adminOnly := security.RequireRole(domain.RoleAdmin)(okHandler)

	// 1. Без сессии в контексте -> 401.
	reqNoAuth := httptest.NewRequest(http.MethodGet, "/admin", nil)
	recNoAuth := httptest.NewRecorder()
	adminOnly.ServeHTTP(recNoAuth, reqNoAuth)
	if recNoAuth.Code != http.StatusUnauthorized {
		t.Errorf("no session status = %d, want 401", recNoAuth.Code)
	}

	// 2. Оператор -> 403.
	reqOp := httptest.NewRequest(http.MethodGet, "/admin", nil)
	reqOp = reqOp.WithContext(security.WithSession(reqOp.Context(), security.Session{Role: domain.RoleOperator}))
	recOp := httptest.NewRecorder()
	adminOnly.ServeHTTP(recOp, reqOp)
	if recOp.Code != http.StatusForbidden {
		t.Errorf("operator status = %d, want 403", recOp.Code)
	}

	// 3. Админ -> 200.
	reqAdmin := httptest.NewRequest(http.MethodGet, "/admin", nil)
	reqAdmin = reqAdmin.WithContext(security.WithSession(reqAdmin.Context(), security.Session{Role: domain.RoleAdmin}))
	recAdmin := httptest.NewRecorder()
	adminOnly.ServeHTTP(recAdmin, reqAdmin)
	if recAdmin.Code != http.StatusOK {
		t.Errorf("admin status = %d, want 200", recAdmin.Code)
	}
}
