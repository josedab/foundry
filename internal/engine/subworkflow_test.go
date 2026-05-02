package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"testing"

	"github.com/foundry-ai/foundry/internal/model"
	"github.com/foundry-ai/foundry/internal/store"
)

// subwfMockStore implements store.Store for sub-workflow tests with workflow support.
type subwfMockStore struct {
	workflows  map[string]*model.Workflow
	executions map[string]*model.Execution
	steps      map[string]*model.StepExecution
}

func newSubwfMockStore() *subwfMockStore {
	return &subwfMockStore{
		workflows:  make(map[string]*model.Workflow),
		executions: make(map[string]*model.Execution),
		steps:      make(map[string]*model.StepExecution),
	}
}

func (m *subwfMockStore) Migrate(_ context.Context) error                                     { return nil }
func (m *subwfMockStore) Ping(_ context.Context) error                                        { return nil }
func (m *subwfMockStore) Close() error                                                        { return nil }
func (m *subwfMockStore) BeginTx(_ context.Context) (store.StoreTx, error)                    { return nil, fmt.Errorf("not implemented") }
func (m *subwfMockStore) CountWorkflows(_ context.Context) (int64, error)                     { return int64(len(m.workflows)), nil }
func (m *subwfMockStore) CountExecutions(_ context.Context) (int64, error)                    { return int64(len(m.executions)), nil }
func (m *subwfMockStore) ListRunningExecutions(_ context.Context) ([]*model.Execution, error) { return nil, nil }

func (m *subwfMockStore) CreateWorkflow(_ context.Context, wf *model.Workflow) error {
	m.workflows[wf.ID] = wf
	return nil
}

func (m *subwfMockStore) GetWorkflow(_ context.Context, id string) (*model.Workflow, error) {
	wf, ok := m.workflows[id]
	if !ok {
		return nil, fmt.Errorf("workflow %s not found", id)
	}
	return wf, nil
}

func (m *subwfMockStore) ListWorkflows(_ context.Context, _, _ int) ([]*model.Workflow, error) {
	var result []*model.Workflow
	for _, wf := range m.workflows {
		result = append(result, wf)
	}
	return result, nil
}

func (m *subwfMockStore) DeleteWorkflow(_ context.Context, _ string) error { return nil }

func (m *subwfMockStore) CreateExecution(_ context.Context, exec *model.Execution) error {
	m.executions[exec.ID] = exec
	return nil
}

func (m *subwfMockStore) GetExecution(_ context.Context, id string) (*model.Execution, error) {
	exec, ok := m.executions[id]
	if !ok {
		return nil, fmt.Errorf("execution %s not found", id)
	}
	return exec, nil
}

func (m *subwfMockStore) UpdateExecution(_ context.Context, exec *model.Execution) error {
	m.executions[exec.ID] = exec
	return nil
}

func (m *subwfMockStore) ListExecutions(_ context.Context, _ string, _, _ int) ([]*model.Execution, error) {
	return nil, nil
}

func (m *subwfMockStore) CreateStepExecution(_ context.Context, se *model.StepExecution) error {
	m.steps[se.ID] = se
	return nil
}

func (m *subwfMockStore) GetStepExecution(_ context.Context, id string) (*model.StepExecution, error) {
	se, ok := m.steps[id]
	if !ok {
		return nil, fmt.Errorf("step execution %s not found", id)
	}
	return se, nil
}

func (m *subwfMockStore) GetStepExecutionByStepID(_ context.Context, executionID, stepID string) (*model.StepExecution, error) {
	for _, se := range m.steps {
		if se.ExecutionID == executionID && se.StepID == stepID {
			return se, nil
		}
	}
	return nil, fmt.Errorf("not found")
}

func (m *subwfMockStore) UpdateStepExecution(_ context.Context, se *model.StepExecution) error {
	m.steps[se.ID] = se
	return nil
}

func (m *subwfMockStore) ListStepExecutions(_ context.Context, executionID string) ([]*model.StepExecution, error) {
	var result []*model.StepExecution
	for _, se := range m.steps {
		if se.ExecutionID == executionID {
			result = append(result, se)
		}
	}
	return result, nil
}

func subwfTestLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError}))
}

func TestSubWorkflow_HappyPath(t *testing.T) {
	ms := newSubwfMockStore()
	logger := subwfTestLogger()
	executor := NewSubWorkflowExecutor(ms, logger)

	childWf := model.NewWorkflow("child-wf", "1.0", []model.Step{
		{ID: "s1", Name: "S1", Type: model.StepTypeCPU, Handler: "noop"},
	})
	ms.CreateWorkflow(context.Background(), childWf)

	executor.SetWorkflowRunner(func(ctx context.Context, workflowID string, input []byte, parentExecID string, depth int) (*model.Execution, error) {
		exec := model.NewExecution(workflowID, 0, input)
		exec.Output = []byte(`{"result":"done"}`)
		exec.TotalCost = 0.05
		return exec, nil
	})

	step := model.Step{
		ID:   "sub-step",
		Type: model.StepTypeWorkflow,
		SubWorkflow: &model.SubWorkflowConfig{
			WorkflowRef: childWf.ID,
		},
	}

	output, cost, err := executor.ExecuteSubWorkflow(context.Background(), step, []byte(`{"input":"test"}`), "parent-exec", 0)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cost != 0.05 {
		t.Errorf("expected cost 0.05, got %f", cost)
	}
	if string(output) != `{"result":"done"}` {
		t.Errorf("unexpected output: %s", string(output))
	}
}

func TestSubWorkflow_MaxNestingDepthExceeded(t *testing.T) {
	ms := newSubwfMockStore()
	executor := NewSubWorkflowExecutor(ms, subwfTestLogger())
	executor.SetWorkflowRunner(func(ctx context.Context, workflowID string, input []byte, parentExecID string, depth int) (*model.Execution, error) {
		return nil, nil
	})

	step := model.Step{
		ID:   "sub-step",
		Type: model.StepTypeWorkflow,
		SubWorkflow: &model.SubWorkflowConfig{
			WorkflowRef: "any-wf",
		},
	}

	_, _, err := executor.ExecuteSubWorkflow(context.Background(), step, nil, "parent", MaxNestingDepth)
	if err == nil {
		t.Fatal("expected error for max nesting depth exceeded")
	}
}

func TestSubWorkflow_CycleDetection(t *testing.T) {
	ms := newSubwfMockStore()
	logger := subwfTestLogger()
	executor := NewSubWorkflowExecutor(ms, logger)

	wfA := model.NewWorkflow("wf-a", "1.0", nil)
	wfB := model.NewWorkflow("wf-b", "1.0", nil)
	ms.CreateWorkflow(context.Background(), wfA)
	ms.CreateWorkflow(context.Background(), wfB)

	// Pre-push wfA into the chain to simulate A→B→A cycle
	executor.pushChain("parent-exec", wfA.ID)

	executor.SetWorkflowRunner(func(ctx context.Context, workflowID string, input []byte, parentExecID string, depth int) (*model.Execution, error) {
		return model.NewExecution(workflowID, 0, nil), nil
	})

	step := model.Step{
		ID:   "sub-step",
		Type: model.StepTypeWorkflow,
		SubWorkflow: &model.SubWorkflowConfig{
			WorkflowRef: wfA.ID,
		},
	}

	_, _, err := executor.ExecuteSubWorkflow(context.Background(), step, nil, "parent-exec", 0)
	if err == nil {
		t.Fatal("expected cycle detection error")
	}
}

func TestSubWorkflow_MissingSubWorkflowConfig(t *testing.T) {
	ms := newSubwfMockStore()
	executor := NewSubWorkflowExecutor(ms, subwfTestLogger())
	executor.SetWorkflowRunner(func(ctx context.Context, workflowID string, input []byte, parentExecID string, depth int) (*model.Execution, error) {
		return nil, nil
	})

	step := model.Step{ID: "sub-step", Type: model.StepTypeWorkflow}
	_, _, err := executor.ExecuteSubWorkflow(context.Background(), step, nil, "parent", 0)
	if err == nil {
		t.Fatal("expected error for missing sub_workflow config")
	}
}

func TestSubWorkflow_RunnerNotConfigured(t *testing.T) {
	ms := newSubwfMockStore()
	executor := NewSubWorkflowExecutor(ms, subwfTestLogger())

	step := model.Step{
		ID:          "sub-step",
		SubWorkflow: &model.SubWorkflowConfig{WorkflowRef: "wf-1"},
	}
	_, _, err := executor.ExecuteSubWorkflow(context.Background(), step, nil, "parent", 0)
	if err == nil {
		t.Fatal("expected error when runner not configured")
	}
}

func TestSubWorkflow_WorkflowNotFound(t *testing.T) {
	ms := newSubwfMockStore()
	executor := NewSubWorkflowExecutor(ms, subwfTestLogger())
	executor.SetWorkflowRunner(func(ctx context.Context, workflowID string, input []byte, parentExecID string, depth int) (*model.Execution, error) {
		return nil, nil
	})

	step := model.Step{
		ID:          "sub-step",
		SubWorkflow: &model.SubWorkflowConfig{WorkflowRef: "nonexistent"},
	}
	_, _, err := executor.ExecuteSubWorkflow(context.Background(), step, nil, "parent", 0)
	if err == nil {
		t.Fatal("expected error for workflow not found")
	}
}

func TestSubWorkflow_InputMapping(t *testing.T) {
	ms := newSubwfMockStore()
	executor := NewSubWorkflowExecutor(ms, subwfTestLogger())

	childWf := model.NewWorkflow("child", "1.0", nil)
	ms.CreateWorkflow(context.Background(), childWf)

	var capturedInput []byte
	executor.SetWorkflowRunner(func(ctx context.Context, workflowID string, input []byte, parentExecID string, depth int) (*model.Execution, error) {
		capturedInput = input
		exec := model.NewExecution(workflowID, 0, input)
		exec.Output = []byte(`{}`)
		return exec, nil
	})

	step := model.Step{
		ID: "sub-step",
		SubWorkflow: &model.SubWorkflowConfig{
			WorkflowRef: childWf.ID,
			InputMap:    map[string]string{"child_query": "query"},
		},
	}

	_, _, err := executor.ExecuteSubWorkflow(context.Background(), step, []byte(`{"query":"hello"}`), "parent", 0)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	var mapped map[string]interface{}
	json.Unmarshal(capturedInput, &mapped)
	if mapped["child_query"] != "hello" {
		t.Errorf("expected input mapping child_query=hello, got %v", mapped)
	}
}

func TestSubWorkflow_OutputMapping(t *testing.T) {
	ms := newSubwfMockStore()
	executor := NewSubWorkflowExecutor(ms, subwfTestLogger())

	childWf := model.NewWorkflow("child", "1.0", nil)
	ms.CreateWorkflow(context.Background(), childWf)

	executor.SetWorkflowRunner(func(ctx context.Context, workflowID string, input []byte, parentExecID string, depth int) (*model.Execution, error) {
		exec := model.NewExecution(workflowID, 0, input)
		exec.Output = []byte(`{"answer":"42","details":"info"}`)
		return exec, nil
	})

	step := model.Step{
		ID: "sub-step",
		SubWorkflow: &model.SubWorkflowConfig{
			WorkflowRef: childWf.ID,
			OutputMap:   map[string]string{"result": "answer"},
		},
	}

	output, _, err := executor.ExecuteSubWorkflow(context.Background(), step, nil, "parent", 0)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	var mapped map[string]interface{}
	json.Unmarshal(output, &mapped)
	if mapped["result"] != "42" {
		t.Errorf("expected output mapping result=42, got %v", mapped)
	}
	if _, exists := mapped["details"]; exists {
		t.Error("expected details to be filtered out by output map")
	}
}

func TestResolveByNameOrID_ByName(t *testing.T) {
	ms := newSubwfMockStore()
	wf := model.NewWorkflow("my-workflow", "1.0", nil)
	ms.CreateWorkflow(context.Background(), wf)

	got, err := resolveByNameOrID(context.Background(), ms, "my-workflow")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got.ID != wf.ID {
		t.Errorf("expected workflow ID %s, got %s", wf.ID, got.ID)
	}
}

func TestResolveByNameOrID_ByID(t *testing.T) {
	ms := newSubwfMockStore()
	wf := model.NewWorkflow("my-workflow", "1.0", nil)
	ms.CreateWorkflow(context.Background(), wf)

	got, err := resolveByNameOrID(context.Background(), ms, wf.ID)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got.Name != "my-workflow" {
		t.Errorf("expected name my-workflow, got %s", got.Name)
	}
}

func TestResolveByNameOrID_NotFound(t *testing.T) {
	ms := newSubwfMockStore()
	_, err := resolveByNameOrID(context.Background(), ms, "nonexistent")
	if err == nil {
		t.Fatal("expected error for not found")
	}
}

func TestValidateDepth_Simple(t *testing.T) {
	ms := newSubwfMockStore()
	wf := model.NewWorkflow("simple", "1.0", []model.Step{
		{ID: "s1", Type: model.StepTypeCPU, Handler: "noop"},
	})
	ms.CreateWorkflow(context.Background(), wf)

	err := ValidateDepth(context.Background(), ms, wf, 0)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestValidateDepth_ExceedsMax(t *testing.T) {
	ms := newSubwfMockStore()
	wf := model.NewWorkflow("deep", "1.0", nil)
	ms.CreateWorkflow(context.Background(), wf)

	err := ValidateDepth(context.Background(), ms, wf, MaxNestingDepth+1)
	if err == nil {
		t.Fatal("expected error for exceeded nesting depth")
	}
}

func TestValidateDepth_Nested(t *testing.T) {
	ms := newSubwfMockStore()

	child := model.NewWorkflow("child", "1.0", []model.Step{
		{ID: "s1", Type: model.StepTypeCPU, Handler: "noop"},
	})
	ms.CreateWorkflow(context.Background(), child)

	parent := model.NewWorkflow("parent", "1.0", []model.Step{
		{ID: "s1", Type: model.StepTypeWorkflow, SubWorkflow: &model.SubWorkflowConfig{WorkflowRef: child.ID}},
	})
	ms.CreateWorkflow(context.Background(), parent)

	err := ValidateDepth(context.Background(), ms, parent, 0)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestMapInput_EmptyMap(t *testing.T) {
	input := []byte(`{"key":"value"}`)
	result, err := mapInput(input, nil)
	if err != nil {
		t.Fatal(err)
	}
	if string(result) != string(input) {
		t.Errorf("expected pass-through, got %s", result)
	}
}

func TestMapInput_NonJSON(t *testing.T) {
	input := []byte("not json")
	result, err := mapInput(input, map[string]string{"a": "b"})
	if err != nil {
		t.Fatal(err)
	}
	if string(result) != "not json" {
		t.Errorf("expected pass-through for non-JSON, got %s", result)
	}
}

func TestMapOutput_NonJSON(t *testing.T) {
	output := []byte("not json")
	result, err := mapOutput(output, map[string]string{"a": "b"})
	if err != nil {
		t.Fatal(err)
	}
	if string(result) != "not json" {
		t.Errorf("expected pass-through for non-JSON, got %s", result)
	}
}
