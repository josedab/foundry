// Package ratelimit provides per-provider rate limiting and circuit breaking
// to prevent workflows from exhausting LLM provider quotas and causing cascade failures.
package ratelimit

import (
	"context"
	"fmt"
	"log/slog"
	"sync"
	"time"
)

// ProviderConfig defines rate limits and circuit breaker settings for a provider.
type ProviderConfig struct {
	// RequestsPerMinute is the max requests per minute (token bucket refill rate).
	RequestsPerMinute int `json:"requests_per_minute"`
	// TokensPerMinute is the max tokens per minute (0 = unlimited).
	TokensPerMinute int `json:"tokens_per_minute"`
	// BurstSize allows short bursts above the sustained rate.
	BurstSize int `json:"burst_size"`
	// Circuit breaker
	FailureThreshold int           `json:"failure_threshold"` // failures before opening circuit
	ResetTimeout     time.Duration `json:"reset_timeout"`     // time before half-open
}

// CircuitState represents the circuit breaker state.
type CircuitState string

const (
	CircuitClosed   CircuitState = "closed"
	CircuitOpen     CircuitState = "open"
	CircuitHalfOpen CircuitState = "half_open"
)

// ProviderStatus reports the current status of a provider.
type ProviderStatus struct {
	Provider         string       `json:"provider"`
	CircuitState     CircuitState `json:"circuit_state"`
	AvailableTokens  float64      `json:"available_tokens"`
	RequestsInWindow int          `json:"requests_in_window"`
	ConsecutiveFails int          `json:"consecutive_fails"`
	LastFailure      time.Time    `json:"last_failure,omitempty"`
	LastSuccess      time.Time    `json:"last_success,omitempty"`
}

type providerState struct {
	mu sync.Mutex

	// Token bucket
	tokens     float64
	maxTokens  float64
	refillRate float64 // tokens per second
	lastRefill time.Time

	// Request window counter
	windowStart   time.Time
	windowCount   int
	maxPerMinute  int

	// Circuit breaker
	circuitState     CircuitState
	consecutiveFails int
	failureThreshold int
	resetTimeout     time.Duration
	lastFailure      time.Time
	lastSuccess      time.Time
	openedAt         time.Time
}

// Default values for rate limiter configuration.
const (
	defaultBurstDivisor      = 6
	defaultFailureThreshold  = 5
	defaultResetTimeout      = 30 * time.Second
)

func newProviderState(cfg ProviderConfig) *providerState {
	burst := cfg.BurstSize
	if burst <= 0 {
		burst = cfg.RequestsPerMinute / defaultBurstDivisor // ~10-second burst
		if burst < 1 {
			burst = 1
		}
	}
	failThreshold := cfg.FailureThreshold
	if failThreshold <= 0 {
		failThreshold = defaultFailureThreshold
	}
	resetTimeout := cfg.ResetTimeout
	if resetTimeout <= 0 {
		resetTimeout = defaultResetTimeout
	}

	return &providerState{
		tokens:           float64(burst),
		maxTokens:        float64(burst),
		refillRate:       float64(cfg.RequestsPerMinute) / 60.0,
		lastRefill:       time.Now(),
		windowStart:      time.Now(),
		maxPerMinute:     cfg.RequestsPerMinute,
		circuitState:     CircuitClosed,
		failureThreshold: failThreshold,
		resetTimeout:     resetTimeout,
	}
}

func (ps *providerState) refill() {
	now := time.Now()
	elapsed := now.Sub(ps.lastRefill).Seconds()
	ps.tokens += elapsed * ps.refillRate
	if ps.tokens > ps.maxTokens {
		ps.tokens = ps.maxTokens
	}
	ps.lastRefill = now

	// Reset window if a minute has passed
	if now.Sub(ps.windowStart) > time.Minute {
		ps.windowStart = now
		ps.windowCount = 0
	}
}

// Limiter manages rate limiting and circuit breaking for multiple providers.
type Limiter struct {
	mu        sync.RWMutex
	providers map[string]*providerState
	logger    *slog.Logger
}

// NewLimiter creates a new rate limiter.
func NewLimiter(logger *slog.Logger) *Limiter {
	return &Limiter{
		providers: make(map[string]*providerState),
		logger:    logger,
	}
}

// Configure sets rate limits for a provider.
func (l *Limiter) Configure(provider string, cfg ProviderConfig) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.providers[provider] = newProviderState(cfg)
	l.logger.Info("rate limiter configured",
		slog.String("provider", provider),
		slog.Int("rpm", cfg.RequestsPerMinute))
}

// Allow checks if a request to the provider is allowed.
// Returns nil if allowed, error if rate limited or circuit is open.
func (l *Limiter) Allow(ctx context.Context, provider string) error {
	l.mu.RLock()
	ps, ok := l.providers[provider]
	l.mu.RUnlock()

	if !ok {
		return nil // No config = no limits
	}

	ps.mu.Lock()
	defer ps.mu.Unlock()

	// Check circuit breaker
	switch ps.circuitState {
	case CircuitOpen:
		if time.Since(ps.openedAt) > ps.resetTimeout {
			ps.circuitState = CircuitHalfOpen
			l.logger.Info("circuit half-open, allowing probe",
				slog.String("provider", provider))
		} else {
			return fmt.Errorf("circuit breaker open for provider %s (consecutive failures: %d)", provider, ps.consecutiveFails)
		}
	case CircuitHalfOpen:
		// Allow one request through as a probe
	}

	// Check token bucket
	ps.refill()
	if ps.tokens < 1 {
		return fmt.Errorf("rate limit exceeded for provider %s (max %d RPM)", provider, ps.maxPerMinute)
	}

	// Check window counter
	if ps.windowCount >= ps.maxPerMinute {
		return fmt.Errorf("rate limit exceeded for provider %s (window: %d/%d)", provider, ps.windowCount, ps.maxPerMinute)
	}

	ps.tokens--
	ps.windowCount++
	return nil
}

// RecordSuccess records a successful request to the provider.
func (l *Limiter) RecordSuccess(provider string) {
	l.mu.RLock()
	ps, ok := l.providers[provider]
	l.mu.RUnlock()

	if !ok {
		return
	}

	ps.mu.Lock()
	defer ps.mu.Unlock()

	ps.consecutiveFails = 0
	ps.lastSuccess = time.Now()

	if ps.circuitState == CircuitHalfOpen {
		ps.circuitState = CircuitClosed
		l.logger.Info("circuit closed after successful probe",
			slog.String("provider", provider))
	}
}

// RecordFailure records a failed request to the provider.
func (l *Limiter) RecordFailure(provider string) {
	l.mu.RLock()
	ps, ok := l.providers[provider]
	l.mu.RUnlock()

	if !ok {
		return
	}

	ps.mu.Lock()
	defer ps.mu.Unlock()

	ps.consecutiveFails++
	ps.lastFailure = time.Now()

	if ps.circuitState == CircuitHalfOpen {
		ps.circuitState = CircuitOpen
		ps.openedAt = time.Now()
		l.logger.Warn("circuit re-opened after failed probe",
			slog.String("provider", provider))
		return
	}

	if ps.consecutiveFails >= ps.failureThreshold && ps.circuitState == CircuitClosed {
		ps.circuitState = CircuitOpen
		ps.openedAt = time.Now()
		l.logger.Warn("circuit opened",
			slog.String("provider", provider),
			slog.Int("consecutive_failures", ps.consecutiveFails))
	}
}

// Status returns the current status of a provider.
func (l *Limiter) Status(provider string) (*ProviderStatus, error) {
	l.mu.RLock()
	ps, ok := l.providers[provider]
	l.mu.RUnlock()

	if !ok {
		return nil, fmt.Errorf("provider %s not configured", provider)
	}

	ps.mu.Lock()
	defer ps.mu.Unlock()
	ps.refill()

	return &ProviderStatus{
		Provider:         provider,
		CircuitState:     ps.circuitState,
		AvailableTokens:  ps.tokens,
		RequestsInWindow: ps.windowCount,
		ConsecutiveFails: ps.consecutiveFails,
		LastFailure:      ps.lastFailure,
		LastSuccess:      ps.lastSuccess,
	}, nil
}

// AllStatuses returns status for all configured providers.
func (l *Limiter) AllStatuses() []ProviderStatus {
	l.mu.RLock()
	defer l.mu.RUnlock()

	result := make([]ProviderStatus, 0, len(l.providers))
	for name, ps := range l.providers {
		ps.mu.Lock()
		ps.refill()
		result = append(result, ProviderStatus{
			Provider:         name,
			CircuitState:     ps.circuitState,
			AvailableTokens:  ps.tokens,
			RequestsInWindow: ps.windowCount,
			ConsecutiveFails: ps.consecutiveFails,
			LastFailure:      ps.lastFailure,
			LastSuccess:      ps.lastSuccess,
		})
		ps.mu.Unlock()
	}
	return result
}

// Reset resets the rate limiter and circuit breaker for a provider.
func (l *Limiter) Reset(provider string) error {
	l.mu.RLock()
	ps, ok := l.providers[provider]
	l.mu.RUnlock()

	if !ok {
		return fmt.Errorf("provider %s not configured", provider)
	}

	ps.mu.Lock()
	defer ps.mu.Unlock()

	ps.tokens = ps.maxTokens
	ps.windowCount = 0
	ps.windowStart = time.Now()
	ps.consecutiveFails = 0
	ps.circuitState = CircuitClosed
	return nil
}
