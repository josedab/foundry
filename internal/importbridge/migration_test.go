package importbridge

import (
	"testing"
)

func TestMigrateWithValidation_Temporal(t *testing.T) {
	def := `{
		"name": "OrderWorkflow",
		"activities": [
			{"name": "ValidateOrder", "type": "cpu", "task_queue": "validation"},
			{"name": "ChargePayment", "type": "io", "task_queue": "payments", "dependencies": ["ValidateOrder"]},
			{"name": "ShipOrder", "type": "io", "task_queue": "shipping", "dependencies": ["ChargePayment"]}
		]
	}`

	result, err := MigrateWithValidation(FormatTemporal, []byte(def))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if result.StepCount != 3 {
		t.Fatalf("expected 3 steps, got %d", result.StepCount)
	}
	if result.MigrationScore <= 0 {
		t.Fatal("migration score should be positive")
	}
	if len(result.StepMappings) != 3 {
		t.Fatalf("expected 3 step mappings, got %d", len(result.StepMappings))
	}
	if result.SourceLanguage != "json" {
		t.Fatalf("expected json language, got %s", result.SourceLanguage)
	}
}

func TestValidateEquivalence(t *testing.T) {
	sourceDef := `{
		"name": "TestWorkflow",
		"activities": [
			{"name": "step1", "type": "cpu"},
			{"name": "step2", "type": "io", "dependencies": ["step1"]}
		]
	}`

	result, _ := Import(FormatTemporal, []byte(sourceDef))
	report, err := ValidateEquivalence(FormatTemporal, []byte(sourceDef), result.FoundryYAML)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if report.SourceSteps != 2 {
		t.Fatalf("expected 2 source steps, got %d", report.SourceSteps)
	}
	if report.FoundrySteps != 2 {
		t.Fatalf("expected 2 foundry steps, got %d", report.FoundrySteps)
	}
	if !report.DependencyMatch {
		t.Fatal("dependencies should match")
	}
	if report.OverallConfidence <= 0 {
		t.Fatal("confidence should be positive")
	}
}

func TestFormatMigrationReport(t *testing.T) {
	result := &MigrationResult{
		ImportResult:   ImportResult{FoundryYAML: "name: test", StepCount: 2, Source: "temporal", Warnings: []string{"test warning"}},
		SourceLanguage: "go",
		MigrationScore: 0.85,
		StepMappings: []StepMapping{
			{SourceName: "step1", FoundryStepID: "step1", FoundryType: "cpu", Confidence: 0.9},
		},
	}

	output := FormatMigrationReport(result)
	if output == "" {
		t.Fatal("expected non-empty report")
	}
}

func TestDetectLanguage(t *testing.T) {
	tests := []struct {
		input    string
		expected string
	}{
		{`func main() { package main }`, "go"},
		{`def process(): import os`, "python"},
		{`export const handler = async () => {}`, "typescript"},
		{`{"name": "test"}`, "json"},
		{`name: test`, "yaml"},
	}

	for _, tt := range tests {
		got := detectLanguage([]byte(tt.input))
		if got != tt.expected {
			t.Errorf("detectLanguage(%q) = %s, want %s", tt.input[:20], got, tt.expected)
		}
	}
}

func TestDetectUnsupportedFeatures(t *testing.T) {
	def := `{
		"name": "workflow",
		"activities": [],
		"signals": true,
		"queries": ["status"]
	}`

	features := detectUnsupportedFeatures(FormatTemporal, []byte(def))
	if len(features) < 2 {
		t.Fatalf("expected at least 2 unsupported features, got %d", len(features))
	}
}

func TestGoTemporalConverter(t *testing.T) {
	goSource := `
package workflows

import "go.temporal.io/sdk/workflow"

func ProcessOrder(ctx workflow.Context, input OrderInput) error {
	workflow.ExecuteActivity(ctx, ValidateOrder)
	workflow.ExecuteActivity(ctx, ChargePayment)
	workflow.ExecuteActivity(ctx, ShipOrder)
	return nil
}
`

	converter := &GoTemporalConverter{}
	wf, warnings := converter.ExtractWorkflowDef(goSource)

	if wf.Name != "ProcessOrder" {
		t.Fatalf("expected ProcessOrder, got %s", wf.Name)
	}
	if len(wf.Activities) != 3 {
		t.Fatalf("expected 3 activities, got %d", len(wf.Activities))
	}
	_ = warnings
}

func TestFormatEquivalenceReport(t *testing.T) {
	report := &EquivalenceReport{
		SourceFormat:      "temporal",
		SourceSteps:       3,
		FoundrySteps:      3,
		MappedSteps:       3,
		DependencyMatch:   true,
		StructuralScore:   0.95,
		OverallConfidence: 0.90,
	}

	output := FormatEquivalenceReport(report)
	if output == "" {
		t.Fatal("expected non-empty output")
	}
}
