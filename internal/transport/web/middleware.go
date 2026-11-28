package web

import (
	"context"
	"net/http"
	"runtime/debug"
	"time"

	"traffic-coursework/internal/security"
)

const sessionCookieName = "traffic_session"

type sessionContextKey struct{}

// SessionFromContext извлекает активную сессию пользователя из контекста запроса.
func SessionFromContext(ctx context.Context) (security.Session, bool) {
	sess, ok := ctx.Value(sessionContextKey{}).(security.Session)
	return sess, ok
}

type statusRecorder struct {
	http.ResponseWriter
	status int
}

// WriteHeader сохраняет HTTP-статус ответа и передаёт вызов вложенному ResponseWriter.
func (r *statusRecorder) WriteHeader(code int) {
	r.status = code
	r.ResponseWriter.WriteHeader(code)
}

// RecoverMiddleware перехватывает паники в хендлерах и возвращает HTTP 500 без падения сервера.
func (s *Server) RecoverMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if rec := recover(); rec != nil {
				s.logger.Error("http handler panic recovered",
					"panic", rec,
					"path", r.URL.Path,
					"stack", string(debug.Stack()),
				)
				http.Error(w, "Внутренняя ошибка сервера (500)", http.StatusInternalServerError)
			}
		}()
		next.ServeHTTP(w, r)
	})
}

// LoggingMiddleware логирует каждый HTTP-запрос с методом, путём, статусом и длительностью.
func (s *Server) LoggingMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}

		next.ServeHTTP(rec, r)

		s.logger.Info("http request",
			"method", r.Method,
			"path", r.URL.Path,
			"status", rec.status,
			"duration", time.Since(start),
		)
	})
}

// TimeoutMiddleware ограничивает время выполнения каждого запроса через context.WithTimeout.
func (s *Server) TimeoutMiddleware(timeout time.Duration) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ctx, cancel := context.WithTimeout(r.Context(), timeout)
			defer cancel()
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

// AuthMiddleware проверяет наличие валидной сессии в cookie; при отсутствии перенаправляет на /login.
func (s *Server) AuthMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cookie, err := r.Cookie(sessionCookieName)
		if err != nil || cookie.Value == "" {
			http.Redirect(w, r, "/login", http.StatusSeeOther)
			return
		}

		sess, err := s.auth.Authenticate(cookie.Value)
		if err != nil {
			http.Redirect(w, r, "/login", http.StatusSeeOther)
			return
		}

		ctx := context.WithValue(r.Context(), sessionContextKey{}, sess)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}
