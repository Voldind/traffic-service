package security

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net/http"
	"sync"
	"time"

	"github.com/google/uuid"

	"traffic-service/internal/domain"
)

const (
	// SessionCookieName — имя HTTP-куки для сессии веб-панели.
	SessionCookieName = "traffic_session"
	sessionTokenBytes = 32
)

// Session хранит данные активной сессии пользователя.
type Session struct {
	Token     string
	UserID    uuid.UUID
	Username  string
	Role      domain.UserRole
	ExpiresAt time.Time
}

// SessionManager управляет серверными сессиями в памяти с защитой от гонок данных.
type SessionManager struct {
	mu           sync.RWMutex
	sessions     map[string]Session
	ttl          time.Duration
	secureCookie bool
	now          func() time.Time
}

// NewSessionManager создаёт менеджер сессий с заданным временем жизни.
func NewSessionManager(ttl time.Duration, secureCookie bool) *SessionManager {
	return &SessionManager{
		sessions:     make(map[string]Session),
		ttl:          ttl,
		secureCookie: secureCookie,
		now:          time.Now,
	}
}

// Create выпускает новый криптостойкий токен и регистрирует сессию пользователя.
func (m *SessionManager) Create(u domain.User) (Session, error) {
	buf := make([]byte, sessionTokenBytes)
	if _, err := rand.Read(buf); err != nil {
		return Session{}, fmt.Errorf("generate session token: %w", err)
	}

	sess := Session{
		Token:     hex.EncodeToString(buf),
		UserID:    u.ID,
		Username:  u.Username,
		Role:      u.Role,
		ExpiresAt: m.now().Add(m.ttl),
	}

	m.mu.Lock()
	m.sessions[sess.Token] = sess
	m.mu.Unlock()

	return sess, nil
}

// Get возвращает активную сессию по токену или domain.ErrUnauthorized, если она не найдена или истекла.
func (m *SessionManager) Get(token string) (Session, error) {
	if token == "" {
		return Session{}, domain.ErrUnauthorized
	}

	m.mu.RLock()
	sess, ok := m.sessions[token]
	m.mu.RUnlock()

	if !ok {
		return Session{}, domain.ErrUnauthorized
	}

	if !m.now().Before(sess.ExpiresAt) {
		m.Delete(token)
		return Session{}, domain.ErrUnauthorized
	}

	return sess, nil
}

// Delete завершает конкретную сессию (logout).
func (m *SessionManager) Delete(token string) {
	if token == "" {
		return
	}
	m.mu.Lock()
	delete(m.sessions, token)
	m.mu.Unlock()
}

// DeleteByUserID отзывает все активные сессии пользователя (например, при удалении или смене пароля).
func (m *SessionManager) DeleteByUserID(userID uuid.UUID) {
	m.mu.Lock()
	for token, sess := range m.sessions {
		if sess.UserID == userID {
			delete(m.sessions, token)
		}
	}
	m.mu.Unlock()
}

// SetCookie записывает HttpOnly, SameSite=Lax куку с токеном сессии.
func (m *SessionManager) SetCookie(w http.ResponseWriter, sess Session) {
	http.SetCookie(w, &http.Cookie{
		Name:     SessionCookieName,
		Value:    sess.Token,
		Path:     "/",
		Expires:  sess.ExpiresAt,
		MaxAge:   int(m.ttl.Seconds()),
		HttpOnly: true,
		Secure:   m.secureCookie,
		SameSite: http.SameSiteLaxMode,
	})
}

// ClearCookie удаляет сессионную куку в браузере.
func (m *SessionManager) ClearCookie(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name:     SessionCookieName,
		Value:    "",
		Path:     "/",
		Expires:  time.Unix(0, 0),
		MaxAge:   -1,
		HttpOnly: true,
		Secure:   m.secureCookie,
		SameSite: http.SameSiteLaxMode,
	})
}

// ReadCookie извлекает токен сессии из входящего HTTP-запроса.
func ReadCookie(r *http.Request) string {
	c, err := r.Cookie(SessionCookieName)
	if err != nil {
		return ""
	}
	return c.Value
}
