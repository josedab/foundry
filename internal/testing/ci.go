package testing

import (
	"encoding/xml"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// GitHubAnnotation represents a GitHub Actions annotation (::error or ::warning).
type GitHubAnnotation struct {
	File    string `json:"file"`
	Line    int    `json:"line"`
	Message string `json:"message"`
	Level   string `json:"level"` // "error" or "warning"
}

// String formats the annotation as a GitHub Actions command.
func (a GitHubAnnotation) String() string {
	if a.File != "" && a.Line > 0 {
		return fmt.Sprintf("::%s file=%s,line=%d::%s", a.Level, a.File, a.Line, a.Message)
	}
	if a.File != "" {
		return fmt.Sprintf("::%s file=%s::%s", a.Level, a.File, a.Message)
	}
	return fmt.Sprintf("::%s::%s", a.Level, a.Message)
}

// CIReport is a summary of all test runs for CI systems.
type CIReport struct {
	TotalSuites int           `json:"total_suites"`
	TotalTests  int           `json:"total_tests"`
	Passed      int           `json:"passed"`
	Failed      int           `json:"failed"`
	Duration    time.Duration `json:"duration"`
	Suites      []*SuiteResult `json:"suites"`
}

// junitTestSuites is the top-level JUnit XML element.
type junitTestSuites struct {
	XMLName  xml.Name         `xml:"testsuites"`
	Tests    int              `xml:"tests,attr"`
	Failures int              `xml:"failures,attr"`
	Time     float64          `xml:"time,attr"`
	Suites   []junitTestSuite `xml:"testsuite"`
}

// junitTestSuite represents a single <testsuite> element.
type junitTestSuite struct {
	XMLName  xml.Name        `xml:"testsuite"`
	Name     string          `xml:"name,attr"`
	Tests    int             `xml:"tests,attr"`
	Failures int             `xml:"failures,attr"`
	Time     float64         `xml:"time,attr"`
	Cases    []junitTestCase `xml:"testcase"`
}

// junitTestCase represents a single <testcase> element.
type junitTestCase struct {
	XMLName  xml.Name      `xml:"testcase"`
	Name     string        `xml:"name,attr"`
	Time     float64       `xml:"time,attr"`
	Failures []junitFailure `xml:"failure,omitempty"`
}

// junitFailure represents a <failure> element inside a test case.
type junitFailure struct {
	Message string `xml:"message,attr"`
}

// GenerateJUnitReport converts multiple suite results to JUnit XML.
func GenerateJUnitReport(suites []*SuiteResult) string {
	root := junitTestSuites{}

	for _, suite := range suites {
		ts := junitTestSuite{
			Name:     suite.Name,
			Tests:    suite.Total,
			Failures: suite.Failed,
		}

		for _, tc := range suite.Tests {
			jc := junitTestCase{
				Name: tc.Name,
				Time: tc.Duration,
			}
			ts.Time += tc.Duration
			if !tc.Passed {
				for _, e := range tc.Errors {
					jc.Failures = append(jc.Failures, junitFailure{Message: e})
				}
			}
			ts.Cases = append(ts.Cases, jc)
		}

		root.Tests += ts.Tests
		root.Failures += ts.Failures
		root.Time += ts.Time
		root.Suites = append(root.Suites, ts)
	}

	data, err := xml.MarshalIndent(root, "", "  ")
	if err != nil {
		return fmt.Sprintf("<!-- XML marshal error: %v -->", err)
	}
	return xml.Header + string(data) + "\n"
}

// GenerateGitHubAnnotations creates GitHub Actions annotations from suite results.
func GenerateGitHubAnnotations(suites []*SuiteResult) []GitHubAnnotation {
	var annotations []GitHubAnnotation
	for _, suite := range suites {
		for _, tc := range suite.Tests {
			if !tc.Passed {
				for _, e := range tc.Errors {
					annotations = append(annotations, GitHubAnnotation{
						Message: fmt.Sprintf("[%s] %s: %s", suite.Name, tc.Name, e),
						Level:   "error",
					})
				}
			}
		}
	}
	return annotations
}

// FormatCIReport builds a comprehensive CI report from suite results.
func FormatCIReport(suites []*SuiteResult) *CIReport {
	report := &CIReport{
		TotalSuites: len(suites),
		Suites:      suites,
	}
	for _, s := range suites {
		report.TotalTests += s.Total
		report.Passed += s.Passed
		report.Failed += s.Failed
		for _, tc := range s.Tests {
			report.Duration += time.Duration(tc.Duration * float64(time.Second))
		}
	}
	return report
}

// ExitCode returns 0 if all suites pass, 1 if any fail.
func ExitCode(suites []*SuiteResult) int {
	for _, s := range suites {
		if s.Failed > 0 {
			return 1
		}
	}
	return 0
}

// WriteCIArtifacts writes JUnit XML and a summary markdown file to the given directory.
func WriteCIArtifacts(dir string, suites []*SuiteResult) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("creating artifact directory: %w", err)
	}

	// Write JUnit XML
	junitXML := GenerateJUnitReport(suites)
	junitPath := filepath.Join(dir, "junit-results.xml")
	if err := os.WriteFile(junitPath, []byte(junitXML), 0o644); err != nil {
		return fmt.Errorf("writing JUnit XML: %w", err)
	}

	// Write summary markdown
	md := formatSummaryMarkdown(suites)
	mdPath := filepath.Join(dir, "test-summary.md")
	if err := os.WriteFile(mdPath, []byte(md), 0o644); err != nil {
		return fmt.Errorf("writing summary markdown: %w", err)
	}

	return nil
}

func formatSummaryMarkdown(suites []*SuiteResult) string {
	var sb strings.Builder
	report := FormatCIReport(suites)

	sb.WriteString("# Foundry Test Summary\n\n")
	sb.WriteString(fmt.Sprintf("| Metric | Value |\n|--------|-------|\n"))
	sb.WriteString(fmt.Sprintf("| Total Suites | %d |\n", report.TotalSuites))
	sb.WriteString(fmt.Sprintf("| Total Tests | %d |\n", report.TotalTests))
	sb.WriteString(fmt.Sprintf("| Passed | %d |\n", report.Passed))
	sb.WriteString(fmt.Sprintf("| Failed | %d |\n", report.Failed))
	sb.WriteString(fmt.Sprintf("| Duration | %.3fs |\n", report.Duration.Seconds()))

	for _, suite := range suites {
		icon := "✅"
		if suite.Failed > 0 {
			icon = "❌"
		}
		sb.WriteString(fmt.Sprintf("\n## %s %s\n\n", icon, suite.Name))
		sb.WriteString("| Test | Status | Duration |\n|------|--------|----------|\n")
		for _, tc := range suite.Tests {
			status := "✅ Pass"
			if !tc.Passed {
				status = "❌ Fail"
			}
			sb.WriteString(fmt.Sprintf("| %s | %s | %.3fs |\n", tc.Name, status, tc.Duration))
		}
	}

	return sb.String()
}
