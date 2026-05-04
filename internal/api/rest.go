// Package api provides the REST API handlers and HTTP server for Foundry.
package api

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/google/uuid"

	"github.com/foundry-ai/foundry/internal/cloud"
	"github.com/foundry-ai/foundry/internal/composition"
	"github.com/foundry-ai/foundry/internal/dashboard"
	"github.com/foundry-ai/foundry/internal/events"
	"github.com/foundry-ai/foundry/internal/gitops"
	"github.com/foundry-ai/foundry/internal/llm"
	"github.com/foundry-ai/foundry/internal/optimizer"
	"github.com/foundry-ai/foundry/internal/prompt"
	"github.com/foundry-ai/foundry/internal/replay"
	"github.com/foundry-ai/foundry/internal/streaming"
	"github.com/foundry-ai/foundry/internal/webhooks"
)

// RESTServer provides the HTTP/REST API.
type RESTServer struct {
	router            *chi.Mux
	handlers          *Handlers
	eventBus          *events.Bus
	streamHub         *streaming.Hub
	llmRegistry       *llm.Registry
	optimizer         *optimizer.Engine
	replayManager     *replay.ReplayManager
	visualDebugger    *replay.VisualDebugger
	adaptiveOptimizer *optimizer.AdaptiveOptimizer
	gitopsController  *gitops.Controller
	eventMesh         *webhooks.EventMesh
	promptIDE         *prompt.IDE
	compositionLib    *composition.StepLibrary
	metering          *cloud.MeteringEngine
	freeTier          *cloud.FreeTierManager
	webhookInbound    *webhooks.InboundWebhookManager
	logger            *slog.Logger
	devMode           bool
}

// NewRESTServer creates a new REST API server.
func NewRESTServer(handlers *Handlers, eventBus *events.Bus, llmReg *llm.Registry, logger *slog.Logger, devMode bool) *RESTServer {
	r := chi.NewRouter()
	snapStore := replay.NewInMemorySnapshotStore()
	replayEngine := replay.NewEngine(snapStore, replay.DefaultRetentionPolicy(), logger)
	debugger := replay.NewDebugger(logger)
	s := &RESTServer{
		router:        r,
		handlers:      handlers,
		eventBus:      eventBus,
		streamHub:     streaming.NewHub(0),
		llmRegistry:   llmReg,
		optimizer:     optimizer.NewEngine(handlers.Store(), logger),
		replayManager: replay.NewReplayManager(replayEngine, debugger),
		visualDebugger: replay.NewVisualDebugger(replayEngine, debugger, logger),
		adaptiveOptimizer: optimizer.NewAdaptiveOptimizer(
			optimizer.RoutingPolicy{Strategy: optimizer.StrategyBalanced, QualityFloor: 0.7},
			optimizer.QualityGuardrail{MinQuality: 0.7, WindowSize: 100, FailureThreshold: 10},
			optimizer.RouterConfig{QualityThreshold: 0.7, MaxCostUSD: 1.0},
			logger,
		),
		gitopsController: gitops.NewController(gitops.RollbackPolicy{
			ErrorRateThreshold:   0.05,
			LatencyThreshold:     2 * time.Second,
			EvaluationWindow:     5 * time.Minute,
			MinEvaluationSamples: 10,
		}, logger),
		eventMesh:      webhooks.NewEventMesh(logger),
		promptIDE:      prompt.NewIDE(prompt.NewRegistry()),
		compositionLib: composition.NewStepLibrary(),
		metering:       cloud.NewMeteringEngine(logger),
		freeTier:       cloud.NewFreeTierManager(logger),
		webhookInbound: webhooks.NewInboundWebhookManager(logger),
		logger:         logger,
		devMode:        devMode,
	}
	s.setupRoutes()

	// Wire inbound webhook trigger to workflow execution
	s.webhookInbound.SetTriggerHandler(func(workflowID string, payload json.RawMessage) error {
		_, err := handlers.RunWorkflow(context.Background(), workflowID, payload)
		return err
	})

	return s
}

// Router returns the chi router for use with http.Server.
func (s *RESTServer) Router() http.Handler {
	return s.router
}

// Metering returns the metering engine for external integration.
func (s *RESTServer) Metering() *cloud.MeteringEngine {
	return s.metering
}

// AdaptiveOptimizer returns the adaptive optimizer for step execution integration.
func (s *RESTServer) AdaptiveOptimizer() *optimizer.AdaptiveOptimizer {
	return s.adaptiveOptimizer
}

// ReplayEngine returns the replay engine for snapshot recording.
func (s *RESTServer) ReplayEngine() *replay.Engine {
	return s.visualDebugger.Engine()
}

// GitOpsController returns the GitOps controller for lifecycle management.
func (s *RESTServer) GitOpsController() *gitops.Controller {
	return s.gitopsController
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
		s.writeInternalError(w, r, "internal server error", err)
		return
	}
	writeJSON(w, http.StatusCreated, wf)
}

func (s *RESTServer) listWorkflows(w http.ResponseWriter, r *http.Request) {
	limit, offset := parsePagination(r)
	workflows, err := s.handlers.ListWorkflows(r.Context(), limit, offset)
	if err != nil {
		s.logError(r, "failed to list workflows", slog.String("error", err.Error()))
		s.writeInternalError(w, r, "internal server error", err)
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

	// Enforce metering rate limits for registered cloud tenants
	tenantID := cloud.TenantFromContext(r.Context())
	if tenantID != "" {
		if err := s.metering.CheckRateLimit(r.Context(), tenantID, cloud.UsageTypeAPICalls); err != nil {
			writeError(w, r, http.StatusTooManyRequests, err.Error())
			return
		}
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
		s.writeInternalError(w, r, "internal server error", err)
		return
	}

	// Record usage event for cloud tenants
	if tenantID != "" {
		_, _ = s.metering.RecordEvent(r.Context(), tenantID, cloud.UsageTypeAPICalls, 1, workflowID)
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
	if workflowID != "" {
		if _, err := uuid.Parse(workflowID); err != nil {
			writeError(w, r, http.StatusBadRequest, "invalid workflow_id format")
			return
		}
	}
	limit, offset := parsePagination(r)
	execs, err := s.handlers.ListExecutions(r.Context(), workflowID, limit, offset)
	if err != nil {
		s.logError(r, "failed to list executions", slog.String("error", err.Error()))
		s.writeInternalError(w, r, "internal server error", err)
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
		s.writeInternalError(w, r, "internal server error", err)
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
		s.writeInternalError(w, r, "internal server error", err)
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
		s.writeInternalError(w, r, "internal server error", err)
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
		s.writeInternalError(w, r, "internal server error", err)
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
		s.writeInternalError(w, r, "internal server error", err)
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
	r.Body = http.MaxBytesReader(w, r.Body, maxBodySize)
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

func (s *RESTServer) optimizeWorkflow(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if _, err := uuid.Parse(id); err != nil {
		writeError(w, r, http.StatusBadRequest, "invalid workflow ID format")
		return
	}
	result, err := s.optimizer.Analyze(r.Context(), id)
	if err != nil {
		s.logError(r, "optimization analysis failed", slog.String("error", err.Error()))
		s.writeInternalError(w, r, "optimization analysis failed", err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (s *RESTServer) listAlertRules(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, []interface{}{})
}

func (s *RESTServer) streamLLMOutput(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if _, err := uuid.Parse(id); err != nil {
		writeError(w, r, http.StatusBadRequest, "invalid execution ID format")
		return
	}

	stepID := r.URL.Query().Get("step_id")

	flusher, ok := w.(http.Flusher)
	if !ok {
		writeError(w, r, http.StatusInternalServerError, "streaming not supported")
		return
	}

	sseCtx, sseCancel := context.WithTimeout(r.Context(), 30*time.Minute)
	defer sseCancel()

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	flusher.Flush()

	var ch chan streaming.StreamChunk
	if stepID != "" {
		ch = s.streamHub.SubscribeStep(id, stepID)
	} else {
		ch = s.streamHub.Subscribe(id)
	}
	if ch == nil {
		http.Error(w, "too many stream subscribers", http.StatusTooManyRequests)
		return
	}
	defer func() {
		if stepID != "" {
			s.streamHub.UnsubscribeStep(id, stepID, ch)
		} else {
			s.streamHub.Unsubscribe(id, ch)
		}
	}()

	for {
		select {
		case <-sseCtx.Done():
			return
		case chunk, ok := <-ch:
			if !ok {
				return
			}
			data, err := json.Marshal(chunk)
			if err != nil {
				continue
			}
			eventType := strings.ReplaceAll(strings.ReplaceAll(string(chunk.Type), "\n", ""), "\r", "")
			fmt.Fprintf(w, "event: %s\ndata: %s\n\n", eventType, string(data))
			flusher.Flush()
		}
	}
}

// StreamHub returns the streaming hub for external wiring.
func (s *RESTServer) StreamHub() *streaming.Hub {
	return s.streamHub
}

func (s *RESTServer) replayExecution(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if _, err := uuid.Parse(id); err != nil {
		writeError(w, r, http.StatusBadRequest, "invalid execution ID format")
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, maxBodySize)
	var req replay.ReplayRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		req = replay.ReplayRequest{}
	}
	req.ExecutionID = id

	result, err := s.replayManager.CreateReplay(r.Context(), req)
	if err != nil {
		s.logError(r, "replay failed", slog.String("error", err.Error()))
		s.writeInternalError(w, r, "replay failed", err)
		return
	}
	writeJSON(w, http.StatusCreated, result)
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

// writeInternalError writes an internal server error response. In dev mode, the
// underlying error string is included in the response body for easier debugging.
func (s *RESTServer) writeInternalError(w http.ResponseWriter, r *http.Request, msg string, err error) {
	resp := map[string]interface{}{
		"error": msg,
		"code":  http.StatusText(http.StatusInternalServerError),
	}
	if reqID := middleware.GetReqID(r.Context()); reqID != "" {
		resp["request_id"] = reqID
	}
	if s.devMode && err != nil {
		resp["detail"] = err.Error()
	}
	writeJSON(w, http.StatusInternalServerError, resp)
}
