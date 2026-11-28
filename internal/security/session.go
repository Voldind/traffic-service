package security

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"sync"
	"time"

	"traffic-coursework/internal/domain"
)

const (
	defaultSessionTTL = 24 * time.Hour
	tokenByteLength   = 32
)

// Session описывает активную пользовательскую сессию.
type Session struct {
	Token     string
	UserID    string
	Username  string
	Role      domain.Role
	ExpiresAt time.Time
}

// IsExpired возвращает true, если срок действия сессии истёк на момент now.
func (s Session) IsExpired(now time.Time) bool {
	return !now.Before(s.ExpiresAt)
}

// SessionManager управляет активными сессиями пользователей в памяти.
type SessionManager struct {
	mu       sync.RWMutex
	sessions map[string]Session
	ttl      time.Duration
}

// NewSessionManager создаёт новый потокобезопасный менеджер сессий с заданным TTL.
func NewSessionManager(ttl time.Duration) *SessionManager {
	if ttl <= 0 {
		ttl = defaultSessionTTL
	}
	return &SessionManager{
		sessions: make(map[string]Session),
		ttl:      ttl,
	}
}

// Create генерирует новый криптостойкий токен и сохраняет сессию пользователя.
func (m *SessionManager) Create(userID, username string, role domain.Role) (Session, error) {
	token, err := generateToken()
	if err != nil {
		return Session{}, err
	}

	sess := Session{
		Token:     token,
		UserID:    userID,
		Username:  username,
		Role:      role,
		ExpiresAt: time.Now().UTC().Add(m.ttl),
	}

	m.mu.Lock()
	m.sessions[token] = sess
	m.mu.Unlock()

	return sess, nil
}

// Get возвращает активную сессию по токену.
// Если сессия не найдена или её TTL истёк, возвращает false и удаляет просроченную запись.
func (m *SessionManager) Get(token string) (Session, bool) {
	if token == "" {
		return Session{}, false
	}

	now := time.Now().UTC()

	m.mu.RLock()
	sess, ok := m.sessions[token]
	m.mu.RUnlock()

	if !ok {
		return Session{}, false
	}

	if sess.IsExpired(now) {
		m.mu.Lock()
		if current, exists := m.sessions[token]; exists && current.IsExpired(now) {
			delete(m.sessions, token)
		}
		m.mu.Unlock()
		return Session{}, false
	}

	return sess, true
}

// Delete удаляет сессию по токену (выход из системы / logout).
func (m *SessionManager) Delete(token string) {
	m.mu.Lock()
	delete(m.sessions, token)
	m.mu.Unlock()
}

// Cleanup удаляет все просроченные сессии и возвращает количество удалённых записей.
func (m *SessionManager) Cleanup() int {
	now := time.Now().UTC()
	removed := 0

	m.mu.Lock()
	defer m.mu.Unlock()

	for token, sess := range m.sessions {
		if sess.IsExpired(now) {
			delete(m.sessions, token)
			removed++
		}
	}

	return removed
}

func generateToken() (string, error) {
	buf := make([]byte, tokenByteLength)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("generate session token: %w", err)
	}
	return hex.EncodeToString(buf), nil
}
