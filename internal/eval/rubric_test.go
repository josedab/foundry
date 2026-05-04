package eval

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCompareModels(t *testing.T) {
	rubric := &RubricConfig{
		Name: "test-rubric",
		Criteria: []Criterion{
			{Name: "contains_hello", MetricType: "contains", Keywords: "hello", Weight: 1.0, Threshold: 0.5},
		},
	}

	callFn := func(_ context.Context, model, prompt string) (string, int64, float64, int, int, error) {
		switch model {
		case "model-a":
			return "hello world", 100, 0.01, 10, 20, nil
		case "model-b":
			return "goodbye", 80, 0.005, 8, 15, nil
		default:
			return "", 0, 0, 0, 0, fmt.Errorf("unknown model")
		}
	}

	comp, err := CompareModels(context.Background(), rubric, []string{"model-a", "model-b"}, "say hello", callFn, slog.Default())
	if err != nil {
		t.Fatal(err)
	}
	if comp.Task != "test-rubric" {
		t.Fatalf("expected task test-rubric, got %s", comp.Task)
	}
	if len(comp.Results) != 2 {
		t.Fatalf("expected 2 results, got %d", len(comp.Results))
	}

	// Results should be sorted by score descending
	if comp.Results[0].Score < comp.Results[1].Score {
		t.Fatal("expected results sorted by score descending")
	}
	if comp.Results[0].Model != "model-a" {
		t.Fatalf("expected model-a as winner, got %s", comp.Results[0].Model)
	}
}

func TestCompareModels_CallbackError(t *testing.T) {
	rubric := &RubricConfig{
		Name: "test",
		Criteria: []Criterion{
			{Name: "check", MetricType: "contains", Keywords: "test", Weight: 1.0},
		},
	}

	callFn := func(_ context.Context, model, prompt string) (string, int64, float64, int, int, error) {
		return "", 0, 0, 0, 0, fmt.Errorf("API error")
	}

	comp, err := CompareModels(context.Background(), rubric, []string{"fail-model"}, "test", callFn, slog.Default())
	if err != nil {
		t.Fatal(err)
	}
	if comp.Results[0].Score != 0 {
		t.Fatalf("expected score 0 for failed model, got %f", comp.Results[0].Score)
	}
}

func TestCompareModels_Tie(t *testing.T) {
	rubric := &RubricConfig{
		Name: "tie-rubric",
		Criteria: []Criterion{
			{Name: "check", MetricType: "exact_match", Reference: "same output", Weight: 1.0},
		},
	}

	callFn := func(_ context.Context, model, prompt string) (string, int64, float64, int, int, error) {
		return "same output", 50, 0.01, 10, 10, nil
	}

	comp, err := CompareModels(context.Background(), rubric, []string{"m1", "m2"}, "test", callFn, slog.Default())
	if err != nil {
		t.Fatal(err)
	}
	if comp.Results[0].Score != comp.Results[1].Score {
		t.Fatal("expected tied scores")
	}
}

func TestFormatComparison(t *testing.T) {
	comp := &ModelComparison{
		Task: "test-task",
		Results: []ModelCompareEntry{
			{Model: "gpt-4o", Score: 0.95, LatencyMs: 1200, CostUSD: 0.05},
			{Model: "claude-3", Score: 0.88, LatencyMs: 800, CostUSD: 0.03},
		},
	}

	output := FormatComparison(comp)
	if !strings.Contains(output, "test-task") {
		t.Error("expected task name in output")
	}
	if !strings.Contains(output, "gpt-4o") {
		t.Error("expected model name in output")
	}
	if !strings.Contains(output, "claude-3") {
		t.Error("expected second model")
	}
	if !strings.Contains(output, "Score") {
		t.Error("expected Score header")
	}
	if !strings.Contains(output, "0.950") {
		t.Error("expected formatted score")
	}
}

func TestGenerateCIReport_MixedResults(t *testing.T) {
	results := []RubricResult{
		{RubricName: "test1", OverallScore: 0.9, Passed: true},
		{RubricName: "test2", OverallScore: 0.5, Passed: false},
	}

	report := GenerateCIReport(results)
	if report.Passed {
		t.Fatal("expected report to fail with one failing rubric")
	}
	if report.ExitCode != 1 {
		t.Fatalf("expected exit code 1, got %d", report.ExitCode)
	}
	if !strings.Contains(report.Summary, "1/2") {
		t.Fatalf("expected 1/2 in summary, got %s", report.Summary)
	}
	if len(report.Results) != 2 {
		t.Fatalf("expected 2 results, got %d", len(report.Results))
	}
}

func TestGenerateCIReport_AllPassedRubric(t *testing.T) {
	results := []RubricResult{
		{RubricName: "a", Passed: true},
		{RubricName: "b", Passed: true},
	}

	report := GenerateCIReport(results)
	if !report.Passed {
		t.Fatal("expected all passed")
	}
	if report.ExitCode != 0 {
		t.Fatalf("expected exit code 0, got %d", report.ExitCode)
	}
}

func TestGenerateCIReport_EmptyResults(t *testing.T) {
	report := GenerateCIReport(nil)
	if !report.Passed {
		t.Fatal("expected passed for empty results")
	}
	if !strings.Contains(report.Summary, "0/0") {
		t.Fatalf("expected 0/0, got %s", report.Summary)
	}
}

func TestFormatCIReport(t *testing.T) {
	report := &CIReport{
		Passed:   true,
		Summary:  "1/1 passed",
		ExitCode: 0,
		Results:  []RubricResult{{RubricName: "test", Passed: true}},
	}

	output := FormatCIReport(report)
	// Should be valid JSON
	var parsed map[string]interface{}
	if err := json.Unmarshal([]byte(output), &parsed); err != nil {
		t.Fatalf("expected valid JSON: %v", err)
	}
	if parsed["passed"] != true {
		t.Fatal("expected passed=true in JSON")
	}
	if parsed["summary"] != "1/1 passed" {
		t.Fatalf("unexpected summary: %v", parsed["summary"])
	}
}

func TestLoadRubric(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "rubric.yaml")

	content := `name: test-rubric
description: A test rubric
version: "1.0"
criteria:
  - name: accuracy
    metric: exact_match
    weight: 1.0
    threshold: 0.8
    reference: expected output
quality_gate:
  min_overall_score: 0.7
  fail_action: fail
`
	os.WriteFile(path, []byte(content), 0644)

	rubric, err := LoadRubric(path)
	if err != nil {
		t.Fatal(err)
	}
	if rubric.Name != "test-rubric" {
		t.Fatalf("expected test-rubric, got %s", rubric.Name)
	}
	if len(rubric.Criteria) != 1 {
		t.Fatalf("expected 1 criterion, got %d", len(rubric.Criteria))
	}
	if rubric.QualityGate == nil {
		t.Fatal("expected quality gate")
	}
}

func TestLoadRubric_MissingName(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "rubric.yaml")
	os.WriteFile(path, []byte("criteria:\n  - name: test\n    metric: contains\n    weight: 1.0\n"), 0644)

	_, err := LoadRubric(path)
	if err == nil {
		t.Fatal("expected error for missing name")
	}
}

func TestLoadRubric_NoCriteria(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "rubric.yaml")
	os.WriteFile(path, []byte("name: empty\n"), 0644)

	_, err := LoadRubric(path)
	if err == nil {
		t.Fatal("expected error for no criteria")
	}
}

func TestLoadRubric_FileNotFound(t *testing.T) {
	_, err := LoadRubric("/nonexistent/rubric.yaml")
	if err == nil {
		t.Fatal("expected error for missing file")
	}
}

func TestLoadRubric_InvalidYAML(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "rubric.yaml")
	os.WriteFile(path, []byte("{{invalid yaml"), 0644)

	_, err := LoadRubric(path)
	if err == nil {
		t.Fatal("expected error for invalid YAML")
	}
}

func TestFormatComparison_SingleModel(t *testing.T) {
	comp := &ModelComparison{
		Task: "single",
		Results: []ModelCompareEntry{
			{Model: "only-model", Score: 1.0, LatencyMs: 500, CostUSD: 0.01},
		},
	}
	output := FormatComparison(comp)
	if !strings.Contains(output, "only-model") {
		t.Error("expected model name")
	}
}
