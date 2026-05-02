// Package chaos provides fault injection for testing workflow resilience.
// It simulates LLM timeouts, error responses, artificial latency, and worker failures.
// Requires explicit --chaos flag to prevent accidental production use.
package chaos

import (
	"context"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"sync"
	"time"
)

// FaultType defines the type of fault to inject.
type FaultType string

const (
	FaultTimeout     FaultType = "timeout"
	FaultError       FaultType = "error"
	FaultLatency     FaultType = "latency"
	FaultKillWorker  FaultType = "kill_worker"
	FaultCorruptData FaultType = "corrupt_data"
	FaultRateLimit   FaultType = "rate_limit"
)

// FaultRule defines when and how to inject a fault.
type FaultRule struct {
	Type        FaultType `yaml:"type" json:"type"`
	Probability float64   `yaml:"probability" json:"probability"` // 0.0-1.0
	StepFilter  string    `yaml:"step_filter,omitempty" json:"step_filter,omitempty"`
	HandlerFilter string  `yaml:"handler_filter,omitempty" json:"handler_filter,omitempty"`
	Delay       string    `yaml:"delay,omitempty" json:"delay,omitempty"` // for latency faults
	ErrorMessage string   `yaml:"error_message,omitempty" json:"error_message,omitempty"`
	Duration    string    `yaml:"duration,omitempty" json:"duration,omitempty"` // for timeout faults
}

// ChaosProfile defines a set of fault injection rules.
type ChaosProfile struct {
	Name        string      `yaml:"name" json:"name"`
	Description string      `yaml:"description,omitempty" json:"description,omitempty"`
	Enabled     bool        `yaml:"enabled" json:"enabled"`
	Rules       []FaultRule `yaml:"rules" json:"rules"`
}

// FaultEvent records an injected fault.
type FaultEvent struct {
	ID          string    `json:"id"`
	FaultType   FaultType `json:"fault_type"`
	StepID      string    `json:"step_id"`
	ExecutionID string    `json:"execution_id"`
	Message     string    `json:"message"`
	Timestamp   time.Time `json:"timestamp"`
}

// ResilienceReport summarizes fault injection results.
type ResilienceReport struct {
	Profile         string  `json:"profile"`
	TotalFaults     int     `json:"total_faults"`
	FaultsByType    map[FaultType]int `json:"faults_by_type"`
	RetrySuccessRate float64 `json:"retry_success_rate"`
	TotalRetries    int     `json:"total_retries"`
	SuccessfulRetries int   `json:"successful_retries"`
	MTTR            float64 `json:"mttr_seconds"` // Mean Time To Recovery
	RecoveryTimes   []float64 `json:"-"`
}

// Injector provides fault injection middleware for the execution engine.
type Injector struct {
	mu       sync.RWMutex
	enabled  bool
	profile  *ChaosProfile
	events   []FaultEvent
	report   *ResilienceReport
	logger   *slog.Logger
}

// NewInjector creates a new fault injector.
// It is disabled by default — call Enable() to activate.
func NewInjector(logger *slog.Logger) *Injector {
	return &Injector{
		enabled: false,
		report: &ResilienceReport{
			FaultsByType: make(map[FaultType]int),
		},
		logger: logger,
	}
}

// Enable activates fault injection. Must be called explicitly (--chaos flag).
func (fi *Injector) Enable(profile *ChaosProfile) error {
	if profile == nil {
		return fmt.Errorf("chaos profile is required")
	}
	if err := profile.Validate(); err != nil {
		return fmt.Errorf("invalid chaos profile: %w", err)
	}

	fi.mu.Lock()
	defer fi.mu.Unlock()
	fi.enabled = true
	fi.profile = profile
	fi.report.Profile = profile.Name
	fi.logger.Warn("⚠️  CHAOS MODE ENABLED",
		slog.String("profile", profile.Name),
		slog.Int("rules", len(profile.Rules)))
	return nil
}

// Disable deactivates fault injection.
func (fi *Injector) Disable() {
	fi.mu.Lock()
	defer fi.mu.Unlock()
	fi.enabled = false
	fi.profile = nil
	fi.logger.Info("chaos mode disabled")
}

// IsEnabled returns whether chaos mode is active.
func (fi *Injector) IsEnabled() bool {
	fi.mu.RLock()
	defer fi.mu.RUnlock()
	return fi.enabled
}

// MaybeInject checks rules and possibly injects a fault before step execution.
// Returns an error if a fault is injected that should prevent execution.
// Returns nil if no fault is injected or if the fault is non-blocking (latency).
func (fi *Injector) MaybeInject(ctx context.Context, stepID, handler, executionID string) error {
	fi.mu.RLock()
	if !fi.enabled || fi.profile == nil {
		fi.mu.RUnlock()
		return nil
	}

	rules := fi.profile.Rules
	fi.mu.RUnlock()

	for _, rule := range rules {
		if !fi.matchesFilter(rule, stepID, handler) {
			continue
		}

		if rand.Float64() > rule.Probability {
			continue
		}

		return fi.injectFault(ctx, rule, stepID, executionID)
	}

	return nil
}

// matchesFilter checks if a rule applies to the current step.
func (fi *Injector) matchesFilter(rule FaultRule, stepID, handler string) bool {
	if rule.StepFilter != "" && rule.StepFilter != stepID && rule.StepFilter != "*" {
		return false
	}
	if rule.HandlerFilter != "" && rule.HandlerFilter != handler && rule.HandlerFilter != "*" {
		return false
	}
	return true
}

// injectFault applies a fault and records the event.
func (fi *Injector) injectFault(ctx context.Context, rule FaultRule, stepID, executionID string) error {
	fi.mu.Lock()
	fi.report.TotalFaults++
	fi.report.FaultsByType[rule.Type]++
	fi.mu.Unlock()

	event := FaultEvent{
		ID:          fmt.Sprintf("fault-%d", time.Now().UnixNano()),
		FaultType:   rule.Type,
		StepID:      stepID,
		ExecutionID: executionID,
		Timestamp:   time.Now().UTC(),
	}

	switch rule.Type {
	case FaultTimeout:
		duration := 30 * time.Second
		if rule.Duration != "" {
			if d, err := time.ParseDuration(rule.Duration); err == nil {
				duration = d
			}
		}
		event.Message = fmt.Sprintf("timeout fault injected: %s", duration)
		fi.recordEvent(event)
		fi.logger.Warn("💥 chaos: timeout injected",
			slog.String("step_id", stepID), slog.Duration("duration", duration))

		select {
		case <-time.After(duration):
			return fmt.Errorf("chaos: simulated timeout after %s", duration)
		case <-ctx.Done():
			return ctx.Err()
		}

	case FaultError:
		msg := rule.ErrorMessage
		if msg == "" {
			msg = "chaos: simulated error response"
		}
		event.Message = msg
		fi.recordEvent(event)
		fi.logger.Warn("💥 chaos: error injected",
			slog.String("step_id", stepID), slog.String("error", msg))
		return fmt.Errorf("%s", msg)

	case FaultLatency:
		delay := 5 * time.Second
		if rule.Delay != "" {
			if d, err := time.ParseDuration(rule.Delay); err == nil {
				delay = d
			}
		}
		event.Message = fmt.Sprintf("latency injected: %s", delay)
		fi.recordEvent(event)
		fi.logger.Warn("💥 chaos: latency injected",
			slog.String("step_id", stepID), slog.Duration("delay", delay))

		select {
		case <-time.After(delay):
		case <-ctx.Done():
			return ctx.Err()
		}
		return nil // non-blocking: continues execution after delay

	case FaultKillWorker:
		event.Message = "worker killed"
		fi.recordEvent(event)
		fi.logger.Warn("💥 chaos: worker kill simulated",
			slog.String("step_id", stepID))
		return fmt.Errorf("chaos: worker process killed")

	case FaultCorruptData:
		event.Message = "data corruption injected"
		fi.recordEvent(event)
		fi.logger.Warn("💥 chaos: data corruption injected",
			slog.String("step_id", stepID))
		return fmt.Errorf("chaos: corrupted response data")

	case FaultRateLimit:
		event.Message = "rate limit injected"
		fi.recordEvent(event)
		fi.logger.Warn("💥 chaos: rate limit injected",
			slog.String("step_id", stepID))
		return fmt.Errorf("chaos: rate limit exceeded (429)")

	default:
		return fmt.Errorf("unknown fault type: %s", rule.Type)
	}
}

func (fi *Injector) recordEvent(event FaultEvent) {
	fi.mu.Lock()
	defer fi.mu.Unlock()
	fi.events = append(fi.events, event)
}

// RecordRecovery records a successful retry/recovery for resilience reporting.
func (fi *Injector) RecordRecovery(recoveryTime time.Duration) {
	fi.mu.Lock()
	defer fi.mu.Unlock()
	fi.report.TotalRetries++
	fi.report.SuccessfulRetries++
	fi.report.RecoveryTimes = append(fi.report.RecoveryTimes, recoveryTime.Seconds())
}

// RecordRetryFailure records a failed retry.
func (fi *Injector) RecordRetryFailure() {
	fi.mu.Lock()
	defer fi.mu.Unlock()
	fi.report.TotalRetries++
}

// GetEvents returns all fault events.
func (fi *Injector) GetEvents() []FaultEvent {
	fi.mu.RLock()
	defer fi.mu.RUnlock()
	result := make([]FaultEvent, len(fi.events))
	copy(result, fi.events)
	return result
}

// GetReport generates the resilience report.
func (fi *Injector) GetReport() *ResilienceReport {
	fi.mu.RLock()
	defer fi.mu.RUnlock()

	report := *fi.report
	report.FaultsByType = make(map[FaultType]int)
	for k, v := range fi.report.FaultsByType {
		report.FaultsByType[k] = v
	}

	if report.TotalRetries > 0 {
		report.RetrySuccessRate = float64(report.SuccessfulRetries) / float64(report.TotalRetries)
	}

	if len(fi.report.RecoveryTimes) > 0 {
		total := 0.0
		for _, t := range fi.report.RecoveryTimes {
			total += t
		}
		report.MTTR = total / float64(len(fi.report.RecoveryTimes))
	}

	return &report
}

// Reset clears all events and the report.
func (fi *Injector) Reset() {
	fi.mu.Lock()
	defer fi.mu.Unlock()
	fi.events = nil
	fi.report = &ResilienceReport{
		FaultsByType: make(map[FaultType]int),
	}
	if fi.profile != nil {
		fi.report.Profile = fi.profile.Name
	}
}

// Validate checks a chaos profile for correctness.
func (p *ChaosProfile) Validate() error {
	if p.Name == "" {
		return fmt.Errorf("profile name is required")
	}
	for i, rule := range p.Rules {
		if rule.Probability < 0 || rule.Probability > 1 {
			return fmt.Errorf("rule %d: probability must be between 0 and 1", i)
		}
		switch rule.Type {
		case FaultTimeout, FaultError, FaultLatency, FaultKillWorker, FaultCorruptData, FaultRateLimit:
		default:
			return fmt.Errorf("rule %d: unknown fault type: %s", i, rule.Type)
		}
		if rule.Delay != "" {
			if _, err := time.ParseDuration(rule.Delay); err != nil {
				return fmt.Errorf("rule %d: invalid delay: %w", i, err)
			}
		}
		if rule.Duration != "" {
			if _, err := time.ParseDuration(rule.Duration); err != nil {
				return fmt.Errorf("rule %d: invalid duration: %w", i, err)
			}
		}
	}
	return nil
}

// PredefinedProfiles returns common chaos profiles.
func PredefinedProfiles() map[string]*ChaosProfile {
	return map[string]*ChaosProfile{
		"gentle": {
			Name:        "gentle",
			Description: "Low-probability faults for basic resilience testing",
			Enabled:     true,
			Rules: []FaultRule{
				{Type: FaultLatency, Probability: 0.1, Delay: "500ms", StepFilter: "*"},
				{Type: FaultError, Probability: 0.05, StepFilter: "*", ErrorMessage: "chaos: transient error"},
			},
		},
		"moderate": {
			Name:        "moderate",
			Description: "Medium faults for thorough resilience testing",
			Enabled:     true,
			Rules: []FaultRule{
				{Type: FaultLatency, Probability: 0.2, Delay: "2s", StepFilter: "*"},
				{Type: FaultError, Probability: 0.15, StepFilter: "*", ErrorMessage: "chaos: service unavailable"},
				{Type: FaultTimeout, Probability: 0.05, Duration: "10s", StepFilter: "*"},
				{Type: FaultRateLimit, Probability: 0.1, StepFilter: "*"},
			},
		},
		"aggressive": {
			Name:        "aggressive",
			Description: "High-probability faults for stress testing",
			Enabled:     true,
			Rules: []FaultRule{
				{Type: FaultLatency, Probability: 0.5, Delay: "5s", StepFilter: "*"},
				{Type: FaultError, Probability: 0.3, StepFilter: "*", ErrorMessage: "chaos: catastrophic failure"},
				{Type: FaultTimeout, Probability: 0.2, Duration: "30s", StepFilter: "*"},
				{Type: FaultKillWorker, Probability: 0.1, StepFilter: "*"},
				{Type: FaultCorruptData, Probability: 0.1, StepFilter: "*"},
				{Type: FaultRateLimit, Probability: 0.2, StepFilter: "*"},
			},
		},
	}
}
