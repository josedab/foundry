// Package engine provides the workflow scheduler and executor with latency-aware step dispatch.
package engine

import (
	"context"
	"fmt"
	"log/slog"
	"sync"

	"github.com/foundry-ai/foundry/internal/cost"
	"github.com/foundry-ai/foundry/internal/model"
	"github.com/foundry-ai/foundry/internal/observability"
	"github.com/foundry-ai/foundry/internal/store"
)

// Scheduler finds ready steps and dispatches them to worker pools.
type Scheduler struct {
	store   store.Store
	tracker *cost.Tracker
	logger  *slog.Logger
	mu      sync.Mutex
}

// NewScheduler creates a new workflow scheduler.
func NewScheduler(s store.Store, t *cost.Tracker, logger *slog.Logger) *Scheduler {
	return &Scheduler{
		store:   s,
		tracker: t,
		logger:  logger,
	}
}

// ReadySteps finds steps whose dependencies are all completed.
func (s *Scheduler) ReadySteps(workflow *model.Workflow, stepExecs []*model.StepExecution) []model.Step {
	statusMap := make(map[string]model.StepStatus)
	for _, se := range stepExecs {
		statusMap[se.StepID] = se.Status
	}

	var ready []model.Step
	for _, step := range workflow.Steps {
		status, exists := statusMap[step.ID]
		if exists && (status == model.StepReady || status == model.StepRunning || IsStepTerminal(status)) {
			continue // skip already-dispatched, running, or terminal steps
		}

		allDepsCompleted := true
		for _, dep := range step.Dependencies {
			depStatus, ok := statusMap[dep]
			if !ok || depStatus != model.StepCompleted {
				allDepsCompleted = false
				break
			}
		}

		if allDepsCompleted {
			ready = append(ready, step)
		}
	}
	return ready
}

// LatencyClass returns the worker pool name for a step type.
func LatencyClass(t model.StepType) string {
	switch t {
	case model.StepTypeInference:
		return "inference"
	case model.StepTypeIO:
		return "io"
	case model.StepTypeCPU:
		return "cpu"
	case model.StepTypeHumanApproval:
		return "human_approval"
	case model.StepTypeAgentLoop:
		return "inference"
	case model.StepTypeWorkflow:
		return "io"
	case model.StepTypeEval:
		return "cpu"
	case model.StepTypeMemory:
		return "io"
	case model.StepTypeEnsemble:
		return "inference"
	case model.StepTypeA2A:
		return "io"
	case model.StepTypeMCP:
		return "io"
	default:
		return "default"
	}
}

// ScheduleExecution initializes and starts scheduling a workflow execution.
func (s *Scheduler) ScheduleExecution(ctx context.Context, exec *model.Execution, workflow *model.Workflow) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	// Check cost budget before starting
	if workflow.CostBudget > 0 {
		if err := s.tracker.SetBudget(exec.ID, workflow.CostBudget); err != nil {
			return fmt.Errorf("setting cost budget: %w", err)
		}
	}

	// Create step executions for all steps
	for _, step := range workflow.Steps {
		se := model.NewStepExecution(exec.ID, step.ID)
		if err := s.store.CreateStepExecution(ctx, se); err != nil {
			return fmt.Errorf("creating step execution for %s: %w", step.ID, err)
		}
	}

	// Transition execution to running
	if err := TransitionExecution(exec, model.ExecutionRunning); err != nil {
		return err
	}
	return s.store.UpdateExecution(ctx, exec)
}

// maxDispatchPerTick caps the number of steps dispatched in a single Tick
// to prevent exhausting the worker pool queue.
const maxDispatchPerTick = 50

// Tick performs one scheduling cycle: finds ready steps and returns them
// grouped by latency class.
func (s *Scheduler) Tick(ctx context.Context, exec *model.Execution, workflow *model.Workflow) (map[string][]model.Step, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	stepExecs, err := s.store.ListStepExecutions(ctx, exec.ID)
	if err != nil {
		return nil, fmt.Errorf("listing step executions: %w", err)
	}

	// Check if execution is complete
	allDone := true
	anyFailed := false
	for _, se := range stepExecs {
		if !IsStepTerminal(se.Status) {
			allDone = false
		}
		if se.Status == model.StepFailed {
			anyFailed = true
		}
	}

	if allDone {
		status := model.ExecutionCompleted
		if anyFailed {
			status = model.ExecutionFailed
			if err := TransitionExecution(exec, model.ExecutionFailed); err != nil {
				s.logger.Error("failed to transition execution to failed",
					slog.String("execution_id", exec.ID), slog.String("error", err.Error()))
			}
		} else {
			if err := TransitionExecution(exec, model.ExecutionCompleted); err != nil {
				s.logger.Error("failed to transition execution to completed",
					slog.String("execution_id", exec.ID), slog.String("error", err.Error()))
			}
		}
		exec.TotalCost = s.tracker.TotalCost(exec.ID)
		observability.ActiveExecutions.Dec()
		observability.ExecutionsCompleted.WithLabelValues(observability.SanitizeStatus(string(status))).Inc()
		observability.WorkflowCostUSD.Observe(exec.TotalCost)
		s.tracker.Reset(exec.ID)
		return nil, s.store.UpdateExecution(ctx, exec)
	}

	// Check cost budget
	if workflow.CostBudget > 0 {
		exceeded, budgetErr := s.tracker.IsBudgetExceeded(exec.ID)
		if budgetErr != nil {
			s.logger.Warn("budget check failed, suspending execution (fail-safe)",
				slog.String("execution_id", exec.ID), slog.String("error", budgetErr.Error()))
			exceeded = true
		}
		if exceeded {
			s.logger.Warn("cost budget exceeded, suspending execution",
				slog.String("execution_id", exec.ID))
			if err := TransitionExecution(exec, model.ExecutionSuspended); err != nil {
				s.logger.Error("failed to transition execution to suspended",
					slog.String("execution_id", exec.ID), slog.String("error", err.Error()))
			}
			return nil, s.store.UpdateExecution(ctx, exec)
		}
	}

	ready := s.ReadySteps(workflow, stepExecs)
	dispatched := make(map[string][]model.Step)
	count := 0

	// Build stepID -> StepExecution lookup for transition
	seMap := make(map[string]*model.StepExecution, len(stepExecs))
	for _, se := range stepExecs {
		seMap[se.StepID] = se
	}

	for _, step := range ready {
		if count >= maxDispatchPerTick {
			break
		}
		// Transition to StepReady to prevent double-dispatch on next tick
		if se, ok := seMap[step.ID]; ok {
			if err := TransitionStep(se, model.StepReady); err == nil {
				if updateErr := s.store.UpdateStepExecution(ctx, se); updateErr != nil {
					s.logger.Warn("failed to mark step as ready",
						slog.String("step_id", step.ID), slog.String("error", updateErr.Error()))
				}
			}
		}
		class := LatencyClass(step.Type)
		dispatched[class] = append(dispatched[class], step)
		count++
	}

	return dispatched, nil
}
