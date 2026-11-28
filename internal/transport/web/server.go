package web

import (
	"bytes"
	"fmt"
	"html/template"
	"io/fs"
	"log/slog"
	"net/http"
	"time"

	"traffic-coursework/internal/domain"
	"traffic-coursework/internal/security"
	"traffic-coursework/internal/service"
)

var monthNames = [domain.MonthsInYear]string{
	"Янв", "Фев", "Мар", "Апр", "Май", "Июн",
	"Июл", "Авг", "Сен", "Окт", "Ноя", "Дек",
}

// Server инкапсулирует HTTP-обработчики, шаблоны и зависимости сервисного слоя.
type Server struct {
	auth      *service.AuthService
	traffic   *service.TrafficService
	analytics *service.AnalyticsService
	logger    *slog.Logger
	templates map[string]*template.Template
	handler   http.Handler
}

// NewServer создаёт и настраивает HTTP-сервер с маршрутами и цепочкой middleware.
func NewServer(
	auth *service.AuthService,
	traffic *service.TrafficService,
	analytics *service.AnalyticsService,
	logger *slog.Logger,
) (*Server, error) {
	if logger == nil {
		logger = slog.Default()
	}

	tmpls, err := parseTemplates()
	if err != nil {
		return nil, err
	}

	s := &Server{
		auth:      auth,
		traffic:   traffic,
		analytics: analytics,
		logger:    logger,
		templates: tmpls,
	}

	s.handler = s.buildHandler()
	return s, nil
}

// Handler возвращает корневой http.Handler для передачи в http.Server или httptest.
func (s *Server) Handler() http.Handler {
	return s.handler
}

func (s *Server) buildHandler() http.Handler {
	mux := http.NewServeMux()

	// Статические файлы из embed.FS.
	staticFS, err := fs.Sub(contentFS, "static")
	if err == nil {
		mux.Handle("GET /static/", http.StripPrefix("/static/", http.FileServer(http.FS(staticFS))))
	}

	// Публичные маршруты аутентификации.
	mux.HandleFunc("GET /login", s.handleLoginPage)
	mux.HandleFunc("POST /login", s.handleLoginSubmit)
	mux.HandleFunc("GET /register", s.handleRegisterPage)
	mux.HandleFunc("POST /register", s.handleRegisterSubmit)

	// Защищённые маршруты (требуют валидную сессию).
	protect := func(h http.HandlerFunc) http.Handler {
		return s.AuthMiddleware(h)
	}

	mux.Handle("POST /logout", protect(s.handleLogout))
	mux.Handle("GET /profile", protect(s.handleProfilePage))
	mux.Handle("POST /profile/password", protect(s.handleChangePassword))

	mux.Handle("GET /{$}", protect(s.handleDashboard))
	mux.Handle("GET /api/stats", protect(s.handleStatsAPI))

	// Операции 1, 2, 6, 7, 8 над файлом «Трафик».
	mux.Handle("GET /traffic", protect(s.handleTrafficList))
	mux.Handle("POST /traffic/init", protect(s.handleTrafficInit))
	mux.Handle("POST /traffic/add", protect(s.handleTrafficAdd))
	mux.Handle("GET /traffic/edit/{id}", protect(s.handleTrafficEditPage))
	mux.Handle("POST /traffic/edit/{id}", protect(s.handleTrafficEditSubmit))
	mux.Handle("POST /traffic/delete/{id}", protect(s.handleTrafficDeleteOne))
	mux.Handle("POST /traffic/delete-companies", protect(s.handleDeleteCompanies))
	mux.Handle("POST /traffic/delete-individuals", protect(s.handleDeleteIndividuals))
	mux.Handle("POST /traffic/update-addresses", protect(s.handleUpdateAddresses))

	// Операции 3, 4, 5 — аналитика и отчёты.
	mux.Handle("GET /reports/legal", protect(s.handleLegalReport))
	mux.Handle("GET /reports/individuals", protect(s.handleIndividualsReport))

	// Цепочка глобальных middleware: Recover -> Logging -> Timeout -> Mux.
	var h http.Handler = mux
	h = s.TimeoutMiddleware(15 * time.Second)(h)
	h = s.LoggingMiddleware(h)
	h = s.RecoverMiddleware(h)
	return h
}

func parseTemplates() (map[string]*template.Template, error) {
	pages := []string{
		"login.html",
		"register.html",
		"dashboard.html",
		"profile.html",
		"traffic.html",
		"traffic_edit.html",
		"report_legal.html",
		"report_individuals.html",
	}

	funcs := template.FuncMap{
		"formatGB": func(v float64) string {
			return fmt.Sprintf("%.2f", v)
		},
		"monthName": func(m time.Month) string {
			idx := int(m) - 1
			if idx >= 0 && idx < len(monthNames) {
				return monthNames[idx]
			}
			return m.String()
		},
		"add1": func(i int) int {
			return i + 1
		},
	}

	result := make(map[string]*template.Template, len(pages))
	for _, page := range pages {
		tmpl, err := template.New("layout.html").Funcs(funcs).ParseFS(
			contentFS,
			"templates/layout.html",
			"templates/"+page,
		)
		if err != nil {
			return nil, fmt.Errorf("parse template %s: %w", page, err)
		}
		result[page] = tmpl
	}

	return result, nil
}

type pageData struct {
	Title      string
	ActiveMenu string
	User       *security.Session
	Error      string
	Success    string
	Data       any
}

func (s *Server) render(w http.ResponseWriter, r *http.Request, page string, status int, data pageData) {
	tmpl, ok := s.templates[page]
	if !ok {
		http.Error(w, "template not found", http.StatusInternalServerError)
		return
	}

	if sess, hasSess := SessionFromContext(r.Context()); hasSess {
		data.User = &sess
	}

	var buf bytes.Buffer
	if err := tmpl.ExecuteTemplate(&buf, "layout", data); err != nil {
		s.logger.Error("render template failed", "page", page, "error", err)
		http.Error(w, "Ошибка отрисовки страницы", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	_, _ = buf.WriteTo(w)
}
