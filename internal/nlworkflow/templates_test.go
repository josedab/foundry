package nlworkflow

import (
	"strings"
	"testing"
)

func TestListTemplates_All(t *testing.T) {
	templates := ListTemplates()
	if len(templates) != 4 {
		t.Fatalf("expected 4 templates, got %d", len(templates))
	}

	names := make(map[string]bool)
	for _, tmpl := range templates {
		if tmpl.Name == "" {
			t.Error("template name should not be empty")
		}
		if tmpl.Description == "" {
			t.Error("template description should not be empty")
		}
		if tmpl.Category == "" {
			t.Error("template category should not be empty")
		}
		if tmpl.YAML == "" {
			t.Error("template YAML should not be empty")
		}
		names[tmpl.Name] = true
	}

	expectedNames := []string{"classify-and-route", "summarize-and-notify", "fetch-analyze-store", "review-pipeline"}
	for _, name := range expectedNames {
		if !names[name] {
			t.Errorf("expected template %q not found", name)
		}
	}
}

func TestGetTemplate_Valid(t *testing.T) {
	tmpl, err := GetTemplate("classify-and-route")
	if err != nil {
		t.Fatalf("GetTemplate: %v", err)
	}
	if tmpl.Name != "classify-and-route" {
		t.Errorf("expected classify-and-route, got %s", tmpl.Name)
	}
	if !strings.Contains(tmpl.YAML, "classify") {
		t.Error("expected YAML to contain 'classify'")
	}
}

func TestGetTemplate_AllTemplates_Templates(t *testing.T) {
	for _, name := range []string{"classify-and-route", "summarize-and-notify", "fetch-analyze-store", "review-pipeline"} {
		tmpl, err := GetTemplate(name)
		if err != nil {
			t.Fatalf("GetTemplate(%s): %v", name, err)
		}
		if tmpl == nil {
			t.Fatalf("GetTemplate(%s) returned nil", name)
		}
	}
}

func TestGetTemplate_NotFound_Templates(t *testing.T) {
	_, err := GetTemplate("nonexistent-template")
	if err == nil {
		t.Error("expected error for nonexistent template")
	}
	if !strings.Contains(err.Error(), "not found") {
		t.Errorf("expected 'not found' in error, got: %v", err)
	}
}

func TestGetTemplate_EmptyName(t *testing.T) {
	_, err := GetTemplate("")
	if err == nil {
		t.Error("expected error for empty template name")
	}
}

func TestSuggestHandlers_GPT_Templates(t *testing.T) {
	suggestions := SuggestHandlers("use GPT to classify emails")
	found := false
	for _, s := range suggestions {
		if s == "openai.chat" {
			found = true
			break
		}
	}
	if !found {
		t.Errorf("expected openai.chat in suggestions, got %v", suggestions)
	}
}

func TestSuggestHandlers_Slack_Templates(t *testing.T) {
	suggestions := SuggestHandlers("send a slack notification")
	found := false
	for _, s := range suggestions {
		if s == "notify.slack" {
			found = true
			break
		}
	}
	if !found {
		t.Errorf("expected notify.slack in suggestions, got %v", suggestions)
	}
}

func TestSuggestHandlers_MultipleKeywords(t *testing.T) {
	suggestions := SuggestHandlers("fetch data from API and send email notification")
	if len(suggestions) < 2 {
		t.Fatalf("expected at least 2 suggestions, got %d", len(suggestions))
	}
}

func TestSuggestHandlers_EmptyDescription(t *testing.T) {
	suggestions := SuggestHandlers("")
	if len(suggestions) == 0 {
		t.Fatal("expected default suggestions for empty description")
	}
	// Should return defaults
	foundDefault := false
	for _, s := range suggestions {
		if s == "openai.chat" || s == "data.transform" {
			foundDefault = true
			break
		}
	}
	if !foundDefault {
		t.Errorf("expected default suggestions, got %v", suggestions)
	}
}

func TestSuggestHandlers_NoMatch(t *testing.T) {
	suggestions := SuggestHandlers("xyzzy frobozz plugh")
	if len(suggestions) == 0 {
		t.Fatal("expected fallback suggestions")
	}
	// Should return defaults
	foundDefault := false
	for _, s := range suggestions {
		if s == "openai.chat" || s == "data.transform" {
			foundDefault = true
			break
		}
	}
	if !foundDefault {
		t.Errorf("expected default suggestions for no match, got %v", suggestions)
	}
}

func TestSuggestHandlers_CaseInsensitive(t *testing.T) {
	suggestions := SuggestHandlers("USE GPT TO CLASSIFY")
	found := false
	for _, s := range suggestions {
		if s == "openai.chat" {
			found = true
			break
		}
	}
	if !found {
		t.Errorf("expected case-insensitive match for openai.chat, got %v", suggestions)
	}
}

func TestSuggestHandlers_SpecialChars(t *testing.T) {
	suggestions := SuggestHandlers("use gpt (version 4) to classify <emails>")
	if len(suggestions) == 0 {
		t.Fatal("expected suggestions even with special chars")
	}
}

func TestSuggestHandlers_VeryLongInput(t *testing.T) {
	longDesc := strings.Repeat("classify emails using gpt ", 100)
	suggestions := SuggestHandlers(longDesc)
	if len(suggestions) == 0 {
		t.Fatal("expected suggestions for long input")
	}
}

func TestFormatBuildResult_WithWarnings(t *testing.T) {
	result := &BuildResult{
		StepCount:    3,
		WorkflowYAML: "name: test\nsteps: []",
		Warnings:     []string{"warning 1", "warning 2"},
	}
	formatted := FormatBuildResult(result)
	if !strings.Contains(formatted, "3 steps") {
		t.Error("expected step count in output")
	}
	if !strings.Contains(formatted, "⚠ warning 1") {
		t.Error("expected warning 1")
	}
	if !strings.Contains(formatted, "⚠ warning 2") {
		t.Error("expected warning 2")
	}
	if !strings.Contains(formatted, "name: test") {
		t.Error("expected YAML in output")
	}
}

func TestFormatBuildResult_NoWarnings_Templates(t *testing.T) {
	result := &BuildResult{
		StepCount:    1,
		WorkflowYAML: "name: simple",
	}
	formatted := FormatBuildResult(result)
	if strings.Contains(formatted, "⚠") {
		t.Error("expected no warning symbols")
	}
	if !strings.Contains(formatted, "1 steps") {
		t.Error("expected step count")
	}
}

func TestFormatBuildResult_ZeroSteps(t *testing.T) {
	result := &BuildResult{
		StepCount:    0,
		WorkflowYAML: "",
	}
	formatted := FormatBuildResult(result)
	if !strings.Contains(formatted, "0 steps") {
		t.Error("expected 0 steps in output")
	}
}

func TestSuggestHandlers_AllHandlerTypes(t *testing.T) {
	tests := []struct {
		desc    string
		handler string
	}{
		{"use claude from anthropic", "anthropic.chat"},
		{"use gemini from google ai", "google.chat"},
		{"run local model with ollama", "ollama.chat"},
		{"download file with get request", "http.get"},
		{"submit form with post", "http.post"},
		{"receive webhook callback", "http.webhook"},
		{"send email notification", "notify.email"},
		{"transform data", "data.transform"},
		{"filter items", "data.filter"},
		{"render template", "data.template"},
		{"query database with sql", "sql.query"},
		{"lookup in redis cache", "cache.redis.get"},
		{"read file from s3", "storage.s3.read"},
		{"upload to s3 store file", "storage.s3.write"},
		{"run shell command", "util.shell"},
		{"check condition if branch", "util.condition"},
		{"wait for delay", "util.delay"},
	}
	for _, tt := range tests {
		t.Run(tt.handler, func(t *testing.T) {
			suggestions := SuggestHandlers(tt.desc)
			found := false
			for _, s := range suggestions {
				if s == tt.handler {
					found = true
					break
				}
			}
			if !found {
				t.Errorf("expected %s in suggestions for %q, got %v", tt.handler, tt.desc, suggestions)
			}
		})
	}
}
