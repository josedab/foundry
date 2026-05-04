package testing

import (
	"strings"
	"testing"
)

func TestGenerateJUnitReport_Empty(t *testing.T) {
	xml := GenerateJUnitReport(nil)
	if !strings.Contains(xml, "<?xml") {
		t.Fatal("expected XML header")
	}
	if !strings.Contains(xml, "tests=\"0\"") {
		t.Fatal("expected 0 tests")
	}
}

func TestGenerateJUnitReport_WithResults(t *testing.T) {
	suites := []*SuiteResult{
		{
			Name:   "test-suite",
			Total:  2,
			Passed: 1,
			Failed: 1,
			Tests: []TestCaseResult{
				{Name: "test1", Passed: true, Duration: 0.5},
				{Name: "test2", Passed: false, Duration: 0.3, Errors: []string{"assertion failed"}},
			},
		},
	}

	xml := GenerateJUnitReport(suites)
	if !strings.Contains(xml, "test-suite") {
		t.Fatal("expected suite name in XML")
	}
	if !strings.Contains(xml, "tests=\"2\"") {
		t.Fatal("expected 2 tests")
	}
	if !strings.Contains(xml, "failures=\"1\"") {
		t.Fatal("expected 1 failure")
	}
	if !strings.Contains(xml, "assertion failed") {
		t.Fatal("expected failure message")
	}
}

func TestGenerateGitHubAnnotations(t *testing.T) {
	suites := []*SuiteResult{
		{
			Name: "suite1",
			Tests: []TestCaseResult{
				{Name: "pass", Passed: true},
				{Name: "fail", Passed: false, Errors: []string{"boom"}},
			},
		},
	}
	annotations := GenerateGitHubAnnotations(suites)
	if len(annotations) != 1 {
		t.Fatalf("expected 1 annotation, got %d", len(annotations))
	}
	if annotations[0].Level != "error" {
		t.Fatalf("expected error level, got %s", annotations[0].Level)
	}
	if !strings.Contains(annotations[0].Message, "boom") {
		t.Fatal("expected 'boom' in annotation message")
	}
}

func TestGitHubAnnotation_String(t *testing.T) {
	a := GitHubAnnotation{Level: "error", Message: "test failed"}
	s := a.String()
	if s != "::error::test failed" {
		t.Fatalf("unexpected format: %s", s)
	}

	a2 := GitHubAnnotation{File: "test.yaml", Line: 10, Level: "warning", Message: "check this"}
	s2 := a2.String()
	if s2 != "::warning file=test.yaml,line=10::check this" {
		t.Fatalf("unexpected format: %s", s2)
	}
}

func TestFormatCIReport(t *testing.T) {
	suites := []*SuiteResult{
		{Name: "a", Total: 3, Passed: 2, Failed: 1, Tests: []TestCaseResult{
			{Duration: 1.0}, {Duration: 2.0}, {Duration: 0.5},
		}},
	}
	report := FormatCIReport(suites)
	if report.TotalSuites != 1 {
		t.Fatal("expected 1 suite")
	}
	if report.TotalTests != 3 {
		t.Fatal("expected 3 tests")
	}
	if report.Failed != 1 {
		t.Fatal("expected 1 failure")
	}
}

func TestExitCode(t *testing.T) {
	allPass := []*SuiteResult{{Failed: 0}}
	if ExitCode(allPass) != 0 {
		t.Fatal("expected exit code 0")
	}

	withFail := []*SuiteResult{{Failed: 1}}
	if ExitCode(withFail) != 1 {
		t.Fatal("expected exit code 1")
	}
}
