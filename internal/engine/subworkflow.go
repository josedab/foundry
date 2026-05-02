// Package engine provides nested workflow execution with depth limits and cycle detection.
package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"sync"

	"github.com/foundry-ai/foundry/internal/model"
	"github.com/foundry-ai/foundry/internal/store"
)

// MaxNestingDepth is the maximum allowed sub-workflow nesting depth.
const MaxNestingDepth = 5

// SubWorkflowExecutor handles sub-workflow step execution.
type SubWorkflowExecutor struct {
	store          store.Store
	workflowRunner WorkflowRunner
	logger         *slog.Logger
	mu             sync.Mutex
	activeChains   map[string][]string // executionID → chain of workflow IDs for cycle detection
}

// WorkflowRunner is the callback to run a workflow (provided by the main engine).
type WorkflowRunner func(ctx context.Context, workflowID string, input []byte, parentExecID string, depth int) (*model.Execution, error)

// NewSubWorkflowExecutor creates a sub-workflow executor.
func NewSubWorkflowExecutor(s store.Store, logger *slog.Logger) *SubWorkflowExecutor {
	return &SubWorkflowExecutor{
		store:        s,
		logger:       logger,
		activeChains: make(map[string][]string),
	}
}

// SetWorkflowRunner sets the callback for executing sub-workflows.
func (e *SubWorkflowExecutor) SetWorkflowRunner(runner WorkflowRunner) {
	e.workflowRunner = runner
}

// ExecuteSubWorkflow runs a sub-workflow step.
func (e *SubWorkflowExecutor) ExecuteSubWorkflow(ctx context.Context, step model.Step, input []byte, parentExecID string, depth int) ([]byte, float64, error) {
	if e.workflowRunner == nil {
		return nil, 0, fmt.Errorf("sub-workflow runner not configured")
	}

	if step.SubWorkflow == nil {
		return nil, 0, fmt.Errorf("step %s: sub_workflow configuration is required for workflow type steps", step.ID)
	}

	if depth >= MaxNestingDepth {
		return nil, 0, fmt.Errorf("sub-workflow nesting depth exceeded (max %d)", MaxNestingDepth)
	}

	// Resolve workflow
	workflowID, err := e.resolveWorkflow(ctx, step.SubWorkflow.WorkflowRef, step.SubWorkflow.Version)
	if err != nil {
		return nil, 0, fmt.Errorf("resolving sub-workflow %q: %w", step.SubWorkflow.WorkflowRef, err)
	}

	// Cycle detection
	if err := e.checkCycle(parentExecID, workflowID); err != nil {
		return nil, 0, err
	}

	// Map input if configured
	mappedInput, err := mapInput(input, step.SubWorkflow.InputMap)
	if err != nil {
		return nil, 0, fmt.Errorf("mapping sub-workflow input: %w", err)
	}

	// Track active chain for cycle detection
	e.pushChain(parentExecID, workflowID)
	defer e.popChain(parentExecID)

	// Run sub-workflow
	e.logger.Info("executing sub-workflow",
		slog.String("parent_exec", parentExecID),
		slog.String("workflow_ref", step.SubWorkflow.WorkflowRef),
		slog.String("workflow_id", workflowID),
		slog.Int("depth", depth+1))

	exec, err := e.workflowRunner(ctx, workflowID, mappedInput, parentExecID, depth+1)
	if err != nil {
		return nil, 0, fmt.Errorf("sub-workflow execution failed: %w", err)
	}

	// Map output if configured
	output := exec.Output
	if step.SubWorkflow.OutputMap != nil && len(output) > 0 {
		output, err = mapOutput(output, step.SubWorkflow.OutputMap)
		if err != nil {
			return nil, 0, fmt.Errorf("mapping sub-workflow output: %w", err)
		}
	}

	return output, exec.TotalCost, nil
}

// resolveWorkflow finds a workflow by name or ID, optionally filtering by version.
func (e *SubWorkflowExecutor) resolveWorkflow(ctx context.Context, ref, version string) (string, error) {
	// Try direct ID lookup first
	wf, err := e.store.GetWorkflow(ctx, ref)
	if err == nil {
		if version == "" || wf.Version == version {
			return wf.ID, nil
		}
	}

	// Search by name
	workflows, err := e.store.ListWorkflows(ctx, 100, 0)
	if err != nil {
		return "", fmt.Errorf("listing workflows: %w", err)
	}

	for _, wf := range workflows {
		if wf.Name == ref {
			if version == "" || wf.Version == version {
				return wf.ID, nil
			}
		}
	}

	return "", fmt.Errorf("workflow %q (version %q) not found", ref, version)
}

func (e *SubWorkflowExecutor) checkCycle(execID, workflowID string) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	chain := e.activeChains[execID]
	for _, id := range chain {
		if id == workflowID {
			return fmt.Errorf("sub-workflow cycle detected: workflow %s already in execution chain %v", workflowID, chain)
		}
	}
	return nil
}

func (e *SubWorkflowExecutor) pushChain(execID, workflowID string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.activeChains[execID] = append(e.activeChains[execID], workflowID)
}

func (e *SubWorkflowExecutor) popChain(execID string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	chain := e.activeChains[execID]
	if len(chain) > 0 {
		e.activeChains[execID] = chain[:len(chain)-1]
	}
	if len(e.activeChains[execID]) == 0 {
		delete(e.activeChains, execID)
	}
}

func mapInput(input []byte, inputMap map[string]string) ([]byte, error) {
	if len(inputMap) == 0 || len(input) == 0 {
		return input, nil
	}
	var src map[string]interface{}
	if err := json.Unmarshal(input, &src); err != nil {
		return input, nil // non-JSON input, pass through
	}
	dst := make(map[string]interface{})
	for dstKey, srcKey := range inputMap {
		if val, ok := src[srcKey]; ok {
			dst[dstKey] = val
		}
	}
	return json.Marshal(dst)
}

func mapOutput(output []byte, outputMap map[string]string) ([]byte, error) {
	var src map[string]interface{}
	if err := json.Unmarshal(output, &src); err != nil {
		return output, nil
	}
	dst := make(map[string]interface{})
	for dstKey, srcKey := range outputMap {
		if val, ok := src[srcKey]; ok {
			dst[dstKey] = val
		}
	}
	return json.Marshal(dst)
}

// ValidateDepth checks that a workflow definition doesn't exceed nesting limits
// at deployment time by walking the sub-workflow references.
func ValidateDepth(ctx context.Context, s store.Store, wf *model.Workflow, currentDepth int) error {
	if currentDepth > MaxNestingDepth {
		return fmt.Errorf("workflow %q exceeds maximum nesting depth of %d", wf.Name, MaxNestingDepth)
	}
	for _, step := range wf.Steps {
		if step.Type == model.StepTypeWorkflow && step.SubWorkflow != nil {
			// Try to resolve the referenced workflow
			subWf, err := resolveByNameOrID(ctx, s, step.SubWorkflow.WorkflowRef)
			if err != nil {
				continue // reference might not exist yet; validated at runtime
			}
			if err := ValidateDepth(ctx, s, subWf, currentDepth+1); err != nil {
				return err
			}
		}
	}
	return nil
}

func resolveByNameOrID(ctx context.Context, s store.Store, ref string) (*model.Workflow, error) {
	wf, err := s.GetWorkflow(ctx, ref)
	if err == nil {
		return wf, nil
	}
	workflows, err := s.ListWorkflows(ctx, 100, 0)
	if err != nil {
		return nil, err
	}
	for _, w := range workflows {
		if w.Name == ref {
			return w, nil
		}
	}
	return nil, fmt.Errorf("workflow %q not found", ref)
}
