package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"time"

	"github.com/foundry-ai/foundry/internal/cost"
	"github.com/foundry-ai/foundry/internal/model"
	"github.com/foundry-ai/foundry/internal/observability"
	"github.com/foundry-ai/foundry/internal/store"
	"github.com/foundry-ai/foundry/internal/telemetry"

	"go.opentelemetry.io/otel/attribute"
)

// StepHandler is the function signature for step execution handlers.
type StepHandler func(ctx context.Context, step model.Step, input []byte) (output []byte, costUSD float64, err error)

// Executor runs individual steps with retries, cost tracking, and suspend/resume.
type Executor struct {
	store    store.Store
	tracker  *cost.Tracker
	handlers map[string]StepHandler
	cache    StepCache
	logger   *slog.Logger
}

// NewExecutor creates a step executor.
func NewExecutor(s store.Store, t *cost.Tracker, logger *slog.Logger) *Executor {
	return &Executor{
		store:    s,
		tracker:  t,
		handlers: make(map[string]StepHandler),
		cache:    &NoOpStepCache{},
		logger:   logger,
	}
}

// SetCache configures the step cache for semantic deduplication.
func (e *Executor) SetCache(cache StepCache) {
	if cache != nil {
		e.cache = cache
	}
}

// RegisterHandler registers a handler for a given handler name.
func (e *Executor) RegisterHandler(name string, h StepHandler) {
	e.handlers[name] = h
}

// Execute runs a step, handling retries and cost tracking.
func (e *Executor) Execute(ctx context.Context, exec *model.Execution, step model.Step, se *model.StepExecution) error {
	// Start a tracing span for this step execution
	ctx, span := telemetry.StartSpan(ctx, "step.execute",
		attribute.String("foundry.step.id", step.ID),
		attribute.String("foundry.step.type", string(step.Type)),
		attribute.String("foundry.step.handler", step.Handler),
		attribute.String("foundry.execution.id", exec.ID),
	)
	defer span.End()

	handler, ok := e.handlers[step.Handler]
	if !ok {
		e.logger.Warn("no handler registered, using default",
			slog.String("handler", step.Handler), slog.String("step_id", step.ID))
		handler = defaultHandler
	}

	// Check cache before executing
	cacheKey := BuildCacheKey(step.ID, step.Handler, step.Config, se.Input)
	if cached, hit := e.cache.Get(cacheKey); hit {
		se.Output = cached.Output
		se.ActualCost = 0 // cached results are free
		if err := TransitionStep(se, model.StepReady); err != nil {
			return fmt.Errorf("transitioning to ready: %w", err)
		}
		if err := TransitionStep(se, model.StepRunning); err != nil {
			return fmt.Errorf("transitioning to running: %w", err)
		}
		if err := TransitionStep(se, model.StepCompleted); err != nil {
			return fmt.Errorf("transitioning to completed: %w", err)
		}
		e.logger.Info("step cache hit", slog.String("step_id", step.ID))
		return e.store.UpdateStepExecution(ctx, se)
	}

	// Apply timeout if configured
	if step.Timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, step.Timeout)
		defer cancel()
	}

	// Transition to running
	if err := TransitionStep(se, model.StepReady); err != nil {
		return fmt.Errorf("transitioning to ready: %w", err)
	}
	if err := TransitionStep(se, model.StepRunning); err != nil {
		return fmt.Errorf("transitioning to running: %w", err)
	}
	if err := e.store.UpdateStepExecution(ctx, se); err != nil {
		return fmt.Errorf("updating step execution: %w", err)
	}

	// Determine max attempts
	maxAttempts := 1
	if step.RetryPolicy != nil {
		maxAttempts = step.RetryPolicy.MaxAttempts
	}

	var lastErr error
	for attempt := 1; attempt <= maxAttempts; attempt++ {
		se.Attempt = attempt

		// Check budget before executing
		if exec.CostBudget > 0 {
			exceeded, budgetErr := e.tracker.IsBudgetExceeded(exec.ID)
			if budgetErr != nil {
				e.logger.Warn("budget check failed, assuming exceeded (fail-safe)",
					slog.String("step_id", step.ID), slog.String("error", budgetErr.Error()))
				exceeded = true
			}
			if exceeded {
				e.logger.Warn("budget exceeded, suspending step",
					slog.String("step_id", step.ID))
				if err := TransitionStep(se, model.StepSuspended); err != nil {
					e.logger.Error("failed to transition step to suspended",
						slog.String("step_id", step.ID), slog.String("error", err.Error()))
				}
				return e.store.UpdateStepExecution(ctx, se)
			}
		}

		stepStart := time.Now()
		output, stepCost, err := handler(ctx, step, se.Input)
		stepDuration := time.Since(stepStart).Seconds()
		if err == nil {
			se.Output = output
			se.ActualCost = stepCost
			e.tracker.RecordCost(exec.ID, step.ID, stepCost) //nolint:errcheck // stepCost from handler is trusted non-negative
			observability.StepDurationSeconds.WithLabelValues(observability.SanitizeStepType(string(step.Type)), "completed").Observe(stepDuration)
			telemetry.SetStepCost(span, stepCost, "")
			// Store in cache for future deduplication
			e.cache.Put(cacheKey, &CacheEntry{
				Output:  output,
				CostUSD: stepCost,
				Model:   cacheKey.Model,
			})
			if err := TransitionStep(se, model.StepCompleted); err != nil {
				e.logger.Error("failed to transition step to completed",
					slog.String("step_id", step.ID), slog.String("error", err.Error()))
			}
			return e.store.UpdateStepExecution(ctx, se)
		}

		lastErr = err
		observability.StepDurationSeconds.WithLabelValues(observability.SanitizeStepType(string(step.Type)), "failed").Observe(stepDuration)
		e.logger.Warn("step attempt failed",
			slog.String("step_id", step.ID),
			slog.Int("attempt", attempt),
			slog.String("error", err.Error()))

		if attempt < maxAttempts {
			// Exponential backoff: backoff = InitialInterval * BackoffFactor^(attempt-1),
			// capped at MaxInterval. The select allows context cancellation during the wait.
			if step.RetryPolicy != nil {
				backoff := step.RetryPolicy.InitialInterval
				for i := 1; i < attempt; i++ {
					backoff = time.Duration(float64(backoff) * step.RetryPolicy.BackoffFactor)
					if backoff > step.RetryPolicy.MaxInterval {
						backoff = step.RetryPolicy.MaxInterval
					}
				}
				select {
				case <-time.After(backoff):
				case <-ctx.Done():
					se.ErrorMessage = sanitizeErrorMessage(ctx.Err().Error())
					if err := TransitionStep(se, model.StepFailed); err != nil {
						e.logger.Error("failed to transition step to failed",
							slog.String("step_id", step.ID), slog.String("error", err.Error()))
					}
					return e.store.UpdateStepExecution(ctx, se)
				}
			}
		}
	}

	if lastErr != nil {
		se.ErrorMessage = sanitizeErrorMessage(lastErr.Error())
	} else {
		se.ErrorMessage = "step failed: unknown error"
	}
	if err := TransitionStep(se, model.StepFailed); err != nil {
		e.logger.Error("failed to transition step to failed",
			slog.String("step_id", se.StepID), slog.String("error", err.Error()))
	}
	return e.store.UpdateStepExecution(ctx, se)
}

// SuspendStep suspends a running step (e.g., for human approval).
func (e *Executor) SuspendStep(ctx context.Context, se *model.StepExecution) error {
	if err := TransitionStep(se, model.StepSuspended); err != nil {
		return err
	}
	return e.store.UpdateStepExecution(ctx, se)
}

// ResumeStep resumes a suspended step.
func (e *Executor) ResumeStep(ctx context.Context, se *model.StepExecution) error {
	if err := TransitionStep(se, model.StepRunning); err != nil {
		return err
	}
	return e.store.UpdateStepExecution(ctx, se)
}

func defaultHandler(_ context.Context, step model.Step, _ []byte) ([]byte, float64, error) {
	resp := map[string]string{"handler": step.Handler, "status": "completed"}
	out, err := json.Marshal(resp)
	if err != nil {
		return nil, 0, fmt.Errorf("marshaling default response: %w", err)
	}
	return out, 0, nil
}

// maxErrorMessageLength is the maximum length for stored error messages.
const maxErrorMessageLength = 256

// sanitizeErrorMessage truncates error messages to a safe length for storage.
func sanitizeErrorMessage(msg string) string {
	if len(msg) <= maxErrorMessageLength {
		return msg
	}
	return msg[:maxErrorMessageLength-3] + "..."
}
