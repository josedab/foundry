package identity

import (
	"crypto/subtle"
	"fmt"
	"time"

	"github.com/google/uuid"
)

// Session represents an authenticated user session.
type Session struct {
	ID           string    `json:"id"`
	UserID       string    `json:"user_id"`
	Token        string    `json:"-"`
	ExpiresAt    time.Time `json:"expires_at"`
	CreatedAt    time.Time `json:"created_at"`
	LastActiveAt time.Time `json:"last_active_at"`
	IPAddress    string    `json:"ip_address,omitempty"`
	UserAgent    string    `json:"user_agent,omitempty"`
}

// CreateSession creates a new authenticated session.
func (m *Manager) CreateSession(userID, ipAddress, userAgent string) (*Session, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	user, ok := m.users[userID]
	if !ok {
		return nil, fmt.Errorf("user %q not found", userID)
	}

	now := time.Now().UTC()
	user.LastLoginAt = &now

	session := &Session{
		ID:           uuid.New().String(),
		UserID:       userID,
		Token:        generateToken(),
		ExpiresAt:    now.Add(m.sessionTTL),
		CreatedAt:    now,
		LastActiveAt: now,
		IPAddress:    ipAddress,
		UserAgent:    userAgent,
	}

	m.sessions[session.ID] = session
	return session, nil
}

// ValidateSession checks if a session token is valid and returns the user.
func (m *Manager) ValidateSession(token string) (*User, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	for _, session := range m.sessions {
		if subtle.ConstantTimeCompare([]byte(session.Token), []byte(token)) == 1 {
			if time.Now().After(session.ExpiresAt) {
				return nil, fmt.Errorf("session expired")
			}
			user, ok := m.users[session.UserID]
			if !ok || !user.Active {
				return nil, fmt.Errorf("user not found or inactive")
			}
			session.LastActiveAt = time.Now().UTC()
			return user, nil
		}
	}
	return nil, fmt.Errorf("invalid session token")
}

// RevokeSession invalidates a session.
func (m *Manager) RevokeSession(sessionID string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.sessions, sessionID)
}

// CleanupExpiredSessions removes expired sessions.
func (m *Manager) CleanupExpiredSessions() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	now := time.Now()
	deleted := 0
	for id, session := range m.sessions {
		if now.After(session.ExpiresAt) {
			delete(m.sessions, id)
			deleted++
		}
	}
	return deleted
}
