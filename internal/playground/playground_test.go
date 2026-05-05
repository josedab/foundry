package playground

import (
	"encoding/json"
	"log/slog"
	"testing"
)

func newTestService() *Service {
	return NewService(PlaygroundConfig{}, slog.Default())
}

func TestCreateSandbox(t *testing.T) {
	svc := newTestService()

	// Empty code should fail
	_, err := svc.CreateSandbox("", nil)
	if err == nil {
		t.Fatal("expected error for empty code")
	}

	sb, err := svc.CreateSandbox("name: test\nsteps: []", nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if sb.ID == "" {
		t.Fatal("expected non-empty ID")
	}
	if sb.ShareToken == "" {
		t.Fatal("expected non-empty share token")
	}
	if sb.Code != "name: test\nsteps: []" {
		t.Fatalf("unexpected code: %s", sb.Code)
	}
}

func TestGetSandbox(t *testing.T) {
	svc := newTestService()

	sb, _ := svc.CreateSandbox("name: test\nsteps: []", nil)

	got, err := svc.GetSandbox(sb.ID)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got.ID != sb.ID {
		t.Fatalf("got ID %s, want %s", got.ID, sb.ID)
	}

	_, err = svc.GetSandbox("nonexistent")
	if err == nil {
		t.Fatal("expected error for nonexistent sandbox")
	}
}

func TestGetByShareToken(t *testing.T) {
	svc := newTestService()

	sb, _ := svc.CreateSandbox("name: test\nsteps: []", nil)

	got, err := svc.GetByShareToken(sb.ShareToken)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got.ID != sb.ID {
		t.Fatalf("got ID %s, want %s", got.ID, sb.ID)
	}

	_, err = svc.GetByShareToken("badtoken")
	if err == nil {
		t.Fatal("expected error for bad token")
	}
}

func TestSimulateExecution_InvalidYAML(t *testing.T) {
	svc := newTestService()

	sb, _ := svc.CreateSandbox("not: valid: yaml: {{", nil)

	result, err := svc.SimulateExecution(sb.ID)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.Parsed {
		t.Fatal("expected parsed=false for invalid YAML")
	}
	if len(result.ValidationErrors) == 0 {
		t.Fatal("expected validation errors")
	}
}

func TestSimulateExecution_ValidWorkflow(t *testing.T) {
	svc := newTestService()

	code := `name: test-workflow
version: "1.0"
steps:
  - id: step1
    name: First Step
    type: inference
    handler: openai.chat
    config:
      model: gpt-4o
    cost_model:
      estimated_cost_usd: 0.05
  - id: step2
    name: Second Step
    type: io
    handler: http.get
    dependencies: [step1]
`
	sb, _ := svc.CreateSandbox(code, nil)

	result, err := svc.SimulateExecution(sb.ID)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !result.Parsed {
		t.Fatal("expected parsed=true")
	}
	if result.WorkflowName != "test-workflow" {
		t.Fatalf("got workflow name %q, want %q", result.WorkflowName, "test-workflow")
	}
	if result.StepCount != 2 {
		t.Fatalf("got step count %d, want 2", result.StepCount)
	}
	if len(result.Nodes) != 2 {
		t.Fatalf("got %d nodes, want 2", len(result.Nodes))
	}
	if len(result.Edges) != 1 {
		t.Fatalf("got %d edges, want 1", len(result.Edges))
	}
	if len(result.ExecutionOrder) != 2 {
		t.Fatalf("got %d execution order steps, want 2", len(result.ExecutionOrder))
	}
	if result.ExecutionOrder[0] != "step1" {
		t.Fatalf("expected step1 first, got %s", result.ExecutionOrder[0])
	}
	if result.EstimatedCost != 0.05 {
		t.Fatalf("got estimated cost %f, want 0.05", result.EstimatedCost)
	}
}

func TestSimulateExecution_Nonexistent(t *testing.T) {
	svc := newTestService()
	_, err := svc.SimulateExecution("nonexistent")
	if err == nil {
		t.Fatal("expected error for nonexistent sandbox")
	}
}

func TestListRecent(t *testing.T) {
	svc := newTestService()

	for i := 0; i < 5; i++ {
		svc.CreateSandbox("name: test\nsteps: []", nil)
	}

	recent := svc.ListRecent(3)
	if len(recent) != 3 {
		t.Fatalf("got %d, want 3", len(recent))
	}
}

func TestGenerateShareURL(t *testing.T) {
	svc := newTestService()

	sb, _ := svc.CreateSandbox("name: test\nsteps: []", nil)
	url := svc.GenerateShareURL(sb.ID)
	if url == "" {
		t.Fatal("expected non-empty URL")
	}

	url = svc.GenerateShareURL("nonexistent")
	if url != "" {
		t.Fatalf("expected empty URL for nonexistent, got %q", url)
	}
}

func TestCleanup(t *testing.T) {
	svc := newTestService()

	sb, _ := svc.CreateSandbox("name: test\nsteps: []", nil)

	// Manually expire it
	svc.mu.Lock()
	svc.sandboxes[sb.ID].ExpiresAt = svc.sandboxes[sb.ID].ExpiresAt.Add(-48 * 60 * 60 * 1e9)
	svc.mu.Unlock()

	svc.Cleanup()

	_, err := svc.GetSandbox(sb.ID)
	if err == nil {
		t.Fatal("expected sandbox to be cleaned up")
	}
}

func TestBuiltinExamples(t *testing.T) {
	examples := BuiltinExamples()
	if len(examples) != 3 {
		t.Fatalf("expected 3 examples, got %d", len(examples))
	}
	for _, ex := range examples {
		if ex.Name == "" {
			t.Fatal("expected non-empty name")
		}
		if ex.Code == "" {
			t.Fatal("expected non-empty code")
		}
	}
}

func TestCreateSandboxWithInput(t *testing.T) {
	svc := newTestService()
	input := json.RawMessage(`{"query":"test"}`)
	sb, err := svc.CreateSandbox("name: test\nsteps: []", input)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if string(sb.Input) != `{"query":"test"}` {
		t.Fatalf("unexpected input: %s", string(sb.Input))
	}
}
