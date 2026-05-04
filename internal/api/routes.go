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
			r.Get("/gitops/repos", s.listGitOpsRepos)
			r.Get("/events/topics", s.listTopics)
			r.Get("/prompts/templates", s.listPromptTemplates)
			r.Get("/webhooks/inbound", s.listInboundEndpoints)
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
		})
	} else {
		r.Handle("/dashboard", http.RedirectHandler("/dashboard/", http.StatusMovedPermanently))
		r.Mount("/dashboard/", http.StripPrefix("/dashboard/", dashboard.Handler(s.logger)))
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
