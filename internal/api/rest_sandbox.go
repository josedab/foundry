package api

import (
	"encoding/json"
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"

	"github.com/foundry-ai/foundry/internal/playground"
)

// sandboxCreate creates an isolated sandbox environment for workflow testing.
func (s *RESTServer) sandboxCreate(w http.ResponseWriter, r *http.Request) {
	if s.sandboxService == nil {
		writeError(w, r, http.StatusServiceUnavailable, "sandbox service not initialized")
		return
	}
	var req struct {
		Code  string          `json:"code"`
		Input json.RawMessage `json:"input,omitempty"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBodySize)).Decode(&req); err != nil {
		writeError(w, r, http.StatusBadRequest, "invalid request body")
		return
	}
	if req.Code == "" {
		writeError(w, r, http.StatusBadRequest, "code is required")
		return
	}

	sb, err := s.sandboxService.CreateSandbox(req.Code, req.Input)
	if err != nil {
		s.writeInternalError(w, r, "failed to create sandbox", err)
		return
	}
	writeJSON(w, http.StatusCreated, sb)
}

// sandboxGet returns a sandbox environment by ID.
func (s *RESTServer) sandboxGet(w http.ResponseWriter, r *http.Request) {
	if s.sandboxService == nil {
		writeError(w, r, http.StatusServiceUnavailable, "sandbox service not initialized")
		return
	}
	id := chi.URLParam(r, "id")
	sb, err := s.sandboxService.GetSandbox(id)
	if err != nil {
		writeError(w, r, http.StatusNotFound, "sandbox not found")
		return
	}
	writeJSON(w, http.StatusOK, sb)
}

// sandboxRun runs a workflow within a sandbox environment.
func (s *RESTServer) sandboxRun(w http.ResponseWriter, r *http.Request) {
	if s.sandboxService == nil {
		writeError(w, r, http.StatusServiceUnavailable, "sandbox service not initialized")
		return
	}
	id := chi.URLParam(r, "id")
	result, err := s.sandboxService.SimulateExecution(id)
	if err != nil {
		writeError(w, r, http.StatusNotFound, "sandbox not found")
		return
	}
	writeJSON(w, http.StatusOK, result)
}

// sandboxGetByToken returns a shared sandbox by its share token.
func (s *RESTServer) sandboxGetByToken(w http.ResponseWriter, r *http.Request) {
	if s.sandboxService == nil {
		writeError(w, r, http.StatusServiceUnavailable, "sandbox service not initialized")
		return
	}
	token := chi.URLParam(r, "token")
	sb, err := s.sandboxService.GetByShareToken(token)
	if err != nil {
		writeError(w, r, http.StatusNotFound, "sandbox not found")
		return
	}
	writeJSON(w, http.StatusOK, sb)
}

// sandboxShareURL returns the shareable URL for a sandbox.
func (s *RESTServer) sandboxShareURL(w http.ResponseWriter, r *http.Request) {
	if s.sandboxService == nil {
		writeError(w, r, http.StatusServiceUnavailable, "sandbox service not initialized")
		return
	}
	id := chi.URLParam(r, "id")
	url := s.sandboxService.GenerateShareURL(id)
	if url == "" {
		writeError(w, r, http.StatusNotFound, "sandbox not found")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"share_url": url})
}

// sandboxListRecent returns recently created sandboxes.
func (s *RESTServer) sandboxListRecent(w http.ResponseWriter, r *http.Request) {
	if s.sandboxService == nil {
		writeError(w, r, http.StatusServiceUnavailable, "sandbox service not initialized")
		return
	}
	limit := 10
	if v := r.URL.Query().Get("limit"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 && n <= 50 {
			limit = n
		}
	}
	sandboxes := s.sandboxService.ListRecent(limit)
	writeJSON(w, http.StatusOK, sandboxes)
}

// sandboxExamples returns example sandbox configurations.
func (s *RESTServer) sandboxExamples(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, playground.BuiltinExamples())
}
