package dashboard

import (
	"testing"
)

func TestGetStepPalette(t *testing.T) {
	palette := GetStepPalette()
	if len(palette) != 9 {
		t.Errorf("expected 9 step types, got %d", len(palette))
	}

	types := make(map[string]bool)
	for _, item := range palette {
		types[item.Type] = true
		if item.Name == "" {
			t.Errorf("step type %s missing name", item.Type)
		}
		if item.Icon == "" {
			t.Errorf("step type %s missing icon", item.Type)
		}
	}

	expected := []string{"inference", "io", "cpu", "human_approval", "agent_loop", "workflow", "eval", "memory", "ensemble"}
	for _, exp := range expected {
		if !types[exp] {
			t.Errorf("missing step type: %s", exp)
		}
	}
}

func TestStudioManager_CreateAndGetSession(t *testing.T) {
	sm := NewStudioManager(nil)
	session := sm.CreateSession("user1")
	if session.ID == "" {
		t.Fatal("expected session ID")
	}

	retrieved, err := sm.GetSession(session.ID)
	if err != nil {
		t.Fatal(err)
	}
	if retrieved.UserID != "user1" {
		t.Errorf("expected user1, got %s", retrieved.UserID)
	}
}

func TestStudioManager_UpdateGraph(t *testing.T) {
	sm := NewStudioManager(nil)
	session := sm.CreateSession("user1")

	graph := WorkflowGraph{
		Name:    "test-workflow",
		Version: "1.0.0",
		Nodes: []GraphNode{
			{ID: "step1", Type: "inference", Label: "LLM Call", Handler: "openai.chat"},
		},
	}
	err := sm.UpdateGraph(session.ID, graph)
	if err != nil {
		t.Fatal(err)
	}

	updated, _ := sm.GetSession(session.ID)
	if updated.Graph.Name != "test-workflow" {
		t.Errorf("expected test-workflow, got %s", updated.Graph.Name)
	}
}

func TestGraphToYAML(t *testing.T) {
	graph := WorkflowGraph{
		Name:    "test-workflow",
		Version: "1.0.0",
		Nodes: []GraphNode{
			{ID: "embed", Type: "inference", Label: "Embed Query", Handler: "openai.chat"},
			{ID: "search", Type: "io", Label: "Search Docs", Handler: "kb.search"},
			{ID: "answer", Type: "inference", Label: "Generate Answer", Handler: "openai.chat"},
		},
		Edges: []GraphEdge{
			{Source: "embed", Target: "search"},
			{Source: "search", Target: "answer"},
		},
	}

	preview := GraphToYAML(graph)
	if !preview.Valid {
		t.Errorf("expected valid YAML, got errors: %v", preview.Errors)
	}
	if preview.YAML == "" {
		t.Error("expected non-empty YAML")
	}
	if len(preview.YAML) < 50 {
		t.Error("YAML seems too short")
	}
}

func TestGraphToYAML_Empty(t *testing.T) {
	graph := WorkflowGraph{Name: "empty", Version: "1.0.0"}
	preview := GraphToYAML(graph)
	if preview.Valid {
		t.Error("expected invalid for empty graph")
	}
}

func TestGraphToYAML_NoType(t *testing.T) {
	graph := WorkflowGraph{
		Name: "test", Version: "1.0.0",
		Nodes: []GraphNode{{ID: "step1", Label: "No Type"}},
	}
	preview := GraphToYAML(graph)
	if len(preview.Errors) == 0 {
		t.Error("expected errors for node without type")
	}
}

func TestStudioManager_NotFound(t *testing.T) {
	sm := NewStudioManager(nil)
	_, err := sm.GetSession("nonexistent")
	if err == nil {
		t.Error("expected error for nonexistent session")
	}
}
