package dashboard

import (
	"testing"
)

func TestValidateConnection_SelfLoop(t *testing.T) {
	graph := WorkflowGraph{
		Nodes: []GraphNode{{ID: "a", Type: "inference"}},
	}
	result := ValidateConnection(graph, "a", "a")
	if result.Valid {
		t.Error("expected self-loop to be invalid")
	}
}

func TestValidateConnection_Valid(t *testing.T) {
	graph := WorkflowGraph{
		Nodes: []GraphNode{
			{ID: "a", Type: "inference"},
			{ID: "b", Type: "cpu"},
		},
	}
	result := ValidateConnection(graph, "a", "b")
	if !result.Valid {
		t.Errorf("expected valid, got errors: %v", result.Errors)
	}
}

func TestValidateConnection_CycleDetection(t *testing.T) {
	graph := WorkflowGraph{
		Nodes: []GraphNode{
			{ID: "a", Type: "inference"},
			{ID: "b", Type: "cpu"},
		},
		Edges: []GraphEdge{{ID: "e1", Source: "a", Target: "b"}},
	}
	// b→a would create cycle
	result := ValidateConnection(graph, "b", "a")
	if result.Valid {
		t.Error("expected cycle to be detected")
	}
}

func TestEstimateCost(t *testing.T) {
	graph := WorkflowGraph{
		Nodes: []GraphNode{
			{ID: "a", Type: "inference", Label: "LLM Call"},
			{ID: "b", Type: "cpu", Label: "Transform"},
		},
	}
	estimate := EstimateCost(graph)
	if estimate.TotalEstimatedUSD <= 0 {
		t.Error("expected positive estimated cost")
	}
	if len(estimate.StepCosts) != 2 {
		t.Errorf("expected 2 step costs, got %d", len(estimate.StepCosts))
	}
}

func TestValidateGraph(t *testing.T) {
	graph := WorkflowGraph{Name: "test"}
	errors := ValidateGraph(graph)
	if len(errors) == 0 {
		t.Error("expected validation errors for empty graph")
	}

	graph.Nodes = []GraphNode{
		{ID: "a", Type: "inference", Label: "Step A", Handler: "openai.chat"},
	}
	errors = ValidateGraph(graph)
	if len(errors) != 0 {
		t.Errorf("expected no errors, got: %v", errors)
	}
}

func TestYAMLToGraph(t *testing.T) {
	yamlContent := `
name: test-workflow
version: "1.0"
steps:
  - id: step1
    name: First Step
    type: inference
    handler: openai.chat
    config:
      model: gpt-4o
  - id: step2
    name: Second Step
    type: cpu
    handler: data.transform
    dependencies:
      - step1
`
	graph, err := YAMLToGraph(yamlContent)
	if err != nil {
		t.Fatalf("YAMLToGraph: %v", err)
	}
	if len(graph.Nodes) != 2 {
		t.Fatalf("expected 2 nodes, got %d", len(graph.Nodes))
	}
	if len(graph.Edges) != 1 {
		t.Fatalf("expected 1 edge, got %d", len(graph.Edges))
	}
	if graph.Edges[0].Source != "step1" || graph.Edges[0].Target != "step2" {
		t.Errorf("unexpected edge: %+v", graph.Edges[0])
	}
}
