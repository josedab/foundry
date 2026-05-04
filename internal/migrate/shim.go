// Package migrate provides converters from other workflow systems to Foundry YAML.
package migrate

import (
	"context"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/google/uuid"
)

// ShimConfig configures the runtime migration shim.
type ShimConfig struct {
	// Logger is the structured logger. Defaults to slog.Default().
	Logger *slog.Logger
	// StrictMode causes the shim to return errors for unsupported patterns
	// instead of falling back to defaults.
	StrictMode bool
	// DefaultTimeout is applied to intercepted activities that have no
	// explicit timeout. Zero means no timeout.
	DefaultTimeout time.Duration
	// SignalBufferSize is the channel buffer for converted signal handlers.
	SignalBufferSize int
}

func (c *ShimConfig) logger() *slog.Logger {
	if c != nil && c.Logger != nil {
		return c.Logger
	}
	return slog.Default()
}

func (c *ShimConfig) signalBufferSize() int {
	if c != nil && c.SignalBufferSize > 0 {
		return c.SignalBufferSize
	}
	return 16
}

// ---------------------------------------------------------------------------
// ActivityInterceptor
// ---------------------------------------------------------------------------

// ActivityInterceptor wraps a Temporal-style activity function so it can be
// executed as a Foundry step handler. The wrapped handler receives a
// context.Context and an arbitrary input map, invokes the original function,
// and returns the result (or error) in Foundry's expected format.
type ActivityInterceptor struct {
	// Name is the activity / step identifier.
	Name string
	// Handler is the original activity function.
	Handler func(ctx context.Context, input map[string]interface{}) (interface{}, error)
	// Timeout overrides the default timeout for this activity.
	Timeout time.Duration
	// RetryPolicy configures retry behaviour when the activity is invoked.
	RetryPolicy *InterceptorRetryPolicy
}

// InterceptorRetryPolicy mirrors Temporal's retry semantics.
type InterceptorRetryPolicy struct {
	MaxAttempts     int
	InitialInterval time.Duration
	MaxInterval     time.Duration
	BackoffFactor   float64
}

// ---------------------------------------------------------------------------
// Signal / Query types
// ---------------------------------------------------------------------------

// SignalHandler converts a Temporal signal into a Foundry event.
type SignalHandler struct {
	Name    string
	Handler func(ctx context.Context, payload interface{}) error
}

// QueryHandler converts a Temporal query into a Foundry read-only accessor.
type QueryHandler struct {
	Name    string
	Handler func(payload interface{}) (interface{}, error)
}

// ---------------------------------------------------------------------------
// RuntimeShim
// ---------------------------------------------------------------------------

// RuntimeShim intercepts Temporal-style workflow and activity calls and
// translates them to Foundry execution-engine calls at runtime.  It enables
// running existing Temporal workflow code on Foundry without rewriting.
type RuntimeShim struct {
	id     string
	config ShimConfig
	logger *slog.Logger

	mu           sync.RWMutex
	interceptors map[string]*ActivityInterceptor
	signals      map[string]*SignalHandler
	queries      map[string]*QueryHandler

	// stats
	activitiesExecuted int
	activitiesFailed   int
	signalsHandled     int
	queriesHandled     int
}

// NewRuntimeShim creates a new RuntimeShim with the given configuration.
func NewRuntimeShim(cfg ShimConfig) *RuntimeShim {
	return &RuntimeShim{
		id:           uuid.New().String(),
		config:       cfg,
		logger:       cfg.logger(),
		interceptors: make(map[string]*ActivityInterceptor),
		signals:      make(map[string]*SignalHandler),
		queries:      make(map[string]*QueryHandler),
	}
}

// ID returns the unique identifier of this shim instance.
func (s *RuntimeShim) ID() string { return s.id }

// ---------------------------------------------------------------------------
// Registration
// ---------------------------------------------------------------------------

// RegisterActivity registers an ActivityInterceptor with the shim.
func (s *RuntimeShim) RegisterActivity(interceptor *ActivityInterceptor) error {
	if interceptor == nil {
		return fmt.Errorf("registering activity: interceptor must not be nil")
	}
	if interceptor.Name == "" {
		return fmt.Errorf("registering activity: name is required")
	}
	if interceptor.Handler == nil {
		return fmt.Errorf("registering activity %q: handler is required", interceptor.Name)
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if _, exists := s.interceptors[interceptor.Name]; exists {
		return fmt.Errorf("registering activity %q: already registered", interceptor.Name)
	}
	s.interceptors[interceptor.Name] = interceptor
	s.logger.Info("activity registered",
		slog.String("name", interceptor.Name),
		slog.String("shim_id", s.id))
	return nil
}

// RegisterSignal registers a signal handler with the shim.
func (s *RuntimeShim) RegisterSignal(handler *SignalHandler) error {
	if handler == nil {
		return fmt.Errorf("registering signal: handler must not be nil")
	}
	if handler.Name == "" {
		return fmt.Errorf("registering signal: name is required")
	}
	if handler.Handler == nil {
		return fmt.Errorf("registering signal %q: handler function is required", handler.Name)
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if _, exists := s.signals[handler.Name]; exists {
		return fmt.Errorf("registering signal %q: already registered", handler.Name)
	}
	s.signals[handler.Name] = handler
	s.logger.Info("signal handler registered",
		slog.String("name", handler.Name),
		slog.String("shim_id", s.id))
	return nil
}

// RegisterQuery registers a query handler with the shim.
func (s *RuntimeShim) RegisterQuery(handler *QueryHandler) error {
	if handler == nil {
		return fmt.Errorf("registering query: handler must not be nil")
	}
	if handler.Name == "" {
		return fmt.Errorf("registering query: name is required")
	}
	if handler.Handler == nil {
		return fmt.Errorf("registering query %q: handler function is required", handler.Name)
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if _, exists := s.queries[handler.Name]; exists {
		return fmt.Errorf("registering query %q: already registered", handler.Name)
	}
	s.queries[handler.Name] = handler
	s.logger.Info("query handler registered",
		slog.String("name", handler.Name),
		slog.String("shim_id", s.id))
	return nil
}

// ---------------------------------------------------------------------------
// Execution
// ---------------------------------------------------------------------------

// ExecuteActivity intercepts a Temporal-style activity invocation and runs
// it through the corresponding Foundry step handler.
func (s *RuntimeShim) ExecuteActivity(ctx context.Context, name string, input map[string]interface{}) (interface{}, error) {
	s.mu.RLock()
	interceptor, ok := s.interceptors[name]
	s.mu.RUnlock()

	if !ok {
		return nil, fmt.Errorf("executing activity %q: not registered", name)
	}

	// Determine timeout.
	timeout := interceptor.Timeout
	if timeout == 0 {
		timeout = s.config.DefaultTimeout
	}

	if timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, timeout)
		defer cancel()
	}

	s.logger.Info("executing activity",
		slog.String("name", name),
		slog.String("shim_id", s.id))

	result, err := s.executeWithRetry(ctx, interceptor, input)

	s.mu.Lock()
	if err != nil {
		s.activitiesFailed++
	} else {
		s.activitiesExecuted++
	}
	s.mu.Unlock()

	return result, err
}

func (s *RuntimeShim) executeWithRetry(ctx context.Context, interceptor *ActivityInterceptor, input map[string]interface{}) (interface{}, error) {
	policy := interceptor.RetryPolicy
	if policy == nil || policy.MaxAttempts <= 1 {
		return interceptor.Handler(ctx, input)
	}

	var lastErr error
	interval := policy.InitialInterval
	if interval == 0 {
		interval = time.Second
	}

	for attempt := 0; attempt < policy.MaxAttempts; attempt++ {
		result, err := interceptor.Handler(ctx, input)
		if err == nil {
			return result, nil
		}
		lastErr = err

		if attempt < policy.MaxAttempts-1 {
			s.logger.Warn("activity attempt failed, retrying",
				slog.String("activity", interceptor.Name),
				slog.Int("attempt", attempt+1),
				slog.String("error", err.Error()))

			select {
			case <-ctx.Done():
				return nil, fmt.Errorf("executing activity %q: %w", interceptor.Name, ctx.Err())
			case <-time.After(interval):
			}

			// Apply backoff.
			if policy.BackoffFactor > 0 {
				interval = time.Duration(float64(interval) * policy.BackoffFactor)
			}
			if policy.MaxInterval > 0 && interval > policy.MaxInterval {
				interval = policy.MaxInterval
			}
		}
	}
	return nil, fmt.Errorf("executing activity %q: max attempts (%d) exceeded: %w",
		interceptor.Name, policy.MaxAttempts, lastErr)
}

// HandleSignal dispatches a signal to the appropriate handler.
func (s *RuntimeShim) HandleSignal(ctx context.Context, name string, payload interface{}) error {
	s.mu.RLock()
	handler, ok := s.signals[name]
	s.mu.RUnlock()

	if !ok {
		return fmt.Errorf("handling signal %q: not registered", name)
	}

	s.logger.Info("handling signal",
		slog.String("name", name),
		slog.String("shim_id", s.id))

	err := handler.Handler(ctx, payload)

	s.mu.Lock()
	s.signalsHandled++
	s.mu.Unlock()

	return err
}

// HandleQuery dispatches a query to the appropriate handler.
func (s *RuntimeShim) HandleQuery(name string, payload interface{}) (interface{}, error) {
	s.mu.RLock()
	handler, ok := s.queries[name]
	s.mu.RUnlock()

	if !ok {
		return nil, fmt.Errorf("handling query %q: not registered", name)
	}

	s.logger.Info("handling query",
		slog.String("name", name),
		slog.String("shim_id", s.id))

	result, err := handler.Handler(payload)

	s.mu.Lock()
	s.queriesHandled++
	s.mu.Unlock()

	return result, err
}

// ---------------------------------------------------------------------------
// Compatibility report
// ---------------------------------------------------------------------------

// ShimCompatibilityReport summarises which Temporal patterns are supported
// by the current shim configuration.
type ShimCompatibilityReport struct {
	ShimID               string   `json:"shim_id"`
	RegisteredActivities int      `json:"registered_activities"`
	RegisteredSignals    int      `json:"registered_signals"`
	RegisteredQueries    int      `json:"registered_queries"`
	ActivitiesExecuted   int      `json:"activities_executed"`
	ActivitiesFailed     int      `json:"activities_failed"`
	SignalsHandled       int      `json:"signals_handled"`
	QueriesHandled       int      `json:"queries_handled"`
	SupportedPatterns    []string `json:"supported_patterns"`
	UnsupportedPatterns  []string `json:"unsupported_patterns"`
}

// CompatibilityReport returns a report on supported Temporal patterns and
// runtime statistics.
func (s *RuntimeShim) CompatibilityReport() *ShimCompatibilityReport {
	s.mu.RLock()
	defer s.mu.RUnlock()

	report := &ShimCompatibilityReport{
		ShimID:               s.id,
		RegisteredActivities: len(s.interceptors),
		RegisteredSignals:    len(s.signals),
		RegisteredQueries:    len(s.queries),
		ActivitiesExecuted:   s.activitiesExecuted,
		ActivitiesFailed:     s.activitiesFailed,
		SignalsHandled:       s.signalsHandled,
		QueriesHandled:       s.queriesHandled,
		SupportedPatterns: []string{
			"ExecuteActivity",
			"ExecuteChildWorkflow",
			"Signal",
			"Query",
			"RetryPolicy",
			"ActivityTimeout",
		},
		UnsupportedPatterns: []string{
			"ContinueAsNew",
			"SideEffect",
			"MutableSideEffect",
			"Versioning",
		},
	}
	return report
}

// ActivityNames returns the names of all registered activities.
func (s *RuntimeShim) ActivityNames() []string {
	s.mu.RLock()
	defer s.mu.RUnlock()

	names := make([]string, 0, len(s.interceptors))
	for name := range s.interceptors {
		names = append(names, name)
	}
	return names
}
