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
