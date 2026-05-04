// Package handlers provides production-ready built-in step handlers for common
// integrations: HTTP, data transformation, notifications, storage, and utilities.
//
// Handler implementations are organized by category in separate files:
//   - handlers_http.go: HTTP request handlers
//   - handlers_data.go: Data transformation handlers
//   - handlers_notify.go: Notification handlers (Slack, email, webhook)
//   - handlers_storage.go: Storage and cache handlers (S3, Redis)
//   - handlers_sql.go: SQL query and execute handlers
//   - handlers_util.go: Utility handlers (delay, shell, regex, etc.)
package handlers

import (
	"context"
	"log/slog"

	"github.com/foundry-ai/foundry/internal/model"
)

// StepHandler is the function signature for step execution handlers.
type StepHandler = func(ctx context.Context, step model.Step, input []byte) (output []byte, costUSD float64, err error)

// Registry holds all registered handlers.
type Registry struct {
	handlers map[string]StepHandler
	logger   *slog.Logger
}

// NewRegistry creates a new handler registry with all built-in handlers.
func NewRegistry(logger *slog.Logger) *Registry {
	r := &Registry{
		handlers: make(map[string]StepHandler),
		logger:   logger,
	}
	r.registerDefaults()
	return r
}

// Get returns a handler by name.
func (r *Registry) Get(name string) (StepHandler, bool) {
	h, ok := r.handlers[name]
	return h, ok
}

// Register adds a handler to the registry.
func (r *Registry) Register(name string, h StepHandler) {
	r.handlers[name] = h
	r.logger.Debug("handler registered", slog.String("name", name))
}

// List returns all registered handler names.
func (r *Registry) List() []string {
	names := make([]string, 0, len(r.handlers))
	for name := range r.handlers {
		names = append(names, name)
	}
	return names
}

// RegisterAll registers all handlers from the registry onto an executor.
func (r *Registry) RegisterAll(registerFn func(string, StepHandler)) {
	for name, handler := range r.handlers {
		registerFn(name, handler)
	}
}

func (r *Registry) registerDefaults() {
	// HTTP handlers
	r.Register("http.request", httpRequestHandler)
	r.Register("http.get", httpGetHandler)
	r.Register("http.post", httpPostHandler)
	r.Register("http.webhook", webhookHandler)

	// Data transformation
	r.Register("data.transform", dataTransformHandler)
	r.Register("data.filter", dataFilterHandler)
	r.Register("data.merge", dataMergeHandler)
	r.Register("data.template", templateHandler)

	// Notification handlers
	r.Register("notify.slack", slackHandler)
	r.Register("notify.email", emailHandler)
	r.Register("notify.webhook", webhookNotifyHandler)

	// Storage handlers
	r.Register("storage.s3.read", s3ReadHandler)
	r.Register("storage.s3.write", s3WriteHandler)

	// Cache handlers
	r.Register("cache.redis.get", redisGetHandler)
	r.Register("cache.redis.set", redisSetHandler)

	// SQL handlers
	r.Register("sql.query", sqlQueryHandler)
	r.Register("sql.execute", sqlExecuteHandler)

	// Utility handlers
	r.Register("util.delay", delayHandler)
	r.Register("util.passthrough", passthroughHandler)
	r.Register("util.echo", echoHandler)
	r.Register("util.shell", shellHandler)
	r.Register("util.regex", regexHandler)
	r.Register("util.condition", conditionHandler)
	r.Register("util.aggregate", aggregateHandler)
}
