package dashboard

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
)

func newTestHandler() (*StudioManager, *StudioAPIHandler) {
	logger := slog.Default()
	sm := NewStudioManager(logger)
	h := NewStudioAPIHandler(sm, logger)
	return sm, h
}

func TestNewStudioAPIHandler_Init(t *testing.T) {
	sm, h := newTestHandler()
	if h.studio != sm {
		t.Error("studio not set")
	}
	if h.logger == nil {
		t.Error("logger not set")
	}
}

func TestHandleGetPalette_HTTP(t *testing.T) {
	_, h := newTestHandler()
	req := httptest.NewRequest(http.MethodGet, "/api/studio/palette", nil)
	w := httptest.NewRecorder()

	h.HandleGetPalette(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("status = %d, want 200", w.Code)
	}
	if ct := w.Header().Get("Content-Type"); ct != "application/json" {
		t.Errorf("content-type = %q", ct)
	}

	var palette []StepPaletteItem
	if err := json.NewDecoder(w.Body).Decode(&palette); err != nil {
		t.Fatalf("decode error: %v", err)
	}
	if len(palette) == 0 {
		t.Error("palette should not be empty")
	}
}

func TestHandleCreateSession_HTTP(t *testing.T) {
	_, h := newTestHandler()

	t.Run("with user_id", func(t *testing.T) {
		body := bytes.NewBufferString(`{"user_id": "user-123"}`)
		req := httptest.NewRequest(http.MethodPost, "/api/studio/sessions", body)
		w := httptest.NewRecorder()

		h.HandleCreateSession(w, req)

		if w.Code != http.StatusCreated {
			t.Errorf("status = %d, want 201", w.Code)
		}
		var session StudioSession
		json.NewDecoder(w.Body).Decode(&session)
		if session.UserID != "user-123" {
			t.Errorf("user_id = %q", session.UserID)
		}
		if session.ID == "" {
			t.Error("session ID should not be empty")
		}
	})

	t.Run("malformed body defaults to anonymous", func(t *testing.T) {
		body := bytes.NewBufferString(`{invalid`)
		req := httptest.NewRequest(http.MethodPost, "/api/studio/sessions", body)
		w := httptest.NewRecorder()

		h.HandleCreateSession(w, req)

		if w.Code != http.StatusCreated {
			t.Errorf("status = %d, want 201", w.Code)
		}
		var session StudioSession
		json.NewDecoder(w.Body).Decode(&session)
		if session.UserID != "anonymous" {
			t.Errorf("user_id = %q, want anonymous", session.UserID)
		}
	})
}

func TestHandleGetSession_HTTP(t *testing.T) {
	sm, h := newTestHandler()

	t.Run("missing session_id", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api/studio/sessions", nil)
		w := httptest.NewRecorder()
		h.HandleGetSession(w, req)
		if w.Code != http.StatusBadRequest {
			t.Errorf("status = %d, want 400", w.Code)
		}
	})

	t.Run("not found", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api/studio/sessions?session_id=nonexistent", nil)
		w := httptest.NewRecorder()
		h.HandleGetSession(w, req)
		if w.Code != http.StatusNotFound {
			t.Errorf("status = %d, want 404", w.Code)
		}
	})

	t.Run("success", func(t *testing.T) {
		session := sm.CreateSession("user-1")
		req := httptest.NewRequest(http.MethodGet, "/api/studio/sessions?session_id="+session.ID, nil)
		w := httptest.NewRecorder()
		h.HandleGetSession(w, req)
		if w.Code != http.StatusOK {
			t.Errorf("status = %d, want 200", w.Code)
		}
		var got StudioSession
		json.NewDecoder(w.Body).Decode(&got)
		if got.ID != session.ID {
			t.Errorf("got ID = %q, want %q", got.ID, session.ID)
		}
	})
}

func TestHandleUpdateGraph_HTTP(t *testing.T) {
	sm, h := newTestHandler()

	t.Run("invalid body", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodPut, "/api/studio/graph", bytes.NewBufferString(`{bad`))
		w := httptest.NewRecorder()
		h.HandleUpdateGraph(w, req)
		if w.Code != http.StatusBadRequest {
			t.Errorf("status = %d, want 400", w.Code)
		}
	})

	t.Run("session not found", func(t *testing.T) {
		body, _ := json.Marshal(map[string]interface{}{
			"session_id": "nonexistent",
			"graph":      WorkflowGraph{Name: "test"},
		})
		req := httptest.NewRequest(http.MethodPut, "/api/studio/graph", bytes.NewReader(body))
		w := httptest.NewRecorder()
		h.HandleUpdateGraph(w, req)
		if w.Code != http.StatusNotFound {
			t.Errorf("status = %d, want 404", w.Code)
		}
	})

	t.Run("success", func(t *testing.T) {
		session := sm.CreateSession("user-1")
		body, _ := json.Marshal(map[string]interface{}{
			"session_id": session.ID,
			"graph": WorkflowGraph{
				Name: "Updated",
				Nodes: []GraphNode{{ID: "n1", Type: "cpu", Label: "Process"}},
			},
		})
		req := httptest.NewRequest(http.MethodPut, "/api/studio/graph", bytes.NewReader(body))
		w := httptest.NewRecorder()
		h.HandleUpdateGraph(w, req)
		if w.Code != http.StatusOK {
			t.Errorf("status = %d, want 200", w.Code)
		}
	})
}

func TestHandlePreviewYAML_HTTP(t *testing.T) {
	_, h := newTestHandler()

	t.Run("invalid body", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodPost, "/api/studio/preview", bytes.NewBufferString(`{bad`))
		w := httptest.NewRecorder()
		h.HandlePreviewYAML(w, req)
		if w.Code != http.StatusBadRequest {
			t.Errorf("status = %d, want 400", w.Code)
		}
	})

	t.Run("valid graph", func(t *testing.T) {
		graph := WorkflowGraph{
			Name:    "test-wf",
			Version: "1.0",
			Nodes: []GraphNode{
				{ID: "s1", Type: "inference", Label: "LLM", Handler: "openai.chat"},
			},
		}
		body, _ := json.Marshal(graph)
		req := httptest.NewRequest(http.MethodPost, "/api/studio/preview", bytes.NewReader(body))
		w := httptest.NewRecorder()
		h.HandlePreviewYAML(w, req)

		if w.Code != http.StatusOK {
			t.Errorf("status = %d, want 200", w.Code)
		}
		var preview YAMLPreview
		json.NewDecoder(w.Body).Decode(&preview)
		if !preview.Valid {
			t.Errorf("expected valid, errors: %v", preview.Errors)
		}
	})
}

func TestConcurrentSessionCreation_HTTP(t *testing.T) {
	sm, _ := newTestHandler()
	var wg sync.WaitGroup

	sessions := make([]*StudioSession, 20)
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			sessions[i] = sm.CreateSession("user-concurrent")
		}(i)
	}
	wg.Wait()

	ids := make(map[string]bool)
	for _, s := range sessions {
		if s == nil {
			t.Fatal("nil session")
		}
		if ids[s.ID] {
			t.Errorf("duplicate session ID: %s", s.ID)
		}
		ids[s.ID] = true
	}
}
