package engine

import (
	"context"
	"errors"
	"log/slog"
	"testing"
	"time"

	"github.com/foundry-ai/foundry/internal/cost"
	"github.com/foundry-ai/foundry/internal/model"
	"github.com/foundry-ai/foundry/internal/store"
)

// mockStore implements store.Store for testing with minimal stubs.
type mockStore struct {
	stepExecs     map[string]*model.StepExecution
	updateErr     error
	createStepErr error
}

func newMockStore() *mockStore {
	return &mockStore{stepExecs: make(map[string]*model.StepExecution)}
}

func (m *mockStore) Migrate(_ context.Context) error   { return nil }
func (m *mockStore) Ping(_ context.Context) error       { return nil }
func (m *mockStore) Close() error                        { return nil }

func (m *mockStore) CreateWorkflow(_ context.Context, _ *model.Workflow) error { return nil }
func (m *mockStore) GetWorkflow(_ context.Context, _ string) (*model.Workflow, error) {
	return nil, nil
}
func (m *mockStore) ListWorkflows(_ context.Context, _, _ int) ([]*model.Workflow, error) {
	return nil, nil
}
func (m *mockStore) CountWorkflows(_ context.Context) (int64, error) { return 0, nil }

func (m *mockStore) CreateExecution(_ context.Context, _ *model.Execution) error { return nil }
func (m *mockStore) GetExecution(_ context.Context, _ string) (*model.Execution, error) {
	return nil, nil
}
func (m *mockStore) UpdateExecution(_ context.Context, _ *model.Execution) error { return nil }
func (m *mockStore) ListExecutions(_ context.Context, _ string, _, _ int) ([]*model.Execution, error) {
	return nil, nil
}
func (m *mockStore) ListRunningExecutions(_ context.Context) ([]*model.Execution, error) {
	return nil, nil
}
func (m *mockStore) CountExecutions(_ context.Context) (int64, error) { return 0, nil }

func (m *mockStore) CreateStepExecution(_ context.Context, se *model.StepExecution) error {
	if m.createStepErr != nil {
		return m.createStepErr
	}
	m.stepExecs[se.ID] = se
	return nil
}
func (m *mockStore) GetStepExecution(_ context.Context, id string) (*model.StepExecution, error) {
	se, ok := m.stepExecs[id]
	if !ok {
		return nil, errors.New("not found")
	}
	return se, nil
}
func (m *mockStore) GetStepExecutionByStepID(_ context.Context, executionID, stepID string) (*model.StepExecution, error) {
	for _, se := range m.stepExecs {
		if se.ExecutionID == executionID && se.StepID == stepID {
			return se, nil
		}
	}
	return nil, errors.New("not found")
}
func (m *mockStore) UpdateStepExecution(_ context.Context, se *model.StepExecution) error {
	if m.updateErr != nil {
		return m.updateErr
	}
	se.ResetOptimisticLock()
	m.stepExecs[se.ID] = se
	return nil
}
func (m *mockStore) ListStepExecutions(_ context.Context, execID string) ([]*model.StepExecution, error) {
	var result []*model.StepExecution
	for _, se := range m.stepExecs {
		if se.ExecutionID == execID {
			result = append(result, se)
		}
	}
	return result, nil
}

func (m *mockStore) DeleteWorkflow(_ context.Context, _ string) error { return nil }

func (m *mockStore) BeginTx(_ context.Context) (store.StoreTx, error) {
	return nil, errors.New("not implemented")
}

func TestExecute_Success(t *testing.T) {
	store := newMockStore()
	tracker := cost.NewTracker()
	logger := slog.Default()
	executor := NewExecutor(store, tracker, logger)

	executor.RegisterHandler("test-handler", func(_ context.Context, _ model.Step, _ []byte) ([]byte, float64, error) {
		return []byte(`{"result":"ok"}`), 0.01, nil
	})

	exec := model.NewExecution("wf-1", 0, nil)
	step := model.Step{ID: "s1", Handler: "test-handler", Type: model.StepTypeIO}
	se := model.NewStepExecution(exec.ID, step.ID)

	err := executor.Execute(context.Background(), exec, step, se)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if se.Status != model.StepCompleted {
		t.Errorf("expected step completed, got %s", se.Status)
	}
	if se.ActualCost != 0.01 {
		t.Errorf("expected cost 0.01, got %f", se.ActualCost)
	}
}

func TestExecute_RetryThenSuccess(t *testing.T) {
	store := newMockStore()
	tracker := cost.NewTracker()
	logger := slog.Default()
	executor := NewExecutor(store, tracker, logger)

	attempts := 0
	executor.RegisterHandler("flaky-handler", func(_ context.Context, _ model.Step, _ []byte) ([]byte, float64, error) {
		attempts++
		if attempts < 3 {
			return nil, 0, errors.New("transient error")
		}
		return []byte(`{"ok":true}`), 0.05, nil
	})

	exec := model.NewExecution("wf-1", 0, nil)
	step := model.Step{
		ID:      "s1",
		Handler: "flaky-handler",
		Type:    model.StepTypeIO,
		RetryPolicy: &model.RetryPolicy{
			MaxAttempts:     3,
			InitialInterval: 1 * time.Millisecond,
			MaxInterval:     5 * time.Millisecond,
			BackoffFactor:   2.0,
		},
	}
	se := model.NewStepExecution(exec.ID, step.ID)

	err := executor.Execute(context.Background(), exec, step, se)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if se.Status != model.StepCompleted {
		t.Errorf("expected completed, got %s", se.Status)
	}
	if attempts != 3 {
		t.Errorf("expected 3 attempts, got %d", attempts)
	}
}

func TestExecute_RetryExhausted(t *testing.T) {
	store := newMockStore()
	tracker := cost.NewTracker()
	logger := slog.Default()
	executor := NewExecutor(store, tracker, logger)

	executor.RegisterHandler("fail-handler", func(_ context.Context, _ model.Step, _ []byte) ([]byte, float64, error) {
		return nil, 0, errors.New("permanent error")
	})

	exec := model.NewExecution("wf-1", 0, nil)
	step := model.Step{
		ID:      "s1",
		Handler: "fail-handler",
		Type:    model.StepTypeIO,
		RetryPolicy: &model.RetryPolicy{
			MaxAttempts:     2,
			InitialInterval: 1 * time.Millisecond,
			MaxInterval:     5 * time.Millisecond,
			BackoffFactor:   1.0,
		},
	}
	se := model.NewStepExecution(exec.ID, step.ID)

	err := executor.Execute(context.Background(), exec, step, se)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if se.Status != model.StepFailed {
		t.Errorf("expected failed, got %s", se.Status)
	}
	if se.ErrorMessage == "" {
		t.Error("expected error message to be set")
	}
}

func TestExecute_BudgetExceeded(t *testing.T) {
	store := newMockStore()
	tracker := cost.NewTracker()
	logger := slog.Default()
	executor := NewExecutor(store, tracker, logger)

	execID := "exec-budget"
	_ = tracker.SetBudget(execID, 0.01)
	_ = tracker.RecordCost(execID, "prev-step", 0.02) // exceed budget

	executor.RegisterHandler("handler", func(_ context.Context, _ model.Step, _ []byte) ([]byte, float64, error) {
		return []byte(`{}`), 0, nil
	})

	exec := &model.Execution{
		ID:         execID,
		WorkflowID: "wf-1",
		Status:     model.ExecutionRunning,
		CostBudget: 0.01,
	}
	step := model.Step{ID: "s1", Handler: "handler", Type: model.StepTypeInference}
	se := model.NewStepExecution(exec.ID, step.ID)

	err := executor.Execute(context.Background(), exec, step, se)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if se.Status != model.StepSuspended {
		t.Errorf("expected suspended, got %s", se.Status)
	}
}

func TestExecute_Timeout(t *testing.T) {
	store := newMockStore()
	tracker := cost.NewTracker()
	logger := slog.Default()
	executor := NewExecutor(store, tracker, logger)

	executor.RegisterHandler("slow-handler", func(ctx context.Context, _ model.Step, _ []byte) ([]byte, float64, error) {
		select {
		case <-ctx.Done():
			return nil, 0, ctx.Err()
		case <-time.After(5 * time.Second):
			return []byte(`{}`), 0, nil
		}
	})

	exec := model.NewExecution("wf-1", 0, nil)
	step := model.Step{
		ID:      "s1",
		Handler: "slow-handler",
		Type:    model.StepTypeIO,
		Timeout: 10 * time.Millisecond,
	}
	se := model.NewStepExecution(exec.ID, step.ID)

	err := executor.Execute(context.Background(), exec, step, se)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if se.Status != model.StepFailed {
		t.Errorf("expected failed, got %s", se.Status)
	}
}

func TestExecute_HandlerNotFound(t *testing.T) {
	store := newMockStore()
	tracker := cost.NewTracker()
	logger := slog.Default()
	executor := NewExecutor(store, tracker, logger)

	exec := model.NewExecution("wf-1", 0, nil)
	step := model.Step{ID: "s1", Handler: "nonexistent", Type: model.StepTypeIO}
	se := model.NewStepExecution(exec.ID, step.ID)

	err := executor.Execute(context.Background(), exec, step, se)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	// Default handler should complete successfully
	if se.Status != model.StepCompleted {
		t.Errorf("expected completed (default handler), got %s", se.Status)
	}
}

func TestSanitizeErrorMessage(t *testing.T) {
	short := "short error"
	if got := sanitizeErrorMessage(short); got != short {
		t.Errorf("expected %q, got %q", short, got)
	}

	long := ""
	for i := 0; i < 300; i++ {
		long += "a"
	}
	got := sanitizeErrorMessage(long)
	if len(got) != maxErrorMessageLength {
		t.Errorf("expected length %d, got %d", maxErrorMessageLength, len(got))
	}
	if got[len(got)-3:] != "..." {
		t.Error("expected truncated message to end with ...")
	}
}

func TestSuspendStep_Success(t *testing.T) {
	ms := newMockStore()
	tracker := cost.NewTracker()
	executor := NewExecutor(ms, tracker, slog.Default())

	se := model.NewStepExecution("exec-1", "s1")
	se.TransitionStep(model.StepReady)
	se.TransitionStep(model.StepRunning)
	ms.stepExecs[se.ID] = se

	if err := executor.SuspendStep(context.Background(), se); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if se.Status != model.StepSuspended {
		t.Errorf("expected suspended, got %s", se.Status)
	}
	got := ms.stepExecs[se.ID]
	if got.Status != model.StepSuspended {
		t.Errorf("store not updated: expected suspended, got %s", got.Status)
	}
}

func TestSuspendStep_NonRunningStep(t *testing.T) {
	ms := newMockStore()
	tracker := cost.NewTracker()
	executor := NewExecutor(ms, tracker, slog.Default())

	se := model.NewStepExecution("exec-1", "s1")
	// Status is pending — cannot suspend
	ms.stepExecs[se.ID] = se

	err := executor.SuspendStep(context.Background(), se)
	if err == nil {
		t.Fatal("expected error suspending non-running step")
	}
	if se.Status != model.StepPending {
		t.Errorf("status should remain pending, got %s", se.Status)
	}
}

func TestResumeStep_Success(t *testing.T) {
	ms := newMockStore()
	tracker := cost.NewTracker()
	executor := NewExecutor(ms, tracker, slog.Default())

	se := model.NewStepExecution("exec-1", "s1")
	se.TransitionStep(model.StepReady)
	se.TransitionStep(model.StepRunning)
	se.TransitionStep(model.StepSuspended)
	se.ResetOptimisticLock()
	ms.stepExecs[se.ID] = se

	if err := executor.ResumeStep(context.Background(), se); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if se.Status != model.StepRunning {
		t.Errorf("expected running, got %s", se.Status)
	}
	got := ms.stepExecs[se.ID]
	if got.Status != model.StepRunning {
		t.Errorf("store not updated: expected running, got %s", got.Status)
	}
}

func TestResumeStep_NonSuspendedStep(t *testing.T) {
	ms := newMockStore()
	tracker := cost.NewTracker()
	executor := NewExecutor(ms, tracker, slog.Default())

	se := model.NewStepExecution("exec-1", "s1")
	// Status is pending — cannot resume to running
	ms.stepExecs[se.ID] = se

	err := executor.ResumeStep(context.Background(), se)
	if err == nil {
		t.Fatal("expected error resuming non-suspended step")
	}
	if se.Status != model.StepPending {
		t.Errorf("status should remain pending, got %s", se.Status)
	}
}

func TestExecute_TransitionStepFails(t *testing.T) {
	ms := newMockStore()
	tracker := cost.NewTracker()
	executor := NewExecutor(ms, tracker, slog.Default())

	executor.RegisterHandler("handler", func(_ context.Context, _ model.Step, _ []byte) ([]byte, float64, error) {
		return []byte(`{}`), 0, nil
	})

	exec := model.NewExecution("wf-1", 0, nil)
	step := model.Step{ID: "s1", Handler: "handler", Type: model.StepTypeIO}
	// Create step already in completed state — TransitionStep to ready will fail
	se := model.NewStepExecution(exec.ID, step.ID)
	se.TransitionStep(model.StepReady)
	se.TransitionStep(model.StepRunning)
	se.TransitionStep(model.StepCompleted)
	se.ResetOptimisticLock()

	err := executor.Execute(context.Background(), exec, step, se)
	if err == nil {
		t.Fatal("expected error when TransitionStep fails")
	}
}

func TestExecute_BudgetCheckError(t *testing.T) {
	ms := newMockStore()
	tracker := cost.NewTracker()
	executor := NewExecutor(ms, tracker, slog.Default())

	executor.RegisterHandler("handler", func(_ context.Context, _ model.Step, _ []byte) ([]byte, float64, error) {
		return []byte(`{}`), 0, nil
	})

	// Set budget but don't set it in tracker — IsBudgetExceeded returns error for unknown exec
	exec := &model.Execution{
		ID:         "exec-unknown-budget",
		WorkflowID: "wf-1",
		Status:     model.ExecutionRunning,
		CostBudget: 1.0,
	}
	step := model.Step{ID: "s1", Handler: "handler", Type: model.StepTypeInference}
	se := model.NewStepExecution(exec.ID, step.ID)

	err := executor.Execute(context.Background(), exec, step, se)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	// Budget check error → fail-safe → exceeded → suspended
	if se.Status != model.StepSuspended {
		t.Errorf("expected suspended (budget check fail-safe), got %s", se.Status)
	}
}

func TestExecute_ContextCancellationDuringRetry(t *testing.T) {
	ms := newMockStore()
	tracker := cost.NewTracker()
	executor := NewExecutor(ms, tracker, slog.Default())

	executor.RegisterHandler("fail-handler", func(_ context.Context, _ model.Step, _ []byte) ([]byte, float64, error) {
		return nil, 0, errors.New("always fails")
	})

	ctx, cancel := context.WithCancel(context.Background())
	exec := model.NewExecution("wf-1", 0, nil)
	step := model.Step{
		ID:      "s1",
		Handler: "fail-handler",
		Type:    model.StepTypeIO,
		RetryPolicy: &model.RetryPolicy{
			MaxAttempts:     5,
			InitialInterval: 500 * time.Millisecond,
			MaxInterval:     2 * time.Second,
			BackoffFactor:   2.0,
		},
	}
	se := model.NewStepExecution(exec.ID, step.ID)

	done := make(chan error, 1)
	go func() {
		done <- executor.Execute(ctx, exec, step, se)
	}()

	// Cancel during retry backoff
	time.Sleep(50 * time.Millisecond)
	cancel()

	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if se.Status != model.StepFailed {
			t.Errorf("expected failed after cancellation, got %s", se.Status)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("Execute did not exit after context cancellation")
	}
}

func TestSuspendStep_StoreUpdateError(t *testing.T) {
	ms := newMockStore()
	ms.updateErr = errors.New("store error")
	tracker := cost.NewTracker()
	executor := NewExecutor(ms, tracker, slog.Default())

	se := model.NewStepExecution("exec-1", "s1")
	se.TransitionStep(model.StepReady)
	se.TransitionStep(model.StepRunning)
	se.ResetOptimisticLock()
	ms.stepExecs[se.ID] = se

	err := executor.SuspendStep(context.Background(), se)
	if err == nil {
		t.Fatal("expected store error")
	}
}

func TestRegisterHandler_Overwrite(t *testing.T) {
	ms := newMockStore()
	tracker := cost.NewTracker()
	executor := NewExecutor(ms, tracker, slog.Default())

	executor.RegisterHandler("h1", func(_ context.Context, _ model.Step, _ []byte) ([]byte, float64, error) {
		return []byte(`{"v":1}`), 0, nil
	})
	executor.RegisterHandler("h1", func(_ context.Context, _ model.Step, _ []byte) ([]byte, float64, error) {
		return []byte(`{"v":2}`), 0.02, nil
	})

	exec := model.NewExecution("wf-1", 0, nil)
	step := model.Step{ID: "s1", Handler: "h1", Type: model.StepTypeIO}
	se := model.NewStepExecution(exec.ID, step.ID)

	if err := executor.Execute(context.Background(), exec, step, se); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if se.ActualCost != 0.02 {
		t.Errorf("expected overwritten handler cost 0.02, got %f", se.ActualCost)
	}
}

func TestExecute_StoreUpdateError(t *testing.T) {
	ms := newMockStore()
	ms.updateErr = errors.New("store write error")
	tracker := cost.NewTracker()
	executor := NewExecutor(ms, tracker, slog.Default())

	executor.RegisterHandler("handler", func(_ context.Context, _ model.Step, _ []byte) ([]byte, float64, error) {
		return []byte(`{}`), 0, nil
	})

	exec := model.NewExecution("wf-1", 0, nil)
	step := model.Step{ID: "s1", Handler: "handler", Type: model.StepTypeIO}
	se := model.NewStepExecution(exec.ID, step.ID)

	err := executor.Execute(context.Background(), exec, step, se)
	if err == nil {
		t.Fatal("expected store error")
	}
}

func TestExecute_ZeroCostHandler(t *testing.T) {
	ms := newMockStore()
	tracker := cost.NewTracker()
	executor := NewExecutor(ms, tracker, slog.Default())

	executor.RegisterHandler("free-handler", func(_ context.Context, _ model.Step, _ []byte) ([]byte, float64, error) {
		return []byte(`{"free":true}`), 0, nil
	})

	exec := model.NewExecution("wf-1", 0, nil)
	step := model.Step{ID: "s1", Handler: "free-handler", Type: model.StepTypeIO}
	se := model.NewStepExecution(exec.ID, step.ID)

	if err := executor.Execute(context.Background(), exec, step, se); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if se.ActualCost != 0 {
		t.Errorf("expected zero cost, got %f", se.ActualCost)
	}
	if se.Status != model.StepCompleted {
		t.Errorf("expected completed, got %s", se.Status)
	}
}

func TestSetCache(t *testing.T) {
	ms := newMockStore()
	tracker := cost.NewTracker()
	executor := NewExecutor(ms, tracker, slog.Default())

	cache := NewInMemoryStepCache(CacheConfig{
		MaxEntries:          100,
		TTL:                 5 * time.Minute,
		SimilarityThreshold: 0.95,
	})
	executor.SetCache(cache)

	// Verify cache is used by executing a step, then checking cache hit
	executor.RegisterHandler("cached-handler", func(_ context.Context, _ model.Step, _ []byte) ([]byte, float64, error) {
		return []byte(`{"result":"cached"}`), 0.05, nil
	})

	exec := model.NewExecution("wf-1", 0, nil)
	step := model.Step{ID: "s1", Handler: "cached-handler", Type: model.StepTypeInference}
	se := model.NewStepExecution(exec.ID, step.ID)

	if err := executor.Execute(context.Background(), exec, step, se); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if se.Status != model.StepCompleted {
		t.Errorf("expected completed, got %s", se.Status)
	}

	stats := cache.Stats()
	if stats.Misses == 0 {
		t.Error("expected at least one cache miss on first execution")
	}
}

func TestSetCache_Nil(t *testing.T) {
	ms := newMockStore()
	tracker := cost.NewTracker()
	executor := NewExecutor(ms, tracker, slog.Default())

	// SetCache with nil should be a no-op
	executor.SetCache(nil)

	exec := model.NewExecution("wf-1", 0, nil)
	step := model.Step{ID: "s1", Handler: "nonexistent", Type: model.StepTypeIO}
	se := model.NewStepExecution(exec.ID, step.ID)

	// Should still work with default NoOpStepCache
	if err := executor.Execute(context.Background(), exec, step, se); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestExecute_CacheHit(t *testing.T) {
	ms := newMockStore()
	tracker := cost.NewTracker()
	executor := NewExecutor(ms, tracker, slog.Default())

	cache := NewInMemoryStepCache(CacheConfig{
		MaxEntries:          100,
		TTL:                 5 * time.Minute,
		SimilarityThreshold: 0.95,
	})
	executor.SetCache(cache)

	handlerCalls := 0
	executor.RegisterHandler("cacheable", func(_ context.Context, _ model.Step, _ []byte) ([]byte, float64, error) {
		handlerCalls++
		return []byte(`{"result":"computed"}`), 0.10, nil
	})

	exec := model.NewExecution("wf-1", 0, nil)
	step := model.Step{ID: "s1", Handler: "cacheable", Type: model.StepTypeInference}

	// First execution: cache miss
	se1 := model.NewStepExecution(exec.ID, step.ID)
	if err := executor.Execute(context.Background(), exec, step, se1); err != nil {
		t.Fatalf("first execute: %v", err)
	}
	if handlerCalls != 1 {
		t.Errorf("expected 1 handler call, got %d", handlerCalls)
	}
	if se1.ActualCost != 0.10 {
		t.Errorf("expected cost 0.10, got %f", se1.ActualCost)
	}

	// Second execution with same step: cache hit
	se2 := model.NewStepExecution(exec.ID, step.ID)
	if err := executor.Execute(context.Background(), exec, step, se2); err != nil {
		t.Fatalf("second execute: %v", err)
	}
	// Handler should NOT be called again
	if handlerCalls != 1 {
		t.Errorf("expected handler not called again (cache hit), got %d calls", handlerCalls)
	}
	// Cached results should have zero cost
	if se2.ActualCost != 0 {
		t.Errorf("expected zero cost for cached result, got %f", se2.ActualCost)
	}
	if se2.Status != model.StepCompleted {
		t.Errorf("expected completed, got %s", se2.Status)
	}
}
