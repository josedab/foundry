package dag

import (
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
			wf := makeWorkflow(tt.steps)
			_, err := BuildFromWorkflow(wf)
			if err == nil {
				t.Errorf("expected error for %s", tt.name)
			}
		})
	}
}

func TestReadySteps(t *testing.T) {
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
