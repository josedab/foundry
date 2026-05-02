// Package audit provides an audit logging and compliance engine for tracking
// workflow executions, capability invocations, and cost decisions to meet
// enterprise regulatory requirements.
package audit

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/google/uuid"
)

// EventType categorizes audit events.
type EventType string

const (
	EventWorkflowCreated   EventType = "workflow.created"
	EventWorkflowDeleted   EventType = "workflow.deleted"
	EventExecutionStarted  EventType = "execution.started"
	EventExecutionCompleted EventType = "execution.completed"
	EventExecutionFailed   EventType = "execution.failed"
	EventExecutionCancelled EventType = "execution.cancelled"
	EventStepStarted       EventType = "step.started"
	EventStepCompleted     EventType = "step.completed"
	EventStepFailed        EventType = "step.failed"
	EventBudgetExceeded    EventType = "budget.exceeded"
	EventSecretAccessed    EventType = "secret.accessed"
	EventAPIRequest        EventType = "api.request"
	EventAuthFailure       EventType = "auth.failure"
	EventConfigChanged     EventType = "config.changed"
)

// Severity indicates the importance of an audit event.
type Severity string

const (
	SeverityInfo     Severity = "info"
	SeverityWarn     Severity = "warn"
	SeverityCritical Severity = "critical"
)

// Event represents a single audit log entry.
type Event struct {
	ID          string            `json:"id"`
	Timestamp   time.Time         `json:"timestamp"`
	Type        EventType         `json:"type"`
	Severity    Severity          `json:"severity"`
	Actor       string            `json:"actor,omitempty"`
	Namespace   string            `json:"namespace,omitempty"`
	ResourceID  string            `json:"resource_id,omitempty"`
	Action      string            `json:"action"`
	Description string            `json:"description,omitempty"`
	Metadata    map[string]string `json:"metadata,omitempty"`
	CostUSD     float64           `json:"cost_usd,omitempty"`
	IPAddress   string            `json:"ip_address,omitempty"`
}

// QueryFilter defines criteria for searching audit events.
type QueryFilter struct {
	Types      []EventType
	Severity   Severity
	Actor      string
	Namespace  string
	ResourceID string
	StartTime  time.Time
	EndTime    time.Time
	Limit      int
	Offset     int
}

// ComplianceRule defines an automated compliance check.
type ComplianceRule struct {
	ID          string    `json:"id"`
	Name        string    `json:"name"`
	Description string    `json:"description"`
	EventTypes  []EventType `json:"event_types"`
	Condition   func(Event) bool `json:"-"`
	Action      func(Event) `json:"-"` // action to take when rule triggers
	Enabled     bool        `json:"enabled"`
}

// ComplianceViolation records when a compliance rule is triggered.
type ComplianceViolation struct {
	ID        string    `json:"id"`
	RuleID    string    `json:"rule_id"`
	RuleName  string    `json:"rule_name"`
	EventID   string    `json:"event_id"`
	Timestamp time.Time `json:"timestamp"`
	Details   string    `json:"details"`
}

// Logger is the core audit logging engine.
type Logger struct {
	mu          sync.RWMutex
	events      []Event
	rules       map[string]*ComplianceRule
	violations  []ComplianceViolation
	logger      *slog.Logger
	maxEvents   int
	subscribers []chan Event
}

// NewLogger creates a new audit logger.
func NewLogger(logger *slog.Logger) *Logger {
	return &Logger{
		events:    make([]Event, 0, 10000),
		rules:     make(map[string]*ComplianceRule),
		logger:    logger,
		maxEvents: 100000, // retain last 100k events in memory
	}
}

// Log records an audit event and evaluates compliance rules.
func (l *Logger) Log(ctx context.Context, event Event) error {
	if event.Type == "" {
		return fmt.Errorf("event type is required")
	}
	if event.Action == "" {
		return fmt.Errorf("event action is required")
	}

	event.ID = uuid.New().String()
	event.Timestamp = time.Now().UTC()
	if event.Severity == "" {
		event.Severity = SeverityInfo
	}

	l.mu.Lock()
	// Evict oldest if at capacity
	if len(l.events) >= l.maxEvents {
		l.events = l.events[1:]
	}
	l.events = append(l.events, event)

	// Evaluate compliance rules
	for _, rule := range l.rules {
		if !rule.Enabled {
			continue
		}
		for _, et := range rule.EventTypes {
			if et == event.Type {
				if rule.Condition != nil && rule.Condition(event) {
					violation := ComplianceViolation{
						ID:        uuid.New().String(),
						RuleID:    rule.ID,
						RuleName:  rule.Name,
						EventID:   event.ID,
						Timestamp: event.Timestamp,
						Details:   fmt.Sprintf("Rule %q triggered by event %s", rule.Name, event.ID),
					}
					l.violations = append(l.violations, violation)
					if rule.Action != nil {
						rule.Action(event)
					}
					l.logger.Warn("compliance violation detected",
						slog.String("rule", rule.Name),
						slog.String("event_type", string(event.Type)))
				}
				break
			}
		}
	}

	// Notify subscribers
	subs := make([]chan Event, len(l.subscribers))
	copy(subs, l.subscribers)
	l.mu.Unlock()

	for _, ch := range subs {
		select {
		case ch <- event:
		default:
			// Don't block on slow subscribers
		}
	}
	return nil
}

// Query searches audit events matching the filter.
func (l *Logger) Query(ctx context.Context, filter QueryFilter) []Event {
	l.mu.RLock()
	defer l.mu.RUnlock()

	if filter.Limit <= 0 {
		filter.Limit = 100
	}

	var results []Event
	skipped := 0
	for i := len(l.events) - 1; i >= 0 && len(results) < filter.Limit; i-- {
		e := l.events[i]
		if !l.matchesFilter(e, filter) {
			continue
		}
		if skipped < filter.Offset {
			skipped++
			continue
		}
		results = append(results, e)
	}
	return results
}

func (l *Logger) matchesFilter(e Event, f QueryFilter) bool {
	if len(f.Types) > 0 {
		found := false
		for _, t := range f.Types {
			if e.Type == t {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	if f.Severity != "" && e.Severity != f.Severity {
		return false
	}
	if f.Actor != "" && e.Actor != f.Actor {
		return false
	}
	if f.Namespace != "" && e.Namespace != f.Namespace {
		return false
	}
	if f.ResourceID != "" && e.ResourceID != f.ResourceID {
		return false
	}
	if !f.StartTime.IsZero() && e.Timestamp.Before(f.StartTime) {
		return false
	}
	if !f.EndTime.IsZero() && e.Timestamp.After(f.EndTime) {
		return false
	}
	return true
}

// AddRule registers a compliance rule.
func (l *Logger) AddRule(rule *ComplianceRule) error {
	if rule.Name == "" {
		return fmt.Errorf("rule name is required")
	}
	if rule.ID == "" {
		rule.ID = uuid.New().String()
	}

	l.mu.Lock()
	defer l.mu.Unlock()
	l.rules[rule.ID] = rule
	l.logger.Info("compliance rule added",
		slog.String("rule", rule.Name),
		slog.String("id", rule.ID))
	return nil
}

// RemoveRule removes a compliance rule by ID.
func (l *Logger) RemoveRule(id string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.rules, id)
}

// ListViolations returns all compliance violations.
func (l *Logger) ListViolations(limit int) []ComplianceViolation {
	l.mu.RLock()
	defer l.mu.RUnlock()

	if limit <= 0 || limit > len(l.violations) {
		limit = len(l.violations)
	}
	result := make([]ComplianceViolation, limit)
	// Return most recent first
	for i := 0; i < limit; i++ {
		result[i] = l.violations[len(l.violations)-1-i]
	}
	return result
}

// Subscribe returns a channel that receives new audit events.
func (l *Logger) Subscribe() chan Event {
	ch := make(chan Event, 100)
	l.mu.Lock()
	l.subscribers = append(l.subscribers, ch)
	l.mu.Unlock()
	return ch
}

// Unsubscribe removes a subscriber channel.
func (l *Logger) Unsubscribe(ch chan Event) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for i, sub := range l.subscribers {
		if sub == ch {
			l.subscribers = append(l.subscribers[:i], l.subscribers[i+1:]...)
			close(ch)
			return
		}
	}
}

// ExportJSON exports all events as JSON.
func (l *Logger) ExportJSON() ([]byte, error) {
	l.mu.RLock()
	defer l.mu.RUnlock()
	return json.Marshal(l.events)
}

// EventCount returns the total number of stored events.
func (l *Logger) EventCount() int {
	l.mu.RLock()
	defer l.mu.RUnlock()
	return len(l.events)
}
