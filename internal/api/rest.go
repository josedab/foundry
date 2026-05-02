// Package api provides the REST API handlers and HTTP server for Foundry.
package api

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/google/uuid"
	"github.com/prometheus/client_golang/prometheus/promhttp"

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

	// Middleware
	r.Use(middleware.RequestID)
	r.Use(middleware.RealIP)
	r.Use(middleware.Heartbeat("/healthz"))
	if os.Getenv("FOUNDRY_LOG_LEVEL") == "debug" {
		r.Use(middleware.Logger)
	}
	r.Use(middleware.Recoverer)
	r.Use(corsMiddleware)
	r.Use(securityHeaders)

	// Routes
	r.Route("/api/v1", func(r chi.Router) {
		// Request context deadline
		r.Use(requestTimeout(30 * time.Second))

		// API key authentication (when FOUNDRY_API_KEY is set)
		if apiKey := os.Getenv("FOUNDRY_API_KEY"); apiKey != "" {
			r.Use(apiKeyAuth(apiKey))
		}

		// Rate limit mutation endpoints
		r.Group(func(r chi.Router) {
			r.Use(middleware.Throttle(100))
			r.Use(requireJSON)
			r.Post("/workflows", s.createWorkflow)
			r.Delete("/workflows/{id}", s.deleteWorkflow)
			r.Post("/workflows/{workflowID}/run", s.runWorkflow)
			r.Post("/executions/{id}/cancel", s.cancelExecution)
			r.Post("/executions/{id}/suspend", s.suspendExecution)
			r.Post("/executions/{id}/resume", s.resumeExecution)
			r.Post("/executions/{id}/rerun", s.rerunExecution)
		})

		// Read-only endpoints (higher throttle to prevent DB pool exhaustion)
		r.Group(func(r chi.Router) {
			r.Use(middleware.Throttle(200))
			r.Get("/workflows", s.listWorkflows)
			r.Get("/workflows/{id}", s.getWorkflow)
			r.Get("/executions/{id}", s.getExecution)
			r.Get("/executions", s.listExecutions)
			r.Get("/executions/{id}/events", s.streamEvents)

			// Health / status
			r.Get("/health", s.health)
			r.Get("/stats", s.stats)

			// Schedules (read)
			r.Get("/schedules", s.listSchedules)
			r.Get("/schedules/{id}", s.getSchedule)

			// Replay / time-travel debugging
			r.Get("/executions/{id}/timeline", s.getExecutionTimeline)
			r.Get("/executions/{id}/cost-breakdown", s.getCostBreakdown)
		})
	})

	// Prometheus metrics (behind API key auth if configured)
	if apiKey := os.Getenv("FOUNDRY_API_KEY"); apiKey != "" {
		r.Group(func(r chi.Router) {
			r.Use(apiKeyAuth(apiKey))
			r.Handle("/metrics", promhttp.Handler())
		})
	} else {
		r.Handle("/metrics", promhttp.Handler())
	}

	// Dashboard (embedded SPA) — behind API key auth if configured
	if apiKey := os.Getenv("FOUNDRY_API_KEY"); apiKey != "" {
		r.Group(func(r chi.Router) {
			r.Use(apiKeyAuth(apiKey))
			r.Handle("/dashboard", http.RedirectHandler("/dashboard/", http.StatusMovedPermanently))
			r.Mount("/dashboard/", http.StripPrefix("/dashboard/", dashboard.Handler(logger)))
		})
	} else {
		r.Handle("/dashboard", http.RedirectHandler("/dashboard/", http.StatusMovedPermanently))
		r.Mount("/dashboard/", http.StripPrefix("/dashboard/", dashboard.Handler(logger)))
	}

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
	// Placeholder: schedule store not yet wired to REST server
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
	writeError(w, r, http.StatusNotImplemented, "rerun is not yet implemented")
}

func (s *RESTServer) getExecutionTimeline(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if _, err := uuid.Parse(id); err != nil {
		writeError(w, r, http.StatusBadRequest, "invalid execution ID format")
		return
	}
	// Placeholder: timeline store not yet wired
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

func (s *RESTServer) streamEvents(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if _, err := uuid.Parse(id); err != nil {
		writeError(w, r, http.StatusBadRequest, "invalid execution ID format")
		return
	}

	flusher, ok := w.(http.Flusher)
	if !ok {
		writeError(w, r, http.StatusInternalServerError, "streaming not supported")
		return
	}

	// Limit SSE connections to 30 minutes to prevent resource exhaustion
	sseCtx, sseCancel := context.WithTimeout(r.Context(), 30*time.Minute)
	defer sseCancel()

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	flusher.Flush()

	ch := s.eventBus.Subscribe(id)
	if ch == nil {
		http.Error(w, "too many subscribers for this execution", http.StatusTooManyRequests)
		return
	}
	defer s.eventBus.Unsubscribe(id, ch)

	for {
		select {
		case <-sseCtx.Done():
			return
		case event, ok := <-ch:
			if !ok {
				return
			}
			data, err := json.Marshal(event)
			if err != nil {
				continue
			}
			eventType := strings.NewReplacer("\n", "", "\r", "").Replace(string(event.Type))
			fmt.Fprintf(w, "event: %s\ndata: %s\n\n", eventType, string(data))
			flusher.Flush()
		}
	}
}

// requestTimeout sets a deadline on the request context.
func requestTimeout(d time.Duration) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ctx, cancel := context.WithTimeout(r.Context(), d)
			defer cancel()
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

// corsMiddleware adds CORS headers. Allowed origins are configured via
// FOUNDRY_CORS_ORIGINS (comma-separated). If unset, no origins are allowed.
func corsMiddleware(next http.Handler) http.Handler {
	allowedOrigins := make(map[string]bool)
	if origins := os.Getenv("FOUNDRY_CORS_ORIGINS"); origins != "" {
		for _, o := range strings.Split(origins, ",") {
			allowedOrigins[strings.TrimSpace(o)] = true
		}
	}

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := r.Header.Get("Origin")
		if origin != "" && allowedOrigins[origin] {
			w.Header().Set("Access-Control-Allow-Origin", origin)
			w.Header().Set("Access-Control-Allow-Methods", "GET, POST, DELETE, OPTIONS")
			w.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type")
			w.Header().Set("Access-Control-Max-Age", "86400")
			w.Header().Set("Vary", "Origin")
		}

		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}

		next.ServeHTTP(w, r)
	})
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

// requireJSON rejects POST requests without Content-Type: application/json.
func requireJSON(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.ContentLength == 0 {
			next.ServeHTTP(w, r)
			return
		}
		ct := r.Header.Get("Content-Type")
		if !strings.HasPrefix(ct, "application/json") {
			writeError(w, r, http.StatusUnsupportedMediaType, "Content-Type must be application/json")
			return
		}
		next.ServeHTTP(w, r)
	})
}

// securityHeaders sets standard security headers on all responses.
func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Strict-Transport-Security", "max-age=63072000; includeSubDomains")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Permissions-Policy", "camera=(), microphone=(), geolocation=()")
		next.ServeHTTP(w, r)
	})
}

// apiKeyAuth returns middleware that validates the Authorization: Bearer <key> header.
func apiKeyAuth(expectedKey string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			auth := r.Header.Get("Authorization")
			if auth == "" {
				writeError(w, r, http.StatusUnauthorized, "missing authorization header")
				return
			}
			token := strings.TrimPrefix(auth, "Bearer ")
			if token == auth || subtle.ConstantTimeCompare([]byte(token), []byte(expectedKey)) != 1 {
				writeError(w, r, http.StatusUnauthorized, "invalid API key")
				return
			}
			next.ServeHTTP(w, r)
		})
	}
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
