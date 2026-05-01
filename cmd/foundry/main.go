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

"github.com/foundry-ai/foundry/internal/api"
"github.com/foundry-ai/foundry/internal/config"
"github.com/foundry-ai/foundry/internal/cost"
"github.com/foundry-ai/foundry/internal/engine"
"github.com/foundry-ai/foundry/internal/store"
"github.com/foundry-ai/foundry/internal/telemetry"
"github.com/foundry-ai/foundry/internal/worker"
)

var version = "dev"

func main() {
if len(os.Args) > 1 && (os.Args[1] == "--version" || os.Args[1] == "-v" || os.Args[1] == "version") {
	fmt.Println(version)
	return
}
cfg := config.Load()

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

logger.Info("starting Foundry",
slog.Bool("dev_mode", cfg.DevMode),
slog.Int("http_port", cfg.HTTPPort),
slog.String("version", version))

// OpenTelemetry
otelShutdown, err := telemetry.Setup("foundry", cfg.OTLPEndpoint, logger)
if err != nil {
	logger.Error("failed to setup telemetry", slog.String("error", err.Error()))
	os.Exit(1)
}
defer otelShutdown()

// Database
var db store.Store
if cfg.DevMode {
logger.Info("using SQLite (dev mode)", slog.String("path", cfg.DatabaseURL))
db, err = store.NewSQLiteStore(cfg.DatabaseURL)
} else {
if cfg.DatabaseURL == "" {
logger.Error("database URL is required in production mode")
os.Exit(1)
}
logger.Info("using PostgreSQL", slog.String("url", sanitizeDSN(cfg.DatabaseURL)))
db, err = store.NewPostgresStore(cfg.DatabaseURL)
}
if err != nil {
logger.Error("failed to connect to database", slog.String("error", err.Error()))
os.Exit(1)
}
defer db.Close()

// Run migrations
ctx := context.Background()
if err := db.Migrate(ctx); err != nil {
logger.Error("failed to run migrations", slog.String("error", err.Error()))
os.Exit(1)
}
logger.Info("database migrations complete")

// Cost tracker
tracker := cost.NewTracker()
tracker.StartEviction(ctx)

// Scheduler and executor
scheduler := engine.NewScheduler(db, tracker, logger)
executor := engine.NewExecutor(db, tracker, logger)

// Worker pools
poolSizes := map[string]int{
"inference":      cfg.InferenceWorkers,
"io":             cfg.IOWorkers,
"cpu":            cfg.CPUWorkers,
"human_approval": cfg.HumanApprovalWorkers,
}
pools := worker.NewPoolManager(logger, poolSizes)
pools.Start(ctx)
defer pools.Stop()

// Handlers
handlers := api.NewHandlers(db, scheduler, executor, tracker, pools, logger)

// REST server
restServer := api.NewRESTServer(handlers, logger)
httpServer := &http.Server{
Addr:              fmt.Sprintf(":%d", cfg.HTTPPort),
Handler:           restServer.Router(),
ReadTimeout:       15 * time.Second,
ReadHeaderTimeout: 5 * time.Second,
WriteTimeout:      15 * time.Second,
IdleTimeout:       60 * time.Second,
}

go func() {
logger.Info("HTTP server starting", slog.Int("port", cfg.HTTPPort))
if err := httpServer.ListenAndServe(); err != nil && err != http.ErrServerClosed {
logger.Error("HTTP server failed", slog.String("error", err.Error()))
os.Exit(1)
}
}()

// Graceful shutdown
sigCh := make(chan os.Signal, 1)
signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
sig := <-sigCh
logger.Info("shutting down", slog.String("signal", sig.String()))

shutdownCtx, cancel := context.WithTimeout(ctx, cfg.ShutdownTimeout)
defer cancel()

if err := httpServer.Shutdown(shutdownCtx); err != nil {
logger.Error("HTTP shutdown error", slog.String("error", err.Error()))
}
logger.Info("Foundry stopped")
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
