package migrate

import (
	"testing"
)

func TestTemporalConverter_BasicWorkflow(t *testing.T) {
	source := `
package workflows

import (
	"context"
	"time"

	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/workflow"
)

func OrderWorkflow(ctx workflow.Context, orderID string) error {
	ao := workflow.ActivityOptions{
		StartToCloseTimeout: 10 * time.Second,
		RetryPolicy: &temporal.RetryPolicy{
			MaximumAttempts: 3,
		},
	}
	ctx = workflow.WithActivityOptions(ctx, ao)

	var result string
	err := workflow.ExecuteActivity(ctx, ValidateOrder, orderID).Get(ctx, &result)
	if err != nil {
		return err
	}

	err = workflow.ExecuteActivity(ctx, ProcessPayment, orderID).Get(ctx, &result)
	if err != nil {
		return err
	}

	err = workflow.ExecuteActivity(ctx, SendConfirmation, orderID).Get(ctx, &result)
	return err
}
`

	converter := NewTemporalConverter()
	result, err := converter.Convert(source, "order_workflow.go")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if len(result.Workflows) != 1 {
		t.Fatalf("expected 1 workflow, got %d", len(result.Workflows))
	}

	wf := result.Workflows[0]
	if wf.Name != "order-workflow" {
		t.Errorf("expected name 'order-workflow', got %q", wf.Name)
	}

	if result.Stats.ActivitiesFound < 3 {
		t.Errorf("expected at least 3 activities, found %d", result.Stats.ActivitiesFound)
	}

	if result.Stats.WorkflowsFound != 1 {
		t.Errorf("expected 1 workflow found, got %d", result.Stats.WorkflowsFound)
	}
}

func TestTemporalConverter_NoTemporalImports(t *testing.T) {
	source := `
package main

import "fmt"

func main() {
	fmt.Println("hello")
}
`
	converter := NewTemporalConverter()
	result, err := converter.Convert(source, "main.go")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if len(result.Workflows) != 0 {
		t.Errorf("expected 0 workflows, got %d", len(result.Workflows))
	}
}

func TestToKebabCase(t *testing.T) {
	tests := []struct {
		input    string
		expected string
	}{
		{"OrderWorkflow", "order-workflow"},
		{"processPayment", "process-payment"},
		{"simple", "simple"},
		{"HTTPHandler", "h-t-t-p-handler"},
	}

	for _, tt := range tests {
		got := toKebabCase(tt.input)
		if got != tt.expected {
			t.Errorf("toKebabCase(%q) = %q, want %q", tt.input, got, tt.expected)
		}
	}
}

func TestInferStepType(t *testing.T) {
	tests := []struct {
		name     string
		expected string
	}{
		{"GenerateResponse", "inference"},
		{"FetchData", "io"},
		{"SendEmail", "io"},
		{"ProcessData", "cpu"},
		{"HumanApproval", "human_approval"},
		{"LLMComplete", "inference"},
	}

	for _, tt := range tests {
		got := inferStepType(tt.name)
		if got != tt.expected {
			t.Errorf("inferStepType(%q) = %q, want %q", tt.name, got, tt.expected)
		}
	}
}
