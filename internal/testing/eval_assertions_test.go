package testing

import (
	"testing"
	"time"
)

func TestEvalAssertion_ContainsKeywords(t *testing.T) {
	ea := EvalAssertion{Metric: "contains_keywords", Expected: "hello,world"}
	if err := ea.Check([]byte(`{"content": "hello beautiful world"}`)); err != nil {
		t.Errorf("expected pass: %v", err)
	}
	if err := ea.Check([]byte(`{"content": "goodbye"}`)); err == nil {
		t.Error("expected fail for missing keyword")
	}
}

func TestEvalAssertion_RegexMatch(t *testing.T) {
	ea := EvalAssertion{Metric: "regex_match", Expected: `\d{3}-\d{4}`}
	if err := ea.Check([]byte("call 555-1234 now")); err != nil {
		t.Errorf("expected match: %v", err)
	}
	if err := ea.Check([]byte("no numbers")); err == nil {
		t.Error("expected no match")
	}
}

func TestEvalAssertion_MinLength(t *testing.T) {
	ea := EvalAssertion{Metric: "min_length", Threshold: 10}
	if err := ea.Check([]byte("short")); err == nil {
		t.Error("expected fail for short output")
	}
	if err := ea.Check([]byte("long enough output")); err != nil {
		t.Errorf("expected pass: %v", err)
	}
}

func TestEvalAssertion_JSONValid(t *testing.T) {
	ea := EvalAssertion{Metric: "json_valid"}
	if err := ea.Check([]byte(`{"valid": true}`)); err != nil {
		t.Errorf("expected valid JSON: %v", err)
	}
	if err := ea.Check([]byte(`not json`)); err == nil {
		t.Error("expected fail for invalid JSON")
	}
}

func TestEvalAssertion_SchemaMatch(t *testing.T) {
	ea := EvalAssertion{Metric: "schema_match", Expected: "name,age"}
	if err := ea.Check([]byte(`{"name": "Alice", "age": 30}`)); err != nil {
		t.Errorf("expected pass: %v", err)
	}
	if err := ea.Check([]byte(`{"name": "Alice"}`)); err == nil {
		t.Error("expected fail for missing field")
	}
}

func TestCostBound_Check(t *testing.T) {
	cb := CostBound{
		MaxTotalCost: 0.10,
		MaxStepCost:  map[string]float64{"s1": 0.05},
	}

	result := &TestResult{
		TotalCost: 0.08,
		StepResults: []StepResult{
			{StepID: "s1", Cost: 0.03},
		},
	}
	errors := cb.Check(result)
	if len(errors) != 0 {
		t.Errorf("expected no errors, got: %v", errors)
	}

	result.TotalCost = 0.15
	errors = cb.Check(result)
	if len(errors) == 0 {
		t.Error("expected cost bound error")
	}
}

func TestComputeCoverage(t *testing.T) {
	suites := []*SuiteResult{
		{
			Name: "test-suite", Total: 1, Passed: 1,
			Tests: []TestCaseResult{{Name: "test1", Passed: true, Duration: 0.1}},
		},
	}
	steps := []string{"step1", "step2", "step3"}

	coverage := ComputeCoverage(suites, steps)
	if coverage.TotalSteps != 3 {
		t.Errorf("expected 3 total steps, got %d", coverage.TotalSteps)
	}
	if coverage.CoveragePercent != 100 {
		t.Errorf("expected 100%% coverage, got %.1f%%", coverage.CoveragePercent)
	}
}

// Silence unused import
var _ = time.Now
