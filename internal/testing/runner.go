// Package testing provides a workflow testing framework with mock handlers,
// assertions, and YAML validation (lint).
package testing

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"strings"
	"time"

	"github.com/foundry-ai/foundry/internal/dag"
	"github.com/foundry-ai/foundry/internal/model"
	"github.com/foundry-ai/foundry/internal/parser"
)

// TestResult represents the result of a workflow test run.
type TestResult struct {
	WorkflowName string         `json:"workflow_name"`
	Passed       bool           `json:"passed"`
	Duration     time.Duration  `json:"duration"`
	StepResults  []StepResult   `json:"step_results"`
	TotalCost    float64        `json:"total_cost"`
	Errors       []string       `json:"errors,omitempty"`
	Warnings     []string       `json:"warnings,omitempty"`
}

// StepResult represents the result of a single step execution in a test.
type StepResult struct {
	StepID   string        `json:"step_id"`
	Status   string        `json:"status"`
	Duration time.Duration `json:"duration"`
	Cost     float64       `json:"cost"`
	Output   []byte        `json:"output,omitempty"`
	Error    string        `json:"error,omitempty"`
}

// MockHandler is a configurable test handler that returns preset responses.
type MockHandler struct {
	Name     string
	Output   []byte
	CostUSD  float64
	Error    error
	Delay    time.Duration
	CallCount int
}

// Handle implements the step handler interface.
func (m *MockHandler) Handle(_ context.Context, _ model.Step, _ []byte) ([]byte, float64, error) {
	m.CallCount++
	if m.Delay > 0 {
		time.Sleep(m.Delay)
	}
	if m.Error != nil {
		return nil, 0, m.Error
	}
	output := m.Output
	if output == nil {
		output = []byte(`{"status": "mock_completed"}`)
	}
	return output, m.CostUSD, nil
}

// MockRegistry manages mock handlers for testing.
type MockRegistry struct {
	handlers map[string]*MockHandler
}

// NewMockRegistry creates a new mock handler registry.
func NewMockRegistry() *MockRegistry {
	return &MockRegistry{
		handlers: make(map[string]*MockHandler),
	}
}

// Register adds a mock handler to the registry.
func (r *MockRegistry) Register(name string, handler *MockHandler) {
	handler.Name = name
	r.handlers[name] = handler
}

// RegisterDefault adds a default mock handler that returns success.
func (r *MockRegistry) RegisterDefault(name string) {
	r.handlers[name] = &MockHandler{
		Name:    name,
		Output:  []byte(fmt.Sprintf(`{"handler": %q, "status": "mock_completed"}`, name)),
		CostUSD: 0.001,
	}
}

// Get returns a mock handler by name, or a default if not registered.
func (r *MockRegistry) Get(name string) *MockHandler {
	if h, ok := r.handlers[name]; ok {
		return h
	}
	// Auto-register a default
	r.RegisterDefault(name)
	return r.handlers[name]
}

// Assertion defines a test assertion on a step or workflow output.
type Assertion struct {
	StepID       string `yaml:"step_id,omitempty" json:"step_id,omitempty"`
	Field        string `yaml:"field" json:"field"`
	Operator     string `yaml:"operator" json:"operator"` // equals, contains, not_empty, gt, lt
	Expected     interface{} `yaml:"expected,omitempty" json:"expected,omitempty"`
}

// Check evaluates an assertion against actual data.
func (a Assertion) Check(data []byte) error {
	if len(data) == 0 {
		if a.Operator == "not_empty" {
			return fmt.Errorf("assertion failed: %s is empty", a.Field)
		}
		return nil
	}

	var obj map[string]interface{}
	if err := json.Unmarshal(data, &obj); err != nil {
		return fmt.Errorf("assertion failed: output is not valid JSON: %w", err)
	}

	actual, ok := obj[a.Field]
	if !ok && a.Operator != "not_empty" {
		return fmt.Errorf("assertion failed: field %q not found in output", a.Field)
	}

	switch a.Operator {
	case "equals":
		actualStr := fmt.Sprintf("%v", actual)
		expectedStr := fmt.Sprintf("%v", a.Expected)
		if actualStr != expectedStr {
			return fmt.Errorf("assertion failed: %s = %v, expected %v", a.Field, actual, a.Expected)
		}
	case "contains":
		actualStr := fmt.Sprintf("%v", actual)
		expectedStr := fmt.Sprintf("%v", a.Expected)
		if !strings.Contains(actualStr, expectedStr) {
			return fmt.Errorf("assertion failed: %s does not contain %v", a.Field, a.Expected)
		}
	case "not_empty":
		if !ok || actual == nil || fmt.Sprintf("%v", actual) == "" {
			return fmt.Errorf("assertion failed: %s is empty", a.Field)
		}
	case "gt":
		actualNum, ok1 := toFloat(actual)
		expectedNum, ok2 := toFloat(a.Expected)
		if !ok1 || !ok2 || actualNum <= expectedNum {
			return fmt.Errorf("assertion failed: %s = %v, expected > %v", a.Field, actual, a.Expected)
		}
	case "lt":
		actualNum, ok1 := toFloat(actual)
		expectedNum, ok2 := toFloat(a.Expected)
		if !ok1 || !ok2 || actualNum >= expectedNum {
			return fmt.Errorf("assertion failed: %s = %v, expected < %v", a.Field, actual, a.Expected)
		}
	default:
		return fmt.Errorf("unknown assertion operator: %s", a.Operator)
	}
	return nil
}

func toFloat(v interface{}) (float64, bool) {
	switch n := v.(type) {
	case float64:
		return n, true
	case int:
		return float64(n), true
	case int64:
		return float64(n), true
	case json.Number:
		f, err := n.Float64()
		return f, err == nil
	}
	return 0, false
}

// Runner executes workflow tests.
type Runner struct {
	mocks      *MockRegistry
	assertions []Assertion
	logger     *slog.Logger
}

// NewRunner creates a test runner.
func NewRunner(logger *slog.Logger) *Runner {
	return &Runner{
		mocks:  NewMockRegistry(),
		logger: logger,
	}
}

// Mocks returns the mock registry.
func (r *Runner) Mocks() *MockRegistry {
	return r.mocks
}

// AddAssertion adds an assertion to run after test execution.
func (r *Runner) AddAssertion(a Assertion) {
	r.assertions = append(r.assertions, a)
}

// RunFile loads a workflow from a YAML file and runs it with mock handlers.
func (r *Runner) RunFile(path string) (*TestResult, error) {
	wf, err := parser.ParseFile(path)
	if err != nil {
		return &TestResult{
			Passed: false,
			Errors: []string{fmt.Sprintf("parse error: %v", err)},
		}, nil
	}
	return r.Run(wf)
}

// Run executes a workflow with mock handlers and returns test results.
func (r *Runner) Run(wf *model.Workflow) (*TestResult, error) {
	start := time.Now()
	result := &TestResult{
		WorkflowName: wf.Name,
		Passed:       true,
	}

	// Validate DAG
	g, err := dag.BuildFromWorkflow(wf)
	if err != nil {
		result.Passed = false
		result.Errors = append(result.Errors, fmt.Sprintf("DAG error: %v", err))
		result.Duration = time.Since(start)
		return result, nil
	}

	// Execute steps in topological order using mock handlers directly
	order := g.TopologicalOrder()
	completedOutputs := make(map[string][]byte)
	var totalCost float64

	for _, stepID := range order {
		step := wf.StepByID(stepID)
		if step == nil {
			result.Passed = false
			result.Errors = append(result.Errors, fmt.Sprintf("step %s not found in workflow", stepID))
			continue
		}

		mock := r.mocks.Get(step.Handler)
		stepStart := time.Now()

		// Use output from first dependency as input
		var input []byte
		if len(step.Dependencies) > 0 {
			input = completedOutputs[step.Dependencies[0]]
		}

		output, stepCost, execErr := mock.Handle(context.Background(), *step, input)
		stepDuration := time.Since(stepStart)

		sr := StepResult{
			StepID:   step.ID,
			Duration: stepDuration,
			Cost:     stepCost,
			Output:   output,
		}

		if execErr != nil {
			sr.Status = "failed"
			sr.Error = execErr.Error()
			result.Passed = false
			result.Errors = append(result.Errors, fmt.Sprintf("step %s failed: %v", step.ID, execErr))
		} else {
			sr.Status = "completed"
			completedOutputs[step.ID] = output
			totalCost += stepCost
		}

		result.StepResults = append(result.StepResults, sr)
	}

	result.TotalCost = totalCost
	result.Duration = time.Since(start)

	// Run assertions
	for _, assertion := range r.assertions {
		var data []byte
		if assertion.StepID != "" {
			data = completedOutputs[assertion.StepID]
		}
		if err := assertion.Check(data); err != nil {
			result.Passed = false
			result.Errors = append(result.Errors, err.Error())
		}
	}

	return result, nil
}

// LintResult contains the results of a YAML workflow lint check.
type LintResult struct {
	Valid    bool     `json:"valid"`
	Errors   []string `json:"errors,omitempty"`
	Warnings []string `json:"warnings,omitempty"`
	Info     []string `json:"info,omitempty"`
}

// LintFile validates a workflow YAML file.
func LintFile(path string) *LintResult {
	result := &LintResult{Valid: true}

	// Check file exists
	if _, err := os.Stat(path); os.IsNotExist(err) {
		result.Valid = false
		result.Errors = append(result.Errors, fmt.Sprintf("file not found: %s", path))
		return result
	}

	// Parse
	wf, err := parser.ParseFile(path)
	if err != nil {
		result.Valid = false
		result.Errors = append(result.Errors, fmt.Sprintf("parse error: %v", err))
		return result
	}

	// Validate DAG
	if _, err := dag.BuildFromWorkflow(wf); err != nil {
		result.Valid = false
		result.Errors = append(result.Errors, fmt.Sprintf("DAG error: %v", err))
	}

	// Warnings
	if wf.CostBudget == 0 {
		result.Warnings = append(result.Warnings, "no cost_budget set — execution will not be cost-limited")
	}
	if wf.Version == "" {
		result.Warnings = append(result.Warnings, "no version set — consider versioning your workflow")
	}

	for _, step := range wf.Steps {
		if step.Timeout == 0 {
			result.Warnings = append(result.Warnings, fmt.Sprintf("step %s: no timeout set", step.ID))
		}
		if step.RetryPolicy == nil {
			result.Info = append(result.Info, fmt.Sprintf("step %s: no retry policy (default: 1 attempt)", step.ID))
		}
		if step.CostModel == nil && step.Type == model.StepTypeInference {
			result.Warnings = append(result.Warnings, fmt.Sprintf("step %s: inference step without cost_model", step.ID))
		}
	}

	// Estimate cost
	var estimatedCost float64
	for _, step := range wf.Steps {
		if step.CostModel != nil {
			estimatedCost += step.CostModel.EstimatedCostUSD
		}
	}
	if estimatedCost > 0 {
		result.Info = append(result.Info, fmt.Sprintf("estimated cost: $%.4f", estimatedCost))
	}

	return result
}

// FormatResult formats a TestResult as a human-readable string.
func FormatResult(r *TestResult) string {
	var sb strings.Builder
	status := "PASS"
	if !r.Passed {
		status = "FAIL"
	}
	sb.WriteString(fmt.Sprintf("[%s] %s (%.3fs, $%.4f)\n", status, r.WorkflowName, r.Duration.Seconds(), r.TotalCost))

	for _, sr := range r.StepResults {
		icon := "✓"
		if sr.Status == "failed" {
			icon = "✗"
		}
		sb.WriteString(fmt.Sprintf("  %s %s: %s (%.3fs, $%.4f)\n", icon, sr.StepID, sr.Status, sr.Duration.Seconds(), sr.Cost))
		if sr.Error != "" {
			sb.WriteString(fmt.Sprintf("    error: %s\n", sr.Error))
		}
	}

	for _, e := range r.Errors {
		sb.WriteString(fmt.Sprintf("  ERROR: %s\n", e))
	}
	for _, w := range r.Warnings {
		sb.WriteString(fmt.Sprintf("  WARN: %s\n", w))
	}
	return sb.String()
}

// FormatJUnit formats test results as JUnit XML.
func FormatJUnit(results []*TestResult) string {
	var sb strings.Builder
	sb.WriteString(`<?xml version="1.0" encoding="UTF-8"?>` + "\n")

	totalTests := 0
	totalFailures := 0
	var totalDuration float64
	for _, r := range results {
		totalTests++
		if !r.Passed {
			totalFailures++
		}
		totalDuration += r.Duration.Seconds()
	}

	sb.WriteString(fmt.Sprintf(`<testsuites tests="%d" failures="%d" time="%.3f">`+"\n", totalTests, totalFailures, totalDuration))
	sb.WriteString(fmt.Sprintf(`  <testsuite name="foundry" tests="%d" failures="%d" time="%.3f">`+"\n", totalTests, totalFailures, totalDuration))

	for _, r := range results {
		sb.WriteString(fmt.Sprintf(`    <testcase name="%s" time="%.3f"`, r.WorkflowName, r.Duration.Seconds()))
		if r.Passed {
			sb.WriteString(" />\n")
		} else {
			sb.WriteString(">\n")
			for _, e := range r.Errors {
				sb.WriteString(fmt.Sprintf(`      <failure message="%s" />`, e))
				sb.WriteString("\n")
			}
			sb.WriteString("    </testcase>\n")
		}
	}

	sb.WriteString("  </testsuite>\n")
	sb.WriteString("</testsuites>\n")
	return sb.String()
}
