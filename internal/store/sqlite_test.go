package store

import (
	"context"
	"os"
	"testing"

	"github.com/foundry-ai/foundry/internal/model"
)

func newTestStore(t *testing.T) *SQLiteStore {
	t.Helper()
	f, err := os.CreateTemp("", "foundry-test-*.db")
	if err != nil {
		t.Fatal(err)
	}
	path := f.Name()
	f.Close()
	t.Cleanup(func() { os.Remove(path) })

	s, err := NewSQLiteStore(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })

	ctx := context.Background()
	if err := s.Migrate(ctx); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	return s
}

func TestMigrate(t *testing.T) {
	s := newTestStore(t)
	// Running Migrate again should be idempotent
	if err := s.Migrate(context.Background()); err != nil {
		t.Fatalf("second migrate failed: %v", err)
	}
}

func TestPing(t *testing.T) {
	s := newTestStore(t)
	if err := s.Ping(context.Background()); err != nil {
		t.Fatalf("ping failed: %v", err)
	}
}

func TestWorkflow_CRUD(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()

	wf := model.NewWorkflow("test-workflow", "1.0.0", []model.Step{
		{ID: "step1", Name: "Step 1", Type: model.StepTypeInference, Handler: "llm"},
		{ID: "step2", Name: "Step 2", Type: model.StepTypeIO, Handler: "http", Dependencies: []string{"step1"}},
	})
	wf.Description = "A test workflow"
	wf.CostBudget = 5.0

	// Create
	if err := s.CreateWorkflow(ctx, wf); err != nil {
		t.Fatalf("create workflow: %v", err)
	}

	// Get
	got, err := s.GetWorkflow(ctx, wf.ID)
	if err != nil {
		t.Fatalf("get workflow: %v", err)
	}
	if got.Name != wf.Name {
		t.Fatalf("expected name %s, got %s", wf.Name, got.Name)
	}
	if got.Version != wf.Version {
		t.Fatalf("expected version %s, got %s", wf.Version, got.Version)
	}
	if got.Description != wf.Description {
		t.Fatalf("expected description %q, got %q", wf.Description, got.Description)
	}
	if got.CostBudget != wf.CostBudget {
		t.Fatalf("expected cost budget %f, got %f", wf.CostBudget, got.CostBudget)
	}
	if len(got.Steps) != 2 {
		t.Fatalf("expected 2 steps, got %d", len(got.Steps))
	}
	if got.Steps[0].ID != "step1" {
		t.Fatalf("expected step1, got %s", got.Steps[0].ID)
	}
	if len(got.Steps[1].Dependencies) != 1 || got.Steps[1].Dependencies[0] != "step1" {
		t.Fatalf("expected step2 to depend on step1, got %v", got.Steps[1].Dependencies)
	}

	// List
	wfs, err := s.ListWorkflows(ctx, 10, 0)
	if err != nil {
		t.Fatalf("list workflows: %v", err)
	}
	if len(wfs) != 1 {
		t.Fatalf("expected 1 workflow, got %d", len(wfs))
	}
}

func TestGetWorkflow_NotFound(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()

	_, err := s.GetWorkflow(ctx, "nonexistent-id")
	if err == nil {
		t.Fatal("expected error for nonexistent workflow, got nil")
	}
}

func TestExecution_CRUD(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()

	// Create a workflow first
	wf := model.NewWorkflow("exec-test-wf", "1.0.0", []model.Step{
		{ID: "s1", Name: "S1", Type: model.StepTypeCPU, Handler: "noop"},
	})
	if err := s.CreateWorkflow(ctx, wf); err != nil {
		t.Fatalf("create workflow: %v", err)
	}

	exec := model.NewExecution(wf.ID, 10.0, []byte(`{"input":"data"}`))

	// Create
	if err := s.CreateExecution(ctx, exec); err != nil {
		t.Fatalf("create execution: %v", err)
	}

	// Get
	got, err := s.GetExecution(ctx, exec.ID)
	if err != nil {
		t.Fatalf("get execution: %v", err)
	}
	if got.WorkflowID != wf.ID {
		t.Fatalf("expected workflow ID %s, got %s", wf.ID, got.WorkflowID)
	}
	if got.Status != model.ExecutionPending {
		t.Fatalf("expected pending status, got %s", got.Status)
	}
	if got.CostBudget != 10.0 {
		t.Fatalf("expected cost budget 10.0, got %f", got.CostBudget)
	}

	// Update
	if err := exec.Transition(model.ExecutionRunning); err != nil {
		t.Fatalf("transition execution: %v", err)
	}
	if err := s.UpdateExecution(ctx, exec); err != nil {
		t.Fatalf("update execution: %v", err)
	}
	got, err = s.GetExecution(ctx, exec.ID)
	if err != nil {
		t.Fatalf("get after update: %v", err)
	}
	if got.Status != model.ExecutionRunning {
		t.Fatalf("expected running status after update, got %s", got.Status)
	}
	if got.StartedAt == nil {
		t.Fatal("expected StartedAt to be set after update")
	}

	// List
	execs, err := s.ListExecutions(ctx, wf.ID, 10, 0)
	if err != nil {
		t.Fatalf("list executions: %v", err)
	}
	if len(execs) != 1 {
		t.Fatalf("expected 1 execution, got %d", len(execs))
	}
}

func TestStepExecution_CRUD(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()

	// Setup workflow and execution
	wf := model.NewWorkflow("step-test-wf", "1.0.0", []model.Step{
		{ID: "s1", Name: "S1", Type: model.StepTypeCPU, Handler: "noop"},
	})
	if err := s.CreateWorkflow(ctx, wf); err != nil {
		t.Fatal(err)
	}
	exec := model.NewExecution(wf.ID, 0, nil)
	if err := s.CreateExecution(ctx, exec); err != nil {
		t.Fatal(err)
	}

	se := model.NewStepExecution(exec.ID, "s1")

	// Create
	if err := s.CreateStepExecution(ctx, se); err != nil {
		t.Fatalf("create step execution: %v", err)
	}

	// Get
	got, err := s.GetStepExecution(ctx, se.ID)
	if err != nil {
		t.Fatalf("get step execution: %v", err)
	}
	if got.ExecutionID != exec.ID {
		t.Fatalf("expected execution ID %s, got %s", exec.ID, got.ExecutionID)
	}
	if got.StepID != "s1" {
		t.Fatalf("expected step ID s1, got %s", got.StepID)
	}
	if got.Status != model.StepPending {
		t.Fatalf("expected pending status, got %s", got.Status)
	}
	if got.Attempt != 1 {
		t.Fatalf("expected attempt 1, got %d", got.Attempt)
	}

	// Update
	if err := se.TransitionStep(model.StepReady); err != nil {
		t.Fatalf("transition step to ready: %v", err)
	}
	if err := se.TransitionStep(model.StepRunning); err != nil {
		t.Fatalf("transition step to running: %v", err)
	}
	if err := s.UpdateStepExecution(ctx, se); err != nil {
		t.Fatalf("update step execution: %v", err)
	}
	got, err = s.GetStepExecution(ctx, se.ID)
	if err != nil {
		t.Fatalf("get after update: %v", err)
	}
	if got.Status != model.StepRunning {
		t.Fatalf("expected running status after update, got %s", got.Status)
	}

	// List
	steps, err := s.ListStepExecutions(ctx, exec.ID)
	if err != nil {
		t.Fatalf("list step executions: %v", err)
	}
	if len(steps) != 1 {
		t.Fatalf("expected 1 step execution, got %d", len(steps))
	}
}

func TestListWorkflows_Pagination(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()

	for i := 0; i < 5; i++ {
		wf := model.NewWorkflow("wf", "1.0", []model.Step{
			{ID: "s1", Name: "S1", Type: model.StepTypeCPU, Handler: "noop"},
		})
		if err := s.CreateWorkflow(ctx, wf); err != nil {
			t.Fatal(err)
		}
	}

	wfs, err := s.ListWorkflows(ctx, 3, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(wfs) != 3 {
		t.Fatalf("expected 3 workflows with limit 3, got %d", len(wfs))
	}

	wfs, err = s.ListWorkflows(ctx, 10, 3)
	if err != nil {
		t.Fatal(err)
	}
	if len(wfs) != 2 {
		t.Fatalf("expected 2 workflows with offset 3, got %d", len(wfs))
	}
}

func TestListExecutions_FilterByWorkflow(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()

	wf1 := model.NewWorkflow("wf1", "1.0", []model.Step{
		{ID: "s1", Name: "S1", Type: model.StepTypeCPU, Handler: "noop"},
	})
	wf2 := model.NewWorkflow("wf2", "1.0", []model.Step{
		{ID: "s1", Name: "S1", Type: model.StepTypeCPU, Handler: "noop"},
	})
	s.CreateWorkflow(ctx, wf1)
	s.CreateWorkflow(ctx, wf2)

	e1 := model.NewExecution(wf1.ID, 0, nil)
	e2 := model.NewExecution(wf2.ID, 0, nil)
	s.CreateExecution(ctx, e1)
	s.CreateExecution(ctx, e2)

	execs, err := s.ListExecutions(ctx, wf1.ID, 10, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(execs) != 1 {
		t.Fatalf("expected 1 execution for wf1, got %d", len(execs))
	}
	if execs[0].WorkflowID != wf1.ID {
		t.Fatalf("expected workflow ID %s, got %s", wf1.ID, execs[0].WorkflowID)
	}
}
