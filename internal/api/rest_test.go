package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
)

func TestMetering_Accessor(t *testing.T) {
	srv, _ := setupTestServer(t)
	m := srv.Metering()
	if m == nil {
		t.Fatal("Metering() should return non-nil")
	}
}

func TestAdaptiveOptimizer_Accessor(t *testing.T) {
	srv, _ := setupTestServer(t)
	ao := srv.AdaptiveOptimizer()
	if ao == nil {
		t.Fatal("AdaptiveOptimizer() should return non-nil")
	}
}

func TestReplayEngine_Accessor(t *testing.T) {
	srv, _ := setupTestServer(t)
	re := srv.ReplayEngine()
	if re == nil {
		t.Fatal("ReplayEngine() should return non-nil")
	}
}

func TestGitOpsController_Accessor(t *testing.T) {
	srv, _ := setupTestServer(t)
	gc := srv.GitOpsController()
	if gc == nil {
		t.Fatal("GitOpsController() should return non-nil")
	}
}

func TestStreamHub_Accessor(t *testing.T) {
	srv, _ := setupTestServer(t)
	sh := srv.StreamHub()
	if sh == nil {
		t.Fatal("StreamHub() should return non-nil")
	}
}

func TestGetStepPalette(t *testing.T) {
	srv, _ := setupTestServer(t)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/studio/palette", nil)
	w := httptest.NewRecorder()
	srv.Router().ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
	}

	var resp interface{}
	if err := json.NewDecoder(w.Body).Decode(&resp); err != nil {
		t.Fatalf("invalid JSON response: %v", err)
	}
}

func TestCreateStudioSession(t *testing.T) {
	srv, _ := setupTestServer(t)

	req := httptest.NewRequest(http.MethodPost, "/api/v1/studio/sessions", nil)
	w := httptest.NewRecorder()
	srv.Router().ServeHTTP(w, req)

	if w.Code != http.StatusCreated {
		t.Fatalf("expected 201, got %d: %s", w.Code, w.Body.String())
	}

	var resp map[string]interface{}
	if err := json.NewDecoder(w.Body).Decode(&resp); err != nil {
		t.Fatalf("invalid JSON: %v", err)
	}
	if resp["ID"] == nil && resp["id"] == nil {
		t.Fatal("expected session ID in response")
	}
}

func TestPreviewYAML_Valid(t *testing.T) {
	srv, _ := setupTestServer(t)

	graph := map[string]interface{}{
		"nodes": []map[string]interface{}{
			{"id": "step1", "type": "inference", "handler": "openai.chat"},
		},
		"edges": []interface{}{},
	}
	body, _ := json.Marshal(graph)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/studio/preview-yaml", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	srv.Router().ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
	}
}

func TestPreviewYAML_MalformedJSON(t *testing.T) {
	srv, _ := setupTestServer(t)

	req := httptest.NewRequest(http.MethodPost, "/api/v1/studio/preview-yaml", bytes.NewReader([]byte(`{bad}`)))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	srv.Router().ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", w.Code)
	}
}

func TestListAlerts(t *testing.T) {
	srv, _ := setupTestServer(t)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/alerts", nil)
	w := httptest.NewRecorder()
	srv.Router().ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
	}

	var resp []interface{}
	if err := json.NewDecoder(w.Body).Decode(&resp); err != nil {
		t.Fatalf("invalid JSON: %v", err)
	}
	if len(resp) != 0 {
		t.Errorf("expected empty alerts, got %d", len(resp))
	}
}

func TestListAlertRules(t *testing.T) {
	srv, _ := setupTestServer(t)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/alerts/rules", nil)
	w := httptest.NewRecorder()
	srv.Router().ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
	}
}

func TestOptimizeWorkflow_InvalidID(t *testing.T) {
	srv, _ := setupTestServer(t)

	req := httptest.NewRequest(http.MethodPost, "/api/v1/workflows/not-a-uuid/optimize", nil)
	w := httptest.NewRecorder()
	srv.Router().ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", w.Code)
	}
}

func TestOptimizeWorkflow_ValidID(t *testing.T) {
	srv, _ := setupTestServer(t)
	wfID := uuid.New().String()

	req := httptest.NewRequest(http.MethodPost, "/api/v1/workflows/"+wfID+"/optimize", nil)
	w := httptest.NewRecorder()
	srv.Router().ServeHTTP(w, req)

	// May return 200 or 500 depending on whether workflow exists
	if w.Code != http.StatusOK && w.Code != http.StatusInternalServerError {
		t.Fatalf("expected 200 or 500, got %d", w.Code)
	}
}

func TestListSchedules_REST(t *testing.T) {
	srv, _ := setupTestServer(t)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/schedules", nil)
	w := httptest.NewRecorder()
	srv.Router().ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
	}
}

func TestGetCostBreakdown_InvalidID_REST(t *testing.T) {
	srv, _ := setupTestServer(t)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/executions/not-a-uuid/cost-breakdown", nil)
	w := httptest.NewRecorder()
	srv.Router().ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", w.Code)
	}
}

func TestGetCostBreakdown_Valid_REST(t *testing.T) {
	srv, _ := setupTestServer(t)
	execID := uuid.New().String()

	req := httptest.NewRequest(http.MethodGet, "/api/v1/executions/"+execID+"/cost-breakdown", nil)
	w := httptest.NewRecorder()
	srv.Router().ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
	}

	var resp map[string]interface{}
	if err := json.NewDecoder(w.Body).Decode(&resp); err != nil {
		t.Fatal(err)
	}
	if resp["execution_id"] != execID {
		t.Errorf("expected execution_id=%s, got %v", execID, resp["execution_id"])
	}
}

func TestGetExecutionTimeline_InvalidID_REST(t *testing.T) {
	srv, _ := setupTestServer(t)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/executions/not-a-uuid/timeline", nil)
	w := httptest.NewRecorder()
	srv.Router().ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", w.Code)
	}
}

func TestRouter_ReturnsHandler(t *testing.T) {
	srv, _ := setupTestServer(t)
	router := srv.Router()
	if router == nil {
		t.Fatal("Router() should return non-nil handler")
	}
}

func TestHealth_REST(t *testing.T) {
	srv, _ := setupTestServer(t)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/health", nil)
	w := httptest.NewRecorder()
	srv.Router().ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
	}
	var resp map[string]interface{}
	if err := json.NewDecoder(w.Body).Decode(&resp); err != nil {
		t.Fatalf("invalid JSON: %v", err)
	}
	if resp["status"] != "ok" {
		t.Errorf("expected status=ok, got %v", resp["status"])
	}
}

func TestStats_REST(t *testing.T) {
	srv, _ := setupTestServer(t)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/stats", nil)
	w := httptest.NewRecorder()
	srv.Router().ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
	}
	var resp map[string]interface{}
	if err := json.NewDecoder(w.Body).Decode(&resp); err != nil {
		t.Fatalf("invalid JSON: %v", err)
	}
}

func TestCancelExecution_REST_Valid(t *testing.T) {
	srv, _ := setupTestServer(t)

	// Create a workflow and run it
	body, _ := json.Marshal(map[string]string{"definition": testWorkflowYAML})
	req := httptest.NewRequest(http.MethodPost, "/api/v1/workflows", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	srv.Router().ServeHTTP(w, req)
	if w.Code != http.StatusCreated {
		t.Fatalf("create workflow: expected 201, got %d: %s", w.Code, w.Body.String())
	}
	var wfResp map[string]interface{}
	json.NewDecoder(w.Body).Decode(&wfResp)
	wfID := wfResp["id"].(string)

	// Run it
	runBody, _ := json.Marshal(map[string]interface{}{"input": nil})
	req = httptest.NewRequest(http.MethodPost, "/api/v1/workflows/"+wfID+"/run", bytes.NewReader(runBody))
	req.Header.Set("Content-Type", "application/json")
	w = httptest.NewRecorder()
	srv.Router().ServeHTTP(w, req)
	if w.Code != http.StatusCreated {
		t.Fatalf("run workflow: expected 201, got %d: %s", w.Code, w.Body.String())
	}
	var execResp map[string]interface{}
	json.NewDecoder(w.Body).Decode(&execResp)
	execID := execResp["id"].(string)

	// Cancel it
	req = httptest.NewRequest(http.MethodPost, "/api/v1/executions/"+execID+"/cancel", nil)
	w = httptest.NewRecorder()
	srv.Router().ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("cancel: expected 200, got %d: %s", w.Code, w.Body.String())
	}
}

func TestCancelExecution_REST_InvalidID(t *testing.T) {
	srv, _ := setupTestServer(t)

	req := httptest.NewRequest(http.MethodPost, "/api/v1/executions/not-a-uuid/cancel", nil)
	w := httptest.NewRecorder()
	srv.Router().ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", w.Code)
	}
}

func TestSuspendExecution_REST_Valid(t *testing.T) {
	srv, _ := setupTestServer(t)

	body, _ := json.Marshal(map[string]string{"definition": testWorkflowYAML})
	req := httptest.NewRequest(http.MethodPost, "/api/v1/workflows", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	srv.Router().ServeHTTP(w, req)
	var wfResp map[string]interface{}
	json.NewDecoder(w.Body).Decode(&wfResp)
	wfID := wfResp["id"].(string)

	runBody, _ := json.Marshal(map[string]interface{}{"input": nil})
	req = httptest.NewRequest(http.MethodPost, "/api/v1/workflows/"+wfID+"/run", bytes.NewReader(runBody))
	req.Header.Set("Content-Type", "application/json")
	w = httptest.NewRecorder()
	srv.Router().ServeHTTP(w, req)
	var execResp map[string]interface{}
	json.NewDecoder(w.Body).Decode(&execResp)
	execID := execResp["id"].(string)

	req = httptest.NewRequest(http.MethodPost, "/api/v1/executions/"+execID+"/suspend", nil)
	w = httptest.NewRecorder()
	srv.Router().ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("suspend: expected 200, got %d: %s", w.Code, w.Body.String())
	}
}

func TestSuspendExecution_REST_InvalidID(t *testing.T) {
	srv, _ := setupTestServer(t)

	req := httptest.NewRequest(http.MethodPost, "/api/v1/executions/not-a-uuid/suspend", nil)
	w := httptest.NewRecorder()
	srv.Router().ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", w.Code)
	}
}

func TestResumeExecution_REST_InvalidID(t *testing.T) {
	srv, _ := setupTestServer(t)

	req := httptest.NewRequest(http.MethodPost, "/api/v1/executions/not-a-uuid/resume", nil)
	w := httptest.NewRecorder()
	srv.Router().ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", w.Code)
	}
}

func TestRerunExecution_REST_Valid(t *testing.T) {
	srv, _ := setupTestServer(t)

	body, _ := json.Marshal(map[string]string{"definition": testWorkflowYAML})
	req := httptest.NewRequest(http.MethodPost, "/api/v1/workflows", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	srv.Router().ServeHTTP(w, req)
	var wfResp map[string]interface{}
	json.NewDecoder(w.Body).Decode(&wfResp)
	wfID := wfResp["id"].(string)

	runBody, _ := json.Marshal(map[string]interface{}{"input": nil})
	req = httptest.NewRequest(http.MethodPost, "/api/v1/workflows/"+wfID+"/run", bytes.NewReader(runBody))
	req.Header.Set("Content-Type", "application/json")
	w = httptest.NewRecorder()
	srv.Router().ServeHTTP(w, req)
	var execResp map[string]interface{}
	json.NewDecoder(w.Body).Decode(&execResp)
	execID := execResp["id"].(string)

	// Rerun
	req = httptest.NewRequest(http.MethodPost, "/api/v1/executions/"+execID+"/rerun", nil)
	w = httptest.NewRecorder()
	srv.Router().ServeHTTP(w, req)

	if w.Code != http.StatusCreated {
		t.Fatalf("rerun: expected 201, got %d: %s", w.Code, w.Body.String())
	}
	var rerunResp map[string]interface{}
	json.NewDecoder(w.Body).Decode(&rerunResp)
	if rerunResp["id"] == execID {
		t.Error("rerun should create a new execution with different ID")
	}
}

func TestRerunExecution_REST_NotFound(t *testing.T) {
	srv, _ := setupTestServer(t)
	execID := uuid.New().String()

	req := httptest.NewRequest(http.MethodPost, "/api/v1/executions/"+execID+"/rerun", nil)
	w := httptest.NewRecorder()
	srv.Router().ServeHTTP(w, req)

	if w.Code != http.StatusNotFound {
		t.Fatalf("expected 404, got %d", w.Code)
	}
}

func TestGetSchedule_REST(t *testing.T) {
	srv, _ := setupTestServer(t)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/schedules/some-schedule", nil)
	w := httptest.NewRecorder()
	srv.Router().ServeHTTP(w, req)

	if w.Code != http.StatusNotFound {
		t.Fatalf("expected 404, got %d", w.Code)
	}
}

func TestListExecutions_REST_WithWorkflowFilter(t *testing.T) {
	srv, _ := setupTestServer(t)
	wfID := uuid.New().String()

	req := httptest.NewRequest(http.MethodGet, "/api/v1/executions?workflow_id="+wfID, nil)
	w := httptest.NewRecorder()
	srv.Router().ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
	}
}

func TestListExecutions_REST_InvalidWorkflowID(t *testing.T) {
	srv, _ := setupTestServer(t)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/executions?workflow_id=not-a-uuid", nil)
	w := httptest.NewRecorder()
	srv.Router().ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", w.Code)
	}
}

func TestListExecutions_REST_NoFilter(t *testing.T) {
	srv, _ := setupTestServer(t)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/executions", nil)
	w := httptest.NewRecorder()
	srv.Router().ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
	}
}

func TestStreamLLMOutput_InvalidID(t *testing.T) {
	srv, _ := setupTestServer(t)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/executions/not-a-uuid/stream", nil)
	w := httptest.NewRecorder()
	srv.Router().ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", w.Code)
	}
}

func TestReplayExecution_InvalidID(t *testing.T) {
	srv, _ := setupTestServer(t)

	req := httptest.NewRequest(http.MethodPost, "/api/v1/executions/not-a-uuid/replay", nil)
	w := httptest.NewRecorder()
	srv.Router().ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", w.Code)
	}
}

func TestReplayExecution_Valid(t *testing.T) {
	srv, _ := setupTestServer(t)
	execID := uuid.New().String()

	body, _ := json.Marshal(map[string]interface{}{})
	req := httptest.NewRequest(http.MethodPost, "/api/v1/executions/"+execID+"/replay", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	srv.Router().ServeHTTP(w, req)

	// May return 201 or 500 depending on execution existence
	if w.Code != http.StatusCreated && w.Code != http.StatusInternalServerError {
		t.Fatalf("expected 201 or 500, got %d: %s", w.Code, w.Body.String())
	}
}

func TestCreateWorkflow_REST_Valid(t *testing.T) {
	srv, _ := setupTestServer(t)

	body, _ := json.Marshal(map[string]string{"definition": testWorkflowYAML})
	req := httptest.NewRequest(http.MethodPost, "/api/v1/workflows", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	srv.Router().ServeHTTP(w, req)

	if w.Code != http.StatusCreated {
		t.Fatalf("expected 201, got %d: %s", w.Code, w.Body.String())
	}

	var resp map[string]interface{}
	json.NewDecoder(w.Body).Decode(&resp)
	if resp["id"] == nil {
		t.Error("expected workflow id in response")
	}
}

func TestCreateWorkflow_REST_MalformedJSON(t *testing.T) {
	srv, _ := setupTestServer(t)

	req := httptest.NewRequest(http.MethodPost, "/api/v1/workflows", bytes.NewReader([]byte("{bad json")))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	srv.Router().ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", w.Code)
	}
}

func TestGetWorkflow_REST_InvalidID(t *testing.T) {
	srv, _ := setupTestServer(t)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/workflows/not-a-uuid", nil)
	w := httptest.NewRecorder()
	srv.Router().ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", w.Code)
	}
}

func TestGetWorkflow_REST_NotFound(t *testing.T) {
	srv, _ := setupTestServer(t)
	wfID := uuid.New().String()

	req := httptest.NewRequest(http.MethodGet, "/api/v1/workflows/"+wfID, nil)
	w := httptest.NewRecorder()
	srv.Router().ServeHTTP(w, req)

	if w.Code != http.StatusNotFound {
		t.Fatalf("expected 404, got %d", w.Code)
	}
}

func TestDeleteWorkflow_REST_InvalidID(t *testing.T) {
	srv, _ := setupTestServer(t)

	req := httptest.NewRequest(http.MethodDelete, "/api/v1/workflows/not-a-uuid", nil)
	w := httptest.NewRecorder()
	srv.Router().ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", w.Code)
	}
}

func TestDeleteWorkflow_REST_NotFound(t *testing.T) {
	srv, _ := setupTestServer(t)
	wfID := uuid.New().String()

	req := httptest.NewRequest(http.MethodDelete, "/api/v1/workflows/"+wfID, nil)
	w := httptest.NewRecorder()
	srv.Router().ServeHTTP(w, req)

	if w.Code != http.StatusNotFound {
		t.Fatalf("expected 404, got %d", w.Code)
	}
}

func TestListWorkflows_REST_Pagination(t *testing.T) {
	srv, _ := setupTestServer(t)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/workflows?limit=5&offset=10", nil)
	w := httptest.NewRecorder()
	srv.Router().ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
	}
}

func TestRunWorkflow_REST_InvalidID(t *testing.T) {
	srv, _ := setupTestServer(t)

	req := httptest.NewRequest(http.MethodPost, "/api/v1/workflows/not-a-uuid/run", nil)
	w := httptest.NewRecorder()
	srv.Router().ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", w.Code)
	}
}

func TestRunWorkflow_REST_MalformedBody(t *testing.T) {
	srv, _ := setupTestServer(t)
	wfID := uuid.New().String()

	req := httptest.NewRequest(http.MethodPost, "/api/v1/workflows/"+wfID+"/run", bytes.NewReader([]byte("{invalid")))
	req.Header.Set("Content-Type", "application/json")
	req.ContentLength = 8
	w := httptest.NewRecorder()
	srv.Router().ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d: %s", w.Code, w.Body.String())
	}
}

func TestGetExecution_REST_InvalidID(t *testing.T) {
	srv, _ := setupTestServer(t)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/executions/not-a-uuid", nil)
	w := httptest.NewRecorder()
	srv.Router().ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", w.Code)
	}
}

func TestGetExecution_REST_NotFound(t *testing.T) {
	srv, _ := setupTestServer(t)
	execID := uuid.New().String()

	req := httptest.NewRequest(http.MethodGet, "/api/v1/executions/"+execID, nil)
	w := httptest.NewRecorder()
	srv.Router().ServeHTTP(w, req)

	if w.Code != http.StatusNotFound {
		t.Fatalf("expected 404, got %d", w.Code)
	}
}

func TestGetExecutionTimeline_REST_Valid(t *testing.T) {
	srv, _ := setupTestServer(t)
	execID := uuid.New().String()

	req := httptest.NewRequest(http.MethodGet, "/api/v1/executions/"+execID+"/timeline", nil)
	w := httptest.NewRecorder()
	srv.Router().ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", w.Code)
	}

	var resp map[string]interface{}
	json.NewDecoder(w.Body).Decode(&resp)
	if resp["execution_id"] != execID {
		t.Errorf("expected execution_id=%s, got %v", execID, resp["execution_id"])
	}
}

func TestRerunExecution_REST_InvalidID(t *testing.T) {
	srv, _ := setupTestServer(t)

	req := httptest.NewRequest(http.MethodPost, "/api/v1/executions/not-a-uuid/rerun", nil)
	w := httptest.NewRecorder()
	srv.Router().ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", w.Code)
	}
}

func TestGetSchedule_REST_Empty(t *testing.T) {
	srv, _ := setupTestServer(t)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/schedules/any-id", nil)
	w := httptest.NewRecorder()
	srv.Router().ServeHTTP(w, req)

	if w.Code != http.StatusNotFound {
		t.Fatalf("expected 404, got %d", w.Code)
	}
}
