package migrate

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBatchConverter_ConvertProject(t *testing.T) {
	dir := t.TempDir()
	outDir := filepath.Join(dir, "output")

	// Create a Temporal workflow file.
	wfSource := `package workflows

import (
	"go.temporal.io/sdk/workflow"
)

func BatchWorkflow(ctx workflow.Context) error {
	workflow.ExecuteActivity(ctx, StepOne).Get(ctx, nil)
	workflow.ExecuteActivity(ctx, StepTwo).Get(ctx, nil)
	return nil
}
`
	if err := os.WriteFile(filepath.Join(dir, "batch.go"), []byte(wfSource), 0o644); err != nil {
		t.Fatal(err)
	}

	// Create a non-Temporal file that should be skipped.
	_ = os.WriteFile(filepath.Join(dir, "util.go"), []byte("package workflows\nfunc helper() {}\n"), 0o644)

	bc := NewBatchConverter(BatchConfig{
		OutputDir: outDir,
		Recursive: false,
	})

	result, err := bc.ConvertProject(dir)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if len(result.Workflows) != 1 {
		t.Fatalf("expected 1 workflow, got %d", len(result.Workflows))
	}
	if result.Workflows[0].Name != "batch-workflow" {
		t.Errorf("expected 'batch-workflow', got %q", result.Workflows[0].Name)
	}
	if result.Stats.WorkflowsConverted != 1 {
		t.Errorf("expected 1 converted, got %d", result.Stats.WorkflowsConverted)
	}
	if result.Stats.Errors != 0 {
		t.Errorf("expected 0 errors, got %d", result.Stats.Errors)
	}

	// Verify output file was written.
	outFile := filepath.Join(outDir, "batch-workflow.yaml")
	if _, statErr := os.Stat(outFile); os.IsNotExist(statErr) {
		t.Errorf("expected output file %s to exist", outFile)
	}
}

func TestBatchConverter_ConvertProject_Recursive(t *testing.T) {
	dir := t.TempDir()
	subDir := filepath.Join(dir, "sub")
	_ = os.Mkdir(subDir, 0o755)

	wfSource := `package sub

import "go.temporal.io/sdk/workflow"

func SubWorkflow(ctx workflow.Context) error {
	workflow.ExecuteActivity(ctx, DoIt).Get(ctx, nil)
	return nil
}
`
	_ = os.WriteFile(filepath.Join(subDir, "sub.go"), []byte(wfSource), 0o644)

	bc := NewBatchConverter(BatchConfig{Recursive: true})
	result, err := bc.ConvertProject(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Workflows) != 1 {
		t.Errorf("expected 1 workflow from recursive scan, got %d", len(result.Workflows))
	}
}

func TestBatchConverter_ConvertProject_NonRecursive_SkipsSubdirs(t *testing.T) {
	dir := t.TempDir()
	subDir := filepath.Join(dir, "sub")
	_ = os.Mkdir(subDir, 0o755)

	wfSource := `package sub

import "go.temporal.io/sdk/workflow"

func SubWorkflow(ctx workflow.Context) error {
	workflow.ExecuteActivity(ctx, DoIt).Get(ctx, nil)
	return nil
}
`
	_ = os.WriteFile(filepath.Join(subDir, "sub.go"), []byte(wfSource), 0o644)

	bc := NewBatchConverter(BatchConfig{Recursive: false})
	result, err := bc.ConvertProject(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Workflows) != 0 {
		t.Errorf("expected 0 workflows (non-recursive), got %d", len(result.Workflows))
	}
}

func TestBatchConverter_ExcludePatterns(t *testing.T) {
	dir := t.TempDir()
	vendorDir := filepath.Join(dir, "vendor")
	_ = os.Mkdir(vendorDir, 0o755)

	_ = os.WriteFile(filepath.Join(vendorDir, "wf.go"), []byte(`package v
import "go.temporal.io/sdk/workflow"
func VendorWorkflow(ctx workflow.Context) error { return nil }
`), 0o644)

	bc := NewBatchConverter(BatchConfig{
		Recursive:       true,
		ExcludePatterns: []string{"vendor"},
	})
	result, err := bc.ConvertProject(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Workflows) != 0 {
		t.Errorf("expected vendor to be excluded, got %d workflows", len(result.Workflows))
	}
}

func TestBatchConverter_EmptyProject(t *testing.T) {
	dir := t.TempDir()
	bc := NewBatchConverter(BatchConfig{})
	result, err := bc.ConvertProject(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Workflows) != 0 {
		t.Errorf("expected 0 workflows, got %d", len(result.Workflows))
	}
}

func TestGeneratePlan(t *testing.T) {
	dir := t.TempDir()

	_ = os.WriteFile(filepath.Join(dir, "wf.go"), []byte(`package p
import "go.temporal.io/sdk/workflow"
func W(ctx workflow.Context) error { return nil }
`), 0o644)
	_ = os.WriteFile(filepath.Join(dir, "util.go"), []byte("package p\nfunc helper() {}\n"), 0o644)

	bc := NewBatchConverter(BatchConfig{})
	plan, err := bc.GeneratePlan(dir)
	if err != nil {
		t.Fatal(err)
	}
	if plan.ID == "" {
		t.Error("expected non-empty plan ID")
	}
	if len(plan.Entries) != 2 {
		t.Fatalf("expected 2 entries, got %d", len(plan.Entries))
	}

	pending := 0
	skipped := 0
	for _, e := range plan.Entries {
		switch e.Status {
		case "pending":
			pending++
		case "skipped":
			skipped++
		}
	}
	if pending != 1 {
		t.Errorf("expected 1 pending entry, got %d", pending)
	}
	if skipped != 1 {
		t.Errorf("expected 1 skipped entry, got %d", skipped)
	}
}

func TestAnalyzeCompatibility(t *testing.T) {
	dir := t.TempDir()

	source := `package workflows

import (
	"go.temporal.io/sdk/workflow"
	"go.temporal.io/sdk/temporal"
)

func MyWorkflow(ctx workflow.Context) error {
	ao := workflow.ActivityOptions{
		RetryPolicy: &temporal.RetryPolicy{
			MaximumAttempts: 3,
		},
	}
	ctx = workflow.WithActivityOptions(ctx, ao)
	workflow.ExecuteActivity(ctx, DoStuff).Get(ctx, nil)
	return nil
}
`
	_ = os.WriteFile(filepath.Join(dir, "wf.go"), []byte(source), 0o644)
	_ = os.WriteFile(filepath.Join(dir, "util.go"), []byte("package workflows\n"), 0o644)

	report, err := AnalyzeCompatibility(dir, false)
	if err != nil {
		t.Fatal(err)
	}
	if report.ID == "" {
		t.Error("expected non-empty report ID")
	}
	if report.TotalGoFiles != 2 {
		t.Errorf("expected 2 total Go files, got %d", report.TotalGoFiles)
	}
	if report.TemporalFiles != 1 {
		t.Errorf("expected 1 Temporal file, got %d", report.TemporalFiles)
	}
	if len(report.SupportedPatterns) == 0 {
		t.Error("expected supported patterns")
	}
	if report.Score <= 0 {
		t.Errorf("expected positive score, got %f", report.Score)
	}
}

func TestAnalyzeCompatibility_WithUnsupported(t *testing.T) {
	dir := t.TempDir()

	source := `package workflows

import "go.temporal.io/sdk/workflow"

func MyWorkflow(ctx workflow.Context) error {
	workflow.ExecuteActivity(ctx, DoStuff).Get(ctx, nil)
	workflow.GetVersion(ctx, "change-1", workflow.DefaultVersion, 1)
	return workflow.NewContinueAsNewError(ctx, MyWorkflow)
}
`
	_ = os.WriteFile(filepath.Join(dir, "wf.go"), []byte(source), 0o644)

	report, err := AnalyzeCompatibility(dir, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(report.UnsupportedPatterns) == 0 {
		t.Error("expected unsupported patterns")
	}
	if report.Score >= 100 {
		t.Errorf("expected score < 100 with unsupported patterns, got %f", report.Score)
	}
}

func TestAnalyzeCompatibility_Recursive(t *testing.T) {
	dir := t.TempDir()
	sub := filepath.Join(dir, "sub")
	_ = os.Mkdir(sub, 0o755)
	_ = os.WriteFile(filepath.Join(sub, "wf.go"), []byte(`package s
import "go.temporal.io/sdk/workflow"
func W(ctx workflow.Context) error { workflow.ExecuteActivity(ctx, A); return nil }
`), 0o644)

	report, err := AnalyzeCompatibility(dir, true)
	if err != nil {
		t.Fatal(err)
	}
	if report.TemporalFiles != 1 {
		t.Errorf("expected 1 Temporal file, got %d", report.TemporalFiles)
	}
}

func TestValidateWorkflow_Valid(t *testing.T) {
	yamlContent := `name: test-workflow
version: "1.0"
steps:
  - id: step1
    name: Step One
    type: cpu
    handler: custom.step-one
  - id: step2
    name: Step Two
    type: io
    handler: custom.step-two
    dependencies:
      - step1
`
	issues := ValidateWorkflow(yamlContent)
	if len(issues) != 0 {
		t.Errorf("expected no issues, got %v", issues)
	}
}

func TestValidateWorkflow_InvalidYAML(t *testing.T) {
	issues := ValidateWorkflow("{{invalid yaml")
	if len(issues) == 0 {
		t.Error("expected issues for invalid YAML")
	}
}

func TestValidateWorkflow_MissingFields(t *testing.T) {
	yamlContent := `steps:
  - id: ""
    name: unnamed
    type: ""
    handler: ""
`
	issues := ValidateWorkflow(yamlContent)
	found := strings.Join(issues, "; ")
	if !strings.Contains(found, "name is empty") {
		t.Error("expected 'name is empty' issue")
	}
	if !strings.Contains(found, "version is empty") {
		t.Error("expected 'version is empty' issue")
	}
}

func TestValidateWorkflow_DuplicateIDs(t *testing.T) {
	yamlContent := `name: dup
version: "1.0"
steps:
  - id: same
    name: A
    type: cpu
    handler: h
  - id: same
    name: B
    type: cpu
    handler: h
`
	issues := ValidateWorkflow(yamlContent)
	found := strings.Join(issues, "; ")
	if !strings.Contains(found, "duplicate id") {
		t.Errorf("expected duplicate id issue, got: %s", found)
	}
}

func TestValidateWorkflow_NoSteps(t *testing.T) {
	yamlContent := `name: empty
version: "1.0"
steps: []
`
	issues := ValidateWorkflow(yamlContent)
	found := strings.Join(issues, "; ")
	if !strings.Contains(found, "no steps") {
		t.Errorf("expected 'no steps' issue, got: %s", found)
	}
}
