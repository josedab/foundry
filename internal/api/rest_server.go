// Package api provides the REST API handlers and HTTP server for Foundry.
package api

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"

	"github.com/foundry-ai/foundry/internal/cloud"
	"github.com/foundry-ai/foundry/internal/composition"
	"github.com/foundry-ai/foundry/internal/cost"
	"github.com/foundry-ai/foundry/internal/events"
	"github.com/foundry-ai/foundry/internal/gitops"
	"github.com/foundry-ai/foundry/internal/llm"
	"github.com/foundry-ai/foundry/internal/marketplace"
	"github.com/foundry-ai/foundry/internal/optimizer"
	"github.com/foundry-ai/foundry/internal/playground"
	"github.com/foundry-ai/foundry/internal/prompt"
	"github.com/foundry-ai/foundry/internal/replay"
	"github.com/foundry-ai/foundry/internal/streaming"
	"github.com/foundry-ai/foundry/internal/versioning"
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
	autoTuner         *optimizer.AutoTuner
	adaptiveOptimizer *optimizer.AdaptiveOptimizer
	gitopsController  *gitops.Controller
	eventMesh         *webhooks.EventMesh
	promptIDE         *prompt.IDE
	playgroundService *prompt.PlaygroundService
	compositionLib    *composition.StepLibrary
	metering          *cloud.MeteringEngine
	freeTier          *cloud.FreeTierManager
	webhookInbound    *webhooks.InboundWebhookManager
	analyticsService     *cost.DashboardService
	marketplaceRegistry  *marketplace.Registry
	communityHub         *marketplace.CommunityHub
	versionStore         *versioning.VersionStore
	healthMonitor     *versioning.HealthMonitor
	gradualRollout    *versioning.GradualRollout
	headerRouter      *versioning.HeaderRouter
	semanticCache     *llm.SemanticCache
	triggerManager    *events.TriggerManager
	sandboxService    *playground.Service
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
		playgroundService: prompt.NewPlaygroundService(prompt.NewIDE(prompt.NewRegistry())),
		compositionLib: composition.NewStepLibrary(),
		metering:       cloud.NewMeteringEngine(logger),
		freeTier:       cloud.NewFreeTierManager(logger),
		webhookInbound:   webhooks.NewInboundWebhookManager(logger),
		analyticsService: cost.NewDashboardService(cost.NewAnalytics()),
		logger:           logger,
		devMode:          devMode,
	}

	// Initialize marketplace subsystem
	mpStore := marketplace.NewInMemoryTemplateStore()
	s.marketplaceRegistry = marketplace.NewRegistry(mpStore, logger)
	s.communityHub = marketplace.NewCommunityHub(s.marketplaceRegistry, logger)

	// Initialize versioning subsystem
	vs := versioning.NewVersionStore(logger)
	hm := versioning.NewHealthMonitor(vs, logger)
	s.versionStore = vs
	s.healthMonitor = hm
	s.gradualRollout = versioning.NewGradualRollout(vs, hm, logger)
	s.headerRouter = versioning.NewHeaderRouter(vs)

	// Initialize semantic cache
	s.semanticCache = llm.NewSemanticCache(llm.DefaultCacheConfig(), nil, logger)

	// Initialize trigger manager
	s.triggerManager = events.NewTriggerManager(logger)

	// Initialize sandbox playground service
	s.sandboxService = playground.NewService(playground.PlaygroundConfig{}, logger)

	// Initialize auto-tuner
	s.autoTuner = optimizer.NewAutoTuner(s.optimizer, s.adaptiveOptimizer)

	s.setupRoutes()

	// Wire inbound webhook trigger to workflow execution
	s.webhookInbound.SetTriggerHandler(func(ctx context.Context, workflowID string, payload json.RawMessage) error {
		_, err := handlers.RunWorkflow(ctx, workflowID, payload)
		return err
	})

	// Wire trigger manager to workflow execution
	s.triggerManager.SetExecutionCallback(func(ctx context.Context, workflowID string, input json.RawMessage) error {
		_, err := handlers.RunWorkflow(ctx, workflowID, input)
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

// StreamHub returns the streaming hub for external wiring.
func (s *RESTServer) StreamHub() *streaming.Hub {
	return s.streamHub
}

// maxBodySize is the maximum allowed request body size (1 MB).
const maxBodySize = 1 << 20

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

// logError logs an error with the chi request ID included automatically.
func (s *RESTServer) logError(r *http.Request, msg string, attrs ...slog.Attr) {
	attrs = append(attrs, slog.String("request_id", middleware.GetReqID(r.Context())))
	args := make([]any, len(attrs))
	for i, a := range attrs {
		args[i] = a
	}
	s.logger.Error(msg, args...)
}
