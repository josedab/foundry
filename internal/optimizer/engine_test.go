package optimizer

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/foundry-ai/foundry/internal/model"
	"github.com/foundry-ai/foundry/internal/store"
)

// mockStore implements store.Store for optimizer testing.
type mockStore struct {
	workflows      map[string]*model.Workflow
	executions     map[string][]*model.Execution
	stepExecutions map[string][]*model.StepExecution
}

func newMockStore() *mockStore {
	return &mockStore{
		workflows:      make(map[string]*model.Workflow),
		executions:     make(map[string][]*model.Execution),
		stepExecutions: make(map[string][]*model.StepExecution),
	}
}

func (m *mockStore) GetWorkflow(_ context.Context, id string) (*model.Workflow, error) {
	wf, ok := m.workflows[id]
	if !ok {
		return nil, fmt.Errorf("not found")
	}
	return wf, nil
}
func (m *mockStore) ListExecutions(_ context.Context, wfID string, limit, _ int) ([]*model.Execution, error) {
	execs := m.executions[wfID]
	if limit > 0 && limit < len(execs) {
		execs = execs[:limit]
	}
	return execs, nil
}
func (m *mockStore) ListStepExecutions(_ context.Context, execID string) ([]*model.StepExecution, error) {
	return m.stepExecutions[execID], nil
}

// Unused interface methods
func (m *mockStore) Migrate(_ context.Context) error                                  { return nil }
func (m *mockStore) CreateWorkflow(_ context.Context, _ *model.Workflow) error         { return nil }
func (m *mockStore) ListWorkflows(_ context.Context, _, _ int) ([]*model.Workflow, error) {
	return nil, nil
}
func (m *mockStore) DeleteWorkflow(_ context.Context, _ string) error                  { return nil }
func (m *mockStore) CountWorkflows(_ context.Context) (int64, error)                   { return 0, nil }
func (m *mockStore) CreateExecution(_ context.Context, _ *model.Execution) error       { return nil }
func (m *mockStore) GetExecution(_ context.Context, _ string) (*model.Execution, error) {
	return nil, nil
}
func (m *mockStore) UpdateExecution(_ context.Context, _ *model.Execution) error       { return nil }
func (m *mockStore) ListRunningExecutions(_ context.Context) ([]*model.Execution, error) {
	return nil, nil
}
func (m *mockStore) CountExecutions(_ context.Context) (int64, error)                  { return 0, nil }
func (m *mockStore) CreateStepExecution(_ context.Context, _ *model.StepExecution) error {
	return nil
}
func (m *mockStore) GetStepExecution(_ context.Context, _ string) (*model.StepExecution, error) {
	return nil, nil
}
func (m *mockStore) GetStepExecutionByStepID(_ context.Context, _, _ string) (*model.StepExecution, error) {
	return nil, nil
}
func (m *mockStore) UpdateStepExecution(_ context.Context, _ *model.StepExecution) error { return nil }
func (m *mockStore) BeginTx(_ context.Context) (store.StoreTx, error) {
	return nil, nil
}
func (m *mockStore) Ping(_ context.Context) error { return nil }
func (m *mockStore) Close() error                 { return nil }

func testLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

func TestEngine_Analyze_EmptyWorkflow(t *testing.T) {
	ms := newMockStore()
	ms.workflows["wf-1"] = &model.Workflow{ID: "wf-1", Name: "test-wf", Steps: nil}
	ms.executions["wf-1"] = nil

	eng := NewEngine(ms, testLogger())
	result, err := eng.Analyze(context.Background(), "wf-1")
	if err != nil {
		t.Fatal(err)
	}
	if result.ExecutionStats.TotalExecutions != 0 {
		t.Errorf("expected 0 executions, got %d", result.ExecutionStats.TotalExecutions)
	}
}

func TestEngine_Analyze_WorkflowNotFound(t *testing.T) {
	ms := newMockStore()
	eng := NewEngine(ms, testLogger())
	_, err := eng.Analyze(context.Background(), "nonexistent")
	if err == nil {
		t.Error("expected error for nonexistent workflow")
	}
}

func TestEngine_Analyze_ModelDowngrade(t *testing.T) {
	ms := newMockStore()
	ms.workflows["wf-1"] = &model.Workflow{
		ID:   "wf-1",
		Name: "test-wf",
		Steps: []model.Step{
			{ID: "s1", Name: "summarize", Config: map[string]interface{}{"model": "gpt-4o"}},
		},
	}

	start := time.Now()
	end := start.Add(time.Second)
	// Create enough executions with high success rate
	for i := 0; i < 10; i++ {
		execID := fmt.Sprintf("exec-%d", i)
		ms.executions["wf-1"] = append(ms.executions["wf-1"], &model.Execution{
			ID:          execID,
			WorkflowID:  "wf-1",
			Status:      model.ExecutionCompleted,
			TotalCost:   0.05,
			StartedAt:   &start,
			CompletedAt: &end,
		})
		ms.stepExecutions[execID] = []*model.StepExecution{
			{ID: "se-" + execID, ExecutionID: execID, StepID: "s1", Status: model.StepCompleted, Attempt: 1, ActualCost: 0.05, StartedAt: &start, CompletedAt: &end},
		}
	}

	eng := NewEngine(ms, testLogger())
	result, err := eng.Analyze(context.Background(), "wf-1")
	if err != nil {
		t.Fatal(err)
	}

	found := false
	for _, s := range result.Suggestions {
		if s.Type == SuggestionModelDowngrade {
			found = true
			if s.SuggestedValue != "gpt-4o-mini" {
				t.Errorf("expected gpt-4o-mini suggestion, got %s", s.SuggestedValue)
			}
		}
	}
	if !found {
		t.Error("expected model downgrade suggestion for gpt-4o")
	}
}

func TestEngine_Analyze_TimeoutTuning(t *testing.T) {
	ms := newMockStore()
	ms.workflows["wf-1"] = &model.Workflow{
		ID:   "wf-1",
		Name: "test-wf",
		Steps: []model.Step{
			{ID: "s1", Name: "fast-step", Timeout: 10 * time.Minute},
		},
	}

	start := time.Now()
	end := start.Add(200 * time.Millisecond) // Very fast step
	for i := 0; i < 10; i++ {
		execID := fmt.Sprintf("exec-%d", i)
		ms.executions["wf-1"] = append(ms.executions["wf-1"], &model.Execution{
			ID: execID, WorkflowID: "wf-1", Status: model.ExecutionCompleted,
			StartedAt: &start, CompletedAt: &end,
		})
		ms.stepExecutions[execID] = []*model.StepExecution{
			{StepID: "s1", Status: model.StepCompleted, Attempt: 1, StartedAt: &start, CompletedAt: &end},
		}
	}

	eng := NewEngine(ms, testLogger())
	result, err := eng.Analyze(context.Background(), "wf-1")
	if err != nil {
		t.Fatal(err)
	}

	found := false
	for _, s := range result.Suggestions {
		if s.Type == SuggestionTimeoutTuning {
			found = true
		}
	}
	if !found {
		t.Error("expected timeout tuning suggestion")
	}
}

func TestEngine_Analyze_BudgetAdjustment(t *testing.T) {
	ms := newMockStore()
	ms.workflows["wf-1"] = &model.Workflow{
		ID: "wf-1", Name: "test-wf", CostBudget: 100.0,
	}

	start := time.Now()
	end := start.Add(time.Second)
	for i := 0; i < 10; i++ {
		execID := fmt.Sprintf("exec-%d", i)
		ms.executions["wf-1"] = append(ms.executions["wf-1"], &model.Execution{
			ID: execID, WorkflowID: "wf-1", Status: model.ExecutionCompleted,
			TotalCost: 0.01, StartedAt: &start, CompletedAt: &end,
		})
	}

	eng := NewEngine(ms, testLogger())
	result, err := eng.Analyze(context.Background(), "wf-1")
	if err != nil {
		t.Fatal(err)
	}

	found := false
	for _, s := range result.Suggestions {
		if s.Type == SuggestionBudgetAdjustment {
			found = true
		}
	}
	if !found {
		t.Error("expected budget adjustment suggestion")
	}
}

func TestComputeExecutionStats_Zero(t *testing.T) {
	eng := NewEngine(newMockStore(), testLogger())
	stats := eng.computeExecutionStats(nil)
	if stats.TotalExecutions != 0 {
		t.Errorf("expected 0, got %d", stats.TotalExecutions)
	}
}

func TestComputeExecutionStats_Mixed(t *testing.T) {
	eng := NewEngine(newMockStore(), testLogger())
	start := time.Now()
	end := start.Add(2 * time.Second)

	execs := []*model.Execution{
		{ID: "e1", Status: model.ExecutionCompleted, TotalCost: 0.10, StartedAt: &start, CompletedAt: &end},
		{ID: "e2", Status: model.ExecutionFailed, TotalCost: 0.05},
	}

	stats := eng.computeExecutionStats(execs)
	if stats.TotalExecutions != 2 {
		t.Errorf("expected 2, got %d", stats.TotalExecutions)
	}
	if stats.SuccessRate != 0.5 {
		t.Errorf("expected 0.5 success rate, got %f", stats.SuccessRate)
	}
	if stats.MaxCostUSD != 0.10 {
		t.Errorf("expected max cost 0.10, got %f", stats.MaxCostUSD)
	}
}

func TestBuildDependencyGraph(t *testing.T) {
	wf := &model.Workflow{
		Steps: []model.Step{
			{ID: "a"},
			{ID: "b", Dependencies: []string{"a"}},
			{ID: "c", Dependencies: []string{"a"}},
		},
	}
	graph := buildDependencyGraph(wf)
	if len(graph["b"]) != 1 || graph["b"][0] != "a" {
		t.Error("expected b depends on a")
	}
}

func TestDependsOn(t *testing.T) {
	graph := map[string][]string{
		"a": {},
		"b": {"a"},
		"c": {"b"},
	}
	if !dependsOn(graph, "c", "a") {
		t.Error("c should transitively depend on a")
	}
	if dependsOn(graph, "a", "c") {
		t.Error("a should not depend on c")
	}
}

func TestHasSameDeps(t *testing.T) {
	a := model.Step{Dependencies: []string{"x", "y"}}
	b := model.Step{Dependencies: []string{"y", "x"}}
	c := model.Step{Dependencies: []string{"x"}}

	if !hasSameDeps(a, b) {
		t.Error("a and b should have same deps")
	}
	if hasSameDeps(a, c) {
		t.Error("a and c should not have same deps")
	}
}
