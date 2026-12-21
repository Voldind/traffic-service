package web

import (
	"bytes"
	"context"
	"embed"
	"errors"
	"fmt"
	"html/template"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"net/url"
	"time"

	"github.com/google/uuid"

	"traffic-service/internal/domain"
	"traffic-service/internal/security"
	"traffic-service/internal/service"
	"traffic-service/internal/storage/postgres"
)

//go:embed templates/*.html
var templatesFS embed.FS

//go:embed static/*
var staticFS embed.FS

// AuthService описывает контракт аутентификации и управления пользователями.
type AuthService interface {
	Login(ctx context.Context, username, plainPassword string) (security.Session, error)
	Logout(token string)
	ChangeOwnPassword(ctx context.Context, actor security.Session, oldPlainPassword, newPlainPassword string) error
	ChangePassword(ctx context.Context, actor security.Session, targetID uuid.UUID, newPlainPassword string) error
	Authenticate(token string) (security.Session, error)
	CreateUser(ctx context.Context, actor security.Session, username, plainPassword string, role domain.UserRole) (domain.User, error)
	ListUsers(ctx context.Context, actor security.Session) ([]domain.User, error)
	DeleteUser(ctx context.Context, actor security.Session, targetID uuid.UUID) error
}

// ConsumerService описывает контракт управления потребителями и тарифами.
type ConsumerService interface {
	ListTariffs(ctx context.Context, actor security.Session) ([]domain.Tariff, error)
	CreateTariff(ctx context.Context, actor security.Session, t domain.Tariff) (domain.Tariff, error)
	ListConsumers(ctx context.Context, actor security.Session, filter postgres.ConsumerFilter) ([]domain.Consumer, error)
	CreateConsumer(ctx context.Context, actor security.Session, c domain.Consumer) (domain.Consumer, error)
	DeleteConsumer(ctx context.Context, actor security.Session, id uuid.UUID) error
	UpdateAddressByType(ctx context.Context, actor security.Session, consumerType domain.ConsumerType, newAddress string) (int64, error)
	DeleteCompaniesByNames(ctx context.Context, actor security.Session, rawNames []string) (int64, error)
}

// BillingService описывает контракт биллинга, KPI и отчётов.
type BillingService interface {
	DeleteInvoice(ctx context.Context, actor security.Session, id uuid.UUID) error
	GenerateMonthlyInvoices(ctx context.Context, actor security.Session, year int, month time.Month) ([]domain.Invoice, error)
	ListInvoices(ctx context.Context, actor security.Session, limit int) ([]domain.InvoiceView, error)
	LegalAnnualReport(ctx context.Context, actor security.Session, year int) ([]domain.LegalAnnualReportRow, error)
	IndividualExportReport(ctx context.Context, actor security.Session, year int) ([]domain.IndividualExportRow, error)
	WriteIndividualsCSV(ctx context.Context, actor security.Session, year int, w io.Writer) error
	DashboardStats(ctx context.Context, actor security.Session) (domain.DashboardStats, error)
}

// AnomalyService описывает контракт просмотра и смены статуса инцидентов.
type AnomalyService interface {
	List(ctx context.Context, actor security.Session, status domain.AnomalyStatus, limit int) ([]domain.Anomaly, error)
	UpdateStatus(ctx context.Context, actor security.Session, id uuid.UUID, status domain.AnomalyStatus) error
}

// ImportService описывает контракт массовой загрузки CSV / JSONL.
type ImportService interface {
	ImportJSONL(ctx context.Context, actor security.Session, r io.Reader) (service.ImportReport, error)
	ImportCSV(ctx context.Context, actor security.Session, r io.Reader) (service.ImportReport, error)
}

// AnomalyStreamBroker описывает подписку на живую ленту аномалий (SSE).
type AnomalyStreamBroker interface {
	Subscribe() (<-chan domain.Anomaly, func())
}

// Deps объединяет зависимости веб-слоя.
type Deps struct {
	Auth           AuthService
	Sessions       *security.SessionManager
	Consumers      ConsumerService
	Billing        BillingService
	Anomalies      AnomalyService
	Import         ImportService
	SSE            AnomalyStreamBroker
	MaxImportBytes int64
	Logger         *slog.Logger
}

// Server обслуживает HTML-интерфейс и поток SSE.
type Server struct {
	deps      Deps
	templates map[string]*template.Template
	logger    *slog.Logger
}

type pageData struct {
	Title      string
	Active     string
	Session    security.Session
	HasSession bool
	IsAdmin    bool
	Notice     string
	Error      string
	Data       any
}

// NewServer компилирует встроенные HTML-шаблоны и создаёт веб-сервер.
func NewServer(deps Deps) (*Server, error) {
	if deps.Logger == nil {
		deps.Logger = slog.Default()
	}
	if deps.MaxImportBytes <= 0 {
		deps.MaxImportBytes = 10 << 20
	}

	funcMap := template.FuncMap{
		"formatTime": func(t time.Time) string {
			if t.IsZero() {
				return "—"
			}
			return t.UTC().Format("02.01.2006 15:04")
		},
		"formatMonth": func(t time.Time) string {
			if t.IsZero() {
				return "—"
			}
			return t.UTC().Format("01.2006")
		},
		"consumerTypeLabel": func(ct domain.ConsumerType) string {
			if ct == domain.ConsumerLegal {
				return "Юр. лицо"
			}
			return "Физ. лицо"
		},
		"anomalyTypeLabel": func(at domain.AnomalyType) string {
			switch at {
			case domain.AnomalyTrafficSpike:
				return "Всплеск трафика"
			case domain.AnomalyNightLegalActivity:
				return "Ночная активность юр. лица"
			case domain.AnomalyQuotaExceeded:
				return "Превышение квоты"
			default:
				return string(at)
			}
		},
		"statusLabel": func(st domain.AnomalyStatus) string {
			switch st {
			case domain.AnomalyOpen:
				return "Открыт"
			case domain.AnomalyAcknowledged:
				return "В работе"
			case domain.AnomalyResolved:
				return "Закрыт"
			default:
				return string(st)
			}
		},
	}

	pages := []string{
		"login.html",
		"dashboard.html",
		"consumers.html",
		"billing.html",
		"reports.html",
		"anomalies.html",
		"import.html",
		"users.html",
		"profile.html",
	}

	templates := make(map[string]*template.Template, len(pages))
	for _, page := range pages {
		tmpl, err := template.New("layout.html").Funcs(funcMap).ParseFS(
			templatesFS,
			"templates/layout.html",
			"templates/"+page,
		)
		if err != nil {
			return nil, fmt.Errorf("parse template %s: %w", page, err)
		}
		templates[page] = tmpl
	}

	return &Server{
		deps:      deps,
		templates: templates,
		logger:    deps.Logger,
	}, nil
}

// Handler возвращает настроенный HTTP-маршрутизатор веб-панели и SSE.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()

	// Статика (CSS).
	staticSub, err := fs.Sub(staticFS, "static")
	if err == nil {
		mux.Handle("GET /static/", http.StripPrefix("/static/", http.FileServer(http.FS(staticSub))))
	}

	// Публичные маршруты входа.
	mux.HandleFunc("GET /login", s.handleLoginPage)
	mux.HandleFunc("POST /login", s.handleLoginSubmit)

	auth := func(h http.HandlerFunc) http.Handler {
		return s.authMiddleware(false)(h)
	}
	authAPI := func(h http.HandlerFunc) http.Handler {
		return s.authMiddleware(true)(h)
	}
	adminOnly := func(h http.HandlerFunc) http.Handler {
		return s.authMiddleware(false)(security.RequireRole(domain.RoleAdmin)(h))
	}

	// Доступно всем авторизованным (operator и admin).
	mux.Handle("GET /profile", auth(s.handleProfilePage))
	mux.Handle("POST /profile/password", auth(s.handleProfilePasswordChange))
	mux.Handle("POST /logout", auth(s.handleLogout))
	mux.Handle("GET /{$}", auth(s.handleDashboard))
	mux.Handle("GET /consumers", auth(s.handleConsumersPage))
	mux.Handle("GET /billing", auth(s.handleBillingPage))
	mux.Handle("GET /reports", auth(s.handleReportsPage))
	mux.Handle("GET /reports/individuals.csv", auth(s.handleIndividualsCSV))
	mux.Handle("GET /anomalies", auth(s.handleAnomaliesPage))
	mux.Handle("POST /anomalies/{id}/status", auth(s.handleAnomalyStatusUpdate))
	mux.Handle("GET /api/v1/anomalies/stream", authAPI(s.handleAnomaliesSSE))

	// Только для администратора (admin).
	mux.Handle("POST /billing/{id}/confirm", adminOnly(s.handleBillingConfirm))
	mux.Handle("POST /billing/{id}/cancel", adminOnly(s.handleBillingCancel))
	mux.Handle("POST /users/{id}/password", adminOnly(s.handleUserPasswordChange))
	mux.Handle("POST /consumers", adminOnly(s.handleConsumerCreate))
	mux.Handle("POST /consumers/{id}/delete", adminOnly(s.handleConsumerDelete))
	mux.Handle("POST /consumers/addresses", adminOnly(s.handleUpdateAddresses))
	mux.Handle("POST /consumers/delete-companies", adminOnly(s.handleDeleteCompanies))
	mux.Handle("POST /tariffs", adminOnly(s.handleTariffCreate))
	mux.Handle("POST /billing/generate", adminOnly(s.handleBillingGenerate))
	mux.Handle("GET /import", adminOnly(s.handleImportPage))
	mux.Handle("POST /import", adminOnly(s.handleImportSubmit))
	mux.Handle("GET /users", adminOnly(s.handleUsersPage))
	mux.Handle("POST /users", adminOnly(s.handleUserCreate))
	mux.Handle("POST /users/{id}/delete", adminOnly(s.handleUserDelete))

	return mux
}

func (s *Server) authMiddleware(apiMode bool) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			token := security.ReadCookie(r)
			sess, err := s.deps.Auth.Authenticate(token)
			if err != nil {
				if apiMode {
					http.Error(w, http.StatusText(http.StatusUnauthorized), http.StatusUnauthorized)
					return
				}
				http.Redirect(w, r, "/login", http.StatusSeeOther)
				return
			}
			ctx := security.WithSession(r.Context(), sess)
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

func (s *Server) render(w http.ResponseWriter, r *http.Request, page string, status int, data pageData) {
	tmpl, ok := s.templates[page]
	if !ok {
		http.Error(w, "template not found", http.StatusInternalServerError)
		return
	}

	if sess, ok := security.SessionFromContext(r.Context()); ok {
		data.Session = sess
		data.HasSession = true
		data.IsAdmin = sess.Role == domain.RoleAdmin
	}
	if data.Notice == "" {
		data.Notice = r.URL.Query().Get("msg")
	}
	if data.Error == "" {
		data.Error = r.URL.Query().Get("err")
	}

	var buf bytes.Buffer
	if err := tmpl.ExecuteTemplate(&buf, "layout.html", data); err != nil {
		s.logger.Error("render template failed", slog.String("page", page), slog.Any("error", err))
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	if _, err := buf.WriteTo(w); err != nil {
		s.logger.Warn("write rendered page failed", slog.String("page", page), slog.Any("error", err))
	}
}

func redirectWithMsg(w http.ResponseWriter, r *http.Request, path, msg string) {
	http.Redirect(w, r, path+"?msg="+url.QueryEscape(msg), http.StatusSeeOther)
}

func redirectWithErr(w http.ResponseWriter, r *http.Request, path, msg string) {
	http.Redirect(w, r, path+"?err="+url.QueryEscape(msg), http.StatusSeeOther)
}

func humanError(err error) string {
	switch {
	case errors.Is(err, domain.ErrForbidden):
		return "Недостаточно прав для выполнения действия"
	case errors.Is(err, domain.ErrConflict):
		return "Запись уже существует или конфликтует со связанными данными"
	case errors.Is(err, domain.ErrNotFound):
		return "Запись не найдена"
	case errors.Is(err, domain.ErrInvalidInput):
		return "Проверьте корректность введённых данных: " + err.Error()
	default:
		return "Внутренняя ошибка сервера"
	}
}