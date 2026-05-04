package store

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/foundry-ai/foundry/internal/model"
)

// newTestPostgresStore creates a PostgresStore for integration tests.
// Requires FOUNDRY_TEST_POSTGRES_URL env var (e.g. "postgres://foundry:foundry@localhost:5432/foundry_test?sslmode=disable").
func newTestPostgresStore(t *testing.T) *PostgresStore {
	t.Helper()
	connStr := os.Getenv("FOUNDRY_TEST_POSTGRES_URL")
	if connStr == "" {
		t.Skip("FOUNDRY_TEST_POSTGRES_URL not set; skipping PostgreSQL integration test")
	}

	s, err := NewPostgresStore(context.Background(), connStr)
	if err != nil {
		t.Fatalf("NewPostgresStore: %v", err)
	}
	t.Cleanup(func() { s.Close() })

	ctx := context.Background()
	if err := s.Migrate(ctx); err != nil {
		t.Fatalf("migrate: %v", err)
	}

	// Clean tables before each test
	s.db.ExecContext(ctx, `DELETE FROM step_executions`)
	s.db.ExecContext(ctx, `DELETE FROM executions`)
	s.db.ExecContext(ctx, `DELETE FROM workflows`)

	return s
}

func TestPostgres_ConnectionPooling(t *testing.T) {
	connStr := os.Getenv("FOUNDRY_TEST_POSTGRES_URL")
	if connStr == "" {
		t.Skip("FOUNDRY_TEST_POSTGRES_URL not set")
	}

	s, err := NewPostgresStore(context.Background(), connStr)
	if err != nil {
		t.Fatalf("NewPostgresStore: %v", err)
	}
	defer s.Close()

	stats := s.db.Stats()
	if stats.MaxOpenConnections != 25 {
		t.Errorf("expected max open conns 25, got %d", stats.MaxOpenConnections)
	}

	if err := s.Ping(context.Background()); err != nil {
		t.Fatalf("ping: %v", err)
	}
}

func TestPostgres_NewPostgresStore_InvalidConnStr(t *testing.T) {
	_, err := NewPostgresStore(context.Background(), "postgres://invalid:invalid@localhost:1/nonexistent?connect_timeout=1")
	if err == nil {
		t.Fatal("expected error for invalid connection string")
	}
}

func TestPostgres_MigrateIdempotent(t *testing.T) {
	s := newTestPostgresStore(t)
	ctx := context.Background()
	if err := s.Migrate(ctx); err != nil {
		t.Fatalf("second migrate: %v", err)
	}
}

func TestPostgres_WorkflowRoundTrip(t *testing.T) {
	s := newTestPostgresStore(t)
	ctx := context.Background()

	wf := model.NewWorkflow("pg-test-wf", "1.0.0", []model.Step{
		{ID: "step1", Name: "Step 1", Type: model.StepTypeInference, Handler: "llm"},
		{ID: "step2", Name: "Step 2", Type: model.StepTypeIO, Handler: "http", Dependencies: []string{"step1"}},
	})
	wf.Description = "A PostgreSQL test workflow"
	wf.CostBudget = 5.0

	if err := s.CreateWorkflow(ctx, wf); err != nil {
		t.Fatalf("create: %v", err)
	}

	got, err := s.GetWorkflow(ctx, wf.ID)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if got.Name != wf.Name {
		t.Errorf("name: want %s, got %s", wf.Name, got.Name)
	}
	if got.Version != wf.Version {
		t.Errorf("version: want %s, got %s", wf.Version, got.Version)
	}
	if got.Description != wf.Description {
		t.Errorf("description: want %q, got %q", wf.Description, got.Description)
	}
	if got.CostBudget != wf.CostBudget {
		t.Errorf("cost budget: want %f, got %f", wf.CostBudget, got.CostBudget)
	}
	if len(got.Steps) != 2 {
		t.Fatalf("steps: want 2, got %d", len(got.Steps))
	}
	if got.Steps[0].ID != "step1" || got.Steps[1].ID != "step2" {
		t.Errorf("step IDs mismatch")
	}
	if len(got.Steps[1].Dependencies) != 1 || got.Steps[1].Dependencies[0] != "step1" {
		t.Errorf("step2 dependencies: want [step1], got %v", got.Steps[1].Dependencies)
	}
}

func TestPostgres_ExecutionRoundTrip(t *testing.T) {
	s := newTestPostgresStore(t)
	ctx := context.Background()

	wf := model.NewWorkflow("pg-exec-wf", "1.0", []model.Step{
		{ID: "s1", Name: "S1", Type: model.StepTypeCPU, Handler: "noop"},
	})
	s.CreateWorkflow(ctx, wf)

	input := []byte(`{"key":"value"}`)
	exec := model.NewExecution(wf.ID, 10.0, input)
	if err := s.CreateExecution(ctx, exec); err != nil {
		t.Fatalf("create: %v", err)
	}

	got, err := s.GetExecution(ctx, exec.ID)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if got.WorkflowID != wf.ID {
		t.Errorf("workflow ID: want %s, got %s", wf.ID, got.WorkflowID)
	}
	if got.Status != model.ExecutionPending {
		t.Errorf("status: want pending, got %s", got.Status)
	}
	if got.CostBudget != 10.0 {
		t.Errorf("budget: want 10.0, got %f", got.CostBudget)
	}
	if string(got.Input) != string(input) {
		t.Errorf("input: want %s, got %s", input, got.Input)
	}
}

func TestPostgres_UpdateExecution_OptimisticLocking(t *testing.T) {
	s := newTestPostgresStore(t)
	ctx := context.Background()

	wf := model.NewWorkflow("pg-lock-wf", "1.0", []model.Step{
		{ID: "s1", Name: "S1", Type: model.StepTypeCPU, Handler: "noop"},
	})
	s.CreateWorkflow(ctx, wf)

	exec := model.NewExecution(wf.ID, 0, nil)
	s.CreateExecution(ctx, exec)

	exec.Transition(model.ExecutionRunning)
	if err := s.UpdateExecution(ctx, exec); err != nil {
		t.Fatalf("first update: %v", err)
	}

	exec.Transition(model.ExecutionSuspended)

	// Simulate concurrent writer
	s.db.ExecContext(ctx, `UPDATE executions SET updated_at = NOW() + INTERVAL '1 minute' WHERE id = $1`, exec.ID)

	err := s.UpdateExecution(ctx, exec)
	if err != ErrConcurrentModification {
		t.Fatalf("expected ErrConcurrentModification, got %v", err)
	}
}

func TestPostgres_BeginTx_CommitRollback(t *testing.T) {
	s := newTestPostgresStore(t)
	ctx := context.Background()

	// Test Commit
	tx, err := s.BeginTx(ctx)
	if err != nil {
		t.Fatalf("begin tx: %v", err)
	}

	wf := model.NewWorkflow("pg-tx-wf", "1.0", []model.Step{
		{ID: "s1", Name: "S1", Type: model.StepTypeCPU, Handler: "noop"},
	})
	if err := tx.CreateWorkflow(ctx, wf); err != nil {
		tx.Rollback()
		t.Fatalf("create in tx: %v", err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatalf("commit: %v", err)
	}

	// Should be visible after commit
	got, err := s.GetWorkflow(ctx, wf.ID)
	if err != nil {
		t.Fatalf("get after commit: %v", err)
	}
	if got.ID != wf.ID {
		t.Errorf("expected wf ID %s, got %s", wf.ID, got.ID)
	}

	// Test Rollback
	tx2, err := s.BeginTx(ctx)
	if err != nil {
		t.Fatalf("begin tx2: %v", err)
	}

	wf2 := model.NewWorkflow("pg-tx-wf2", "1.0", []model.Step{
		{ID: "s1", Name: "S1", Type: model.StepTypeCPU, Handler: "noop"},
	})
	if err := tx2.CreateWorkflow(ctx, wf2); err != nil {
		t.Fatalf("create in tx2: %v", err)
	}
	if err := tx2.Rollback(); err != nil {
		t.Fatalf("rollback: %v", err)
	}

	// Should NOT be visible after rollback
	_, err = s.GetWorkflow(ctx, wf2.ID)
	if err == nil {
		t.Fatal("expected error for rolled-back workflow, got nil")
	}
}

func TestPostgres_BeginTx_NestedNotSupported(t *testing.T) {
	s := newTestPostgresStore(t)
	ctx := context.Background()

	tx, err := s.BeginTx(ctx)
	if err != nil {
		t.Fatalf("begin tx: %v", err)
	}
	defer tx.Rollback()

	_, err = tx.BeginTx(ctx)
	if err == nil {
		t.Fatal("expected error for nested transaction")
	}
}

func TestPostgres_ListExecutions_WorkflowFilter(t *testing.T) {
	s := newTestPostgresStore(t)
	ctx := context.Background()

	wf1 := model.NewWorkflow("pg-filter-wf1", "1.0", []model.Step{{ID: "s1", Name: "S1", Type: model.StepTypeCPU, Handler: "noop"}})
	wf2 := model.NewWorkflow("pg-filter-wf2", "1.0", []model.Step{{ID: "s1", Name: "S1", Type: model.StepTypeCPU, Handler: "noop"}})
	s.CreateWorkflow(ctx, wf1)
	s.CreateWorkflow(ctx, wf2)

	s.CreateExecution(ctx, model.NewExecution(wf1.ID, 0, nil))
	s.CreateExecution(ctx, model.NewExecution(wf1.ID, 0, nil))
	s.CreateExecution(ctx, model.NewExecution(wf2.ID, 0, nil))

	// Filter by wf1
	execs, err := s.ListExecutions(ctx, wf1.ID, 10, 0)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(execs) != 2 {
		t.Errorf("expected 2 executions for wf1, got %d", len(execs))
	}

	// All workflows (empty filter)
	all, err := s.ListExecutions(ctx, "", 10, 0)
	if err != nil {
		t.Fatalf("list all: %v", err)
	}
	if len(all) != 3 {
		t.Errorf("expected 3 total executions, got %d", len(all))
	}
}

func TestPostgres_ListExecutions_Pagination(t *testing.T) {
	s := newTestPostgresStore(t)
	ctx := context.Background()

	wf := model.NewWorkflow("pg-pag-wf", "1.0", []model.Step{{ID: "s1", Name: "S1", Type: model.StepTypeCPU, Handler: "noop"}})
	s.CreateWorkflow(ctx, wf)

	for i := 0; i < 5; i++ {
		s.CreateExecution(ctx, model.NewExecution(wf.ID, 0, nil))
		time.Sleep(time.Millisecond) // ensure distinct created_at
	}

	page1, _ := s.ListExecutions(ctx, wf.ID, 3, 0)
	if len(page1) != 3 {
		t.Errorf("page1: expected 3, got %d", len(page1))
	}

	page2, _ := s.ListExecutions(ctx, wf.ID, 10, 3)
	if len(page2) != 2 {
		t.Errorf("page2: expected 2, got %d", len(page2))
	}
}

func TestPostgres_NullStringNullTimeHandling(t *testing.T) {
	s := newTestPostgresStore(t)
	ctx := context.Background()

	wf := model.NewWorkflow("pg-null-wf", "1.0", []model.Step{{ID: "s1", Name: "S1", Type: model.StepTypeCPU, Handler: "noop"}})
	s.CreateWorkflow(ctx, wf)

	// Execution with nil input, nil startedAt, nil completedAt
	exec := model.NewExecution(wf.ID, 0, nil)
	s.CreateExecution(ctx, exec)

	got, err := s.GetExecution(ctx, exec.ID)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if got.Input != nil {
		t.Errorf("expected nil input, got %s", got.Input)
	}
	if got.Output != nil {
		t.Errorf("expected nil output, got %s", got.Output)
	}
	if got.StartedAt != nil {
		t.Errorf("expected nil startedAt")
	}
	if got.CompletedAt != nil {
		t.Errorf("expected nil completedAt")
	}
}

func TestPostgres_StepExecutionCRUD(t *testing.T) {
	s := newTestPostgresStore(t)
	ctx := context.Background()

	wf := model.NewWorkflow("pg-step-wf", "1.0", []model.Step{
		{ID: "s1", Name: "S1", Type: model.StepTypeCPU, Handler: "noop"},
	})
	s.CreateWorkflow(ctx, wf)
	exec := model.NewExecution(wf.ID, 0, nil)
	s.CreateExecution(ctx, exec)

	se := model.NewStepExecution(exec.ID, "s1")
	se.Input = []byte(`{"step":"data"}`)
	if err := s.CreateStepExecution(ctx, se); err != nil {
		t.Fatalf("create step: %v", err)
	}

	got, err := s.GetStepExecution(ctx, se.ID)
	if err != nil {
		t.Fatalf("get step: %v", err)
	}
	if got.StepID != "s1" {
		t.Errorf("step ID: want s1, got %s", got.StepID)
	}
	if got.Status != model.StepPending {
		t.Errorf("status: want pending, got %s", got.Status)
	}

	// GetStepExecutionByStepID
	got2, err := s.GetStepExecutionByStepID(ctx, exec.ID, "s1")
	if err != nil {
		t.Fatalf("get by step ID: %v", err)
	}
	if got2.ID != se.ID {
		t.Errorf("expected same step exec ID")
	}

	// Update
	se.TransitionStep(model.StepReady)
	se.TransitionStep(model.StepRunning)
	if err := s.UpdateStepExecution(ctx, se); err != nil {
		t.Fatalf("update step: %v", err)
	}

	got3, _ := s.GetStepExecution(ctx, se.ID)
	if got3.Status != model.StepRunning {
		t.Errorf("expected running, got %s", got3.Status)
	}

	// List
	steps, err := s.ListStepExecutions(ctx, exec.ID)
	if err != nil {
		t.Fatalf("list steps: %v", err)
	}
	if len(steps) != 1 {
		t.Errorf("expected 1, got %d", len(steps))
	}
}

func TestPostgres_ListRunningExecutions(t *testing.T) {
	s := newTestPostgresStore(t)
	ctx := context.Background()

	wf := model.NewWorkflow("pg-run-wf", "1.0", []model.Step{{ID: "s1", Name: "S1", Type: model.StepTypeCPU, Handler: "noop"}})
	s.CreateWorkflow(ctx, wf)

	exec1 := model.NewExecution(wf.ID, 0, nil)
	s.CreateExecution(ctx, exec1)

	exec2 := model.NewExecution(wf.ID, 0, nil)
	exec2.Transition(model.ExecutionRunning)
	s.CreateExecution(ctx, exec2)

	running, err := s.ListRunningExecutions(ctx)
	if err != nil {
		t.Fatalf("list running: %v", err)
	}
	if len(running) != 1 {
		t.Fatalf("expected 1 running, got %d", len(running))
	}
	if running[0].Status != model.ExecutionRunning {
		t.Errorf("expected running, got %s", running[0].Status)
	}
}

func TestPostgres_CountWorkflowsAndExecutions(t *testing.T) {
	s := newTestPostgresStore(t)
	ctx := context.Background()

	cnt, _ := s.CountWorkflows(ctx)
	if cnt != 0 {
		t.Errorf("expected 0 workflows, got %d", cnt)
	}

	wf := model.NewWorkflow("pg-cnt-wf", "1.0", []model.Step{{ID: "s1", Name: "S1", Type: model.StepTypeCPU, Handler: "noop"}})
	s.CreateWorkflow(ctx, wf)

	cnt, _ = s.CountWorkflows(ctx)
	if cnt != 1 {
		t.Errorf("expected 1 workflow, got %d", cnt)
	}

	ecnt, _ := s.CountExecutions(ctx)
	if ecnt != 0 {
		t.Errorf("expected 0 executions, got %d", ecnt)
	}

	s.CreateExecution(ctx, model.NewExecution(wf.ID, 0, nil))
	ecnt, _ = s.CountExecutions(ctx)
	if ecnt != 1 {
		t.Errorf("expected 1 execution, got %d", ecnt)
	}
}

func TestPostgres_DeleteWorkflow(t *testing.T) {
	s := newTestPostgresStore(t)
	ctx := context.Background()

	wf := model.NewWorkflow("pg-del-wf", "1.0", []model.Step{{ID: "s1", Name: "S1", Type: model.StepTypeCPU, Handler: "noop"}})
	s.CreateWorkflow(ctx, wf)

	if err := s.DeleteWorkflow(ctx, wf.ID); err != nil {
		t.Fatalf("delete: %v", err)
	}

	_, err := s.GetWorkflow(ctx, wf.ID)
	if err == nil {
		t.Fatal("expected error for deleted workflow")
	}

	// Delete non-existent
	err = s.DeleteWorkflow(ctx, "nonexistent")
	if err == nil {
		t.Fatal("expected error for nonexistent workflow")
	}
}

func TestPostgres_ListWorkflows(t *testing.T) {
	s := newTestPostgresStore(t)
	ctx := context.Background()

	for i := 0; i < 3; i++ {
		wf := model.NewWorkflow("pg-list-wf", "1.0", []model.Step{{ID: "s1", Name: "S1", Type: model.StepTypeCPU, Handler: "noop"}})
		s.CreateWorkflow(ctx, wf)
		time.Sleep(time.Millisecond)
	}

	wfs, err := s.ListWorkflows(ctx, 2, 0)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(wfs) != 2 {
		t.Errorf("expected 2, got %d", len(wfs))
	}

	wfs, _ = s.ListWorkflows(ctx, 10, 2)
	if len(wfs) != 1 {
		t.Errorf("expected 1 with offset 2, got %d", len(wfs))
	}
}
