package testing

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"
)

// TestSuiteConfig defines a test suite loaded from a YAML file.
type TestSuiteConfig struct {
	Name      string           `yaml:"name"`
	Workflow  string           `yaml:"workflow"` // path to workflow YAML
	MockDir   string           `yaml:"mock_dir,omitempty"`
	Tests     []TestCaseConfig `yaml:"tests"`
	Snapshots *SnapshotConfig  `yaml:"snapshots,omitempty"`
}

// TestCaseConfig defines a single test case.
type TestCaseConfig struct {
	Name       string                        `yaml:"name"`
	Input      map[string]interface{}         `yaml:"input,omitempty"`
	Mocks      map[string]MockHandlerConfig   `yaml:"mocks,omitempty"`
	Assertions []AssertionConfig              `yaml:"assertions,omitempty"`
	Snapshot   bool                           `yaml:"snapshot,omitempty"`
}

// MockHandlerConfig defines mock behavior for a step.
type MockHandlerConfig struct {
	Output  interface{} `yaml:"output"`
	Cost    float64     `yaml:"cost,omitempty"`
	Error   string      `yaml:"error,omitempty"`
	Latency string      `yaml:"latency,omitempty"`
}

// AssertionConfig defines an assertion in YAML.
type AssertionConfig struct {
	Step     string `yaml:"step"`
	Field    string `yaml:"field,omitempty"`
	Operator string `yaml:"operator"` // equals, contains, not_empty, gt, lt, matches
	Expected string `yaml:"expected,omitempty"`
}

// SnapshotConfig controls snapshot testing behavior.
type SnapshotConfig struct {
	Dir    string `yaml:"dir"`
	Update bool   `yaml:"update,omitempty"`
}

// RunTestSuite executes a test suite from a config file.
func RunTestSuite(configPath string, logger *slog.Logger) (*SuiteResult, error) {
	data, err := os.ReadFile(configPath)
	if err != nil {
		return nil, fmt.Errorf("reading test config: %w", err)
	}

	var suite TestSuiteConfig
	if err := yaml.Unmarshal(data, &suite); err != nil {
		return nil, fmt.Errorf("parsing test config: %w", err)
	}

	// Load workflow definition
	workflowPath := suite.Workflow
	if !filepath.IsAbs(workflowPath) {
		workflowPath = filepath.Join(filepath.Dir(configPath), workflowPath)
	}

	result := &SuiteResult{
		Name:  suite.Name,
		Tests: make([]TestCaseResult, 0, len(suite.Tests)),
	}

	// Setup snapshot manager if needed
	var snapMgr *SnapshotManager
	if suite.Snapshots != nil {
		snapDir := suite.Snapshots.Dir
		if !filepath.IsAbs(snapDir) {
			snapDir = filepath.Join(filepath.Dir(configPath), snapDir)
		}
		snapMgr = NewSnapshotManager(snapDir)
	}

	for _, tc := range suite.Tests {
		tcResult := runTestCase(tc, workflowPath, snapMgr, suite.Snapshots, logger)
		result.Tests = append(result.Tests, tcResult)
		if tcResult.Passed {
			result.Passed++
		} else {
			result.Failed++
		}
	}

	result.Total = len(suite.Tests)
	return result, nil
}

// SuiteResult is the overall result of a test suite.
type SuiteResult struct {
	Name   string           `json:"name"`
	Total  int              `json:"total"`
	Passed int              `json:"passed"`
	Failed int              `json:"failed"`
	Tests  []TestCaseResult `json:"tests"`
}

// TestCaseResult is the result of a single test case.
type TestCaseResult struct {
	Name     string   `json:"name"`
	Passed   bool     `json:"passed"`
	Errors   []string `json:"errors,omitempty"`
	Duration float64  `json:"duration_seconds"`
}

func runTestCase(tc TestCaseConfig, workflowPath string, snapMgr *SnapshotManager, snapCfg *SnapshotConfig, logger *slog.Logger) TestCaseResult {
	result := TestCaseResult{Name: tc.Name, Passed: true}

	// Create runner
	runner := NewRunner(logger)

	// Register mocks
	for stepID, mock := range tc.Mocks {
		handler := &MockHandler{}
		if mock.Output != nil {
			outputBytes, err := json.Marshal(mock.Output)
			if err == nil {
				handler.Output = outputBytes
			}
		}
		if mock.Cost > 0 {
			handler.CostUSD = mock.Cost
		}
		if mock.Error != "" {
			handler.Error = fmt.Errorf("%s", mock.Error)
		}
		runner.Mocks().Register(stepID, handler)
	}

	// Add assertions
	for _, ac := range tc.Assertions {
		runner.AddAssertion(Assertion{
			StepID:   ac.Step,
			Field:    ac.Field,
			Operator: ac.Operator,
			Expected: ac.Expected,
		})
	}

	// Run the workflow
	testResult, err := runner.RunFile(workflowPath)
	if err != nil {
		result.Passed = false
		result.Errors = append(result.Errors, fmt.Sprintf("run error: %v", err))
		return result
	}

	result.Duration = testResult.Duration.Seconds()
	result.Passed = testResult.Passed

	if !testResult.Passed {
		for _, e := range testResult.Errors {
			result.Errors = append(result.Errors, e)
		}
	}

	// Snapshot testing
	if tc.Snapshot && snapMgr != nil {
		if snapCfg != nil && snapCfg.Update {
			snapMgr.SetUpdate(true)
		}
		for _, sr := range testResult.StepResults {
			if sr.Output == nil {
				continue
			}
			snapResult, snapErr := snapMgr.Check(testResult.WorkflowName, sr.StepID, sr.Output)
			if snapErr != nil {
				result.Passed = false
				result.Errors = append(result.Errors, fmt.Sprintf("snapshot error for step %s: %v", sr.StepID, snapErr))
			} else if snapResult.Status == "mismatch" {
				result.Passed = false
				result.Errors = append(result.Errors, fmt.Sprintf("snapshot mismatch for step %s", sr.StepID))
			}
		}
	}

	return result
}

// FormatSuiteResult formats a suite result for terminal output.
func FormatSuiteResult(result *SuiteResult) string {
	var sb strings.Builder

	sb.WriteString(fmt.Sprintf("\n=== Test Suite: %s ===\n\n", result.Name))

	for _, tc := range result.Tests {
		icon := "✓"
		if !tc.Passed {
			icon = "✗"
		}
		sb.WriteString(fmt.Sprintf("  %s %s (%.3fs)\n", icon, tc.Name, tc.Duration))
		for _, err := range tc.Errors {
			sb.WriteString(fmt.Sprintf("    → %s\n", err))
		}
	}

	sb.WriteString(fmt.Sprintf("\n  %d/%d passed", result.Passed, result.Total))
	if result.Failed > 0 {
		sb.WriteString(fmt.Sprintf(", %d failed", result.Failed))
	}
	sb.WriteString("\n")

	return sb.String()
}
