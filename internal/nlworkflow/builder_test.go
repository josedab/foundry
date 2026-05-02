package nlworkflow

import (
	"context"
	"strings"
	"testing"
)

func TestSimpleDescription(t *testing.T) {
	b := NewBuilder()
	result, err := b.Build(context.Background(), "classify customer emails using GPT then send a notification")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.StepCount < 2 {
		t.Fatalf("expected at least 2 steps, got %d", result.StepCount)
	}
	if !strings.Contains(result.WorkflowYAML, "inference") {
		t.Fatal("expected inference step type")
	}
}

func TestSingleStepFallback(t *testing.T) {
	b := NewBuilder()
	result, err := b.Build(context.Background(), "summarize text")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.StepCount != 1 {
		t.Fatalf("expected 1 step, got %d", result.StepCount)
	}
	if !strings.Contains(result.WorkflowYAML, "inference") {
		t.Fatal("expected inference type for summarize")
	}
}

func TestBudgetExtraction(t *testing.T) {
	b := NewBuilder()
	result, err := b.Build(context.Background(), "analyze data with a $5.00 budget")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !strings.Contains(result.WorkflowYAML, "cost_budget: 5") {
		t.Fatal("expected budget in output")
	}
}

func TestIOStepDetection(t *testing.T) {
	b := NewBuilder()
	result, err := b.Build(context.Background(), "fetch data from API then send email notification")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !strings.Contains(result.WorkflowYAML, "io") {
		t.Fatal("expected io step type")
	}
}

func TestHumanApprovalDetection(t *testing.T) {
	b := NewBuilder()
	result, err := b.Build(context.Background(), "generate report then get human approval")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !strings.Contains(result.WorkflowYAML, "human_approval") {
		t.Fatal("expected human_approval step type")
	}
}

func TestEmptyDescription(t *testing.T) {
	b := NewBuilder()
	_, err := b.Build(context.Background(), "")
	if err == nil {
		t.Fatal("expected error for empty description")
	}
}

func TestWorkflowNameExtraction(t *testing.T) {
	tests := []struct {
		desc string
		want string
	}{
		{"workflow for email classification", "email-classification"},
		{"build a data pipeline", "data-pipeline"},
	}
	for _, tc := range tests {
		name := extractWorkflowName(tc.desc)
		if name != tc.want {
			t.Errorf("extractWorkflowName(%q) = %q, want %q", tc.desc, name, tc.want)
		}
	}
}

func TestModelConfigExtraction(t *testing.T) {
	config := extractConfig("classify emails using gpt-4o")
	model, ok := config["model"]
	if !ok || model != "gpt-4o" {
		t.Fatalf("expected model gpt-4o, got %v", config)
	}
}

func TestWithLLMFallback(t *testing.T) {
	b := NewBuilder().WithLLM(func(ctx context.Context, prompt string) (string, error) {
		return "invalid yaml: [[[", nil // Force fallback
	})

	// Long description triggers LLM path, which fails, falls back to patterns
	longDesc := strings.Repeat("analyze and summarize data ", 3)
	result, err := b.Build(context.Background(), longDesc)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.StepCount == 0 {
		t.Fatal("expected at least one step from fallback")
	}
}
