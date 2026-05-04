package api

import (
	"context"
	"log/slog"
	"os"
	"testing"

	"github.com/foundry-ai/foundry/internal/cost"
	"github.com/foundry-ai/foundry/internal/engine"
	"github.com/foundry-ai/foundry/internal/store"
	"github.com/foundry-ai/foundry/internal/worker"
)

func setupTestHandlers(t *testing.T) (*Handlers, *store.SQLiteStore) {
	t.Helper()

	f, err := os.CreateTemp("", "foundry-handlers-test-*.db")
	if err != nil {
		t.Fatal(err)
	}
	path := f.Name()
	f.Close()
	t.Cleanup(func() { os.Remove(path) })

	s, err := store.NewSQLiteStore(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })

	if err := s.Migrate(context.Background()); err != nil {
		t.Fatal(err)
	}

	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError}))
	tracker := cost.NewTracker()
	sched := engine.NewScheduler(s, tracker, logger)
	exec := engine.NewExecutor(s, tracker, logger)
	pools := worker.NewPoolManager(logger, map[string]int{"default": 2})

	return NewHandlers(s, sched, exec, tracker, pools, logger), s
}

func TestHandlers_Store(t *testing.T) {
	h, s := setupTestHandlers(t)
	if h.Store() != s {
		t.Error("Store() should return the underlying store")
	}
}

func TestHandlers_CreateWorkflow(t *testing.T) {
	h, _ := setupTestHandlers(t)
	ctx := context.Background()

	yaml := []byte(`name: test-wf
version: "1.0"
steps:
  - id: step1
    type: inference
    handler: test.handler
`)

	wf, err := h.CreateWorkflow(ctx, yaml)
	if err != nil {
		t.Fatalf("CreateWorkflow: %v", err)
	}
	if wf.Name != "test-wf" {
		t.Errorf("expected name test-wf, got %s", wf.Name)
	}
	if wf.ID == "" {
		t.Error("expected non-empty ID")
	}
}

func TestHandlers_CreateWorkflow_InvalidYAML(t *testing.T) {
	h, _ := setupTestHandlers(t)
	ctx := context.Background()

	_, err := h.CreateWorkflow(ctx, []byte(`invalid: yaml: {{`))
	if err == nil {
		t.Error("expected error for invalid YAML")
	}
}

func TestHandlers_CreateWorkflow_MissingName(t *testing.T) {
	h, _ := setupTestHandlers(t)
	ctx := context.Background()

	yaml := []byte(`version: "1.0"
steps:
  - id: step1
    type: inference
    handler: test.handler
`)

	_, err := h.CreateWorkflow(ctx, yaml)
	if err == nil {
		t.Error("expected error for workflow missing name")
	}
}

func TestHandlers_GetWorkflow(t *testing.T) {
	h, _ := setupTestHandlers(t)
	ctx := context.Background()

	yaml := []byte(`name: get-test
version: "1.0"
steps:
  - id: step1
    type: inference
    handler: test.handler
`)

	created, _ := h.CreateWorkflow(ctx, yaml)

	got, err := h.GetWorkflow(ctx, created.ID)
	if err != nil {
		t.Fatalf("GetWorkflow: %v", err)
	}
	if got.Name != "get-test" {
		t.Errorf("expected name get-test, got %s", got.Name)
	}
}

func TestHandlers_GetWorkflow_NotFound(t *testing.T) {
	h, _ := setupTestHandlers(t)
	ctx := context.Background()

	_, err := h.GetWorkflow(ctx, "nonexistent-id")
	if err == nil {
		t.Error("expected error for nonexistent workflow")
	}
}

func TestHandlers_ListWorkflows(t *testing.T) {
	h, _ := setupTestHandlers(t)
	ctx := context.Background()

	for i := 0; i < 3; i++ {
		yaml := []byte(`name: list-test
version: "1.0"
steps:
  - id: step1
    type: inference
    handler: test.handler
`)
		h.CreateWorkflow(ctx, yaml)
	}

	wfs, err := h.ListWorkflows(ctx, 10, 0)
	if err != nil {
		t.Fatalf("ListWorkflows: %v", err)
	}
	if len(wfs) != 3 {
		t.Errorf("expected 3 workflows, got %d", len(wfs))
	}
}

func TestHandlers_ListWorkflows_Pagination(t *testing.T) {
	h, _ := setupTestHandlers(t)
	ctx := context.Background()

	for i := 0; i < 5; i++ {
		yaml := []byte(`name: page-test
version: "1.0"
steps:
  - id: step1
    type: inference
    handler: test.handler
`)
		h.CreateWorkflow(ctx, yaml)
	}

	wfs, err := h.ListWorkflows(ctx, 2, 0)
	if err != nil {
		t.Fatalf("ListWorkflows: %v", err)
	}
	if len(wfs) != 2 {
		t.Errorf("expected 2 workflows with limit=2, got %d", len(wfs))
	}
}

func TestHandlers_DeleteWorkflow(t *testing.T) {
	h, _ := setupTestHandlers(t)
	ctx := context.Background()

	yaml := []byte(`name: del-test
version: "1.0"
steps:
  - id: step1
    type: inference
    handler: test.handler
`)
	wf, _ := h.CreateWorkflow(ctx, yaml)

	if err := h.DeleteWorkflow(ctx, wf.ID); err != nil {
		t.Fatalf("DeleteWorkflow: %v", err)
	}

	_, err := h.GetWorkflow(ctx, wf.ID)
	if err == nil {
		t.Error("expected error after deletion")
	}
}

func TestHandlers_DeleteWorkflow_NotFound(t *testing.T) {
	h, _ := setupTestHandlers(t)
	ctx := context.Background()

	err := h.DeleteWorkflow(ctx, "nonexistent-id")
	if err == nil {
		t.Error("expected error for nonexistent workflow")
	}
}

func TestHandlers_RunWorkflow(t *testing.T) {
	h, _ := setupTestHandlers(t)
	ctx := context.Background()

	yaml := []byte(`name: run-test
version: "1.0"
steps:
  - id: step1
    type: inference
    handler: test.handler
`)
	wf, _ := h.CreateWorkflow(ctx, yaml)

	exec, err := h.RunWorkflow(ctx, wf.ID, []byte(`{"key":"value"}`))
	if err != nil {
		t.Fatalf("RunWorkflow: %v", err)
	}
	if exec.ID == "" {
		t.Error("expected non-empty execution ID")
	}
	if exec.WorkflowID != wf.ID {
		t.Errorf("expected workflow ID %s, got %s", wf.ID, exec.WorkflowID)
	}
}

func TestHandlers_RunWorkflow_NotFound(t *testing.T) {
	h, _ := setupTestHandlers(t)
	ctx := context.Background()

	_, err := h.RunWorkflow(ctx, "nonexistent-id", nil)
	if err == nil {
		t.Error("expected error for nonexistent workflow")
	}
}

func TestHandlers_GetExecution(t *testing.T) {
	h, _ := setupTestHandlers(t)
	ctx := context.Background()

	yaml := []byte(`name: exec-test
version: "1.0"
steps:
  - id: step1
    type: inference
    handler: test.handler
`)
	wf, _ := h.CreateWorkflow(ctx, yaml)
	exec, _ := h.RunWorkflow(ctx, wf.ID, nil)

	got, err := h.GetExecution(ctx, exec.ID)
	if err != nil {
		t.Fatalf("GetExecution: %v", err)
	}
	if got.ID != exec.ID {
		t.Errorf("expected ID %s, got %s", exec.ID, got.ID)
	}
}

func TestHandlers_GetExecution_NotFound(t *testing.T) {
	h, _ := setupTestHandlers(t)
	ctx := context.Background()

	_, err := h.GetExecution(ctx, "nonexistent-id")
	if err == nil {
		t.Error("expected error for nonexistent execution")
	}
}

func TestHandlers_ListExecutions(t *testing.T) {
	h, _ := setupTestHandlers(t)
	ctx := context.Background()

	yaml := []byte(`name: list-exec-test
version: "1.0"
steps:
  - id: step1
    type: inference
    handler: test.handler
`)
	wf, _ := h.CreateWorkflow(ctx, yaml)
	h.RunWorkflow(ctx, wf.ID, nil)
	h.RunWorkflow(ctx, wf.ID, nil)

	execs, err := h.ListExecutions(ctx, wf.ID, 10, 0)
	if err != nil {
		t.Fatalf("ListExecutions: %v", err)
	}
	if len(execs) != 2 {
		t.Errorf("expected 2 executions, got %d", len(execs))
	}
}

func TestHandlers_CancelExecution(t *testing.T) {
	h, _ := setupTestHandlers(t)
	ctx := context.Background()

	yaml := []byte(`name: cancel-test
version: "1.0"
steps:
  - id: step1
    type: inference
    handler: test.handler
`)
	wf, _ := h.CreateWorkflow(ctx, yaml)
	exec, _ := h.RunWorkflow(ctx, wf.ID, nil)

	if err := h.CancelExecution(ctx, exec.ID); err != nil {
		t.Fatalf("CancelExecution: %v", err)
	}

	got, _ := h.GetExecution(ctx, exec.ID)
	if got.Status != "cancelled" {
		t.Errorf("expected status cancelled, got %s", got.Status)
	}
}

func TestHandlers_CancelExecution_NotFound(t *testing.T) {
	h, _ := setupTestHandlers(t)
	ctx := context.Background()

	err := h.CancelExecution(ctx, "nonexistent-id")
	if err == nil {
		t.Error("expected error for nonexistent execution")
	}
}

func TestHandlers_Health(t *testing.T) {
	h, _ := setupTestHandlers(t)
	ctx := context.Background()

	result, err := h.Health(ctx)
	if err != nil {
		t.Fatalf("Health: %v", err)
	}
	if result["service"] != "foundry" {
		t.Errorf("expected service=foundry, got %v", result["service"])
	}
	if result["status"] != "ok" {
		t.Errorf("expected status=ok, got %v", result["status"])
	}
	if result["db"] != "connected" {
		t.Errorf("expected db=connected, got %v", result["db"])
	}
	if result["memory"] == nil {
		t.Error("expected memory info")
	}
}

func TestHandlers_Stats(t *testing.T) {
	h, _ := setupTestHandlers(t)
	ctx := context.Background()

	yaml := []byte(`name: stats-test
version: "1.0"
steps:
  - id: step1
    type: inference
    handler: test.handler
`)
	h.CreateWorkflow(ctx, yaml)

	stats, err := h.Stats(ctx)
	if err != nil {
		t.Fatalf("Stats: %v", err)
	}
	wfCount, ok := stats["workflows"].(int64)
	if !ok {
		t.Fatalf("expected workflows to be int64, got %T", stats["workflows"])
	}
	if wfCount != 1 {
		t.Errorf("expected 1 workflow, got %d", wfCount)
	}
}

func TestHandlers_SuspendAndResumeExecution(t *testing.T) {
	h, _ := setupTestHandlers(t)
	ctx := context.Background()

	yaml := []byte(`name: suspend-test
version: "1.0"
steps:
  - id: step1
    type: inference
    handler: test.handler
`)
	wf, _ := h.CreateWorkflow(ctx, yaml)
	exec, _ := h.RunWorkflow(ctx, wf.ID, nil)

	if err := h.SuspendExecution(ctx, exec.ID); err != nil {
		t.Fatalf("SuspendExecution: %v", err)
	}
	got, _ := h.GetExecution(ctx, exec.ID)
	if got.Status != "suspended" {
		t.Errorf("expected status suspended, got %s", got.Status)
	}

	if err := h.ResumeExecution(ctx, exec.ID); err != nil {
		t.Fatalf("ResumeExecution: %v", err)
	}
	got, _ = h.GetExecution(ctx, exec.ID)
	if got.Status != "running" {
		t.Errorf("expected status running, got %s", got.Status)
	}
}
