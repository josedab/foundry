package api

import (
	"log/slog"
	"net/http"
	"os"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/prometheus/client_golang/prometheus/promhttp"

	"github.com/foundry-ai/foundry/internal/dashboard"
)

// setupRoutes configures all HTTP routes, middleware, and authentication.
func (s *RESTServer) setupRoutes() {
	r := s.router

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
	r.Use(csrfProtection)

	// Routes
	r.Route("/api/v1", func(r chi.Router) {
		// Request context deadline
		r.Use(requestTimeout(30 * time.Second))

		// API key authentication (when FOUNDRY_API_KEY is set)
		if apiKey := os.Getenv("FOUNDRY_API_KEY"); apiKey != "" {
			r.Use(apiKeyAuth(apiKey))
		} else {
			slog.Warn("FOUNDRY_API_KEY is not set: all API endpoints are publicly accessible with no authentication")
		}

		// Rate limit mutation endpoints
		r.Group(func(r chi.Router) {
			r.Use(middleware.Throttle(100))
			r.Use(perIPRateLimit(20, 1*time.Minute))
			r.Use(requireJSON)
			r.Post("/workflows", s.createWorkflow)
			r.Delete("/workflows/{id}", s.deleteWorkflow)
			r.Post("/workflows/{workflowID}/run", s.runWorkflow)
			r.Post("/workflows/{id}/optimize", s.optimizeWorkflow)
			r.Post("/executions/{id}/cancel", s.cancelExecution)
			r.Post("/executions/{id}/suspend", s.suspendExecution)
			r.Post("/executions/{id}/resume", s.resumeExecution)
			r.Post("/executions/{id}/rerun", s.rerunExecution)
			r.Post("/executions/{id}/replay", s.replayExecution)
			r.Post("/studio/sessions", s.createStudioSession)
			r.Post("/studio/preview-yaml", s.previewYAML)

			// Feature endpoints (mutations)
			r.Post("/migrate/temporal", s.migrateFromTemporal)
			r.Post("/migrate/import", s.importFromFormat)
			r.Post("/executions/{id}/checkpoint", s.createCheckpoint)
			r.Post("/eval/benchmark", s.runBenchmark)
			r.Post("/templates/resolve", s.resolveTemplate)
			r.Post("/multimodal/detect", s.detectModality)
			r.Post("/prompts/preview", s.previewPrompt)
			r.Post("/prompts/lint", s.lintPrompt)
			r.Post("/optimizer/route", s.routeOptimizer)
			r.Post("/gitops/repos", s.addGitOpsRepo)
			r.Post("/events/topics", s.createTopic)
			r.Post("/events/topics/{name}/publish", s.publishToTopic)
			r.Post("/webhooks/inbound", s.createInboundEndpoint)

			// Trigger endpoints (mutations)
			r.Post("/triggers", s.createTrigger)
			r.Delete("/triggers/{id}", s.removeTrigger)
			r.Post("/triggers/{id}/test", s.testTrigger)
			r.Post("/triggers/dlq/{eventId}/retry", s.retryDLQEntry)

			// Optimizer auto-tuner endpoints (mutations)
			r.Post("/optimizer/{workflowId}/analyze", s.analyzeWorkflowOptimizer)
			r.Post("/optimizer/{workflowId}/apply", s.applyOptimizer)
			r.Post("/optimizer/{workflowId}/auto-apply", s.autoApplyOptimizer)
			r.Post("/optimizer/feedback", s.recordOptimizerFeedback)

			// Versioning endpoints (mutations)
			r.Post("/versions", s.storeVersion)
			r.Post("/versions/{name}/canary", s.setCanary)
			r.Delete("/versions/{name}/canary", s.removeCanary)
			r.Post("/versions/{name}/canary/policy", s.setCanaryPolicy)
			r.Post("/versions/{name}/rollout", s.startRollout)
			r.Post("/versions/{name}/rollout/advance", s.advanceRollout)
			r.Post("/versions/{name}/rollback", s.rollbackVersion)
			r.Post("/versions/{name}/route", s.routeVersion)

			// Analytics budget mutation
			r.Post("/analytics/budgets", s.handleAnalyticsSetBudget)

			// Marketplace endpoints (mutations)
			r.Post("/marketplace/publish", s.publishTemplate)
			r.Post("/marketplace/templates/{id}/install", s.installMarketplaceTemplate)
			r.Delete("/marketplace/templates/{id}", s.deleteMarketplaceTemplate)
			r.Post("/marketplace/templates/{id}/review", s.addTemplateReview)
			r.Post("/marketplace/templates/{id}/fork", s.forkMarketplaceTemplate)

			// Debugger endpoints (mutations)
			r.Post("/debugger/{executionId}/breakpoints", s.debuggerSetBreakpoint)
			r.Delete("/debugger/{executionId}/breakpoints/{stepId}", s.debuggerRemoveBreakpoint)
			r.Post("/debugger/{executionId}/checkpoints", s.debuggerCreateCheckpoint)
			r.Post("/debugger/checkpoints/{checkpointId}/replay", s.debuggerReplayCheckpoint)
			r.Post("/debugger/sessions", s.debuggerCreateSession)
			r.Post("/debugger/sessions/{sessionId}/join", s.debuggerJoinSession)
			r.Post("/debugger/sessions/{sessionId}/annotate", s.debuggerAnnotate)

			// Testing endpoints (mutations)
			r.Post("/testing/run", s.runTestsAPI)
			r.Post("/testing/lint", s.lintTestsAPI)
			r.Post("/testing/suite", s.runSuiteAPI)

			// Cache endpoints (mutations)
			r.Post("/cache/invalidate", s.handleInvalidateCache)
			r.Post("/cache/clear", s.handleClearCache)
			r.Put("/cache/config", s.handleUpdateCacheConfig)

			// Playground endpoints (mutations)
			r.Post("/playground/workspaces", s.playgroundCreateWorkspace)
			r.Delete("/playground/workspaces/{id}", s.playgroundDeleteWorkspace)
			r.Post("/playground/workspaces/{id}/sessions", s.playgroundCreateSession)
			r.Post("/playground/workspaces/{wsId}/sessions/{sessId}/edit", s.playgroundApplyEdit)
			r.Post("/playground/workspaces/{wsId}/sessions/{sessId}/undo", s.playgroundUndo)
			r.Post("/playground/workspaces/{wsId}/sessions/{sessId}/redo", s.playgroundRedo)
			r.Post("/playground/preview", s.playgroundPreview)
			r.Post("/playground/live-test", s.playgroundLiveTest)
			r.Post("/playground/compare", s.playgroundCompare)
			r.Post("/playground/lint", s.playgroundLint)
			r.Post("/playground/sessions/{sessId}/collab", s.playgroundCollabCreate)
			r.Post("/playground/sessions/{sessId}/collab/join", s.playgroundCollabJoin)
			r.Post("/playground/sessions/{sessId}/collab/comment", s.playgroundCollabAddComment)
			r.Post("/playground/sessions/{sessId}/collab/comments/{commentId}/resolve", s.playgroundCollabResolveComment)
			r.Post("/playground/templates", s.playgroundRegisterTemplate)
			r.Post("/playground/experiments", s.playgroundCreateExperiment)

			// Sandbox endpoints (mutations)
			r.Post("/sandbox/create", s.sandboxCreate)
			r.Post("/sandbox/{id}/run", s.sandboxRun)
		})

		// Read-only endpoints (higher throttle to prevent DB pool exhaustion)
		r.Group(func(r chi.Router) {
			r.Use(middleware.Throttle(200))
			r.Get("/workflows", s.listWorkflows)
			r.Get("/workflows/{id}", s.getWorkflow)
			r.Get("/executions/{id}", s.getExecution)
			r.Get("/executions", s.listExecutions)
			r.Get("/executions/{id}/events", s.streamEvents)
			r.Get("/executions/{id}/stream", s.streamLLMOutput)

			// Health / status
			r.Get("/health", s.health)
			r.Get("/stats", s.stats)

			// Schedules (read)
			r.Get("/schedules", s.listSchedules)
			r.Get("/schedules/{id}", s.getSchedule)

			// Replay / time-travel debugging
			r.Get("/executions/{id}/timeline", s.getExecutionTimeline)
			r.Get("/executions/{id}/cost-breakdown", s.getCostBreakdown)

			// Workflow Studio API
			r.Get("/studio/palette", s.getStepPalette)

			// Observability alerting
			r.Get("/alerts", s.listAlerts)
			r.Get("/alerts/rules", s.listAlertRules)

			// Feature endpoints (read-only)
			r.Get("/migrate/formats", s.listImportFormats)
			r.Get("/cloud/usage", s.getCloudUsage)
			r.Get("/cloud/plans", s.getCloudPlans)
			r.Get("/executions/{id}/dag", s.getExecutionDAG)
			r.Get("/executions/{id}/inspect/{stepId}", s.inspectStep)
			r.Get("/eval/datasets", s.listDatasets)
			r.Get("/eval/history/{workflowId}", s.getEvalHistory)
			r.Get("/templates/library", s.listStepLibrary)
			r.Get("/multimodal/providers", s.listMultimodalProviders)
			r.Get("/optimizer/savings", s.getOptimizerSavings)
			r.Get("/optimizer/effectiveness", s.getOptimizerEffectiveness)
			r.Get("/optimizer/profiles/{stepId}", s.getOptimizerProfiles)
			r.Get("/optimizer/decisions", s.getOptimizerDecisions)
			r.Get("/optimizer/{workflowId}/dry-run", s.dryRunOptimizer)
			r.Get("/gitops/repos", s.listGitOpsRepos)
			r.Get("/events/topics", s.listTopics)
			r.Get("/prompts/templates", s.listPromptTemplates)
			r.Get("/webhooks/inbound", s.listInboundEndpoints)

			// Trigger endpoints (read-only)
			r.Get("/triggers", s.listTriggers)
			r.Get("/triggers/{id}/events", s.getTriggerEvents)
			r.Get("/triggers/dlq", s.getDLQEntries)
			r.Get("/triggers/stats", s.getTriggerStats)

			// Versioning endpoints (read-only)
			r.Get("/versions/{name}", s.listVersions)
			r.Get("/versions/{name}/latest", s.getLatestVersion)
			r.Get("/versions/{name}/{version}", s.getVersion)
			r.Get("/versions/{name}/canary", s.getCanary)
			r.Get("/versions/{name}/metrics", s.getVersionMetrics)
			r.Get("/versions/rollback-history", s.getRollbackHistory)

			// Analytics dashboard endpoints
			r.Get("/analytics/summary", s.handleAnalyticsSummary)

			// Marketplace endpoints (read-only)
			r.Get("/marketplace/search", s.searchMarketplace)
			r.Get("/marketplace/templates/{id}", s.getMarketplaceTemplate)
			r.Get("/marketplace/templates/{id}/reviews", s.getTemplateReviews)
			r.Get("/marketplace/templates/{id}/stats", s.getTemplateStats)
			r.Get("/marketplace/trending", s.getMarketplaceTrending)
			r.Get("/marketplace/categories", s.listMarketplaceCategories)
			r.Get("/marketplace/builtin", s.listMarketplaceBuiltin)
			r.Get("/analytics/cost-trends", s.handleAnalyticsCostTrends)
			r.Get("/analytics/model-usage", s.handleAnalyticsModelUsage)
			r.Get("/analytics/latency", s.handleAnalyticsLatency)
			r.Get("/analytics/anomalies", s.handleAnalyticsAnomalies)
			r.Get("/analytics/patterns", s.handleAnalyticsPatterns)
			r.Get("/analytics/forecast", s.handleAnalyticsForecast)
			r.Get("/analytics/alerts", s.handleAnalyticsAlerts)

			// Debugger endpoints (read-only)
			r.Get("/debugger/{executionId}/breakpoints", s.debuggerListBreakpoints)
			r.Get("/debugger/{executionId}/dag", s.debuggerGetDAG)
			r.Get("/debugger/{executionId}/timeline", s.debuggerGetTimeline)
			r.Get("/debugger/{executionId}/inspect/{stepId}", s.debuggerInspectStep)
			r.Get("/debugger/{executionId}/scrubber", s.debuggerGetScrubber)
			r.Get("/debugger/{executionId}/states", s.debuggerGetStates)
			r.Get("/debugger/{executionId}/diff", s.debuggerGetDiff)
			r.Get("/debugger/{executionId}/checkpoints", s.debuggerListCheckpoints)
			r.Get("/debugger/sessions/{sessionId}", s.debuggerGetSession)
			r.Get("/debugger/{executionId}/cost-breakdown", s.debuggerGetCostBreakdown)

			// Testing endpoints (read-only)
			r.Get("/testing/report", s.getTestReport)

			// Cache endpoints (read-only)
			r.Get("/cache/stats", s.handleGetCacheStats)
			r.Get("/cache/config", s.handleGetCacheConfig)

			// Playground endpoints (read-only)
			r.Get("/playground/workspaces", s.playgroundListWorkspaces)
			r.Get("/playground/workspaces/{id}", s.playgroundGetWorkspace)
			r.Get("/playground/workspaces/{wsId}/sessions/{sessId}", s.playgroundGetSession)
			r.Get("/playground/sessions/{sessId}/collab/members", s.playgroundCollabMembers)
			r.Get("/playground/sessions/{sessId}/collab/comments", s.playgroundCollabListComments)
			r.Get("/playground/templates", s.playgroundListTemplates)
			r.Get("/playground/experiments/{id}", s.playgroundGetExperiment)

			// Sandbox endpoints (read-only)
			r.Get("/sandbox/{id}", s.sandboxGet)
			r.Get("/sandbox/share/{token}", s.sandboxGetByToken)
			r.Get("/sandbox/{id}/share-url", s.sandboxShareURL)
			r.Get("/sandbox/recent", s.sandboxListRecent)
			r.Get("/sandbox/examples", s.sandboxExamples)
		})
	})

	// Inbound webhook receiver (outside /api/v1, no auth by default)
	r.Post("/webhooks/*", s.handleInboundWebhook)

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
			r.Mount("/dashboard/", http.StripPrefix("/dashboard/", dashboard.Handler(s.logger)))
			r.Handle("/playground", http.RedirectHandler("/playground/", http.StatusMovedPermanently))
			r.Mount("/playground/", http.StripPrefix("/playground/", dashboard.PlaygroundHandler(s.logger)))
		})
	} else {
		r.Handle("/dashboard", http.RedirectHandler("/dashboard/", http.StatusMovedPermanently))
		r.Mount("/dashboard/", http.StripPrefix("/dashboard/", dashboard.Handler(s.logger)))
		r.Handle("/playground", http.RedirectHandler("/playground/", http.StatusMovedPermanently))
		r.Mount("/playground/", http.StripPrefix("/playground/", dashboard.PlaygroundHandler(s.logger)))
	}

	// OpenAPI spec (behind API key auth if configured)
	if apiKey := os.Getenv("FOUNDRY_API_KEY"); apiKey != "" {
		r.Group(func(r chi.Router) {
			r.Use(apiKeyAuth(apiKey))
			r.Get("/api/docs", serveOpenAPISpec)
		})
	} else {
		r.Get("/api/docs", serveOpenAPISpec)
	}
}
