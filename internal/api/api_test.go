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
	"time"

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
	server := NewRESTServer(handlers, eventBus, nil, logger, false)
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

	var resp map[string]interface{}
	if err := json.NewDecoder(w.Body).Decode(&resp); err != nil {
		t.Fatal(err)
	}
	if resp["status"] != "ok" {
		t.Fatalf("expected status ok, got %v", resp["status"])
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

func TestListSchedules(t *testing.T) {
	srv, _ := setupTestServer(t)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/schedules", nil)
	w := httptest.NewRecorder()
	srv.Router().ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", w.Code)
	}
	var schedules []interface{}
	if err := json.NewDecoder(w.Body).Decode(&schedules); err != nil {
		t.Fatal(err)
	}
	if len(schedules) != 0 {
		t.Errorf("expected empty schedules, got %d", len(schedules))
	}
}

func TestGetSchedule_NotFound(t *testing.T) {
	srv, _ := setupTestServer(t)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/schedules/some-id", nil)
	w := httptest.NewRecorder()
	srv.Router().ServeHTTP(w, req)

	if w.Code != http.StatusNotFound {
		t.Fatalf("expected 404, got %d", w.Code)
	}
}

func TestRerunExecution(t *testing.T) {
	srv, _ := setupTestServer(t)
	_, exec := createAndRunWorkflow(t, srv)

	req := httptest.NewRequest(http.MethodPost, "/api/v1/executions/"+exec.ID+"/rerun", nil)
	w := httptest.NewRecorder()
	srv.Router().ServeHTTP(w, req)

	if w.Code != http.StatusCreated {
		t.Fatalf("expected 201, got %d: %s", w.Code, w.Body.String())
	}
	var newExec map[string]interface{}
	json.NewDecoder(w.Body).Decode(&newExec)
	if newExec["workflow_id"] != exec.WorkflowID {
		t.Errorf("expected workflow_id %s, got %v", exec.WorkflowID, newExec["workflow_id"])
	}
	if newExec["id"] == exec.ID {
		t.Errorf("expected new execution ID, got same as original")
	}
}

func TestRerunExecution_InvalidID(t *testing.T) {
	srv, _ := setupTestServer(t)

	req := httptest.NewRequest(http.MethodPost, "/api/v1/executions/not-a-uuid/rerun", nil)
	w := httptest.NewRecorder()
	srv.Router().ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", w.Code)
	}
}

func TestGetExecutionTimeline(t *testing.T) {
	srv, _ := setupTestServer(t)
	_, exec := createAndRunWorkflow(t, srv)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/executions/"+exec.ID+"/timeline", nil)
	w := httptest.NewRecorder()
	srv.Router().ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", w.Code)
	}
	var resp map[string]interface{}
	json.NewDecoder(w.Body).Decode(&resp)
	if resp["execution_id"] != exec.ID {
		t.Errorf("expected execution_id %s, got %v", exec.ID, resp["execution_id"])
	}
}

func TestGetExecutionTimeline_InvalidID(t *testing.T) {
	srv, _ := setupTestServer(t)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/executions/bad-id/timeline", nil)
	w := httptest.NewRecorder()
	srv.Router().ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", w.Code)
	}
}

func TestGetCostBreakdown(t *testing.T) {
	srv, _ := setupTestServer(t)
	_, exec := createAndRunWorkflow(t, srv)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/executions/"+exec.ID+"/cost-breakdown", nil)
	w := httptest.NewRecorder()
	srv.Router().ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", w.Code)
	}
	var resp map[string]interface{}
	json.NewDecoder(w.Body).Decode(&resp)
	if resp["execution_id"] != exec.ID {
		t.Errorf("expected execution_id %s, got %v", exec.ID, resp["execution_id"])
	}
}

func TestGetCostBreakdown_InvalidID(t *testing.T) {
	srv, _ := setupTestServer(t)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/executions/bad-id/cost-breakdown", nil)
	w := httptest.NewRecorder()
	srv.Router().ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", w.Code)
	}
}

func TestStreamEvents_InvalidID(t *testing.T) {
	srv, _ := setupTestServer(t)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/executions/bad-id/events", nil)
	w := httptest.NewRecorder()
	srv.Router().ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", w.Code)
	}
}

func TestAPIKeyAuth_Valid(t *testing.T) {
	expectedKey := "test-api-key"
	handler := apiKeyAuth(expectedKey)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	req := httptest.NewRequest(http.MethodGet, "/test", nil)
	req.Header.Set("Authorization", "Bearer test-api-key")
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", w.Code)
	}
}

func TestAPIKeyAuth_Missing(t *testing.T) {
	handler := apiKeyAuth("test-key")(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	req := httptest.NewRequest(http.MethodGet, "/test", nil)
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)

	if w.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", w.Code)
	}
}

func TestAPIKeyAuth_Invalid(t *testing.T) {
	handler := apiKeyAuth("correct-key")(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	req := httptest.NewRequest(http.MethodGet, "/test", nil)
	req.Header.Set("Authorization", "Bearer wrong-key")
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)

	if w.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", w.Code)
	}
}

func TestAPIKeyAuth_NoBearerPrefix(t *testing.T) {
	handler := apiKeyAuth("test-key")(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	req := httptest.NewRequest(http.MethodGet, "/test", nil)
	req.Header.Set("Authorization", "test-key")
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)

	if w.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for non-bearer auth, got %d", w.Code)
	}
}

func TestParsePagination_Defaults(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/test", nil)
	limit, offset := parsePagination(req)
	if limit != maxPageLimit {
		t.Errorf("expected default limit %d, got %d", maxPageLimit, limit)
	}
	if offset != 0 {
		t.Errorf("expected default offset 0, got %d", offset)
	}
}

func TestParsePagination_CustomValues(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/test?limit=25&offset=10", nil)
	limit, offset := parsePagination(req)
	if limit != 25 {
		t.Errorf("expected limit 25, got %d", limit)
	}
	if offset != 10 {
		t.Errorf("expected offset 10, got %d", offset)
	}
}

func TestParsePagination_NegativeValues(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/test?limit=-5&offset=-1", nil)
	limit, offset := parsePagination(req)
	if limit != maxPageLimit {
		t.Errorf("expected default limit for negative, got %d", limit)
	}
	if offset != 0 {
		t.Errorf("expected default offset for negative, got %d", offset)
	}
}

func TestParsePagination_OverMaxLimit(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/test?limit=999", nil)
	limit, _ := parsePagination(req)
	if limit != maxPageLimit {
		t.Errorf("expected max limit %d for overflow, got %d", maxPageLimit, limit)
	}
}

func TestParsePagination_InvalidStrings(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/test?limit=abc&offset=xyz", nil)
	limit, offset := parsePagination(req)
	if limit != maxPageLimit {
		t.Errorf("expected default limit for invalid, got %d", limit)
	}
	if offset != 0 {
		t.Errorf("expected default offset for invalid, got %d", offset)
	}
}

func TestGetWorkflow_InvalidID(t *testing.T) {
	srv, _ := setupTestServer(t)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/workflows/not-a-uuid", nil)
	w := httptest.NewRecorder()
	srv.Router().ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid UUID, got %d", w.Code)
	}
}

func TestDeleteWorkflow_InvalidID(t *testing.T) {
	srv, _ := setupTestServer(t)

	req := httptest.NewRequest(http.MethodDelete, "/api/v1/workflows/not-a-uuid", nil)
	w := httptest.NewRecorder()
	srv.Router().ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid UUID, got %d", w.Code)
	}
}

func TestCancelExecution_InvalidID(t *testing.T) {
	srv, _ := setupTestServer(t)

	req := httptest.NewRequest(http.MethodPost, "/api/v1/executions/not-a-uuid/cancel", nil)
	w := httptest.NewRecorder()
	srv.Router().ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid UUID, got %d", w.Code)
	}
}

func TestSecurityHeaders(t *testing.T) {
	srv, _ := setupTestServer(t)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/health", nil)
	w := httptest.NewRecorder()
	srv.Router().ServeHTTP(w, req)

	expectedHeaders := map[string]string{
		"X-Content-Type-Options":    "nosniff",
		"X-Frame-Options":          "DENY",
		"Cache-Control":            "no-store",
		"Strict-Transport-Security": "max-age=63072000; includeSubDomains",
		"Referrer-Policy":          "no-referrer",
	}
	for header, expected := range expectedHeaders {
		got := w.Header().Get(header)
		if got != expected {
			t.Errorf("expected %s: %s, got %s", header, expected, got)
		}
	}
}

func TestRequireJSON_NoBody(t *testing.T) {
	handler := requireJSON(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	req := httptest.NewRequest(http.MethodPost, "/test", nil)
	req.ContentLength = 0
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 for empty body, got %d", w.Code)
	}
}

func TestRequireJSON_WrongContentType(t *testing.T) {
	handler := requireJSON(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	req := httptest.NewRequest(http.MethodPost, "/test", bytes.NewReader([]byte("data")))
	req.Header.Set("Content-Type", "text/plain")
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)

	if w.Code != http.StatusUnsupportedMediaType {
		t.Fatalf("expected 415 for wrong content type, got %d", w.Code)
	}
}

func TestOpenAPISpec(t *testing.T) {
	srv, _ := setupTestServer(t)

	req := httptest.NewRequest(http.MethodGet, "/api/docs", nil)
	w := httptest.NewRecorder()
	srv.Router().ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", w.Code)
	}
	ct := w.Header().Get("Content-Type")
	if ct != "application/yaml" {
		t.Fatalf("expected application/yaml, got %s", ct)
	}
	if len(w.Body.Bytes()) == 0 {
		t.Fatal("expected non-empty OpenAPI spec")
	}
}

// --- Additional middleware tests ---

func TestCORSMiddleware_AllowedOrigin(t *testing.T) {
	old := os.Getenv("FOUNDRY_CORS_ORIGINS")
	os.Setenv("FOUNDRY_CORS_ORIGINS", "https://example.com,https://app.example.com")
	defer os.Setenv("FOUNDRY_CORS_ORIGINS", old)

	handler := corsMiddleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(200)
	}))

	req := httptest.NewRequest("GET", "/api/test", nil)
	req.Header.Set("Origin", "https://example.com")
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)

	if w.Header().Get("Access-Control-Allow-Origin") != "https://example.com" {
		t.Errorf("expected CORS origin header, got %q", w.Header().Get("Access-Control-Allow-Origin"))
	}
}

func TestCORSMiddleware_DisallowedOrigin(t *testing.T) {
	old := os.Getenv("FOUNDRY_CORS_ORIGINS")
	os.Setenv("FOUNDRY_CORS_ORIGINS", "https://example.com")
	defer os.Setenv("FOUNDRY_CORS_ORIGINS", old)

	handler := corsMiddleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(200)
	}))

	req := httptest.NewRequest("GET", "/api/test", nil)
	req.Header.Set("Origin", "https://evil.com")
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)

	if w.Header().Get("Access-Control-Allow-Origin") != "" {
		t.Error("should not set CORS header for disallowed origin")
	}
}

func TestCORSMiddleware_Preflight(t *testing.T) {
	old := os.Getenv("FOUNDRY_CORS_ORIGINS")
	os.Setenv("FOUNDRY_CORS_ORIGINS", "https://example.com")
	defer os.Setenv("FOUNDRY_CORS_ORIGINS", old)

	handler := corsMiddleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("should not reach handler on OPTIONS")
	}))

	req := httptest.NewRequest("OPTIONS", "/api/test", nil)
	req.Header.Set("Origin", "https://example.com")
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)

	if w.Code != http.StatusNoContent {
		t.Errorf("expected 204 for preflight, got %d", w.Code)
	}
}

func TestCORSMiddleware_NoOrigin(t *testing.T) {
	old := os.Getenv("FOUNDRY_CORS_ORIGINS")
	os.Setenv("FOUNDRY_CORS_ORIGINS", "https://example.com")
	defer os.Setenv("FOUNDRY_CORS_ORIGINS", old)

	handler := corsMiddleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(200)
	}))

	req := httptest.NewRequest("GET", "/api/test", nil)
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)

	if w.Header().Get("Access-Control-Allow-Origin") != "" {
		t.Error("should not set CORS header when no origin sent")
	}
}

func TestRequestTimeout(t *testing.T) {
	handler := requestTimeout(50 * time.Millisecond)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		deadline, ok := r.Context().Deadline()
		if !ok {
			t.Error("expected deadline on context")
		}
		if time.Until(deadline) > 100*time.Millisecond {
			t.Error("deadline too far in future")
		}
		w.WriteHeader(200)
	}))

	req := httptest.NewRequest("GET", "/test", nil)
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)
	if w.Code != 200 {
		t.Errorf("expected 200, got %d", w.Code)
	}
}

func TestRequireJSON_ValidJSON(t *testing.T) {
	handler := requireJSON(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(200)
	}))

	body := bytes.NewReader([]byte(`{"key":"value"}`))
	req := httptest.NewRequest("POST", "/test", body)
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)

	if w.Code != 200 {
		t.Errorf("expected 200, got %d", w.Code)
	}
}

// --- REST handler error path tests ---

func TestRunWorkflow_WrongContentType(t *testing.T) {
	srv, _ := setupTestServer(t)

	body, _ := json.Marshal(map[string]string{"definition": testWorkflowYAML})
	req := httptest.NewRequest(http.MethodPost, "/api/v1/workflows", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	srv.Router().ServeHTTP(w, req)
	if w.Code != http.StatusCreated {
		t.Fatalf("expected 201, got %d: %s", w.Code, w.Body.String())
	}

	var wfResp map[string]interface{}
	json.NewDecoder(w.Body).Decode(&wfResp)
	wfID := wfResp["id"].(string)

	// Send wrong content type
	req = httptest.NewRequest(http.MethodPost, "/api/v1/workflows/"+wfID+"/run",
		bytes.NewReader([]byte("not json")))
	req.Header.Set("Content-Type", "text/plain")
	w = httptest.NewRecorder()
	srv.Router().ServeHTTP(w, req)

	if w.Code != http.StatusUnsupportedMediaType {
		t.Errorf("expected 415 for wrong content type, got %d", w.Code)
	}
}

func TestRunWorkflow_InvalidWorkflowID(t *testing.T) {
	srv, _ := setupTestServer(t)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/workflows/not-a-uuid/execute", nil)
	w := httptest.NewRecorder()
	srv.Router().ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest && w.Code != http.StatusNotFound {
		t.Errorf("expected 400 or 404 for invalid workflow ID, got %d", w.Code)
	}
}

func TestGetWorkflow_MalformedUUID(t *testing.T) {
	srv, _ := setupTestServer(t)
	req := httptest.NewRequest(http.MethodGet, "/api/v1/workflows/not-valid", nil)
	w := httptest.NewRecorder()
	srv.Router().ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Errorf("expected 400 for malformed UUID, got %d", w.Code)
	}
}

func TestListWorkflows_Pagination(t *testing.T) {
	srv, _ := setupTestServer(t)

	// Create a workflow first
	body, _ := json.Marshal(map[string]string{"definition": testWorkflowYAML})
	req := httptest.NewRequest(http.MethodPost, "/api/v1/workflows", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	srv.Router().ServeHTTP(w, req)
	if w.Code != http.StatusCreated {
		t.Fatalf("setup failed: %d", w.Code)
	}

	// List with pagination params - verify request is accepted
	req = httptest.NewRequest(http.MethodGet, "/api/v1/workflows?limit=10&offset=0", nil)
	w = httptest.NewRecorder()
	srv.Router().ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", w.Code)
	}
}

func TestGetExecution_MalformedUUID(t *testing.T) {
	srv, _ := setupTestServer(t)
	req := httptest.NewRequest(http.MethodGet, "/api/v1/executions/not-valid", nil)
	w := httptest.NewRecorder()
	srv.Router().ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Errorf("expected 400 for malformed UUID, got %d", w.Code)
	}
}

func TestCancelExecution_NotFound(t *testing.T) {
	srv, _ := setupTestServer(t)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/executions/00000000-0000-0000-0000-000000000001/cancel", nil)
	w := httptest.NewRecorder()
	srv.Router().ServeHTTP(w, req)

	if w.Code != http.StatusNotFound && w.Code != http.StatusInternalServerError {
		t.Errorf("expected 404 or 500, got %d", w.Code)
	}
}

func TestWriteJSON(t *testing.T) {
	w := httptest.NewRecorder()
	writeJSON(w, 200, map[string]string{"key": "value"})

	if w.Code != 200 {
		t.Errorf("expected 200, got %d", w.Code)
	}
	if w.Header().Get("Content-Type") != "application/json" {
		t.Error("expected application/json content type")
	}
}

func TestWriteError(t *testing.T) {
	w := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/test", nil)
	writeError(w, req, 500, "internal error")

	if w.Code != 500 {
		t.Errorf("expected 500, got %d", w.Code)
	}
	var result map[string]interface{}
	json.NewDecoder(w.Body).Decode(&result)
	if result["error"] != "internal error" {
		t.Errorf("expected error message, got %v", result["error"])
	}
}
