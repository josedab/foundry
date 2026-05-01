package api

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"os"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

// RESTServer provides the HTTP/REST API.
type RESTServer struct {
	router   *chi.Mux
	handlers *Handlers
	logger   *slog.Logger
}

// NewRESTServer creates a new REST API server.
func NewRESTServer(handlers *Handlers, logger *slog.Logger) *RESTServer {
	r := chi.NewRouter()
	s := &RESTServer{
		router:   r,
		handlers: handlers,
		logger:   logger,
	}

	// Middleware
	r.Use(middleware.RequestID)
	r.Use(middleware.RealIP)
	if os.Getenv("FOUNDRY_LOG_LEVEL") == "debug" {
		r.Use(middleware.Logger)
	}
	r.Use(middleware.Recoverer)
	r.Use(middleware.Heartbeat("/healthz"))

	// Routes
	r.Route("/api/v1", func(r chi.Router) {
		// Workflows
		r.Post("/workflows", s.createWorkflow)
		r.Get("/workflows", s.listWorkflows)
		r.Get("/workflows/{id}", s.getWorkflow)

		// Executions
		r.Post("/workflows/{workflowID}/run", s.runWorkflow)
		r.Get("/executions/{id}", s.getExecution)
		r.Get("/executions", s.listExecutions)
		r.Post("/executions/{id}/cancel", s.cancelExecution)
		r.Post("/executions/{id}/suspend", s.suspendExecution)
		r.Post("/executions/{id}/resume", s.resumeExecution)

		// Health / status
		r.Get("/health", s.health)
		r.Get("/stats", s.stats)
	})

	// Prometheus metrics
	r.Handle("/metrics", promhttp.Handler())

	return s
}

// Router returns the chi router for use with http.Server.
func (s *RESTServer) Router() http.Handler {
	return s.router
}

// Serve starts the HTTP server.
func (s *RESTServer) Serve(port int) error {
	addr := fmt.Sprintf(":%d", port)
	s.logger.Info("REST server starting", slog.String("addr", addr))
	return http.ListenAndServe(addr, s.router)
}

func (s *RESTServer) createWorkflow(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Definition string `json:"definition"` // YAML string
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, r, http.StatusBadRequest, "invalid request body")
		return
	}

	wf, err := s.handlers.CreateWorkflow(r.Context(), []byte(req.Definition))
	if err != nil {
		writeError(w, r, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, wf)
}

func (s *RESTServer) listWorkflows(w http.ResponseWriter, r *http.Request) {
	workflows, err := s.handlers.ListWorkflows(r.Context(), 100, 0)
	if err != nil {
		writeError(w, r, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, workflows)
}

func (s *RESTServer) getWorkflow(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	wf, err := s.handlers.GetWorkflow(r.Context(), id)
	if err != nil {
		writeError(w, r, http.StatusNotFound, "workflow not found")
		return
	}
	writeJSON(w, http.StatusOK, wf)
}

func (s *RESTServer) runWorkflow(w http.ResponseWriter, r *http.Request) {
	workflowID := chi.URLParam(r, "workflowID")
	var req struct {
		Input json.RawMessage `json:"input,omitempty"`
	}
	if r.Body != nil && r.ContentLength != 0 {
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeError(w, r, http.StatusBadRequest, "invalid request body")
			return
		}
	}

	exec, err := s.handlers.RunWorkflow(r.Context(), workflowID, req.Input)
	if err != nil {
		writeError(w, r, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, exec)
}

func (s *RESTServer) getExecution(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	exec, err := s.handlers.GetExecution(r.Context(), id)
	if err != nil {
		writeError(w, r, http.StatusNotFound, "execution not found")
		return
	}
	writeJSON(w, http.StatusOK, exec)
}

func (s *RESTServer) listExecutions(w http.ResponseWriter, r *http.Request) {
	workflowID := r.URL.Query().Get("workflow_id")
	execs, err := s.handlers.ListExecutions(r.Context(), workflowID, 100, 0)
	if err != nil {
		writeError(w, r, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, execs)
}

func (s *RESTServer) cancelExecution(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if err := s.handlers.CancelExecution(r.Context(), id); err != nil {
		writeError(w, r, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"success": true})
}

func (s *RESTServer) suspendExecution(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if err := s.handlers.SuspendExecution(r.Context(), id); err != nil {
		writeError(w, r, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"success": true})
}

func (s *RESTServer) resumeExecution(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if err := s.handlers.ResumeExecution(r.Context(), id); err != nil {
		writeError(w, r, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"success": true})
}

func (s *RESTServer) health(w http.ResponseWriter, r *http.Request) {
	status, err := s.handlers.Health(r.Context())
	if err != nil {
		writeError(w, r, http.StatusServiceUnavailable, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, status)
}

func (s *RESTServer) stats(w http.ResponseWriter, r *http.Request) {
	stats, err := s.handlers.Stats(r.Context())
	if err != nil {
		s.logger.Error("failed to get stats", slog.String("error", err.Error()))
		writeError(w, r, http.StatusInternalServerError, "internal server error")
		return
	}
	writeJSON(w, http.StatusOK, stats)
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
