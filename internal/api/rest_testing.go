package api

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"os"
	"sync"

	foundrytesting "github.com/foundry-ai/foundry/internal/testing"
)

// latestReport stores the most recent CI report (in-memory).
var (
	latestReportMu sync.RWMutex
	latestReport   *foundrytesting.CIReport
)

// runTestsAPI handles POST /api/v1/testing/run
func (s *RESTServer) runTestsAPI(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxBodySize)

	var req struct {
		WorkflowYAML string                        `json:"workflow_yaml"`
		Mocks        map[string]mockHandlerRequest  `json:"mocks,omitempty"`
		Assertions   []assertionRequest             `json:"assertions,omitempty"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, r, http.StatusBadRequest, "invalid request body")
		return
	}

	if req.WorkflowYAML == "" {
		writeError(w, r, http.StatusBadRequest, "workflow_yaml is required")
		return
	}

	runner := foundrytesting.NewRunner(slog.Default())

	// Register mocks
	for name, m := range req.Mocks {
		handler := &foundrytesting.MockHandler{CostUSD: m.Cost}
		if m.Output != nil {
			outputBytes, err := json.Marshal(m.Output)
			if err == nil {
				handler.Output = outputBytes
			}
		}
		runner.Mocks().Register(name, handler)
	}

	// Add assertions
	for _, a := range req.Assertions {
		runner.AddAssertion(foundrytesting.Assertion{
			StepID:   a.StepID,
			Field:    a.Field,
			Operator: a.Operator,
			Expected: a.Expected,
		})
	}

	// Write YAML to temp file and run
	tmpFile, err := writeTempYAML(req.WorkflowYAML)
	if err != nil {
		s.writeInternalError(w, r, "failed to create temp file", err)
		return
	}
	defer removeTempFile(tmpFile)

	result, err := runner.RunFile(tmpFile)
	if err != nil {
		s.writeInternalError(w, r, "test run failed", err)
		return
	}

	writeJSON(w, http.StatusOK, result)
}

// lintTestsAPI handles POST /api/v1/testing/lint
func (s *RESTServer) lintTestsAPI(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxBodySize)

	var req struct {
		WorkflowYAML string `json:"workflow_yaml"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, r, http.StatusBadRequest, "invalid request body")
		return
	}

	if req.WorkflowYAML == "" {
		writeError(w, r, http.StatusBadRequest, "workflow_yaml is required")
		return
	}

	tmpFile, err := writeTempYAML(req.WorkflowYAML)
	if err != nil {
		s.writeInternalError(w, r, "failed to create temp file", err)
		return
	}
	defer removeTempFile(tmpFile)

	result := foundrytesting.LintFile(tmpFile)
	writeJSON(w, http.StatusOK, result)
}

// runSuiteAPI handles POST /api/v1/testing/suite
func (s *RESTServer) runSuiteAPI(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxBodySize)

	var req struct {
		ConfigYAML string `json:"config_yaml"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, r, http.StatusBadRequest, "invalid request body")
		return
	}

	if req.ConfigYAML == "" {
		writeError(w, r, http.StatusBadRequest, "config_yaml is required")
		return
	}

	tmpFile, err := writeTempYAML(req.ConfigYAML)
	if err != nil {
		s.writeInternalError(w, r, "failed to create temp file", err)
		return
	}
	defer removeTempFile(tmpFile)

	suiteResult, err := foundrytesting.RunTestSuite(tmpFile, slog.Default())
	if err != nil {
		s.writeInternalError(w, r, "test suite failed", err)
		return
	}

	// Store as latest report
	suites := []*foundrytesting.SuiteResult{suiteResult}
	report := foundrytesting.FormatCIReport(suites)
	latestReportMu.Lock()
	latestReport = report
	latestReportMu.Unlock()

	writeJSON(w, http.StatusOK, suiteResult)
}

// getTestReport handles GET /api/v1/testing/report
func (s *RESTServer) getTestReport(w http.ResponseWriter, r *http.Request) {
	latestReportMu.RLock()
	report := latestReport
	latestReportMu.RUnlock()

	if report == nil {
		writeError(w, r, http.StatusNotFound, "no test report available")
		return
	}

	writeJSON(w, http.StatusOK, report)
}

// Request types for testing endpoints.
type mockHandlerRequest struct {
	Output interface{} `json:"output,omitempty"`
	Cost   float64     `json:"cost,omitempty"`
}

type assertionRequest struct {
	StepID   string      `json:"step_id,omitempty"`
	Field    string      `json:"field"`
	Operator string      `json:"operator"`
	Expected interface{} `json:"expected,omitempty"`
}

// writeTempYAML writes YAML content to a temporary file and returns the path.
func writeTempYAML(content string) (string, error) {
	f, err := os.CreateTemp("", "foundry-test-*.yaml")
	if err != nil {
		return "", err
	}
	if _, err := f.WriteString(content); err != nil {
		f.Close()
		os.Remove(f.Name())
		return "", err
	}
	f.Close()
	return f.Name(), nil
}

func removeTempFile(path string) {
	os.Remove(path)
}
