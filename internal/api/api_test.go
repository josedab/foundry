package api

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"

	"github.com/foundry-ai/foundry/internal/cost"
	"github.com/foundry-ai/foundry/internal/engine"
	"github.com/foundry-ai/foundry/internal/events"
	"github.com/foundry-ai/foundry/internal/model"
	"github.com/foundry-ai/foundry/internal/store"
	"github.com/foundry-ai/foundry/internal/worker"
)

func setupTestServer(t *testing.T) (*RESTServer, *store.SQLiteStore) {
	t.Helper()

	f, err := os.CreateTemp("", "foundry-api-test-*.db")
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

	handlers := NewHandlers(s, sched, exec, tracker, pools, logger)
	eventBus := events.NewBus(256)
	server := NewRESTServer(handlers, eventBus, logger)
	return server, s
}

const testWorkflowYAML = `
name: test-workflow
version: "1.0"
description: A test workflow
cost_budget: 5.0
steps:
  - id: step1
    name: Classify
    type: inference
    handler: llm
  - id: step2
    name: Process
    type: cpu
    handler: processor
    dependencies:
      - step1
`

func TestHealth(t *testing.T) {
	srv, _ := setupTestServer(t)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/health", nil)
	w := httptest.NewRecorder()
	srv.Router().ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", w.Code)
	}

	var resp map[string]string
	if err := json.NewDecoder(w.Body).Decode(&resp); err != nil {
		t.Fatal(err)
	}
	if resp["status"] != "ok" {
		t.Fatalf("expected status ok, got %s", resp["status"])
	}
}

func TestHealthz(t *testing.T) {
	srv, _ := setupTestServer(t)

	req := httptest.NewRequest(http.MethodGet, "/healthz", nil)
	w := httptest.NewRecorder()
	srv.Router().ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", w.Code)
	}
}

func TestCreateWorkflow(t *testing.T) {
	srv, _ := setupTestServer(t)

	body, _ := json.Marshal(map[string]string{"definition": testWorkflowYAML})
	req := httptest.NewRequest(http.MethodPost, "/api/v1/workflows", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	srv.Router().ServeHTTP(w, req)

	if w.Code != http.StatusCreated {
		t.Fatalf("expected 201, got %d: %s", w.Code, w.Body.String())
	}

	var wf model.Workflow
	if err := json.NewDecoder(w.Body).Decode(&wf); err != nil {
		t.Fatal(err)
	}
	if wf.ID == "" {
		t.Fatal("expected non-empty workflow ID")
	}
	if wf.Name != "test-workflow" {
		t.Fatalf("expected name test-workflow, got %s", wf.Name)
	}
	if len(wf.Steps) != 2 {
		t.Fatalf("expected 2 steps, got %d", len(wf.Steps))
	}
}

func TestCreateWorkflow_InvalidBody(t *testing.T) {
	srv, _ := setupTestServer(t)

	req := httptest.NewRequest(http.MethodPost, "/api/v1/workflows", bytes.NewReader([]byte("not-json")))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	srv.Router().ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid body, got %d", w.Code)
	}
}

func TestListWorkflows(t *testing.T) {
	srv, _ := setupTestServer(t)

	// Create a workflow first
	body, _ := json.Marshal(map[string]string{"definition": testWorkflowYAML})
	createReq := httptest.NewRequest(http.MethodPost, "/api/v1/workflows", bytes.NewReader(body))
	createReq.Header.Set("Content-Type", "application/json")
	cw := httptest.NewRecorder()
	srv.Router().ServeHTTP(cw, createReq)
	if cw.Code != http.StatusCreated {
		t.Fatalf("create failed: %d", cw.Code)
	}

	// List
	req := httptest.NewRequest(http.MethodGet, "/api/v1/workflows", nil)
	w := httptest.NewRecorder()
	srv.Router().ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", w.Code)
	}

	var wfs []*model.Workflow
	if err := json.NewDecoder(w.Body).Decode(&wfs); err != nil {
		t.Fatal(err)
	}
	if len(wfs) != 1 {
		t.Fatalf("expected 1 workflow, got %d", len(wfs))
	}
}

func TestGetWorkflow(t *testing.T) {
	srv, _ := setupTestServer(t)

	// Create
	body, _ := json.Marshal(map[string]string{"definition": testWorkflowYAML})
	createReq := httptest.NewRequest(http.MethodPost, "/api/v1/workflows", bytes.NewReader(body))
	createReq.Header.Set("Content-Type", "application/json")
	cw := httptest.NewRecorder()
	srv.Router().ServeHTTP(cw, createReq)

	var created model.Workflow
	json.NewDecoder(cw.Body).Decode(&created)

	// Get
	req := httptest.NewRequest(http.MethodGet, "/api/v1/workflows/"+created.ID, nil)
	w := httptest.NewRecorder()
	srv.Router().ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
	}

	var got model.Workflow
	json.NewDecoder(w.Body).Decode(&got)
	if got.ID != created.ID {
		t.Fatalf("expected workflow ID %s, got %s", created.ID, got.ID)
	}
}

func TestGetWorkflow_NotFound(t *testing.T) {
	srv, _ := setupTestServer(t)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/workflows/00000000-0000-0000-0000-000000000000", nil)
	w := httptest.NewRecorder()
	srv.Router().ServeHTTP(w, req)

	if w.Code != http.StatusNotFound {
		t.Fatalf("expected 404, got %d", w.Code)
	}
}

func TestRunWorkflow(t *testing.T) {
	srv, _ := setupTestServer(t)

	// Create workflow
	body, _ := json.Marshal(map[string]string{"definition": testWorkflowYAML})
	createReq := httptest.NewRequest(http.MethodPost, "/api/v1/workflows", bytes.NewReader(body))
	createReq.Header.Set("Content-Type", "application/json")
	cw := httptest.NewRecorder()
	srv.Router().ServeHTTP(cw, createReq)

	var created model.Workflow
	json.NewDecoder(cw.Body).Decode(&created)

	// Run workflow
	inputBody, _ := json.Marshal(map[string]interface{}{"input": map[string]string{"query": "test"}})
	runReq := httptest.NewRequest(http.MethodPost, "/api/v1/workflows/"+created.ID+"/run", bytes.NewReader(inputBody))
	runReq.Header.Set("Content-Type", "application/json")
	rw := httptest.NewRecorder()
	srv.Router().ServeHTTP(rw, runReq)

	if rw.Code != http.StatusCreated {
		t.Fatalf("expected 201, got %d: %s", rw.Code, rw.Body.String())
	}

	var exec model.Execution
	if err := json.NewDecoder(rw.Body).Decode(&exec); err != nil {
		t.Fatal(err)
	}
	if exec.ID == "" {
		t.Fatal("expected non-empty execution ID")
	}
	if exec.WorkflowID != created.ID {
		t.Fatalf("expected workflow ID %s, got %s", created.ID, exec.WorkflowID)
	}
	if exec.Status != model.ExecutionRunning {
		t.Fatalf("expected running status, got %s", exec.Status)
	}
}

func TestRunWorkflow_NotFound(t *testing.T) {
	srv, _ := setupTestServer(t)

	req := httptest.NewRequest(http.MethodPost, "/api/v1/workflows/00000000-0000-0000-0000-000000000000/run", nil)
	w := httptest.NewRecorder()
	srv.Router().ServeHTTP(w, req)

	if w.Code != http.StatusInternalServerError {
		t.Fatalf("expected 500 for nonexistent workflow, got %d", w.Code)
	}
}

func TestGetExecution(t *testing.T) {
	srv, _ := setupTestServer(t)

	// Create and run workflow
	body, _ := json.Marshal(map[string]string{"definition": testWorkflowYAML})
	createReq := httptest.NewRequest(http.MethodPost, "/api/v1/workflows", bytes.NewReader(body))
	createReq.Header.Set("Content-Type", "application/json")
	cw := httptest.NewRecorder()
	srv.Router().ServeHTTP(cw, createReq)

	var created model.Workflow
	json.NewDecoder(cw.Body).Decode(&created)

	runReq := httptest.NewRequest(http.MethodPost, "/api/v1/workflows/"+created.ID+"/run", nil)
	rw := httptest.NewRecorder()
	srv.Router().ServeHTTP(rw, runReq)

	var exec model.Execution
	json.NewDecoder(rw.Body).Decode(&exec)

	// Get execution
	req := httptest.NewRequest(http.MethodGet, "/api/v1/executions/"+exec.ID, nil)
	w := httptest.NewRecorder()
	srv.Router().ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
	}

	var got model.Execution
	json.NewDecoder(w.Body).Decode(&got)
	if got.ID != exec.ID {
		t.Fatalf("expected execution ID %s, got %s", exec.ID, got.ID)
	}
	if got.Status != model.ExecutionRunning {
		t.Fatalf("expected running status, got %s", got.Status)
	}
}

func TestGetExecution_NotFound(t *testing.T) {
	srv, _ := setupTestServer(t)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/executions/00000000-0000-0000-0000-000000000000", nil)
	w := httptest.NewRecorder()
	srv.Router().ServeHTTP(w, req)

	if w.Code != http.StatusNotFound {
		t.Fatalf("expected 404, got %d", w.Code)
	}
}

func TestStats(t *testing.T) {
	srv, _ := setupTestServer(t)

	// Create a workflow
	body, _ := json.Marshal(map[string]string{"definition": testWorkflowYAML})
	createReq := httptest.NewRequest(http.MethodPost, "/api/v1/workflows", bytes.NewReader(body))
	createReq.Header.Set("Content-Type", "application/json")
	cw := httptest.NewRecorder()
	srv.Router().ServeHTTP(cw, createReq)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/stats", nil)
	w := httptest.NewRecorder()
	srv.Router().ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", w.Code)
	}

	var stats map[string]interface{}
	json.NewDecoder(w.Body).Decode(&stats)
	if stats["workflows"].(float64) != 1 {
		t.Fatalf("expected 1 workflow in stats, got %v", stats["workflows"])
	}
}

func TestListExecutions(t *testing.T) {
	srv, _ := setupTestServer(t)

	// Create workflow and run it
	body, _ := json.Marshal(map[string]string{"definition": testWorkflowYAML})
	createReq := httptest.NewRequest(http.MethodPost, "/api/v1/workflows", bytes.NewReader(body))
	createReq.Header.Set("Content-Type", "application/json")
	cw := httptest.NewRecorder()
	srv.Router().ServeHTTP(cw, createReq)

	var created model.Workflow
	json.NewDecoder(cw.Body).Decode(&created)

	runReq := httptest.NewRequest(http.MethodPost, "/api/v1/workflows/"+created.ID+"/run", nil)
	rw := httptest.NewRecorder()
	srv.Router().ServeHTTP(rw, runReq)

	// List all executions
	req := httptest.NewRequest(http.MethodGet, "/api/v1/executions", nil)
	w := httptest.NewRecorder()
	srv.Router().ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", w.Code)
	}

	var execs []*model.Execution
	json.NewDecoder(w.Body).Decode(&execs)
	if len(execs) != 1 {
		t.Fatalf("expected 1 execution, got %d", len(execs))
	}
}

func TestCancelExecution(t *testing.T) {
	srv, _ := setupTestServer(t)

	// Create and run
	body, _ := json.Marshal(map[string]string{"definition": testWorkflowYAML})
	createReq := httptest.NewRequest(http.MethodPost, "/api/v1/workflows", bytes.NewReader(body))
	createReq.Header.Set("Content-Type", "application/json")
	cw := httptest.NewRecorder()
	srv.Router().ServeHTTP(cw, createReq)

	var created model.Workflow
	json.NewDecoder(cw.Body).Decode(&created)

	runReq := httptest.NewRequest(http.MethodPost, "/api/v1/workflows/"+created.ID+"/run", nil)
	rw := httptest.NewRecorder()
	srv.Router().ServeHTTP(rw, runReq)

	var exec model.Execution
	json.NewDecoder(rw.Body).Decode(&exec)

	// Cancel
	cancelReq := httptest.NewRequest(http.MethodPost, "/api/v1/executions/"+exec.ID+"/cancel", nil)
	cancelW := httptest.NewRecorder()
	srv.Router().ServeHTTP(cancelW, cancelReq)

	if cancelW.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", cancelW.Code, cancelW.Body.String())
	}

	// Verify cancelled
	getReq := httptest.NewRequest(http.MethodGet, "/api/v1/executions/"+exec.ID, nil)
	getW := httptest.NewRecorder()
	srv.Router().ServeHTTP(getW, getReq)

	var got model.Execution
	json.NewDecoder(getW.Body).Decode(&got)
	if got.Status != model.ExecutionCancelled {
		t.Fatalf("expected cancelled status, got %s", got.Status)
	}
}

func TestDeleteWorkflow_Success(t *testing.T) {
	srv, _ := setupTestServer(t)

	// Create workflow
	body, _ := json.Marshal(map[string]string{"definition": testWorkflowYAML})
	createReq := httptest.NewRequest(http.MethodPost, "/api/v1/workflows", bytes.NewReader(body))
	createReq.Header.Set("Content-Type", "application/json")
	cw := httptest.NewRecorder()
	srv.Router().ServeHTTP(cw, createReq)

	var created model.Workflow
	json.NewDecoder(cw.Body).Decode(&created)

	// Delete
	delReq := httptest.NewRequest(http.MethodDelete, "/api/v1/workflows/"+created.ID, nil)
	dw := httptest.NewRecorder()
	srv.Router().ServeHTTP(dw, delReq)

	if dw.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", dw.Code, dw.Body.String())
	}

	// Verify deleted
	getReq := httptest.NewRequest(http.MethodGet, "/api/v1/workflows/"+created.ID, nil)
	gw := httptest.NewRecorder()
	srv.Router().ServeHTTP(gw, getReq)
	if gw.Code != http.StatusNotFound {
		t.Fatalf("expected 404 after delete, got %d", gw.Code)
	}
}

func TestDeleteWorkflow_NotFound(t *testing.T) {
	srv, _ := setupTestServer(t)

	req := httptest.NewRequest(http.MethodDelete, "/api/v1/workflows/00000000-0000-0000-0000-000000000000", nil)
	w := httptest.NewRecorder()
	srv.Router().ServeHTTP(w, req)

	if w.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for nonexistent workflow, got %d", w.Code)
	}
}

func createAndRunWorkflow(t *testing.T, srv *RESTServer) (model.Workflow, model.Execution) {
	t.Helper()
	body, _ := json.Marshal(map[string]string{"definition": testWorkflowYAML})
	createReq := httptest.NewRequest(http.MethodPost, "/api/v1/workflows", bytes.NewReader(body))
	createReq.Header.Set("Content-Type", "application/json")
	cw := httptest.NewRecorder()
	srv.Router().ServeHTTP(cw, createReq)

	var wf model.Workflow
	json.NewDecoder(cw.Body).Decode(&wf)

	runReq := httptest.NewRequest(http.MethodPost, "/api/v1/workflows/"+wf.ID+"/run", nil)
	rw := httptest.NewRecorder()
	srv.Router().ServeHTTP(rw, runReq)

	var exec model.Execution
	json.NewDecoder(rw.Body).Decode(&exec)
	return wf, exec
}

func TestSuspendExecution_Success(t *testing.T) {
	srv, _ := setupTestServer(t)
	_, exec := createAndRunWorkflow(t, srv)

	// Suspend
	req := httptest.NewRequest(http.MethodPost, "/api/v1/executions/"+exec.ID+"/suspend", nil)
	w := httptest.NewRecorder()
	srv.Router().ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
	}

	// Verify
	getReq := httptest.NewRequest(http.MethodGet, "/api/v1/executions/"+exec.ID, nil)
	gw := httptest.NewRecorder()
	srv.Router().ServeHTTP(gw, getReq)

	var got model.Execution
	json.NewDecoder(gw.Body).Decode(&got)
	if got.Status != model.ExecutionSuspended {
		t.Fatalf("expected suspended, got %s", got.Status)
	}
}

func TestSuspendExecution_NotFound(t *testing.T) {
	srv, _ := setupTestServer(t)

	req := httptest.NewRequest(http.MethodPost, "/api/v1/executions/00000000-0000-0000-0000-000000000000/suspend", nil)
	w := httptest.NewRecorder()
	srv.Router().ServeHTTP(w, req)

	if w.Code != http.StatusInternalServerError {
		t.Fatalf("expected 500, got %d", w.Code)
	}
}

func TestResumeExecution_Success(t *testing.T) {
	srv, _ := setupTestServer(t)
	_, exec := createAndRunWorkflow(t, srv)

	// Suspend first
	suspReq := httptest.NewRequest(http.MethodPost, "/api/v1/executions/"+exec.ID+"/suspend", nil)
	sw := httptest.NewRecorder()
	srv.Router().ServeHTTP(sw, suspReq)

	// Resume
	resReq := httptest.NewRequest(http.MethodPost, "/api/v1/executions/"+exec.ID+"/resume", nil)
	rw := httptest.NewRecorder()
	srv.Router().ServeHTTP(rw, resReq)

	if rw.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rw.Code, rw.Body.String())
	}

	// Verify resumed to running
	getReq := httptest.NewRequest(http.MethodGet, "/api/v1/executions/"+exec.ID, nil)
	gw := httptest.NewRecorder()
	srv.Router().ServeHTTP(gw, getReq)

	var got model.Execution
	json.NewDecoder(gw.Body).Decode(&got)
	if got.Status != model.ExecutionRunning {
		t.Fatalf("expected running after resume, got %s", got.Status)
	}
}

func TestResumeExecution_NotSuspended(t *testing.T) {
	srv, _ := setupTestServer(t)
	_, exec := createAndRunWorkflow(t, srv)

	// Try to resume a running execution (invalid transition)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/executions/"+exec.ID+"/resume", nil)
	w := httptest.NewRecorder()
	srv.Router().ServeHTTP(w, req)

	// Should fail because running→running is not a valid transition
	if w.Code == http.StatusOK {
		t.Fatal("expected error when resuming a non-suspended execution")
	}
}

func TestResumeExecution_NotFound(t *testing.T) {
	srv, _ := setupTestServer(t)

	req := httptest.NewRequest(http.MethodPost, "/api/v1/executions/00000000-0000-0000-0000-000000000000/resume", nil)
	w := httptest.NewRecorder()
	srv.Router().ServeHTTP(w, req)

	if w.Code != http.StatusInternalServerError {
		t.Fatalf("expected 500, got %d", w.Code)
	}
}

func TestCreateWorkflow_InvalidYAML(t *testing.T) {
	srv, _ := setupTestServer(t)

	body, _ := json.Marshal(map[string]string{"definition": "not: valid: yaml: [["})
	req := httptest.NewRequest(http.MethodPost, "/api/v1/workflows", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	srv.Router().ServeHTTP(w, req)

	if w.Code != http.StatusInternalServerError {
		t.Fatalf("expected 500 for invalid YAML, got %d: %s", w.Code, w.Body.String())
	}
}
