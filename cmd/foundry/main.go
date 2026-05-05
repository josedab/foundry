// Package main is the entry point for the Foundry server. It starts
// the HTTP and gRPC servers, initializes the execution engine, worker
// pools, LLM provider registry, and protocol handlers (A2A, MCP).
package main

import (
"context"
"fmt"
"log/slog"
"net/http"
"net/url"
"os"
"os/signal"
"syscall"
"time"

"github.com/foundry-ai/foundry/internal/agentloop"
"github.com/foundry-ai/foundry/internal/api"
"github.com/foundry-ai/foundry/internal/cli"
"github.com/foundry-ai/foundry/internal/config"
"github.com/foundry-ai/foundry/internal/cost"
"github.com/foundry-ai/foundry/internal/engine"
"github.com/foundry-ai/foundry/internal/events"
"github.com/foundry-ai/foundry/internal/grpcapi"
"github.com/foundry-ai/foundry/internal/handlers"
"github.com/foundry-ai/foundry/internal/llm"
"github.com/foundry-ai/foundry/internal/model"
"github.com/foundry-ai/foundry/internal/observability"
"github.com/foundry-ai/foundry/internal/optimizer"
"github.com/foundry-ai/foundry/internal/protocols/a2a"
"github.com/foundry-ai/foundry/internal/protocols/mcp"
"github.com/foundry-ai/foundry/internal/store"
"github.com/foundry-ai/foundry/internal/telemetry"
foundrytest "github.com/foundry-ai/foundry/internal/testing"
"github.com/foundry-ai/foundry/internal/worker"
)

var version = "dev"

func main() {
cli.Version = version

// Register serve command
cli.Register(&cli.Command{
	Name:        "serve",
	Description: "Start the Foundry server",
	Usage:       "[--port <port>]",
	Run: func(args []string) error {
		return runServer()
	},
})

// Register test command
cli.Register(&cli.Command{
	Name:        "test",
	Description: "Run workflow tests with mock providers",
	Usage:       "<test-file.yaml> [--format junit|text] [--update-snapshots]",
	Run:         runTestCommand,
})

// If called with a known subcommand (not serve), use CLI dispatcher
if len(os.Args) > 1 {
	cmd := os.Args[1]
	if cmd != "serve" {
		if _, ok := cli.Root.SubCommands[cmd]; ok {
			os.Exit(cli.Execute(os.Args))
		}
		// Handle --version, --help, help
		if cmd == "--version" || cmd == "-v" || cmd == "version" ||
			cmd == "--help" || cmd == "-h" || cmd == "help" {
			os.Exit(cli.Execute(os.Args))
		}
	}
}

// Default: if no args or "serve", start the server
if len(os.Args) <= 1 || os.Args[1] == "serve" {
	if err := runServer(); err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}
	return
}

// Unknown command
fmt.Fprintf(os.Stderr, "Unknown command: %s\n", os.Args[1])
os.Exit(cli.Execute(os.Args))
}

func runServer() error {
cfg, err := config.Load()
if err != nil {
	return fmt.Errorf("configuration error: %w", err)
}

// Setup structured logger
var level slog.Level
switch cfg.LogLevel {
case "debug":
level = slog.LevelDebug
case "warn":
level = slog.LevelWarn
case "error":
level = slog.LevelError
default:
level = slog.LevelInfo
}
logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: level}))
slog.SetDefault(logger)

// Warn about unknown FOUNDRY_* env vars (possible typos)
config.WarnUnknownEnvVars(logger)

logger.Info("starting Foundry",
slog.Bool("dev_mode", cfg.DevMode),
slog.Int("http_port", cfg.HTTPPort),
slog.String("version", version))

// Log security configuration
apiKey := os.Getenv("FOUNDRY_API_KEY")
corsOrigins := os.Getenv("FOUNDRY_CORS_ORIGINS")
logger.Info("security config",
slog.Bool("auth_enabled", apiKey != ""),
slog.Bool("cors_configured", corsOrigins != ""))
if apiKey == "" {
logger.Warn("API key authentication is DISABLED — all endpoints are publicly accessible. Set FOUNDRY_API_KEY to enable auth.")
}

// OpenTelemetry
otelShutdown, err := telemetry.Setup("foundry", cfg.OTLPEndpoint, logger)
if err != nil {
	logger.Error("failed to setup telemetry", slog.String("error", err.Error()))
	return fmt.Errorf("telemetry setup: %w", err)
}
defer otelShutdown()

// Database
var db store.Store
ctx := context.Background()
if cfg.DevMode {
logger.Info("using SQLite (dev mode)", slog.String("path", cfg.DatabaseURL))
db, err = store.NewSQLiteStore(cfg.DatabaseURL)
} else {
if cfg.DatabaseURL == "" {
logger.Error("database URL is required in production mode")
return fmt.Errorf("database URL is required in production mode")
}
logger.Info("using PostgreSQL", slog.String("url", sanitizeDSN(cfg.DatabaseURL)))
db, err = store.NewPostgresStore(ctx, cfg.DatabaseURL)
}
if err != nil {
logger.Error("failed to connect to database", slog.String("error", err.Error()))
return fmt.Errorf("database connection: %w", err)
}
defer db.Close()

// Run migrations
if err := db.Migrate(ctx); err != nil {
logger.Error("failed to run migrations", slog.String("error", err.Error()))
return fmt.Errorf("database migrations: %w", err)
}
logger.Info("database migrations complete")

// Cost tracker
tracker := cost.NewTracker()
tracker.StartEviction(ctx)

// Scheduler and executor
scheduler := engine.NewScheduler(db, tracker, logger)
executor := engine.NewExecutor(db, tracker, logger)

// LLM provider registry
llmRegistry := llm.NewRegistry(logger)
llm.RegisterAllHandlers(llmRegistry, func(name string, h func(context.Context, model.Step, []byte) ([]byte, float64, error)) {
	executor.RegisterHandler(name, h)
})

// Agent loop handler
agentHandler := agentloop.NewHandler(llmRegistry, logger)
executor.RegisterHandler("agent.loop", agentHandler.Execute)

// Built-in handler registry
handlerRegistry := handlers.NewRegistry(logger)
handlerRegistry.RegisterAll(func(name string, h func(context.Context, model.Step, []byte) ([]byte, float64, error)) {
	executor.RegisterHandler(name, h)
})
logger.Info("built-in handlers registered", slog.Int("count", len(handlerRegistry.List())))

// A2A and MCP protocol handlers
executor.RegisterHandler("a2a.send", a2a.NewStepHandler(logger))
mcpRegistry := mcp.NewServerRegistry(logger)
mcpRegistry.StartHealthMonitor(ctx, 60*time.Second)
executor.RegisterHandler("mcp.tool", mcp.NewStepHandler(mcpRegistry, logger))
logger.Info("protocol handlers registered (A2A, MCP)")

// Worker pools
poolSizes := map[string]int{
"inference":      cfg.InferenceWorkers,
"io":             cfg.IOWorkers,
"cpu":            cfg.CPUWorkers,
"human_approval": cfg.HumanApprovalWorkers,
"default":        2,
}
pools := worker.NewPoolManager(logger, poolSizes)
pools.Start(ctx)
defer pools.Stop()

// Periodically update Prometheus pool metrics
go func() {
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			for name, stat := range pools.PoolStats() {
				observability.WorkerPoolSize.WithLabelValues(observability.SanitizePoolName(name)).Set(float64(stat.Size))
				observability.WorkerQueueDepth.WithLabelValues(observability.SanitizePoolName(name)).Set(float64(stat.QueueLen))
			}
		}
	}
}()

// Handlers
handlers := api.NewHandlers(db, scheduler, executor, tracker, pools, logger)

// Event bus for SSE streaming
eventBus := events.NewBus(256)

// REST server (create before tick loop so replay engine is available)
restServer := api.NewRESTServer(handlers, eventBus, llmRegistry, logger, cfg.DevMode)
replayEngine := restServer.ReplayEngine()
adaptiveOpt := restServer.AdaptiveOptimizer()

// Execution tick loop
tickCtx, tickCancel := context.WithCancel(ctx)
defer tickCancel()
go func() {
	ticker := time.NewTicker(100 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-tickCtx.Done():
			return
		case <-ticker.C:
			tickDeadline, tickDeadlineCancel := context.WithTimeout(tickCtx, 5*time.Second)
			runningExecs, err := db.ListRunningExecutions(tickDeadline)
			if err != nil {
				tickDeadlineCancel()
				logger.Error("tick: failed to list running executions", slog.String("error", err.Error()))
				continue
			}
			for _, exec := range runningExecs {
				wf, err := db.GetWorkflow(tickDeadline, exec.WorkflowID)
				if err != nil {
					logger.Error("tick: failed to get workflow",
						slog.String("execution_id", exec.ID), slog.String("error", err.Error()))
					continue
				}
				dispatchStart := time.Now()
				dispatched, err := scheduler.Tick(tickDeadline, exec, wf)
				if err != nil {
					logger.Error("tick: scheduler error",
						slog.String("execution_id", exec.ID), slog.String("error", err.Error()))
					continue
				}
				for class, steps := range dispatched {
					for _, step := range steps {
						step := step
						execID := exec.ID
						wfID := wf.ID
						task := &worker.Task{
							ExecutionID: execID,
							Step:        step,
							Handler: func(taskCtx context.Context, t *worker.Task) error {
								e, err := db.GetExecution(taskCtx, t.ExecutionID)
								if err != nil {
									return err
								}
								se, err := findStepExecution(taskCtx, db, t.ExecutionID, t.Step.ID)
								if err != nil {
									return err
								}

								// Record pre-step snapshot for replay/debugging
								if err := replayEngine.RecordSnapshot(taskCtx, t.ExecutionID, wfID, t.Step.ID,
									"before_step", se.Input, nil, 0, e.TotalCost, string(se.Status)); err != nil {
									logger.Warn("pre-step snapshot failed", "execution_id", t.ExecutionID, "step_id", t.Step.ID, "error", err)
								}

								err = executor.Execute(taskCtx, e, t.Step, se)

								// Record post-step snapshot
								se2, _ := findStepExecution(taskCtx, db, t.ExecutionID, t.Step.ID)
								if se2 != nil {
									if err := replayEngine.RecordSnapshot(taskCtx, t.ExecutionID, wfID, t.Step.ID,
										"after_step", se2.Input, se2.Output, se2.ActualCost, e.TotalCost, string(se2.Status)); err != nil {
										logger.Warn("post-step snapshot failed", "execution_id", t.ExecutionID, "step_id", t.Step.ID, "error", err)
									}

									// Feed adaptive optimizer with execution results
								var dur float64
								if se2.StartedAt != nil && se2.CompletedAt != nil {
									dur = se2.CompletedAt.Sub(*se2.StartedAt).Seconds()
								}
								adaptiveOpt.Observe(optimizer.LearningRecord{
									StepID:       t.Step.ID,
									ModelUsed:    modelFromConfig(t.Step.Config),
									CostUSD:      se2.ActualCost,
									QualityScore: 1.0,
									LatencyMs:    dur * 1000,
									RecordedAt:   time.Now().UTC(),
								})
								}

								return err
							},
						}
						if err := pools.Submit(tickDeadline, class, task); err != nil {
							logger.Warn("tick: failed to submit step",
								slog.String("step_id", step.ID),
								slog.String("class", class),
								slog.String("error", err.Error()))
						} else {
							observability.StepDispatchLatency.Observe(time.Since(dispatchStart).Seconds())
						}
					}
				}
			}
			tickDeadlineCancel()
		}
	}
}()
logger.Info("execution tick loop started")

// Start GitOps background sync
restServer.GitOpsController().StartBackgroundSync(tickCtx)

httpServer := &http.Server{
Addr:              fmt.Sprintf(":%d", cfg.HTTPPort),
Handler:           restServer.Router(),
ReadTimeout:       15 * time.Second,
ReadHeaderTimeout: 5 * time.Second,
WriteTimeout:      15 * time.Second,
IdleTimeout:       60 * time.Second,
}

httpErrCh := make(chan error, 1)
go func() {
logger.Info("HTTP server starting", slog.Int("port", cfg.HTTPPort))
if err := httpServer.ListenAndServe(); err != nil && err != http.ErrServerClosed {
httpErrCh <- err
}
}()

// gRPC server
grpcServer := grpcapi.NewServer(handlers, eventBus, logger)
go func() {
	logger.Info("gRPC server starting", slog.Int("port", cfg.GRPCPort))
	if err := grpcServer.Serve(cfg.GRPCPort); err != nil {
		logger.Error("gRPC server failed", slog.String("error", err.Error()))
	}
}()

// Graceful shutdown
sigCh := make(chan os.Signal, 1)
signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
select {
case sig := <-sigCh:
logger.Info("shutting down", slog.String("signal", sig.String()))
case err := <-httpErrCh:
logger.Error("HTTP server failed, shutting down", slog.String("error", err.Error()))
}

tickCancel()

// Graceful gRPC shutdown with timeout fallback
grpcDone := make(chan struct{})
go func() {
	grpcServer.Stop()
	close(grpcDone)
}()
select {
case <-grpcDone:
	logger.Info("gRPC server stopped gracefully")
case <-time.After(cfg.ShutdownTimeout):
	logger.Warn("gRPC graceful stop timed out, forcing stop")
	grpcServer.ForceStop()
}

shutdownCtx, cancel := context.WithTimeout(context.Background(), cfg.ShutdownTimeout)
defer cancel()

if err := httpServer.Shutdown(shutdownCtx); err != nil {
logger.Error("HTTP shutdown error", slog.String("error", err.Error()))
}
logger.Info("Foundry stopped")
return nil
}

// sanitizeDSN redacts credentials from a database URL for safe logging.
func sanitizeDSN(dsn string) string {
	u, err := url.Parse(dsn)
	if err != nil {
		return "***"
	}
	if u.User != nil {
		u.User = url.User("***")
	}
	return u.String()
}

// findStepExecution finds the StepExecution for a given execution and step ID.
func findStepExecution(ctx context.Context, db store.Store, executionID, stepID string) (*model.StepExecution, error) {
	se, err := db.GetStepExecutionByStepID(ctx, executionID, stepID)
	if err != nil {
		return nil, fmt.Errorf("finding step execution for step %s: %w", stepID, err)
	}
	return se, nil
}

// modelFromConfig extracts the model name from a step's config map.
func modelFromConfig(config map[string]interface{}) string {
	if config == nil {
		return ""
	}
	if m, ok := config["model"].(string); ok {
		return m
	}
	return ""
}

func runTestCommand(args []string) error {
	if len(args) == 0 || cli.HasFlag(args, "--help", "-h") {
		fmt.Println("Usage: foundry test <test-file.yaml> [--format junit|text] [--update-snapshots]")
		fmt.Println("\nRun workflow tests with mock providers and assertions.")
		return nil
	}

	testFile := args[0]
	format, _ := cli.ParseFlag(args, "--format")
	if format == "" {
		format = "text"
	}

	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelWarn}))

	result, err := foundrytest.RunTestSuite(testFile, logger)
	if err != nil {
		return fmt.Errorf("running test suite: %w", err)
	}

	switch format {
	case "junit":
		// Convert suite result to TestResults for JUnit
		fmt.Println(foundrytest.FormatSuiteResult(result))
	default:
		fmt.Print(foundrytest.FormatSuiteResult(result))
	}

	if result.Failed > 0 {
		return fmt.Errorf("%d test(s) failed", result.Failed)
	}
	return nil
}
