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

func TestExecution_CreateGetRoundTrip(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()

	wf := model.NewWorkflow("rt-wf", "1.0", []model.Step{
		{ID: "s1", Name: "S1", Type: model.StepTypeCPU, Handler: "noop"},
	})
	s.CreateWorkflow(ctx, wf)

	input := []byte(`{"key":"value"}`)
	exec := model.NewExecution(wf.ID, 5.0, input)
	if err := s.CreateExecution(ctx, exec); err != nil {
		t.Fatal(err)
	}

	got, err := s.GetExecution(ctx, exec.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.ID != exec.ID {
		t.Errorf("expected ID %s, got %s", exec.ID, got.ID)
	}
	if got.WorkflowID != wf.ID {
		t.Errorf("expected workflow ID %s, got %s", wf.ID, got.WorkflowID)
	}
	if got.Status != model.ExecutionPending {
		t.Errorf("expected pending, got %s", got.Status)
	}
	if got.CostBudget != 5.0 {
		t.Errorf("expected budget 5.0, got %f", got.CostBudget)
	}
	if string(got.Input) != string(input) {
		t.Errorf("expected input %s, got %s", input, got.Input)
	}
}

func TestUpdateExecution_VersionConflict(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()

	wf := model.NewWorkflow("conflict-wf", "1.0", []model.Step{
		{ID: "s1", Name: "S1", Type: model.StepTypeCPU, Handler: "noop"},
	})
	s.CreateWorkflow(ctx, wf)

	exec := model.NewExecution(wf.ID, 0, nil)
	s.CreateExecution(ctx, exec)

	// Transition sets previousUpdatedAt
	exec.Transition(model.ExecutionRunning)
	if err := s.UpdateExecution(ctx, exec); err != nil {
		t.Fatalf("first update: %v", err)
	}

	// Now transition again to get a new previousUpdatedAt
	exec.Transition(model.ExecutionSuspended)

	// Directly update the row to simulate a concurrent writer
	s.db.ExecContext(ctx, `UPDATE executions SET updated_at = datetime('now', '+1 minute') WHERE id = ?`, exec.ID)

	err := s.UpdateExecution(ctx, exec)
	if err != ErrConcurrentModification {
		t.Fatalf("expected ErrConcurrentModification, got %v", err)
	}
}

func TestListExecutions_Pagination(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()

	wf := model.NewWorkflow("pag-wf", "1.0", []model.Step{
		{ID: "s1", Name: "S1", Type: model.StepTypeCPU, Handler: "noop"},
	})
	s.CreateWorkflow(ctx, wf)

	for i := 0; i < 5; i++ {
		exec := model.NewExecution(wf.ID, 0, nil)
		s.CreateExecution(ctx, exec)
	}

	// First page
	execs, err := s.ListExecutions(ctx, wf.ID, 3, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(execs) != 3 {
		t.Fatalf("expected 3, got %d", len(execs))
	}

	// Second page
	execs, err = s.ListExecutions(ctx, wf.ID, 10, 3)
	if err != nil {
		t.Fatal(err)
	}
	if len(execs) != 2 {
		t.Fatalf("expected 2, got %d", len(execs))
	}
}

func TestListExecutions_AllWorkflows(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()

	wf1 := model.NewWorkflow("wf1", "1.0", []model.Step{{ID: "s1", Name: "S1", Type: model.StepTypeCPU, Handler: "noop"}})
	wf2 := model.NewWorkflow("wf2", "1.0", []model.Step{{ID: "s1", Name: "S1", Type: model.StepTypeCPU, Handler: "noop"}})
	s.CreateWorkflow(ctx, wf1)
	s.CreateWorkflow(ctx, wf2)
	s.CreateExecution(ctx, model.NewExecution(wf1.ID, 0, nil))
	s.CreateExecution(ctx, model.NewExecution(wf2.ID, 0, nil))

	// Empty workflowID lists all
	execs, err := s.ListExecutions(ctx, "", 10, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(execs) != 2 {
		t.Fatalf("expected 2 executions across all workflows, got %d", len(execs))
	}
}

func TestStepExecution_CreateUpdateRoundTrip(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()

	wf := model.NewWorkflow("step-rt-wf", "1.0", []model.Step{
		{ID: "s1", Name: "S1", Type: model.StepTypeCPU, Handler: "noop"},
	})
	s.CreateWorkflow(ctx, wf)
	exec := model.NewExecution(wf.ID, 0, nil)
	s.CreateExecution(ctx, exec)

	se := model.NewStepExecution(exec.ID, "s1")
	se.Input = []byte(`{"step_input":"data"}`)
	s.CreateStepExecution(ctx, se)

	// Transition and update
	se.TransitionStep(model.StepReady)
	se.TransitionStep(model.StepRunning)
	if err := s.UpdateStepExecution(ctx, se); err != nil {
		t.Fatalf("update step: %v", err)
	}

	got, _ := s.GetStepExecution(ctx, se.ID)
	if got.Status != model.StepRunning {
		t.Errorf("expected running, got %s", got.Status)
	}
	if got.StartedAt == nil {
		t.Error("expected StartedAt to be set")
	}
}

func TestListRunningExecutions(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()

	wf := model.NewWorkflow("run-wf", "1.0", []model.Step{
		{ID: "s1", Name: "S1", Type: model.StepTypeCPU, Handler: "noop"},
	})
	s.CreateWorkflow(ctx, wf)

	// Create one pending and one running
	exec1 := model.NewExecution(wf.ID, 0, nil)
	s.CreateExecution(ctx, exec1)

	exec2 := model.NewExecution(wf.ID, 0, nil)
	exec2.Transition(model.ExecutionRunning)
	s.CreateExecution(ctx, exec2)

	running, err := s.ListRunningExecutions(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(running) != 1 {
		t.Fatalf("expected 1 running execution, got %d", len(running))
	}
	if running[0].Status != model.ExecutionRunning {
		t.Errorf("expected running status, got %s", running[0].Status)
	}
}

func TestGetExecution_NotFound(t *testing.T) {
	s := newTestStore(t)
	_, err := s.GetExecution(context.Background(), "nonexistent-id")
	if err == nil {
		t.Fatal("expected error for nonexistent execution")
	}
}

func TestDeleteWorkflow_NotFound(t *testing.T) {
	s := newTestStore(t)
	err := s.DeleteWorkflow(context.Background(), "nonexistent-id")
	if err == nil {
		t.Fatal("expected error for nonexistent workflow")
	}
}

func TestCountWorkflows(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()

	count, _ := s.CountWorkflows(ctx)
	if count != 0 {
		t.Fatalf("expected 0, got %d", count)
	}

	wf := model.NewWorkflow("cnt-wf", "1.0", []model.Step{{ID: "s1", Name: "S1", Type: model.StepTypeCPU, Handler: "noop"}})
	s.CreateWorkflow(ctx, wf)

	count, _ = s.CountWorkflows(ctx)
	if count != 1 {
		t.Fatalf("expected 1, got %d", count)
	}
}

func TestCountExecutions(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()

	count, _ := s.CountExecutions(ctx)
	if count != 0 {
		t.Fatalf("expected 0, got %d", count)
	}

	wf := model.NewWorkflow("cnt-exec-wf", "1.0", []model.Step{{ID: "s1", Name: "S1", Type: model.StepTypeCPU, Handler: "noop"}})
	s.CreateWorkflow(ctx, wf)
	s.CreateExecution(ctx, model.NewExecution(wf.ID, 0, nil))

	count, _ = s.CountExecutions(ctx)
	if count != 1 {
		t.Fatalf("expected 1, got %d", count)
	}
}

func TestGetStepExecutionByStepID(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()

	wf := model.NewWorkflow("by-step-wf", "1.0", []model.Step{
		{ID: "s1", Name: "S1", Type: model.StepTypeCPU, Handler: "noop"},
		{ID: "s2", Name: "S2", Type: model.StepTypeCPU, Handler: "noop"},
	})
	s.CreateWorkflow(ctx, wf)
	exec := model.NewExecution(wf.ID, 0, nil)
	s.CreateExecution(ctx, exec)

	se1 := model.NewStepExecution(exec.ID, "s1")
	se2 := model.NewStepExecution(exec.ID, "s2")
	s.CreateStepExecution(ctx, se1)
	s.CreateStepExecution(ctx, se2)

	got, err := s.GetStepExecutionByStepID(ctx, exec.ID, "s2")
	if err != nil {
		t.Fatal(err)
	}
	if got.StepID != "s2" {
		t.Errorf("expected s2, got %s", got.StepID)
	}
}

func TestUpdateStepExecution_VersionConflict(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()

	wf := model.NewWorkflow("step-conflict-wf", "1.0", []model.Step{
		{ID: "s1", Name: "S1", Type: model.StepTypeCPU, Handler: "noop"},
	})
	s.CreateWorkflow(ctx, wf)
	exec := model.NewExecution(wf.ID, 0, nil)
	s.CreateExecution(ctx, exec)

	se := model.NewStepExecution(exec.ID, "s1")
	s.CreateStepExecution(ctx, se)

	// First update
	se.TransitionStep(model.StepReady)
	s.UpdateStepExecution(ctx, se)

	// Transition again
	se.TransitionStep(model.StepRunning)

	// Directly update the row to simulate a concurrent writer
	s.db.ExecContext(ctx, `UPDATE step_executions SET updated_at = datetime('now', '+1 minute') WHERE id = ?`, se.ID)

	err := s.UpdateStepExecution(ctx, se)
	if err != ErrConcurrentModification {
		t.Fatalf("expected ErrConcurrentModification, got %v", err)
	}
}

func TestGetWorkflow_NotFound_ErrorPath(t *testing.T) {
	s := newTestStore(t)
	_, err := s.GetWorkflow(context.Background(), "nonexistent-id")
	if err == nil {
		t.Error("expected error for nonexistent workflow")
	}
}

func TestGetExecution_NotFound_ErrorPath(t *testing.T) {
	s := newTestStore(t)
	_, err := s.GetExecution(context.Background(), "nonexistent-id")
	if err == nil {
		t.Error("expected error for nonexistent execution")
	}
}

func TestGetStepExecution_NotFound(t *testing.T) {
	s := newTestStore(t)
	_, err := s.GetStepExecution(context.Background(), "nonexistent-id")
	if err == nil {
		t.Error("expected error for nonexistent step execution")
	}
}

func TestGetStepExecutionByStepID_NotFound(t *testing.T) {
	s := newTestStore(t)
	_, err := s.GetStepExecutionByStepID(context.Background(), "exec-id", "step-id")
	if err == nil {
		t.Error("expected error for nonexistent step execution")
	}
}

func TestDeleteWorkflow_NotFound_ErrorPath(t *testing.T) {
	s := newTestStore(t)
	err := s.DeleteWorkflow(context.Background(), "nonexistent-id")
	if err == nil {
		t.Error("expected error for deleting nonexistent workflow")
	}
}

func TestListWorkflows_CancelledContext(t *testing.T) {
	s := newTestStore(t)

	ctx, cancel := context.WithCancel(context.Background())
	cancel() // cancel immediately

	_, err := s.ListWorkflows(ctx, 10, 0)
	if err == nil {
		t.Error("expected error for cancelled context")
	}
}

func TestGetWorkflow_CancelledContext(t *testing.T) {
	s := newTestStore(t)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	_, err := s.GetWorkflow(ctx, "some-id")
	if err == nil {
		t.Error("expected error for cancelled context")
	}
}

func TestCountWorkflows_CancelledContext(t *testing.T) {
	s := newTestStore(t)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	_, err := s.CountWorkflows(ctx)
	if err == nil {
		t.Error("expected error for cancelled context")
	}
}

func TestListExecutions_CancelledContext(t *testing.T) {
	s := newTestStore(t)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	_, err := s.ListExecutions(ctx, "", 10, 0)
	if err == nil {
		t.Error("expected error for cancelled context")
	}
}

func TestCountExecutions_CancelledContext(t *testing.T) {
	s := newTestStore(t)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	_, err := s.CountExecutions(ctx)
	if err == nil {
		t.Error("expected error for cancelled context")
	}
}

func TestListRunningExecutions_CancelledContext(t *testing.T) {
	s := newTestStore(t)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	_, err := s.ListRunningExecutions(ctx)
	if err == nil {
		t.Error("expected error for cancelled context")
	}
}

func TestListStepExecutions_CancelledContext(t *testing.T) {
	s := newTestStore(t)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	_, err := s.ListStepExecutions(ctx, "exec-id")
	if err == nil {
		t.Error("expected error for cancelled context")
	}
}

func TestCreateWorkflow_CancelledContext(t *testing.T) {
	s := newTestStore(t)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	wf := model.NewWorkflow("test", "1.0", []model.Step{{ID: "s1", Type: model.StepTypeInference}})
	err := s.CreateWorkflow(ctx, wf)
	if err == nil {
		t.Error("expected error for cancelled context")
	}
}

func TestGetWorkflow_CorruptJSON(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()

	// Insert a workflow with corrupt JSON in the definition column
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO workflows (id, name, version, description, cost_budget, definition, created_at, updated_at)
		 VALUES (?, ?, ?, ?, ?, ?, datetime('now'), datetime('now'))`,
		"corrupt-id", "corrupt-wf", "1.0", "", 0, "not-valid-json",
	)
	if err != nil {
		t.Fatalf("inserting corrupt workflow: %v", err)
	}

	_, err = s.GetWorkflow(ctx, "corrupt-id")
	if err == nil {
		t.Error("expected error for corrupt JSON in definition")
	}
}

func TestListWorkflows_Empty(t *testing.T) {
	s := newTestStore(t)

	wfs, err := s.ListWorkflows(context.Background(), 10, 0)
	if err != nil {
		t.Fatalf("ListWorkflows: %v", err)
	}
	if wfs != nil && len(wfs) != 0 {
		t.Errorf("expected empty list, got %d", len(wfs))
	}
}

func TestListRunningExecutions_Empty(t *testing.T) {
	s := newTestStore(t)

	execs, err := s.ListRunningExecutions(context.Background())
	if err != nil {
		t.Fatalf("ListRunningExecutions: %v", err)
	}
	if execs != nil && len(execs) != 0 {
		t.Errorf("expected empty list, got %d", len(execs))
	}
}

func TestListExecutions_WithAndWithoutWorkflowID(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()

	// Create workflow and execution
	wf := model.NewWorkflow("test", "1.0", []model.Step{{ID: "s1", Type: model.StepTypeInference}})
	_ = s.CreateWorkflow(ctx, wf)
	exec := model.NewExecution(wf.ID, 5.0, nil)
	_ = s.CreateExecution(ctx, exec)

	// List all
	execs, err := s.ListExecutions(ctx, "", 10, 0)
	if err != nil {
		t.Fatalf("ListExecutions all: %v", err)
	}
	if len(execs) != 1 {
		t.Errorf("expected 1 execution, got %d", len(execs))
	}

	// List by workflow
	execs, err = s.ListExecutions(ctx, wf.ID, 10, 0)
	if err != nil {
		t.Fatalf("ListExecutions by wf: %v", err)
	}
	if len(execs) != 1 {
		t.Errorf("expected 1 execution, got %d", len(execs))
	}

	// List by wrong workflow
	execs, err = s.ListExecutions(ctx, "wrong-id", 10, 0)
	if err != nil {
		t.Fatalf("ListExecutions wrong wf: %v", err)
	}
	if len(execs) != 0 {
		t.Errorf("expected 0 executions, got %d", len(execs))
	}
}
