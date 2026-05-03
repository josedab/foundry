package migrate

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestConvertFile(t *testing.T) {
	dir := t.TempDir()
	goFile := filepath.Join(dir, "workflow.go")
	source := `package workflows

import (
	"go.temporal.io/sdk/workflow"
)

func MyWorkflow(ctx workflow.Context) error {
	workflow.ExecuteActivity(ctx, DoStuff).Get(ctx, nil)
	return nil
}
`
	if err := os.WriteFile(goFile, []byte(source), 0o644); err != nil {
		t.Fatal(err)
	}

	c := NewTemporalConverter()
	result, err := c.ConvertFile(goFile)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Workflows) != 1 {
		t.Errorf("expected 1 workflow, got %d", len(result.Workflows))
	}
}

func TestConvertFile_NotFound(t *testing.T) {
	c := NewTemporalConverter()
	_, err := c.ConvertFile("/nonexistent/path.go")
	if err == nil {
		t.Error("expected error for nonexistent file")
	}
}

func TestConvertDirectory(t *testing.T) {
	dir := t.TempDir()

	// Temporal workflow file
	wfFile := filepath.Join(dir, "order.go")
	source := `package workflows

import (
	"go.temporal.io/sdk/workflow"
)

func OrderFlow(ctx workflow.Context) error {
	workflow.ExecuteActivity(ctx, Validate).Get(ctx, nil)
	return nil
}
`
	_ = os.WriteFile(wfFile, []byte(source), 0o644)

	// Non-temporal file (should be skipped)
	plainFile := filepath.Join(dir, "util.go")
	_ = os.WriteFile(plainFile, []byte(`package workflows

func helper() {}
`), 0o644)

	// Non-Go file (should be skipped)
	_ = os.WriteFile(filepath.Join(dir, "readme.md"), []byte("# readme"), 0o644)

	c := NewTemporalConverter()
	result, err := c.ConvertDirectory(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Workflows) != 1 {
		t.Errorf("expected 1 workflow, got %d", len(result.Workflows))
	}
}

func TestConvertDirectory_EmptyDir(t *testing.T) {
	dir := t.TempDir()
	c := NewTemporalConverter()
	result, err := c.ConvertDirectory(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Workflows) != 0 {
		t.Errorf("expected 0 workflows, got %d", len(result.Workflows))
	}
}

func TestConvert_NoActivities(t *testing.T) {
	source := `package workflows

import (
	"go.temporal.io/sdk/workflow"
)

func EmptyWorkflow(ctx workflow.Context) error {
	return nil
}
`
	c := NewTemporalConverter()
	result, err := c.Convert(source, "empty.go")
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Workflows) != 1 {
		t.Fatalf("expected 1 workflow, got %d", len(result.Workflows))
	}
	// Should have placeholder step
	if !strings.Contains(result.Workflows[0].YAML, "placeholder") {
		t.Error("expected placeholder step for workflow with no activities")
	}
}

func TestConvert_MalformedGoCode(t *testing.T) {
	c := NewTemporalConverter()
	_, err := c.Convert("this is not valid go code {{{", "bad.go")
	if err == nil {
		t.Error("expected error for malformed Go code")
	}
}

func TestConvert_ChildWorkflow(t *testing.T) {
	source := `package workflows

import (
	"go.temporal.io/sdk/workflow"
)

func ParentWorkflow(ctx workflow.Context) error {
	workflow.ExecuteChildWorkflow(ctx, ChildWorkflow).Get(ctx, nil)
	return nil
}
`
	c := NewTemporalConverter()
	result, err := c.Convert(source, "parent.go")
	if err != nil {
		t.Fatal(err)
	}
	if c.stats.ChildWorkflows == 0 {
		t.Error("expected child workflow to be detected")
	}
	if len(result.Workflows) != 1 {
		t.Errorf("expected 1 workflow, got %d", len(result.Workflows))
	}
}

func TestConvert_WithTimer(t *testing.T) {
	source := `package workflows

import (
	"go.temporal.io/sdk/workflow"
)

func TimerWorkflow(ctx workflow.Context) error {
	workflow.Sleep(ctx, 5)
	return nil
}
`
	c := NewTemporalConverter()
	_, err := c.Convert(source, "timer.go")
	if err != nil {
		t.Fatal(err)
	}
}

func TestExtractRetryPolicy(t *testing.T) {
	c := NewTemporalConverter()

	body := `RetryPolicy: &temporal.RetryPolicy{
		MaximumAttempts: 5,
	}`
	retry := c.extractRetryPolicy(body, "activity")
	if retry == nil {
		t.Fatal("expected retry policy")
	}
	if retry.maxAttempts != 5 {
		t.Errorf("expected 5 max attempts, got %d", retry.maxAttempts)
	}
}

func TestExtractRetryPolicy_WithInterval(t *testing.T) {
	c := NewTemporalConverter()

	body := `InitialInterval: 2 * time.Second`
	retry := c.extractRetryPolicy(body, "activity")
	if retry == nil {
		t.Fatal("expected retry policy")
	}
}

func TestExtractRetryPolicy_NoMatch(t *testing.T) {
	c := NewTemporalConverter()
	retry := c.extractRetryPolicy("no retry here", "activity")
	if retry != nil {
		t.Error("expected nil for no retry patterns")
	}
}

func TestExtractTimeout(t *testing.T) {
	c := NewTemporalConverter()

	body := `StartToCloseTimeout: 10*time.Second`
	timeout := c.extractTimeout(body)
	if timeout == "" {
		t.Error("expected timeout")
	}
	if timeout != "10s" {
		t.Errorf("expected 10s, got %s", timeout)
	}
}

func TestExtractTimeout_ScheduleToClose(t *testing.T) {
	c := NewTemporalConverter()

	body := `ScheduleToCloseTimeout: 5*time.Minute`
	timeout := c.extractTimeout(body)
	if timeout != "5m" {
		t.Errorf("expected 5m, got %s", timeout)
	}
}

func TestExtractTimeout_NoMatch(t *testing.T) {
	c := NewTemporalConverter()
	timeout := c.extractTimeout("no timeout here")
	if timeout != "" {
		t.Error("expected empty for no timeout")
	}
}

func TestParseGoDuration(t *testing.T) {
	tests := []struct {
		input, want string
	}{
		{"10*time.Second", "10s"},
		{"time.Minute", "m"},
		{"5*time.Minute", "5m"},
		{"time.Hour", "h"},
		{"200*time.Millisecond", "200ms"},
		{"", "30s"},
	}
	for _, tt := range tests {
		got := parseGoDuration(tt.input)
		if got != tt.want {
			t.Errorf("parseGoDuration(%q) = %q, want %q", tt.input, got, tt.want)
		}
	}
}

func TestFormatStats(t *testing.T) {
	stats := ConversionStats{
		FilesProcessed:    3,
		WorkflowsFound:   2,
		ActivitiesFound:  5,
		PatternsConverted: 2,
		PatternsSkipped:   1,
		ChildWorkflows:    1,
	}

	output := stats.FormatStats()
	if !strings.Contains(output, "Files processed:     3") {
		t.Error("expected files processed count")
	}
	if !strings.Contains(output, "Workflows found:     2") {
		t.Error("expected workflows found count")
	}
	if !strings.Contains(output, "Patterns skipped:    1") {
		t.Error("expected patterns skipped")
	}
	if !strings.Contains(output, "Child workflows:     1") {
		t.Error("expected child workflows")
	}
}

func TestFormatStats_Minimal(t *testing.T) {
	stats := ConversionStats{FilesProcessed: 1}
	output := stats.FormatStats()
	if strings.Contains(output, "skipped") {
		t.Error("should not show skipped when 0")
	}
	if strings.Contains(output, "Child") {
		t.Error("should not show child workflows when 0")
	}
}
