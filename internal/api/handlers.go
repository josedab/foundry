package api

import (
	"context"
	"fmt"
	"log/slog"
	"runtime"

	"github.com/foundry-ai/foundry/internal/cost"
	"github.com/foundry-ai/foundry/internal/engine"
	"github.com/foundry-ai/foundry/internal/model"
	"github.com/foundry-ai/foundry/internal/observability"
	"github.com/foundry-ai/foundry/internal/parser"
	"github.com/foundry-ai/foundry/internal/store"
	"github.com/foundry-ai/foundry/internal/worker"
)

// Handlers provides the core service layer used by both REST and gRPC servers.
type Handlers struct {
	store     store.Store
	scheduler *engine.Scheduler
	executor  *engine.Executor
	tracker   *cost.Tracker
	pools     *worker.PoolManager
	logger    *slog.Logger
}

// NewHandlers creates a new Handlers instance.
func NewHandlers(
	s store.Store,
	sched *engine.Scheduler,
	exec *engine.Executor,
	tracker *cost.Tracker,
	pools *worker.PoolManager,
	logger *slog.Logger,
) *Handlers {
	return &Handlers{
		store:     s,
		scheduler: sched,
		executor:  exec,
		tracker:   tracker,
		pools:     pools,
		logger:    logger,
	}
}

// Store returns the underlying store for use by other API components.
func (h *Handlers) Store() store.Store {
	return h.store
}

// CreateWorkflow parses a YAML definition and stores the workflow.
func (h *Handlers) CreateWorkflow(ctx context.Context, yamlDef []byte) (*model.Workflow, error) {
wf, err := parser.Parse(yamlDef)
if err != nil {
return nil, fmt.Errorf("parsing workflow: %w", err)
}
if err := h.store.CreateWorkflow(ctx, wf); err != nil {
return nil, fmt.Errorf("storing workflow: %w", err)
}
observability.WorkflowsCreated.Inc()
return wf, nil
}

// ListWorkflows returns workflows with pagination.
func (h *Handlers) ListWorkflows(ctx context.Context, limit, offset int) ([]*model.Workflow, error) {
return h.store.ListWorkflows(ctx, limit, offset)
}

// GetWorkflow retrieves a workflow by ID.
func (h *Handlers) GetWorkflow(ctx context.Context, id string) (*model.Workflow, error) {
wf, err := h.store.GetWorkflow(ctx, id)
if err != nil {
return nil, fmt.Errorf("workflow %s not found: %w", id, err)
}
return wf, nil
}

// DeleteWorkflow deletes a workflow by ID.
func (h *Handlers) DeleteWorkflow(ctx context.Context, id string) error {
	if err := h.store.DeleteWorkflow(ctx, id); err != nil {
		return fmt.Errorf("deleting workflow %s: %w", id, err)
	}
	return nil
}

// RunWorkflow creates and starts an execution of a workflow.
func (h *Handlers) RunWorkflow(ctx context.Context, workflowID string, input []byte) (*model.Execution, error) {
wf, err := h.store.GetWorkflow(ctx, workflowID)
if err != nil {
return nil, fmt.Errorf("workflow %s not found: %w", workflowID, err)
}

exec := model.NewExecution(wf.ID, wf.CostBudget, input)
if err := h.store.CreateExecution(ctx, exec); err != nil {
return nil, fmt.Errorf("storing execution: %w", err)
}

if err := h.scheduler.ScheduleExecution(ctx, exec, wf); err != nil {
return nil, fmt.Errorf("scheduling execution: %w", err)
}

observability.ExecutionsStarted.Inc()
observability.ActiveExecutions.Inc()
return exec, nil
}

// GetExecution retrieves an execution by ID, including its step executions.
func (h *Handlers) GetExecution(ctx context.Context, id string) (*model.Execution, error) {
exec, err := h.store.GetExecution(ctx, id)
if err != nil {
return nil, fmt.Errorf("execution %s not found: %w", id, err)
}
steps, err := h.store.ListStepExecutions(ctx, exec.ID)
if err != nil {
return nil, fmt.Errorf("listing steps for execution %s: %w", id, err)
}
if steps != nil {
exec.Steps = make([]model.StepExecution, len(steps))
for i, s := range steps {
	exec.Steps[i] = *s
}
}
return exec, nil
}

// ListExecutions returns executions for a workflow.
func (h *Handlers) ListExecutions(ctx context.Context, workflowID string, limit, offset int) ([]*model.Execution, error) {
return h.store.ListExecutions(ctx, workflowID, limit, offset)
}

// CancelExecution cancels a running execution.
func (h *Handlers) CancelExecution(ctx context.Context, id string) error {
exec, err := h.store.GetExecution(ctx, id)
if err != nil {
return fmt.Errorf("execution %s not found: %w", id, err)
}
if err := exec.Transition(model.ExecutionCancelled); err != nil {
return err
}
if err := h.store.UpdateExecution(ctx, exec); err != nil {
return err
}
h.tracker.Reset(id)
observability.ExecutionsCompleted.WithLabelValues("cancelled").Inc()
observability.ActiveExecutions.Dec()
return nil
}

// SuspendExecution suspends a running execution.
func (h *Handlers) SuspendExecution(ctx context.Context, id string) error {
exec, err := h.store.GetExecution(ctx, id)
if err != nil {
return fmt.Errorf("execution %s not found: %w", id, err)
}
if err := exec.Transition(model.ExecutionSuspended); err != nil {
return err
}
return h.store.UpdateExecution(ctx, exec)
}

// ResumeExecution resumes a suspended execution.
func (h *Handlers) ResumeExecution(ctx context.Context, id string) error {
exec, err := h.store.GetExecution(ctx, id)
if err != nil {
return fmt.Errorf("execution %s not found: %w", id, err)
}
if err := exec.Transition(model.ExecutionRunning); err != nil {
return err
}
return h.store.UpdateExecution(ctx, exec)
}

// Health returns the service health status with dependency checks.
func (h *Handlers) Health(ctx context.Context) (map[string]interface{}, error) {
	result := map[string]interface{}{
		"service": "foundry",
	}

	// Database check
	dbStatus := "connected"
	overallStatus := "ok"
	var healthErr error
	if err := h.store.Ping(ctx); err != nil {
		dbStatus = "unreachable"
		overallStatus = "degraded"
		healthErr = fmt.Errorf("database ping failed: %w", err)
	}
	result["db"] = dbStatus

	// Worker pool status
	if h.pools != nil {
		poolStats := make(map[string]interface{})
		for name, stat := range h.pools.PoolStats() {
			poolStats[name] = map[string]interface{}{
				"size":           stat.Size,
				"queue_length":   stat.QueueLen,
				"queue_capacity": stat.QueueCap,
			}
		}
		result["worker_pools"] = poolStats
	}

	// Memory usage
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	result["memory"] = map[string]interface{}{
		"alloc_mb":       float64(m.Alloc) / 1024 / 1024,
		"sys_mb":         float64(m.Sys) / 1024 / 1024,
		"num_goroutines": runtime.NumGoroutine(),
	}

	result["status"] = overallStatus
	return result, healthErr
}

// Stats returns service statistics.
func (h *Handlers) Stats(ctx context.Context) (map[string]interface{}, error) {
workflows, err := h.store.CountWorkflows(ctx)
if err != nil {
return nil, fmt.Errorf("counting workflows: %w", err)
}
executions, err := h.store.CountExecutions(ctx)
if err != nil {
return nil, fmt.Errorf("counting executions: %w", err)
}
return map[string]interface{}{
"workflows":  workflows,
"executions": executions,
}, nil
}
