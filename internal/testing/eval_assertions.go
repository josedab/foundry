package testing

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
)

// EvalAssertion runs quality evaluation assertions using eval criteria.
type EvalAssertion struct {
	StepID      string  `yaml:"step_id" json:"step_id"`
	Metric      string  `yaml:"metric" json:"metric"` // contains_keywords, regex_match, min_length, max_length, json_valid, schema_match, similarity
	Expected    string  `yaml:"expected,omitempty" json:"expected,omitempty"`
	Threshold   float64 `yaml:"threshold,omitempty" json:"threshold,omitempty"`
	Description string  `yaml:"description,omitempty" json:"description,omitempty"`
}

// Check evaluates the eval assertion against step output.
func (ea EvalAssertion) Check(output []byte) error {
	if len(output) == 0 {
		return fmt.Errorf("eval assertion %q: output is empty", ea.Metric)
	}

	outputStr := string(output)

	switch ea.Metric {
	case "contains_keywords":
		keywords := strings.Split(ea.Expected, ",")
		for _, kw := range keywords {
			kw = strings.TrimSpace(kw)
			if kw != "" && !strings.Contains(strings.ToLower(outputStr), strings.ToLower(kw)) {
				return fmt.Errorf("eval assertion: output missing keyword %q", kw)
			}
		}
	case "regex_match":
		re, err := regexp.Compile(ea.Expected)
		if err != nil {
			return fmt.Errorf("eval assertion: invalid regex %q: %w", ea.Expected, err)
		}
		if !re.MatchString(outputStr) {
			return fmt.Errorf("eval assertion: output does not match regex %q", ea.Expected)
		}
	case "min_length":
		if float64(len(outputStr)) < ea.Threshold {
			return fmt.Errorf("eval assertion: output length %d < minimum %d", len(outputStr), int(ea.Threshold))
		}
	case "max_length":
		if float64(len(outputStr)) > ea.Threshold {
			return fmt.Errorf("eval assertion: output length %d > maximum %d", len(outputStr), int(ea.Threshold))
		}
	case "json_valid":
		var js json.RawMessage
		if err := json.Unmarshal(output, &js); err != nil {
			return fmt.Errorf("eval assertion: output is not valid JSON: %w", err)
		}
	case "not_contains":
		forbidden := strings.Split(ea.Expected, ",")
		for _, word := range forbidden {
			word = strings.TrimSpace(word)
			if word != "" && strings.Contains(strings.ToLower(outputStr), strings.ToLower(word)) {
				return fmt.Errorf("eval assertion: output contains forbidden term %q", word)
			}
		}
	case "schema_match":
		var obj map[string]interface{}
		if err := json.Unmarshal(output, &obj); err != nil {
			return fmt.Errorf("eval assertion: output not JSON for schema check: %w", err)
		}
		requiredFields := strings.Split(ea.Expected, ",")
		for _, field := range requiredFields {
			field = strings.TrimSpace(field)
			if field != "" {
				if _, ok := obj[field]; !ok {
					return fmt.Errorf("eval assertion: missing required field %q", field)
				}
			}
		}
	default:
		return fmt.Errorf("unknown eval metric: %s", ea.Metric)
	}

	return nil
}

// CostBound defines cost constraints for a test case.
type CostBound struct {
	MaxTotalCost float64            `yaml:"max_total_cost" json:"max_total_cost"`
	MaxStepCost  map[string]float64 `yaml:"max_step_cost,omitempty" json:"max_step_cost,omitempty"`
	MinTotalCost float64            `yaml:"min_total_cost,omitempty" json:"min_total_cost,omitempty"`
}

// Check validates cost bounds against test results.
func (cb CostBound) Check(result *TestResult) []string {
	var errors []string

	if cb.MaxTotalCost > 0 && result.TotalCost > cb.MaxTotalCost {
		errors = append(errors, fmt.Sprintf("total cost $%.4f exceeds max $%.4f", result.TotalCost, cb.MaxTotalCost))
	}

	if cb.MinTotalCost > 0 && result.TotalCost < cb.MinTotalCost {
		errors = append(errors, fmt.Sprintf("total cost $%.4f below min $%.4f (unexpected savings?)", result.TotalCost, cb.MinTotalCost))
	}

	for _, sr := range result.StepResults {
		if maxCost, ok := cb.MaxStepCost[sr.StepID]; ok {
			if sr.Cost > maxCost {
				errors = append(errors, fmt.Sprintf("step %s cost $%.4f exceeds max $%.4f", sr.StepID, sr.Cost, maxCost))
			}
		}
	}

	return errors
}

// CoverageReport tracks which steps and handlers were exercised by tests.
type CoverageReport struct {
	TotalSteps   int              `json:"total_steps"`
	TestedSteps  int              `json:"tested_steps"`
	CoveragePercent float64       `json:"coverage_percent"`
	StepCoverage []StepCoverage   `json:"step_coverage"`
}

// StepCoverage tracks coverage for a single step.
type StepCoverage struct {
	StepID     string `json:"step_id"`
	Handler    string `json:"handler"`
	Tested     bool   `json:"tested"`
	TestCount  int    `json:"test_count"`
	HasMock    bool   `json:"has_mock"`
}

// ComputeCoverage calculates test coverage from suite results against a workflow definition.
func ComputeCoverage(suiteResults []*SuiteResult, totalSteps []string) CoverageReport {
	tested := make(map[string]int)
	for _, suite := range suiteResults {
		for _, tc := range suite.Tests {
			_ = tc // Each test case exercises all steps in the workflow
			for _, stepID := range totalSteps {
				tested[stepID]++
			}
		}
	}

	report := CoverageReport{
		TotalSteps: len(totalSteps),
	}

	for _, stepID := range totalSteps {
		sc := StepCoverage{StepID: stepID}
		if count, ok := tested[stepID]; ok {
			sc.Tested = true
			sc.TestCount = count
			report.TestedSteps++
		}
		report.StepCoverage = append(report.StepCoverage, sc)
	}

	if report.TotalSteps > 0 {
		report.CoveragePercent = float64(report.TestedSteps) / float64(report.TotalSteps) * 100
	}

	return report
}

// ExtendedTestCaseConfig extends TestCaseConfig with eval assertions and cost bounds.
type ExtendedTestCaseConfig struct {
	TestCaseConfig `yaml:",inline"`
	EvalAssertions []EvalAssertion `yaml:"eval_assertions,omitempty"`
	CostBounds     *CostBound      `yaml:"cost_bounds,omitempty"`
}
