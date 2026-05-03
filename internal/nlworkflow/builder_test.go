package nlworkflow

import (
	"context"
	"strings"
	"testing"
)

func TestSimpleDescription(t *testing.T) {
	b := NewBuilder()
	result, err := b.Build(context.Background(), "classify customer emails using GPT then send a notification")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.StepCount < 2 {
		t.Fatalf("expected at least 2 steps, got %d", result.StepCount)
	}
	if !strings.Contains(result.WorkflowYAML, "inference") {
		t.Fatal("expected inference step type")
	}
}

func TestSingleStepFallback(t *testing.T) {
	b := NewBuilder()
	result, err := b.Build(context.Background(), "summarize text")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.StepCount != 1 {
		t.Fatalf("expected 1 step, got %d", result.StepCount)
	}
	if !strings.Contains(result.WorkflowYAML, "inference") {
		t.Fatal("expected inference type for summarize")
	}
}

func TestBudgetExtraction(t *testing.T) {
	b := NewBuilder()
	result, err := b.Build(context.Background(), "analyze data with a $5.00 budget")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !strings.Contains(result.WorkflowYAML, "cost_budget: 5") {
		t.Fatal("expected budget in output")
	}
}

func TestIOStepDetection(t *testing.T) {
	b := NewBuilder()
	result, err := b.Build(context.Background(), "fetch data from API then send email notification")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !strings.Contains(result.WorkflowYAML, "io") {
		t.Fatal("expected io step type")
	}
}

func TestHumanApprovalDetection(t *testing.T) {
	b := NewBuilder()
	result, err := b.Build(context.Background(), "generate report then get human approval")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !strings.Contains(result.WorkflowYAML, "human_approval") {
		t.Fatal("expected human_approval step type")
	}
}

func TestEmptyDescription(t *testing.T) {
	b := NewBuilder()
	_, err := b.Build(context.Background(), "")
	if err == nil {
		t.Fatal("expected error for empty description")
	}
}

func TestWorkflowNameExtraction(t *testing.T) {
	tests := []struct {
		desc string
		want string
	}{
		{"workflow for email classification", "email-classification"},
		{"build a data pipeline", "data-pipeline"},
	}
	for _, tc := range tests {
		name := extractWorkflowName(tc.desc)
		if name != tc.want {
			t.Errorf("extractWorkflowName(%q) = %q, want %q", tc.desc, name, tc.want)
		}
	}
}

func TestModelConfigExtraction(t *testing.T) {
	config := extractConfig("classify emails using gpt-4o")
	model, ok := config["model"]
	if !ok || model != "gpt-4o" {
		t.Fatalf("expected model gpt-4o, got %v", config)
	}
}

func TestWithLLMFallback(t *testing.T) {
	b := NewBuilder().WithLLM(func(ctx context.Context, prompt string) (string, error) {
		return "invalid yaml: [[[", nil // Force fallback
	})

	// Long description triggers LLM path, which fails, falls back to patterns
	longDesc := strings.Repeat("analyze and summarize data ", 3)
	result, err := b.Build(context.Background(), longDesc)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.StepCount == 0 {
		t.Fatal("expected at least one step from fallback")
	}
}

// --- Template Tests ---

func TestListTemplates(t *testing.T) {
	templates := ListTemplates()
	if len(templates) == 0 {
		t.Fatal("expected templates")
	}
	for _, tmpl := range templates {
		if tmpl.Name == "" || tmpl.YAML == "" {
			t.Errorf("template has empty name or YAML: %s", tmpl.Name)
		}
	}
}

func TestGetTemplate_Found(t *testing.T) {
	tmpl, err := GetTemplate("classify-and-route")
	if err != nil {
		t.Fatal(err)
	}
	if tmpl.Name != "classify-and-route" {
		t.Errorf("expected classify-and-route, got %s", tmpl.Name)
	}
	if tmpl.Category == "" {
		t.Error("expected non-empty category")
	}
}

func TestGetTemplate_NotFound(t *testing.T) {
	_, err := GetTemplate("nonexistent-template")
	if err == nil {
		t.Error("expected error for nonexistent template")
	}
}

func TestGetTemplate_AllTemplates(t *testing.T) {
	names := []string{"classify-and-route", "summarize-and-notify", "fetch-analyze-store", "review-pipeline"}
	for _, name := range names {
		tmpl, err := GetTemplate(name)
		if err != nil {
			t.Errorf("template %s not found: %v", name, err)
			continue
		}
		if !strings.Contains(tmpl.YAML, "steps:") {
			t.Errorf("template %s YAML missing steps", name)
		}
	}
}

// --- SuggestHandlers Tests ---

func TestSuggestHandlers_GPT(t *testing.T) {
	suggestions := SuggestHandlers("classify emails using GPT")
	found := false
	for _, s := range suggestions {
		if s == "openai.chat" {
			found = true
			break
		}
	}
	if !found {
		t.Error("expected openai.chat suggestion for GPT description")
	}
}

func TestSuggestHandlers_Slack(t *testing.T) {
	suggestions := SuggestHandlers("send slack notification")
	found := false
	for _, s := range suggestions {
		if s == "notify.slack" {
			found = true
			break
		}
	}
	if !found {
		t.Error("expected notify.slack suggestion")
	}
}

func TestSuggestHandlers_Shell(t *testing.T) {
	suggestions := SuggestHandlers("run shell command")
	found := false
	for _, s := range suggestions {
		if s == "util.shell" {
			found = true
			break
		}
	}
	if !found {
		t.Error("expected util.shell suggestion")
	}
}

func TestSuggestHandlers_Default(t *testing.T) {
	suggestions := SuggestHandlers("do something vague")
	if len(suggestions) == 0 {
		t.Error("expected default suggestions")
	}
}

func TestSuggestHandlers_Multiple(t *testing.T) {
	suggestions := SuggestHandlers("fetch data from API and store in s3")
	if len(suggestions) < 2 {
		t.Errorf("expected multiple suggestions, got %d", len(suggestions))
	}
}

// --- FormatBuildResult ---

func TestFormatBuildResult(t *testing.T) {
	result := &BuildResult{
		WorkflowYAML: "name: test\nsteps: []",
		StepCount:    2,
		Warnings:     []string{"warning1"},
		Description:  "test workflow",
	}
	formatted := FormatBuildResult(result)
	if !strings.Contains(formatted, "2 steps") {
		t.Error("expected step count in output")
	}
	if !strings.Contains(formatted, "warning1") {
		t.Error("expected warning in output")
	}
	if !strings.Contains(formatted, "name: test") {
		t.Error("expected YAML in output")
	}
}

func TestFormatBuildResult_NoWarnings(t *testing.T) {
	result := &BuildResult{
		WorkflowYAML: "name: test",
		StepCount:    1,
	}
	formatted := FormatBuildResult(result)
	if !strings.Contains(formatted, "1 steps") {
		t.Error("expected step count")
	}
}

// --- Additional Builder Tests ---

func TestSanitizeDescription(t *testing.T) {
	// Control characters should be stripped
	result := sanitizeDescription("hello\x00world\x01test")
	if strings.ContainsAny(result, "\x00\x01") {
		t.Error("expected control characters to be stripped")
	}
}

func TestSanitizeDescription_TruncatesLong(t *testing.T) {
	longDesc := strings.Repeat("a", 6000)
	result := sanitizeDescription(longDesc)
	if len(result) > 5000 {
		t.Errorf("expected truncation to 5000, got %d", len(result))
	}
}

func TestSanitizeDescription_Short(t *testing.T) {
	result := sanitizeDescription("short text")
	if result != "short text" {
		t.Errorf("expected unchanged short text, got %q", result)
	}
}

func TestExtractBudget(t *testing.T) {
	tests := []struct {
		desc   string
		budget float64
	}{
		{"analyze data with a $5.00 budget", 5.0},
		{"no budget here", 0},
		{"budget of $10.50 per run", 10.5},
	}
	for _, tt := range tests {
		got := extractBudget(tt.desc)
		if got != tt.budget {
			t.Errorf("extractBudget(%q) = %v, want %v", tt.desc, got, tt.budget)
		}
	}
}

func TestInferStepType(t *testing.T) {
	tests := []struct {
		text     string
		expected string
	}{
		{"classify emails using GPT", "inference"},
		{"fetch data from API", "io"},
		{"process and compute results", "cpu"},
		{"get human approval for review", "human_approval"},
	}
	for _, tt := range tests {
		got := inferStepType(tt.text)
		if got != tt.expected {
			t.Errorf("inferStepType(%q) = %q, want %q", tt.text, got, tt.expected)
		}
	}
}

func TestIsComplexDescription(t *testing.T) {
	simple := "classify emails"
	if isComplexDescription(simple) {
		t.Error("expected simple description to not be complex")
	}
	complex := strings.Repeat("word ", 35)
	if !isComplexDescription(complex) {
		t.Error("expected long description to be complex")
	}
}

func TestBuildWithLLM_ContextCancel(t *testing.T) {
	b := NewBuilder().WithLLM(func(ctx context.Context, prompt string) (string, error) {
		return "", ctx.Err()
	})

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	longDesc := strings.Repeat("analyze data with AI ", 5)
	result, err := b.Build(ctx, longDesc)
	// Should fallback to pattern-based
	if err != nil {
		t.Fatalf("expected fallback, got error: %v", err)
	}
	if result.StepCount == 0 {
		t.Error("expected at least 1 step from fallback")
	}
}

func TestBuild_CPUStep(t *testing.T) {
	b := NewBuilder()
	result, err := b.Build(context.Background(), "compute statistics and process data")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(result.WorkflowYAML, "cpu") {
		t.Error("expected cpu step type")
	}
}
