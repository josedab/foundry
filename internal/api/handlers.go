package api

import (
	"context"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/foundry-ai/foundry/internal/cost"
	"github.com/foundry-ai/foundry/internal/engine"
	"github.com/foundry-ai/foundry/internal/model"
	"github.com/foundry-ai/foundry/internal/parser"
	"github.com/foundry-ai/foundry/internal/store"
	"github.com/foundry-ai/foundry/internal/worker"
	"github.com/google/uuid"
)

// Handlers provides the core service layer used by both REST and gRPC servers.
type Handlers struct {
	mu         sync.RWMutex
	workflows  map[string]*model.Workflow
	executions map[string]*model.Execution
	store      store.Store
	scheduler  *engine.Scheduler
	executor   *engine.Executor
	tracker    *cost.Tracker
	pools      *worker.PoolManager
	logger     *slog.Logger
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
		workflows:  make(map[string]*model.Workflow),
		executions: make(map[string]*model.Execution),
		store:      s,
		scheduler:  sched,
		executor:   exec,
		tracker:    tracker,
		pools:      pools,
		logger:     logger,
	}
}

// CreateWorkflow parses a YAML definition and stores the workflow.
func (h *Handlers) CreateWorkflow(ctx context.Context, yamlDef []byte) (*model.Workflow, error) {
wf, err := parser.Parse(yamlDef)
if err != nil {
return nil, fmt.Errorf("parsing workflow: %w", err)
}
h.mu.Lock()
defer h.mu.Unlock()
h.workflows[wf.ID] = wf
return wf, nil
}

// ListWorkflows returns workflows with pagination.
func (h *Handlers) ListWorkflows(ctx context.Context, limit, offset int) ([]*model.Workflow, error) {
h.mu.RLock()
defer h.mu.RUnlock()
var result []*model.Workflow
i := 0
for _, wf := range h.workflows {
if i >= offset && len(result) < limit {
result = append(result, wf)
}
i++
}
return result, nil
}

// GetWorkflow retrieves a workflow by ID.
func (h *Handlers) GetWorkflow(ctx context.Context, id string) (*model.Workflow, error) {
h.mu.RLock()
defer h.mu.RUnlock()
wf, ok := h.workflows[id]
if !ok {
return nil, fmt.Errorf("workflow %s not found", id)
}
return wf, nil
}

// RunWorkflow creates and starts an execution of a workflow.
func (h *Handlers) RunWorkflow(ctx context.Context, workflowID string, input []byte) (*model.Execution, error) {
h.mu.Lock()
defer h.mu.Unlock()

wf, ok := h.workflows[workflowID]
if !ok {
return nil, fmt.Errorf("workflow %s not found", workflowID)
}

exec := model.NewExecution(wf.ID, wf.CostBudget, input)
now := time.Now().UTC()
exec.StartedAt = &now
exec.Status = model.ExecutionRunning

h.executions[exec.ID] = exec
return exec, nil
}

// GetExecution retrieves an execution by ID.
func (h *Handlers) GetExecution(ctx context.Context, id string) (*model.Execution, error) {
h.mu.RLock()
defer h.mu.RUnlock()
exec, ok := h.executions[id]
if !ok {
return nil, fmt.Errorf("execution %s not found", id)
}
return exec, nil
}

// ListExecutions returns executions for a workflow.
func (h *Handlers) ListExecutions(ctx context.Context, workflowID string, limit, offset int) ([]*model.Execution, error) {
h.mu.RLock()
defer h.mu.RUnlock()
var result []*model.Execution
for _, exec := range h.executions {
if workflowID == "" || exec.WorkflowID == workflowID {
result = append(result, exec)
}
}
return result, nil
}

// CancelExecution cancels a running execution.
func (h *Handlers) CancelExecution(ctx context.Context, id string) error {
h.mu.Lock()
defer h.mu.Unlock()
exec, ok := h.executions[id]
if !ok {
return fmt.Errorf("execution %s not found", id)
}
return exec.Transition(model.ExecutionCancelled)
}

// SuspendExecution suspends a running execution.
func (h *Handlers) SuspendExecution(ctx context.Context, id string) error {
h.mu.Lock()
defer h.mu.Unlock()
exec, ok := h.executions[id]
if !ok {
return fmt.Errorf("execution %s not found", id)
}
return exec.Transition(model.ExecutionSuspended)
}

// ResumeExecution resumes a suspended execution.
func (h *Handlers) ResumeExecution(ctx context.Context, id string) error {
h.mu.Lock()
defer h.mu.Unlock()
exec, ok := h.executions[id]
if !ok {
return fmt.Errorf("execution %s not found", id)
}
return exec.Transition(model.ExecutionRunning)
}

// Health returns the service health status.
func (h *Handlers) Health(ctx context.Context) (map[string]string, error) {
return map[string]string{
"status":  "ok",
"service": "foundry",
}, nil
}

// Stats returns service statistics.
func (h *Handlers) Stats() map[string]interface{} {
h.mu.RLock()
defer h.mu.RUnlock()
return map[string]interface{}{
"workflows":  len(h.workflows),
"executions": len(h.executions),
}
}

// compile-time check: uuid is used
var _ = uuid.New
