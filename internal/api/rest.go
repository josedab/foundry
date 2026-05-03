// Package api provides the REST API handlers and HTTP server for Foundry.
package api

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/google/uuid"

	"github.com/foundry-ai/foundry/internal/dashboard"
	"github.com/foundry-ai/foundry/internal/events"
)

// RESTServer provides the HTTP/REST API.
type RESTServer struct {
	router   *chi.Mux
	handlers *Handlers
	eventBus *events.Bus
	logger   *slog.Logger
}

// NewRESTServer creates a new REST API server.
func NewRESTServer(handlers *Handlers, eventBus *events.Bus, logger *slog.Logger) *RESTServer {
	r := chi.NewRouter()
	s := &RESTServer{
		router:   r,
		handlers: handlers,
		eventBus: eventBus,
		logger:   logger,
	}
	s.setupRoutes()
	return s
}

// Router returns the chi router for use with http.Server.
func (s *RESTServer) Router() http.Handler {
	return s.router
}

// maxBodySize is the maximum allowed request body size (1 MB).
const maxBodySize = 1 << 20

func (s *RESTServer) createWorkflow(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxBodySize)
	var req struct {
		Definition string `json:"definition"` // YAML string
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, r, http.StatusBadRequest, "invalid request body")
		return
	}

	wf, err := s.handlers.CreateWorkflow(r.Context(), []byte(req.Definition))
	if err != nil {
		s.logError(r, "failed to create workflow", slog.String("error", err.Error()))
		writeError(w, r, http.StatusInternalServerError, "internal server error")
		return
	}
	writeJSON(w, http.StatusCreated, wf)
}

func (s *RESTServer) listWorkflows(w http.ResponseWriter, r *http.Request) {
	limit, offset := parsePagination(r)
	workflows, err := s.handlers.ListWorkflows(r.Context(), limit, offset)
	if err != nil {
		s.logError(r, "failed to list workflows", slog.String("error", err.Error()))
		writeError(w, r, http.StatusInternalServerError, "internal server error")
		return
	}
	writeJSON(w, http.StatusOK, workflows)
}

func (s *RESTServer) getWorkflow(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if _, err := uuid.Parse(id); err != nil {
		writeError(w, r, http.StatusBadRequest, "invalid workflow ID format")
		return
	}
	wf, err := s.handlers.GetWorkflow(r.Context(), id)
	if err != nil {
		writeError(w, r, http.StatusNotFound, "workflow not found")
		return
	}
	writeJSON(w, http.StatusOK, wf)
}

func (s *RESTServer) deleteWorkflow(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if _, err := uuid.Parse(id); err != nil {
		writeError(w, r, http.StatusBadRequest, "invalid workflow ID format")
		return
	}
	if err := s.handlers.DeleteWorkflow(r.Context(), id); err != nil {
		s.logError(r, "failed to delete workflow", slog.String("error", err.Error()), slog.String("id", id))
		writeError(w, r, http.StatusNotFound, "workflow not found")
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"success": true})
}

func (s *RESTServer) runWorkflow(w http.ResponseWriter, r *http.Request) {
	workflowID := chi.URLParam(r, "workflowID")
	if _, err := uuid.Parse(workflowID); err != nil {
		writeError(w, r, http.StatusBadRequest, "invalid workflow ID format")
		return
	}
	var req struct {
		Input json.RawMessage `json:"input,omitempty"`
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxBodySize)
	if r.Body != nil && r.ContentLength != 0 {
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeError(w, r, http.StatusBadRequest, "invalid request body")
			return
		}
	}

	exec, err := s.handlers.RunWorkflow(r.Context(), workflowID, req.Input)
	if err != nil {
		s.logError(r, "failed to run workflow", slog.String("error", err.Error()), slog.String("workflow_id", workflowID))
		writeError(w, r, http.StatusInternalServerError, "internal server error")
		return
	}
	writeJSON(w, http.StatusCreated, exec)
}

func (s *RESTServer) getExecution(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if _, err := uuid.Parse(id); err != nil {
		writeError(w, r, http.StatusBadRequest, "invalid execution ID format")
		return
	}
	exec, err := s.handlers.GetExecution(r.Context(), id)
	if err != nil {
		writeError(w, r, http.StatusNotFound, "execution not found")
		return
	}
	writeJSON(w, http.StatusOK, exec)
}

func (s *RESTServer) listExecutions(w http.ResponseWriter, r *http.Request) {
	workflowID := r.URL.Query().Get("workflow_id")
	limit, offset := parsePagination(r)
	execs, err := s.handlers.ListExecutions(r.Context(), workflowID, limit, offset)
	if err != nil {
		s.logError(r, "failed to list executions", slog.String("error", err.Error()))
		writeError(w, r, http.StatusInternalServerError, "internal server error")
		return
	}
	writeJSON(w, http.StatusOK, execs)
}

func (s *RESTServer) cancelExecution(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if _, err := uuid.Parse(id); err != nil {
		writeError(w, r, http.StatusBadRequest, "invalid execution ID format")
		return
	}
	if err := s.handlers.CancelExecution(r.Context(), id); err != nil {
		s.logError(r, "failed to cancel execution", slog.String("error", err.Error()), slog.String("id", id))
		writeError(w, r, http.StatusInternalServerError, "internal server error")
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"success": true})
}

func (s *RESTServer) suspendExecution(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if _, err := uuid.Parse(id); err != nil {
		writeError(w, r, http.StatusBadRequest, "invalid execution ID format")
		return
	}
	if err := s.handlers.SuspendExecution(r.Context(), id); err != nil {
		s.logError(r, "failed to suspend execution", slog.String("error", err.Error()), slog.String("id", id))
		writeError(w, r, http.StatusInternalServerError, "internal server error")
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"success": true})
}

func (s *RESTServer) resumeExecution(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if _, err := uuid.Parse(id); err != nil {
		writeError(w, r, http.StatusBadRequest, "invalid execution ID format")
		return
	}
	if err := s.handlers.ResumeExecution(r.Context(), id); err != nil {
		s.logError(r, "failed to resume execution", slog.String("error", err.Error()), slog.String("id", id))
		writeError(w, r, http.StatusInternalServerError, "internal server error")
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"success": true})
}

func (s *RESTServer) health(w http.ResponseWriter, r *http.Request) {
	status, err := s.handlers.Health(r.Context())
	if err != nil {
		s.logError(r, "health check failed", slog.String("error", err.Error()))
		writeError(w, r, http.StatusServiceUnavailable, "service unavailable")
		return
	}
	writeJSON(w, http.StatusOK, status)
}

func (s *RESTServer) stats(w http.ResponseWriter, r *http.Request) {
	stats, err := s.handlers.Stats(r.Context())
	if err != nil {
		s.logError(r, "failed to get stats", slog.String("error", err.Error()))
		writeError(w, r, http.StatusInternalServerError, "internal server error")
		return
	}
	writeJSON(w, http.StatusOK, stats)
}

func (s *RESTServer) listSchedules(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, []interface{}{})
}

func (s *RESTServer) getSchedule(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if id == "" {
		writeError(w, r, http.StatusBadRequest, "schedule ID required")
		return
	}
	writeError(w, r, http.StatusNotFound, "schedule not found")
}

func (s *RESTServer) rerunExecution(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if _, err := uuid.Parse(id); err != nil {
		writeError(w, r, http.StatusBadRequest, "invalid execution ID format")
		return
	}

	exec, err := s.handlers.GetExecution(r.Context(), id)
	if err != nil {
		writeError(w, r, http.StatusNotFound, "execution not found")
		return
	}

	newExec, err := s.handlers.RunWorkflow(r.Context(), exec.WorkflowID, exec.Input)
	if err != nil {
		s.logError(r, "failed to rerun execution", slog.String("error", err.Error()), slog.String("original_id", id))
		writeError(w, r, http.StatusInternalServerError, "internal server error")
		return
	}
	writeJSON(w, http.StatusCreated, newExec)
}

func (s *RESTServer) getExecutionTimeline(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if _, err := uuid.Parse(id); err != nil {
		writeError(w, r, http.StatusBadRequest, "invalid execution ID format")
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"execution_id": id,
		"snapshots":    []interface{}{},
	})
}

func (s *RESTServer) getCostBreakdown(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if _, err := uuid.Parse(id); err != nil {
		writeError(w, r, http.StatusBadRequest, "invalid execution ID format")
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"execution_id": id,
		"total_cost":   0,
		"steps":        []interface{}{},
	})
}

func (s *RESTServer) getStepPalette(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, dashboard.GetStepPalette())
}

func (s *RESTServer) createStudioSession(w http.ResponseWriter, r *http.Request) {
	studio := dashboard.NewStudioManager(s.logger)
	session := studio.CreateSession("api-user")
	writeJSON(w, http.StatusCreated, session)
}

func (s *RESTServer) previewYAML(w http.ResponseWriter, r *http.Request) {
	var graph dashboard.WorkflowGraph
	if err := json.NewDecoder(r.Body).Decode(&graph); err != nil {
		writeError(w, r, http.StatusBadRequest, "invalid graph")
		return
	}
	preview := dashboard.GraphToYAML(graph)
	writeJSON(w, http.StatusOK, preview)
}

func (s *RESTServer) listAlerts(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, []interface{}{})
}

func (s *RESTServer) listAlertRules(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, []interface{}{})
}

// logError logs an error with the chi request ID included automatically.
func (s *RESTServer) logError(r *http.Request, msg string, attrs ...slog.Attr) {
	attrs = append(attrs, slog.String("request_id", middleware.GetReqID(r.Context())))
	args := make([]any, len(attrs))
	for i, a := range attrs {
		args[i] = a
	}
	s.logger.Error(msg, args...)
}

// maxPageLimit is the maximum number of items per page.
const maxPageLimit = 100

// maxOffset is the maximum allowed pagination offset to prevent DoS.
const maxOffset = 100000

// parsePagination extracts and validates limit/offset query parameters.
func parsePagination(r *http.Request) (limit, offset int) {
	limit = maxPageLimit
	if v := r.URL.Query().Get("limit"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 && n <= maxPageLimit {
			limit = n
		}
	}
	if v := r.URL.Query().Get("offset"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n >= 0 && n <= maxOffset {
			offset = n
		}
	}
	return limit, offset
}

func writeJSON(w http.ResponseWriter, code int, v interface{}) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	if err := json.NewEncoder(w).Encode(v); err != nil {
		slog.Error("failed to encode JSON response", slog.String("error", err.Error()))
	}
}

func writeError(w http.ResponseWriter, r *http.Request, code int, msg string) {
	resp := map[string]interface{}{
		"error": msg,
		"code":  http.StatusText(code),
	}
	if reqID := middleware.GetReqID(r.Context()); reqID != "" {
		resp["request_id"] = reqID
	}
	writeJSON(w, code, resp)
}
