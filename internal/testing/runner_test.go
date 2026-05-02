package testing

import (
	"log/slog"
	"os"
	"testing"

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
