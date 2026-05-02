package testing

import (
	"fmt"
	"log/slog"
	"os"
	"testing"
	"time"

	"github.com/foundry-ai/foundry/internal/model"
)

func TestMockHandler(t *testing.T) {
	mock := &MockHandler{
		Output:  []byte(`{"result": "test"}`),
		CostUSD: 0.01,
	}

	output, cost, err := mock.Handle(nil, model.Step{}, nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cost != 0.01 {
		t.Errorf("expected cost 0.01, got %f", cost)
	}
	if string(output) != `{"result": "test"}` {
		t.Errorf("unexpected output: %s", output)
	}
	if mock.CallCount != 1 {
		t.Errorf("expected call count 1, got %d", mock.CallCount)
	}
}

func TestMockRegistry(t *testing.T) {
	r := NewMockRegistry()
	r.Register("custom", &MockHandler{Output: []byte(`{"custom": true}`), CostUSD: 0.05})

	h := r.Get("custom")
	if h.CostUSD != 0.05 {
		t.Errorf("expected cost 0.05, got %f", h.CostUSD)
	}

	// Auto-register default
	h2 := r.Get("unknown")
	if h2 == nil {
		t.Error("expected auto-registered handler")
	}
}

func TestAssertion(t *testing.T) {
	data := []byte(`{"status": "ok", "count": 42, "name": "test-workflow"}`)

	tests := []struct {
		name    string
		assert  Assertion
		wantErr bool
	}{
		{"equals pass", Assertion{Field: "status", Operator: "equals", Expected: "ok"}, false},
		{"equals fail", Assertion{Field: "status", Operator: "equals", Expected: "bad"}, true},
		{"contains pass", Assertion{Field: "name", Operator: "contains", Expected: "test"}, false},
		{"contains fail", Assertion{Field: "name", Operator: "contains", Expected: "xyz"}, true},
		{"not_empty pass", Assertion{Field: "status", Operator: "not_empty"}, false},
		{"gt pass", Assertion{Field: "count", Operator: "gt", Expected: float64(10)}, false},
		{"gt fail", Assertion{Field: "count", Operator: "gt", Expected: float64(50)}, true},
		{"lt pass", Assertion{Field: "count", Operator: "lt", Expected: float64(50)}, false},
		{"unknown field", Assertion{Field: "missing", Operator: "equals", Expected: "x"}, true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.assert.Check(data)
			if (err != nil) != tt.wantErr {
				t.Errorf("Check() error = %v, wantErr %v", err, tt.wantErr)
			}
		})
	}
}

func TestRunner(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))
	runner := NewRunner(logger)

	runner.Mocks().Register("test.handler", &MockHandler{
		Output:  []byte(`{"result": "success"}`),
		CostUSD: 0.01,
	})

	wf := model.NewWorkflow("test-workflow", "1.0", []model.Step{
		{
			ID:      "step1",
			Name:    "Test Step",
			Type:    model.StepTypeIO,
			Handler: "test.handler",
		},
	})

	result, err := runner.Run(wf)
	if err != nil {
		t.Fatalf("Run failed: %v", err)
	}
	if !result.Passed {
		t.Errorf("expected test to pass, got errors: %v", result.Errors)
	}
	if len(result.StepResults) == 0 {
		t.Error("expected step results")
	}
}

func TestFormatJUnit(t *testing.T) {
	results := []*TestResult{
		{WorkflowName: "test1", Passed: true, Duration: 100},
		{WorkflowName: "test2", Passed: false, Duration: 200, Errors: []string{"oops"}},
	}
	xml := FormatJUnit(results)
	if xml == "" {
		t.Error("expected non-empty JUnit XML")
	}
	if !contains(xml, "test1") || !contains(xml, "test2") {
		t.Error("expected workflow names in JUnit output")
	}
}

func TestRunFile_ValidYAML(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))
	runner := NewRunner(logger)

	// Use an example file from the repo
	result, err := runner.RunFile("../../examples/simple-inference.yaml")
	if err != nil {
		t.Fatalf("RunFile failed: %v", err)
	}
	if result == nil {
		t.Fatal("expected non-nil result")
	}
	// Should pass with default mock handlers
	if !result.Passed {
		t.Errorf("expected test to pass, got errors: %v", result.Errors)
	}
}

func TestRunFile_NonExistentPath(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))
	runner := NewRunner(logger)

	result, err := runner.RunFile("/nonexistent/path/workflow.yaml")
	if err != nil {
		t.Fatalf("RunFile should not return Go error: %v", err)
	}
	if result.Passed {
		t.Error("expected test to fail for non-existent file")
	}
	if len(result.Errors) == 0 {
		t.Error("expected parse error")
	}
}

func TestRunFile_InvalidYAML(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))
	runner := NewRunner(logger)

	// Create a temp file with invalid YAML
	f, err := os.CreateTemp("", "invalid-*.yaml")
	if err != nil {
		t.Fatal(err)
	}
	defer os.Remove(f.Name())
	f.WriteString("not: valid: yaml: [[")
	f.Close()

	result, err := runner.RunFile(f.Name())
	if err != nil {
		t.Fatalf("RunFile should not return Go error: %v", err)
	}
	if result.Passed {
		t.Error("expected test to fail for invalid YAML")
	}
}

func TestAddAssertion_Run(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))
	runner := NewRunner(logger)

	runner.Mocks().Register("test.handler", &MockHandler{
		Output:  []byte(`{"status": "ok", "count": 42}`),
		CostUSD: 0.01,
	})

	runner.AddAssertion(Assertion{
		StepID:   "step1",
		Field:    "status",
		Operator: "equals",
		Expected: "ok",
	})
	runner.AddAssertion(Assertion{
		StepID:   "step1",
		Field:    "count",
		Operator: "gt",
		Expected: float64(10),
	})

	wf := model.NewWorkflow("test", "1.0", []model.Step{
		{ID: "step1", Type: model.StepTypeIO, Handler: "test.handler"},
	})

	result, err := runner.Run(wf)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !result.Passed {
		t.Errorf("expected pass, got errors: %v", result.Errors)
	}
}

func TestAssertion_NotEmpty_EmptyData(t *testing.T) {
	a := Assertion{Field: "any", Operator: "not_empty"}
	err := a.Check(nil)
	if err == nil {
		t.Error("expected error for empty data with not_empty")
	}
}

func TestAssertion_UnknownOperator(t *testing.T) {
	data := []byte(`{"field": "value"}`)
	a := Assertion{Field: "field", Operator: "unknown_op"}
	err := a.Check(data)
	if err == nil {
		t.Error("expected error for unknown operator")
	}
}

func TestAssertion_InvalidJSON(t *testing.T) {
	data := []byte("not json")
	a := Assertion{Field: "field", Operator: "equals", Expected: "val"}
	err := a.Check(data)
	if err == nil {
		t.Error("expected error for invalid JSON")
	}
}

func TestAssertion_LtPass(t *testing.T) {
	data := []byte(`{"val": 5}`)
	a := Assertion{Field: "val", Operator: "lt", Expected: float64(10)}
	err := a.Check(data)
	if err != nil {
		t.Errorf("expected pass, got %v", err)
	}
}

func TestAssertion_LtFail(t *testing.T) {
	data := []byte(`{"val": 50}`)
	a := Assertion{Field: "val", Operator: "lt", Expected: float64(10)}
	err := a.Check(data)
	if err == nil {
		t.Error("expected failure for lt")
	}
}

func TestAssertion_NonExistentStep(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))
	runner := NewRunner(logger)

	runner.AddAssertion(Assertion{
		StepID:   "nonexistent_step",
		Field:    "status",
		Operator: "not_empty",
	})

	wf := model.NewWorkflow("test", "1.0", []model.Step{
		{ID: "step1", Type: model.StepTypeIO, Handler: "test.handler"},
	})

	result, err := runner.Run(wf)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	// Assertion on nonexistent step should fail (empty data → not_empty fails)
	if result.Passed {
		t.Error("expected failure for assertion on nonexistent step output")
	}
}

func TestLintFile_ValidWorkflow(t *testing.T) {
	result := LintFile("../../examples/simple-inference.yaml")
	if !result.Valid {
		t.Errorf("expected valid, got errors: %v", result.Errors)
	}
}

func TestLintFile_NonExistentFile(t *testing.T) {
	result := LintFile("/nonexistent/path.yaml")
	if result.Valid {
		t.Error("expected invalid for non-existent file")
	}
	if len(result.Errors) == 0 {
		t.Error("expected errors")
	}
}

func TestLintFile_Warnings(t *testing.T) {
	// Create a workflow without cost_budget and version
	f, err := os.CreateTemp("", "lint-test-*.yaml")
	if err != nil {
		t.Fatal(err)
	}
	defer os.Remove(f.Name())
	f.WriteString(`
name: lint-test
steps:
  - id: step1
    name: Test
    type: cpu
    handler: test
`)
	f.Close()

	result := LintFile(f.Name())
	if !result.Valid {
		t.Errorf("expected valid (warnings, not errors), got errors: %v", result.Errors)
	}
	// Should have warnings about missing cost_budget, version, timeout
	hasVersionWarning := false
	for _, w := range result.Warnings {
		if contains(w, "version") {
			hasVersionWarning = true
		}
	}
	if !hasVersionWarning {
		t.Error("expected warning about missing version")
	}
}

func TestFormatResult_Pass(t *testing.T) {
	result := &TestResult{
		WorkflowName: "test-wf",
		Passed:       true,
		Duration:     500 * time.Millisecond,
		TotalCost:    0.05,
		StepResults: []StepResult{
			{StepID: "s1", Status: "completed", Duration: 100 * time.Millisecond, Cost: 0.05},
		},
	}
	output := FormatResult(result)
	if !contains(output, "PASS") {
		t.Error("expected PASS in output")
	}
	if !contains(output, "test-wf") {
		t.Error("expected workflow name in output")
	}
}

func TestFormatResult_Fail(t *testing.T) {
	result := &TestResult{
		WorkflowName: "test-wf",
		Passed:       false,
		Duration:     500 * time.Millisecond,
		StepResults: []StepResult{
			{StepID: "s1", Status: "failed", Error: "something broke"},
		},
		Errors:   []string{"step failed"},
		Warnings: []string{"no budget"},
	}
	output := FormatResult(result)
	if !contains(output, "FAIL") {
		t.Error("expected FAIL in output")
	}
	if !contains(output, "ERROR") {
		t.Error("expected ERROR in output")
	}
	if !contains(output, "WARN") {
		t.Error("expected WARN in output")
	}
}

func TestFormatJUnit_SinglePass(t *testing.T) {
	results := []*TestResult{
		{WorkflowName: "pass-test", Passed: true, Duration: 100 * time.Millisecond},
	}
	xml := FormatJUnit(results)
	if !contains(xml, `tests="1"`) {
		t.Error("expected 1 test in XML")
	}
	if !contains(xml, `failures="0"`) {
		t.Error("expected 0 failures in XML")
	}
	if !contains(xml, "pass-test") {
		t.Error("expected test name in XML")
	}
}

func TestFormatJUnit_WithFailure(t *testing.T) {
	results := []*TestResult{
		{WorkflowName: "fail-test", Passed: false, Duration: 200 * time.Millisecond, Errors: []string{"assertion failed"}},
	}
	xml := FormatJUnit(results)
	if !contains(xml, `failures="1"`) {
		t.Error("expected 1 failure in XML")
	}
	if !contains(xml, "failure") {
		t.Error("expected failure element in XML")
	}
}

func TestRunner_FailingStep(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))
	runner := NewRunner(logger)

	runner.Mocks().Register("failing.handler", &MockHandler{
		Error: fmt.Errorf("handler error"),
	})

	wf := model.NewWorkflow("fail-test", "1.0", []model.Step{
		{ID: "step1", Type: model.StepTypeIO, Handler: "failing.handler"},
	})

	result, err := runner.Run(wf)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.Passed {
		t.Error("expected failure")
	}
	if len(result.StepResults) == 0 {
		t.Error("expected step results")
	}
	if result.StepResults[0].Status != "failed" {
		t.Errorf("expected failed status, got %s", result.StepResults[0].Status)
	}
}

func TestRunner_WithDependencies(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))
	runner := NewRunner(logger)

	wf := model.NewWorkflow("dep-test", "1.0", []model.Step{
		{ID: "step1", Type: model.StepTypeIO, Handler: "test.handler"},
		{ID: "step2", Type: model.StepTypeCPU, Handler: "test.handler", Dependencies: []string{"step1"}},
	})

	result, err := runner.Run(wf)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !result.Passed {
		t.Errorf("expected pass, errors: %v", result.Errors)
	}
	if len(result.StepResults) != 2 {
		t.Errorf("expected 2 step results, got %d", len(result.StepResults))
	}
}

func TestMockHandler_DefaultOutput(t *testing.T) {
	mock := &MockHandler{}
	output, _, err := mock.Handle(nil, model.Step{}, nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if string(output) != `{"status": "mock_completed"}` {
		t.Errorf("unexpected default output: %s", output)
	}
}

func contains(s, substr string) bool {
	return len(s) >= len(substr) && searchString(s, substr)
}

func searchString(s, sub string) bool {
	for i := 0; i <= len(s)-len(sub); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}
