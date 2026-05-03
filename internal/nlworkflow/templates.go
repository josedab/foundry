package nlworkflow

import (
	"fmt"
	"strings"
)

// Template represents a pre-built workflow template.
type Template struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Category    string `json:"category"`
	YAML        string `json:"yaml"`
}

// ListTemplates returns available workflow templates.
func ListTemplates() []Template {
	return []Template{
		{
			Name:        "classify-and-route",
			Description: "Classify input and route to appropriate handler",
			Category:    "AI",
			YAML: `name: classify-and-route
version: "1.0"
description: Classify input text and route to handler
steps:
  - id: classify
    type: inference
    handler: openai.chat
    config:
      model: gpt-4o-mini
      prompt: "Classify the following input into categories"
  - id: route
    type: cpu
    handler: util.condition
    dependencies: [classify]
    config:
      field: category
      operator: equals
`,
		},
		{
			Name:        "summarize-and-notify",
			Description: "Summarize content with an LLM and send notification",
			Category:    "AI + Notification",
			YAML: `name: summarize-and-notify
version: "1.0"
description: Summarize content and send notification
steps:
  - id: summarize
    type: inference
    handler: openai.chat
    config:
      model: gpt-4o
      prompt: "Summarize the following content concisely"
  - id: notify
    type: io
    handler: notify.slack
    dependencies: [summarize]
    config:
      webhook_url: ""
`,
		},
		{
			Name:        "fetch-analyze-store",
			Description: "Fetch data from API, analyze with LLM, store results",
			Category:    "ETL + AI",
			YAML: `name: fetch-analyze-store
version: "1.0"
description: Fetch, analyze, and store data
steps:
  - id: fetch
    type: io
    handler: http.get
    config:
      url: ""
  - id: analyze
    type: inference
    handler: openai.chat
    dependencies: [fetch]
    config:
      model: gpt-4o
      prompt: "Analyze the following data"
  - id: store
    type: io
    handler: storage.s3.write
    dependencies: [analyze]
    config:
      bucket: ""
      key: ""
`,
		},
		{
			Name:        "review-pipeline",
			Description: "AI analysis with human review gate",
			Category:    "AI + Human-in-the-loop",
			YAML: `name: review-pipeline
version: "1.0"
description: AI analysis followed by human review
steps:
  - id: analyze
    type: inference
    handler: openai.chat
    config:
      model: gpt-4o
      prompt: "Analyze and provide recommendations"
  - id: review
    type: human_approval
    handler: approval.gate
    dependencies: [analyze]
    config:
      prompt: "Review the AI analysis before proceeding"
  - id: execute
    type: io
    handler: http.post
    dependencies: [review]
`,
		},
	}
}

// GetTemplate returns a template by name.
func GetTemplate(name string) (*Template, error) {
	for _, t := range ListTemplates() {
		if t.Name == name {
			return &t, nil
		}
	}
	return nil, fmt.Errorf("template %q not found", name)
}

// SuggestHandlers returns handler suggestions based on a description.
func SuggestHandlers(description string) []string {
	lower := strings.ToLower(description)
	var suggestions []string

	handlerKeywords := map[string][]string{
		"openai.chat":      {"gpt", "openai", "classify", "summarize", "generate text"},
		"anthropic.chat":   {"claude", "anthropic"},
		"google.chat":      {"gemini", "google ai"},
		"ollama.chat":      {"ollama", "local model", "llama"},
		"http.get":         {"fetch", "download", "get request"},
		"http.post":        {"post", "submit", "send request"},
		"http.webhook":     {"webhook", "callback"},
		"notify.slack":     {"slack", "slack notification"},
		"notify.email":     {"email", "mail", "send email"},
		"data.transform":   {"transform", "map", "convert"},
		"data.filter":      {"filter", "exclude", "include only"},
		"data.template":    {"template", "format", "render"},
		"sql.query":        {"query", "database", "sql", "select"},
		"cache.redis.get":  {"cache", "redis", "lookup"},
		"storage.s3.read":  {"s3", "read file", "download from s3"},
		"storage.s3.write": {"s3", "upload", "write to s3", "store file"},
		"util.shell":       {"shell", "command", "script", "bash"},
		"util.condition":   {"condition", "if", "branch", "check"},
		"util.delay":       {"wait", "delay", "pause"},
	}

	for handler, keywords := range handlerKeywords {
		for _, kw := range keywords {
			if strings.Contains(lower, kw) {
				suggestions = append(suggestions, handler)
				break
			}
		}
	}

	if len(suggestions) == 0 {
		suggestions = []string{"openai.chat", "data.transform"}
	}

	return suggestions
}

// FormatBuildResult formats a BuildResult for terminal output.
func FormatBuildResult(result *BuildResult) string {
	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("Generated workflow (%d steps):\n", result.StepCount))
	if len(result.Warnings) > 0 {
		for _, w := range result.Warnings {
			sb.WriteString(fmt.Sprintf("  ⚠ %s\n", w))
		}
	}
	sb.WriteString("\n")
	sb.WriteString(result.WorkflowYAML)
	return sb.String()
}
