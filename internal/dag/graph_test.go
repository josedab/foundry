package dag

import (
	"sync"
	"testing"

	"github.com/foundry-ai/foundry/internal/model"
)

func makeWorkflow(steps []model.Step) *model.Workflow {
	return &model.Workflow{
		Name:    "test",
		Version: "1.0",
		Steps:   steps,
	}
}

func TestBuildSimpleGraph(t *testing.T) {
	t.Parallel()
	wf := makeWorkflow([]model.Step{
		{ID: "a", Type: model.StepTypeInference},
		{ID: "b", Type: model.StepTypeIO, Dependencies: []string{"a"}},
		{ID: "c", Type: model.StepTypeCPU, Dependencies: []string{"a"}},
	})

	g, err := BuildFromWorkflow(wf)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(g.Nodes) != 3 {
		t.Errorf("expected 3 nodes, got %d", len(g.Nodes))
	}

	// Check dependents
	nodeA := g.Nodes["a"]
	if len(nodeA.Dependents) != 2 {
		t.Errorf("expected node A to have 2 dependents, got %d", len(nodeA.Dependents))
	}
}

func TestBuildFromWorkflow_Errors(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		steps []model.Step
	}{
		{
			name: "cycle detection",
			steps: []model.Step{
				{ID: "a", Type: model.StepTypeInference, Dependencies: []string{"c"}},
				{ID: "b", Type: model.StepTypeIO, Dependencies: []string{"a"}},
				{ID: "c", Type: model.StepTypeCPU, Dependencies: []string{"b"}},
			},
		},
		{
			name: "unknown dependency",
			steps: []model.Step{
				{ID: "a", Type: model.StepTypeInference, Dependencies: []string{"nonexistent"}},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			wf := makeWorkflow(tt.steps)
			_, err := BuildFromWorkflow(wf)
			if err == nil {
				t.Errorf("expected error for %s", tt.name)
			}
		})
	}
}

func TestReadySteps(t *testing.T) {
	t.Parallel()
	wf := makeWorkflow([]model.Step{
		{ID: "a", Type: model.StepTypeInference},
		{ID: "b", Type: model.StepTypeIO, Dependencies: []string{"a"}},
		{ID: "c", Type: model.StepTypeCPU},
	})

	g, err := BuildFromWorkflow(wf)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// Initially, a and c should be ready
	ready := g.ReadySteps()
	if len(ready) != 2 {
		t.Errorf("expected 2 ready steps, got %d", len(ready))
	}

	// Complete a and c, now b should become ready
	g.Nodes["a"].SetStatus(model.StepCompleted)
	g.Nodes["c"].SetStatus(model.StepCompleted)

	ready = g.ReadySteps()
	if len(ready) != 1 {
		t.Errorf("expected 1 ready step, got %d", len(ready))
	}
	if ready[0].Step.ID != "b" {
		t.Errorf("expected step 'b' to be ready, got '%s'", ready[0].Step.ID)
	}
}

func TestTopologicalOrder(t *testing.T) {
	t.Parallel()
	wf := makeWorkflow([]model.Step{
		{ID: "a", Type: model.StepTypeInference},
		{ID: "b", Type: model.StepTypeIO, Dependencies: []string{"a"}},
		{ID: "c", Type: model.StepTypeCPU, Dependencies: []string{"b"}},
	})

	g, err := BuildFromWorkflow(wf)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	order := g.TopologicalOrder()
	if len(order) != 3 {
		t.Fatalf("expected 3 nodes in order, got %d", len(order))
	}

	// a must come before b, b before c
	indexOf := func(id string) int {
		for i, s := range order {
			if s == id {
				return i
			}
		}
		return -1
	}

	if indexOf("a") >= indexOf("b") {
		t.Error("a must come before b")
	}
	if indexOf("b") >= indexOf("c") {
		t.Error("b must come before c")
	}
}

func TestIsComplete(t *testing.T) {
	t.Parallel()
	wf := makeWorkflow([]model.Step{
		{ID: "a", Type: model.StepTypeInference},
		{ID: "b", Type: model.StepTypeIO},
	})

	g, err := BuildFromWorkflow(wf)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if g.IsComplete() {
		t.Error("graph should not be complete initially")
	}

	g.Nodes["a"].SetStatus(model.StepCompleted)
	if g.IsComplete() {
		t.Error("graph should not be complete with one pending node")
	}

	g.Nodes["b"].SetStatus(model.StepCompleted)
	if !g.IsComplete() {
		t.Error("graph should be complete")
	}
}

func TestSkippedDependencySatisfies(t *testing.T) {
	t.Parallel()
	wf := makeWorkflow([]model.Step{
		{ID: "a", Type: model.StepTypeCPU},
		{ID: "b", Type: model.StepTypeIO, Dependencies: []string{"a"}},
	})

	g, err := BuildFromWorkflow(wf)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// Skipped steps should satisfy dependencies
	g.Nodes["a"].SetStatus(model.StepSkipped)
	ready := g.ReadySteps()
	if len(ready) != 1 || ready[0].Step.ID != "b" {
		t.Error("skipped dependency should satisfy downstream steps")
	}
}

func TestSetOutputs_GetOutputs(t *testing.T) {
	t.Parallel()
	wf := makeWorkflow([]model.Step{
		{ID: "a", Type: model.StepTypeInference},
	})
	g, err := BuildFromWorkflow(wf)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	outputs := map[string]interface{}{
		"result": "success",
		"score":  0.95,
	}
	g.Nodes["a"].SetOutputs(outputs)

	got := g.Nodes["a"].GetOutputs()
	if got["result"] != "success" {
		t.Errorf("expected result=success, got %v", got["result"])
	}
	if got["score"] != 0.95 {
		t.Errorf("expected score=0.95, got %v", got["score"])
	}
}

func TestGetOutputs_Empty(t *testing.T) {
	t.Parallel()
	wf := makeWorkflow([]model.Step{
		{ID: "a", Type: model.StepTypeInference},
	})
	g, err := BuildFromWorkflow(wf)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	got := g.Nodes["a"].GetOutputs()
	if len(got) != 0 {
		t.Errorf("expected empty outputs, got %d", len(got))
	}
}

func TestGetOutputs_IsCopy(t *testing.T) {
	t.Parallel()
	wf := makeWorkflow([]model.Step{
		{ID: "a", Type: model.StepTypeInference},
	})
	g, err := BuildFromWorkflow(wf)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	g.Nodes["a"].SetOutputs(map[string]interface{}{"key": "original"})
	got := g.Nodes["a"].GetOutputs()
	got["key"] = "modified"

	// Original should be unchanged
	original := g.Nodes["a"].GetOutputs()
	if original["key"] != "original" {
		t.Error("GetOutputs should return a copy")
	}
}

func TestGetNode_Valid(t *testing.T) {
	t.Parallel()
	wf := makeWorkflow([]model.Step{
		{ID: "a", Type: model.StepTypeInference},
		{ID: "b", Type: model.StepTypeIO},
	})
	g, err := BuildFromWorkflow(wf)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	node, ok := g.GetNode("a")
	if !ok {
		t.Error("expected node a to be found")
	}
	if node.Step.ID != "a" {
		t.Errorf("expected step ID a, got %s", node.Step.ID)
	}
}

func TestGetNode_Invalid(t *testing.T) {
	t.Parallel()
	wf := makeWorkflow([]model.Step{
		{ID: "a", Type: model.StepTypeInference},
	})
	g, err := BuildFromWorkflow(wf)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	_, ok := g.GetNode("nonexistent")
	if ok {
		t.Error("expected node to not be found")
	}
}

func TestHasFailures_NoFailed(t *testing.T) {
	t.Parallel()
	wf := makeWorkflow([]model.Step{
		{ID: "a", Type: model.StepTypeInference},
		{ID: "b", Type: model.StepTypeIO},
	})
	g, err := BuildFromWorkflow(wf)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	g.Nodes["a"].SetStatus(model.StepCompleted)
	g.Nodes["b"].SetStatus(model.StepCompleted)

	if g.HasFailures() {
		t.Error("expected no failures")
	}
}

func TestHasFailures_OneFailed(t *testing.T) {
	t.Parallel()
	wf := makeWorkflow([]model.Step{
		{ID: "a", Type: model.StepTypeInference},
		{ID: "b", Type: model.StepTypeIO},
	})
	g, err := BuildFromWorkflow(wf)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	g.Nodes["a"].SetStatus(model.StepCompleted)
	g.Nodes["b"].SetStatus(model.StepFailed)

	if !g.HasFailures() {
		t.Error("expected failures")
	}
}

func TestHasFailures_PendingNodes(t *testing.T) {
	t.Parallel()
	wf := makeWorkflow([]model.Step{
		{ID: "a", Type: model.StepTypeInference},
	})
	g, err := BuildFromWorkflow(wf)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// Pending = no failures
	if g.HasFailures() {
		t.Error("pending nodes should not count as failures")
	}
}

func TestStepOutputs_CompletedSteps(t *testing.T) {
	t.Parallel()
	wf := makeWorkflow([]model.Step{
		{ID: "a", Type: model.StepTypeInference},
		{ID: "b", Type: model.StepTypeIO},
	})
	g, err := BuildFromWorkflow(wf)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	g.Nodes["a"].SetOutputs(map[string]interface{}{"result": "a-output"})
	g.Nodes["b"].SetOutputs(map[string]interface{}{"result": "b-output"})

	outputs := g.StepOutputs()
	if len(outputs) != 2 {
		t.Errorf("expected 2 step outputs, got %d", len(outputs))
	}
	if outputs["a"]["result"] != "a-output" {
		t.Errorf("expected a-output, got %v", outputs["a"]["result"])
	}
}

func TestStepOutputs_NoCompletedSteps(t *testing.T) {
	t.Parallel()
	wf := makeWorkflow([]model.Step{
		{ID: "a", Type: model.StepTypeInference},
	})
	g, err := BuildFromWorkflow(wf)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	outputs := g.StepOutputs()
	if len(outputs) != 0 {
		t.Errorf("expected empty outputs, got %d", len(outputs))
	}
}

func TestNodeSetStatus_GetStatus(t *testing.T) {
	t.Parallel()
	node := &Node{
		Step:   &model.Step{ID: "test"},
		Status: model.StepPending,
	}

	if node.GetStatus() != model.StepPending {
		t.Errorf("expected pending, got %s", node.GetStatus())
	}

	node.SetStatus(model.StepRunning)
	if node.GetStatus() != model.StepRunning {
		t.Errorf("expected running, got %s", node.GetStatus())
	}

	node.SetStatus(model.StepFailed)
	if node.GetStatus() != model.StepFailed {
		t.Errorf("expected failed, got %s", node.GetStatus())
	}
}

func TestNewGraph(t *testing.T) {
	t.Parallel()
	g := NewGraph()
	if g.Nodes == nil {
		t.Error("expected non-nil nodes map")
	}
	if len(g.Nodes) != 0 {
		t.Errorf("expected empty graph, got %d nodes", len(g.Nodes))
	}
}

func TestConcurrentSetOutputs(t *testing.T) {
	t.Parallel()
	wf := makeWorkflow([]model.Step{
		{ID: "a", Type: model.StepTypeInference},
	})
	g, err := BuildFromWorkflow(wf)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	var wg sync.WaitGroup
	for i := 0; i < 50; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			g.Nodes["a"].SetOutputs(map[string]interface{}{
				"iteration": i,
			})
		}(i)
	}
	for i := 0; i < 50; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_ = g.Nodes["a"].GetOutputs()
		}()
	}
	wg.Wait()

	// Should not panic, outputs should be valid
	got := g.Nodes["a"].GetOutputs()
	if got == nil {
		t.Error("expected non-nil outputs after concurrent writes")
	}
}

func TestHasFailures_AllFailed(t *testing.T) {
	t.Parallel()
	wf := makeWorkflow([]model.Step{
		{ID: "a", Type: model.StepTypeInference},
		{ID: "b", Type: model.StepTypeIO},
	})
	g, err := BuildFromWorkflow(wf)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	g.Nodes["a"].SetStatus(model.StepFailed)
	g.Nodes["b"].SetStatus(model.StepFailed)

	if !g.HasFailures() {
		t.Error("expected failures when all nodes failed")
	}
}

func TestStepOutputs_OnlyWithOutputs(t *testing.T) {
	t.Parallel()
	wf := makeWorkflow([]model.Step{
		{ID: "a", Type: model.StepTypeInference},
		{ID: "b", Type: model.StepTypeIO},
		{ID: "c", Type: model.StepTypeCPU},
	})
	g, err := BuildFromWorkflow(wf)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// Only set outputs on "a", leave "b" and "c" without outputs
	g.Nodes["a"].SetOutputs(map[string]interface{}{"result": "done"})
	g.Nodes["b"].SetStatus(model.StepCompleted)
	// c has no outputs and is still pending

	outputs := g.StepOutputs()
	if len(outputs) != 1 {
		t.Errorf("expected 1 step with outputs, got %d", len(outputs))
	}
	if outputs["a"]["result"] != "done" {
		t.Errorf("expected a output 'done', got %v", outputs["a"]["result"])
	}
}

func TestAreDependenciesSatisfied_Unsatisfied(t *testing.T) {
	t.Parallel()
	wf := makeWorkflow([]model.Step{
		{ID: "a", Type: model.StepTypeInference},
		{ID: "b", Type: model.StepTypeIO, Dependencies: []string{"a"}},
	})
	g, err := BuildFromWorkflow(wf)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// a is still pending — b should not be ready
	g.Nodes["a"].SetStatus(model.StepRunning)
	ready := g.ReadySteps()
	for _, r := range ready {
		if r.Step.ID == "b" {
			t.Error("b should not be ready while a is running")
		}
	}

	// Set a to failed — b should still not be ready
	g.Nodes["a"].SetStatus(model.StepFailed)
	ready = g.ReadySteps()
	for _, r := range ready {
		if r.Step.ID == "b" {
			t.Error("b should not be ready when a has failed")
		}
	}
}

func TestAreDependenciesSatisfied_MissingDep(t *testing.T) {
	t.Parallel()
	g := NewGraph()
	g.Nodes["b"] = &Node{
		Step:         &model.Step{ID: "b", Type: model.StepTypeIO},
		Status:       model.StepPending,
		Dependencies: []string{"nonexistent"},
	}

	ready := g.ReadySteps()
	if len(ready) != 0 {
		t.Error("node with missing dependency should not be ready")
	}
}
