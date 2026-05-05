package playground

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net/http"
	"sync"
	"time"
)

// AuthConfig configures playground authentication and usage limits.
type AuthConfig struct {
	Enabled            bool          `json:"enabled"`
	FreeCreditsUSD     float64       `json:"free_credits_usd"`
	MaxSessionsPerUser int           `json:"max_sessions_per_user"`
	SessionTimeout     time.Duration `json:"session_timeout"`
	RateLimitPerMinute int           `json:"rate_limit_per_minute"`
}

// DefaultAuthConfig returns sensible defaults for hosted playground auth.
func DefaultAuthConfig() AuthConfig {
	return AuthConfig{
		Enabled:            false,
		FreeCreditsUSD:     5.0,
		MaxSessionsPerUser: 10,
		SessionTimeout:     30 * time.Minute,
		RateLimitPerMinute: 30,
	}
}

// UserSession represents an authenticated playground user session.
type UserSession struct {
	ID            string    `json:"id"`
	UserID        string    `json:"user_id"`
	Email         string    `json:"email,omitempty"`
	APIToken      string    `json:"api_token"`
	CreditsUsed   float64   `json:"credits_used"`
	CreditLimit   float64   `json:"credit_limit"`
	ExecutionCount int      `json:"execution_count"`
	CreatedAt     time.Time `json:"created_at"`
	ExpiresAt     time.Time `json:"expires_at"`
	LastActiveAt  time.Time `json:"last_active_at"`
}

// HasCredits returns true if the user has remaining free credits.
func (s *UserSession) HasCredits() bool {
	return s.CreditsUsed < s.CreditLimit
}

// RemainingCredits returns the amount of credits remaining.
func (s *UserSession) RemainingCredits() float64 {
	remaining := s.CreditLimit - s.CreditsUsed
	if remaining < 0 {
		return 0
	}
	return remaining
}

// IsExpired checks if the session has expired.
func (s *UserSession) IsExpired() bool {
	return time.Now().After(s.ExpiresAt)
}

// UsageStats tracks usage statistics for the hosted playground.
type UsageStats struct {
	TotalSessions      int     `json:"total_sessions"`
	ActiveSessions     int     `json:"active_sessions"`
	TotalExecutions    int     `json:"total_executions"`
	TotalCreditsUsed   float64 `json:"total_credits_used"`
	AvgCreditsPerUser  float64 `json:"avg_credits_per_user"`
}

// SessionManager manages user sessions for the hosted playground.
type AuthSessionManager struct {
	mu       sync.RWMutex
	sessions map[string]*UserSession // token -> session
	byUser   map[string][]string     // userID -> session IDs
	config   AuthConfig
}

// NewAuthSessionManager creates a new session manager.
func NewAuthSessionManager(config AuthConfig) *AuthSessionManager {
	return &AuthSessionManager{
		sessions: make(map[string]*UserSession),
		byUser:   make(map[string][]string),
		config:   config,
	}
}

// CreateSession creates a new authenticated session.
func (m *AuthSessionManager) CreateSession(userID, email string) (*UserSession, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	// Check per-user session limit
	if existing, ok := m.byUser[userID]; ok {
		activeCount := 0
		for _, sid := range existing {
			if s, ok := m.sessions[sid]; ok && !s.IsExpired() {
				activeCount++
			}
		}
		if activeCount >= m.config.MaxSessionsPerUser {
			return nil, fmt.Errorf("maximum sessions (%d) reached for user", m.config.MaxSessionsPerUser)
		}
	}

	token, err := generateToken(32)
	if err != nil {
		return nil, fmt.Errorf("generating session token: %w", err)
	}

	now := time.Now().UTC()
	session := &UserSession{
		ID:           token[:16],
		UserID:       userID,
		Email:        email,
		APIToken:     token,
		CreditLimit:  m.config.FreeCreditsUSD,
		CreatedAt:    now,
		ExpiresAt:    now.Add(m.config.SessionTimeout),
		LastActiveAt: now,
	}

	m.sessions[token] = session
	m.byUser[userID] = append(m.byUser[userID], token)

	return session, nil
}

// ValidateToken validates a session token and returns the session.
func (m *AuthSessionManager) ValidateToken(token string) (*UserSession, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	session, ok := m.sessions[token]
	if !ok {
		return nil, fmt.Errorf("invalid session token")
	}
	if session.IsExpired() {
		return nil, fmt.Errorf("session expired")
	}
	return session, nil
}

// RecordUsage records credit usage for a session.
func (m *AuthSessionManager) RecordUsage(token string, costUSD float64) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	session, ok := m.sessions[token]
	if !ok {
		return fmt.Errorf("invalid session token")
	}
	if session.CreditsUsed+costUSD > session.CreditLimit {
		return fmt.Errorf("insufficient credits: %.4f remaining", session.RemainingCredits())
	}

	session.CreditsUsed += costUSD
	session.ExecutionCount++
	session.LastActiveAt = time.Now().UTC()
	return nil
}

// GetUsageStats returns aggregate usage statistics.
func (m *AuthSessionManager) GetUsageStats() UsageStats {
	m.mu.RLock()
	defer m.mu.RUnlock()

	stats := UsageStats{TotalSessions: len(m.sessions)}
	now := time.Now()
	users := make(map[string]bool)

	for _, s := range m.sessions {
		if !s.IsExpired() && now.Sub(s.LastActiveAt) < 15*time.Minute {
			stats.ActiveSessions++
		}
		stats.TotalExecutions += s.ExecutionCount
		stats.TotalCreditsUsed += s.CreditsUsed
		users[s.UserID] = true
	}

	if len(users) > 0 {
		stats.AvgCreditsPerUser = stats.TotalCreditsUsed / float64(len(users))
	}
	return stats
}

// CleanupExpired removes expired sessions.
func (m *AuthSessionManager) CleanupExpired() int {
	m.mu.Lock()
	defer m.mu.Unlock()

	removed := 0
	for token, session := range m.sessions {
		if session.IsExpired() {
			delete(m.sessions, token)
			removed++
		}
	}
	return removed
}

// RateLimiter implements simple per-IP rate limiting for the playground.
type PlaygroundRateLimiter struct {
	mu       sync.Mutex
	requests map[string][]time.Time
	limit    int
	window   time.Duration
}

// NewPlaygroundRateLimiter creates a new rate limiter.
func NewPlaygroundRateLimiter(limitPerMinute int) *PlaygroundRateLimiter {
	return &PlaygroundRateLimiter{
		requests: make(map[string][]time.Time),
		limit:    limitPerMinute,
		window:   time.Minute,
	}
}

// Allow checks if a request from the given IP is allowed.
func (rl *PlaygroundRateLimiter) Allow(ip string) bool {
	rl.mu.Lock()
	defer rl.mu.Unlock()

	now := time.Now()
	cutoff := now.Add(-rl.window)

	// Filter old requests
	var recent []time.Time
	for _, t := range rl.requests[ip] {
		if t.After(cutoff) {
			recent = append(recent, t)
		}
	}

	if len(recent) >= rl.limit {
		rl.requests[ip] = recent
		return false
	}

	rl.requests[ip] = append(recent, now)
	return true
}

// RateLimitMiddleware returns HTTP middleware that enforces rate limits.
func (rl *PlaygroundRateLimiter) RateLimitMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ip := r.RemoteAddr
		if forwarded := r.Header.Get("X-Forwarded-For"); forwarded != "" {
			ip = forwarded
		}

		if !rl.Allow(ip) {
			http.Error(w, "rate limit exceeded", http.StatusTooManyRequests)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// MonacoEditorConfig provides configuration hints for a Monaco-based YAML editor.
type MonacoEditorConfig struct {
	Language           string   `json:"language"`
	Theme              string   `json:"theme"`
	AutocompleteFields []string `json:"autocomplete_fields"`
	ValidationSchema   string   `json:"validation_schema"`
	LivePreview        bool     `json:"live_preview"`
}

// DefaultMonacoConfig returns the default Monaco editor configuration.
func DefaultMonacoConfig() MonacoEditorConfig {
	return MonacoEditorConfig{
		Language: "yaml",
		Theme:    "vs-dark",
		AutocompleteFields: []string{
			"name", "version", "description", "cost_budget",
			"steps", "id", "type", "handler", "dependencies",
			"config", "cost_model", "retry_policy", "timeout",
			"guardrails", "routing", "imports", "cache",
			"estimated_cost_usd", "max_cost_usd",
			"max_attempts", "initial_interval", "max_interval", "backoff_factor",
			"inference", "io", "cpu", "human_approval", "eval", "memory",
		},
		LivePreview: true,
	}
}

// SandboxResourceLimits defines resource constraints for sandbox execution.
type SandboxResourceLimits struct {
	MaxMemoryMB       int           `json:"max_memory_mb"`
	MaxCPUPercent     int           `json:"max_cpu_percent"`
	MaxExecutionTime  time.Duration `json:"max_execution_time"`
	MaxSteps          int           `json:"max_steps"`
	MaxCostBudget     float64       `json:"max_cost_budget"`
	MaxOutputSizeKB   int           `json:"max_output_size_kb"`
	AllowedProviders  []string      `json:"allowed_providers"`
}

// DefaultResourceLimits returns safe defaults for sandbox execution.
func DefaultResourceLimits() SandboxResourceLimits {
	return SandboxResourceLimits{
		MaxMemoryMB:      256,
		MaxCPUPercent:    50,
		MaxExecutionTime: 30 * time.Second,
		MaxSteps:         20,
		MaxCostBudget:    1.0,
		MaxOutputSizeKB:  512,
		AllowedProviders: []string{"openai", "anthropic", "google"},
	}
}

// ValidateResourceLimits checks if an execution would violate resource limits.
func (l *SandboxResourceLimits) ValidateExecution(stepCount int, costBudget float64) error {
	if stepCount > l.MaxSteps {
		return fmt.Errorf("workflow has %d steps, maximum is %d", stepCount, l.MaxSteps)
	}
	if costBudget > l.MaxCostBudget {
		return fmt.Errorf("cost budget $%.2f exceeds maximum $%.2f", costBudget, l.MaxCostBudget)
	}
	return nil
}

func generateToken(length int) (string, error) {
	b := make([]byte, length)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}
