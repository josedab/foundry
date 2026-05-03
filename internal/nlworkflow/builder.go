// Package nlworkflow provides a natural language interface for building
// Foundry workflows. It parses plain English descriptions and generates
// declarative capability graphs (YAML workflow definitions).
//
// The builder uses keyword/pattern matching for deterministic extraction
// and an optional LLM backend for complex descriptions.
package nlworkflow

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"unicode"

	"gopkg.in/yaml.v3"
)

// maxDescriptionLength limits input description length to prevent abuse.
const maxDescriptionLength = 5000

// allowedStepTypes are the safe step types that generated workflows may use.
var allowedStepTypes = map[string]bool{
	"inference":      true,
	"io":             true,
	"cpu":            true,
	"human_approval": true,
}

// allowedHandlers are the safe handler names that generated workflows may reference.
var allowedHandlers = map[string]bool{
	"openai.chat":      true,
	"anthropic.chat":   true,
	"http.request":     true,
	"data.transform":   true,
	"approval.gate":    true,
}

// sanitizeDescription strips control characters and limits length.
func sanitizeDescription(desc string) string {
	cleaned := strings.Map(func(r rune) rune {
		if unicode.IsControl(r) && r != '\n' && r != '\t' {
			return -1
		}
		return r
	}, desc)
	cleaned = strings.TrimSpace(cleaned)
	if len(cleaned) > maxDescriptionLength {
		cleaned = cleaned[:maxDescriptionLength]
	}
	return cleaned
}

// validateWorkflowSteps checks that all steps use allowed types and handlers.
func validateWorkflowSteps(wf *workflowDef) error {
	for i, step := range wf.Steps {
		if step.Type != "" && !allowedStepTypes[step.Type] {
			return fmt.Errorf("step %d has disallowed type %q", i, step.Type)
		}
		if step.Handler != "" && !allowedHandlers[step.Handler] {
			return fmt.Errorf("step %d has disallowed handler %q", i, step.Handler)
		}
	}
	return nil
}

// Pre-compiled regex patterns to avoid repeated compilation.
var (
	workflowNamePatterns = []*regexp.Regexp{
		regexp.MustCompile(`(?:workflow|pipeline|process)\s+(?:for|to)\s+(\w[\w\s]{2,30})`),
		regexp.MustCompile(`(?:build|create|make)\s+(?:a\s+)?(\w[\w\s]{2,30})`),
	}
	stepSeparatorPattern = regexp.MustCompile(`(?:,?\s+then\s+|,?\s+and then\s+|,?\s+next\s+|,?\s+after that\s+|\.\s+|\d+\.\s+)`)
	modelPattern         = regexp.MustCompile(`(?:using|with)\s+(gpt-[\w-]+|claude[\w-]*|gemini[\w-]*)`)
	quotePattern         = regexp.MustCompile(`"([^"]+)"`)
	budgetPattern        = regexp.MustCompile(`\$(\d+(?:\.\d+)?)`)
)

// Builder converts natural language descriptions into Foundry workflows.
type Builder struct {
	llmEnabled bool
	llmFunc    func(ctx context.Context, prompt string) (string, error)
}

// NewBuilder creates a new NL workflow builder.
func NewBuilder() *Builder {
	return &Builder{}
}

// WithLLM enables LLM-powered generation for complex descriptions.
func (b *Builder) WithLLM(fn func(ctx context.Context, prompt string) (string, error)) *Builder {
	b.llmFunc = fn
	b.llmEnabled = true
	return b
}

// BuildResult contains the generated workflow and metadata.
type BuildResult struct {
	WorkflowYAML string   `json:"workflow_yaml"`
	StepCount    int      `json:"step_count"`
	Warnings     []string `json:"warnings,omitempty"`
	Description  string   `json:"description"`
}

// workflowDef is the intermediate struct for YAML output.
type workflowDef struct {
	Name        string    `yaml:"name"`
	Version     string    `yaml:"version"`
	Description string    `yaml:"description,omitempty"`
	CostBudget  float64   `yaml:"cost_budget,omitempty"`
	Steps       []stepDef `yaml:"steps"`
}

type stepDef struct {
	ID           string                 `yaml:"id"`
	Type         string                 `yaml:"type"`
	Handler      string                 `yaml:"handler,omitempty"`
	Dependencies []string               `yaml:"dependencies,omitempty"`
	Config       map[string]interface{} `yaml:"config,omitempty"`
	Timeout      string                 `yaml:"timeout,omitempty"`
}

// Build generates a Foundry workflow from a natural language description.
func (b *Builder) Build(ctx context.Context, description string) (*BuildResult, error) {
	if strings.TrimSpace(description) == "" {
		return nil, fmt.Errorf("description is required")
	}

	// If LLM is available and description is complex, use it
	if b.llmEnabled && isComplexDescription(description) {
		return b.buildWithLLM(ctx, description)
	}

	return b.buildWithPatterns(description)
}

// buildWithPatterns uses deterministic keyword/pattern extraction.
func (b *Builder) buildWithPatterns(description string) (*BuildResult, error) {
	lower := strings.ToLower(description)
	name := extractWorkflowName(lower)

	wf := workflowDef{
		Name:        name,
		Version:     "1.0",
		Description: description,
	}

	var warnings []string
	steps := extractSteps(lower)

	if len(steps) == 0 {
		// Fallback: create a single-step workflow
		s := stepDef{
			ID:   "main",
			Type: inferStepType(lower),
		}
		s.Handler = inferHandler(lower, s.Type)
		if s.Handler == "" {
			warnings = append(warnings, "could not determine handler; using default")
		}
		steps = []stepDef{s}
	}

	// Convert to stepDefs with dependency chaining
	for i, s := range steps {
		sd := stepDef{
			ID:      s.ID,
			Type:    s.Type,
			Handler: s.Handler,
			Config:  s.Config,
		}
		if i > 0 {
			sd.Dependencies = []string{steps[i-1].ID}
		}
		wf.Steps = append(wf.Steps, sd)
	}

	// Detect budget
	if budget := extractBudget(lower); budget > 0 {
		wf.CostBudget = budget
	}

	out, err := yaml.Marshal(&wf)
	if err != nil {
		return nil, fmt.Errorf("marshaling workflow: %w", err)
	}

	return &BuildResult{
		WorkflowYAML: string(out),
		StepCount:    len(wf.Steps),
		Warnings:     warnings,
		Description:  description,
	}, nil
}

// extractWorkflowName derives a name from the description.
func extractWorkflowName(desc string) string {
	for _, re := range workflowNamePatterns {
		if m := re.FindStringSubmatch(desc); len(m) > 1 {
			name := strings.TrimSpace(m[1])
			name = strings.ReplaceAll(name, " ", "-")
			if len(name) > 30 {
				name = name[:30]
			}
			return name
		}
	}

	// Fallback: use first few words
	words := strings.Fields(desc)
	if len(words) > 4 {
		words = words[:4]
	}
	return strings.Join(words, "-")
}

// extractSteps identifies discrete steps from the description.
func extractSteps(desc string) []stepDef {
	var steps []stepDef

	// Pattern: "then" / "and then" / "next" / "after that" / numbered steps
	parts := stepSeparatorPattern.Split(desc, -1)

	for i, part := range parts {
		part = strings.TrimSpace(part)
		if len(part) < 3 {
			continue
		}

		stepType := inferStepType(part)
		handler := inferHandler(part, stepType)

		s := stepDef{
			ID:      fmt.Sprintf("step_%d", i+1),
			Type:    stepType,
			Handler: handler,
		}

		// Extract config hints
		config := extractConfig(part)
		if len(config) > 0 {
			s.Config = config
		}

		steps = append(steps, s)
	}

	return steps
}

// inferStepType determines the step type from keywords.
func inferStepType(text string) string {
	llmKeywords := []string{"classify", "summarize", "generate", "translate", "analyze",
		"gpt", "claude", "llm", "ai", "model", "prompt", "chat", "embed"}
	for _, kw := range llmKeywords {
		if strings.Contains(text, kw) {
			return "inference"
		}
	}

	ioKeywords := []string{"fetch", "download", "upload", "send", "email",
		"api", "http", "webhook", "notify", "request", "call"}
	for _, kw := range ioKeywords {
		if strings.Contains(text, kw) {
			return "io"
		}
	}

	approvalKeywords := []string{"approve", "review", "human", "manual", "confirm"}
	for _, kw := range approvalKeywords {
		if strings.Contains(text, kw) {
			return "human_approval"
		}
	}

	return "cpu"
}

// inferHandler maps keywords to known handlers.
func inferHandler(text, stepType string) string {
	switch stepType {
	case "inference":
		if strings.Contains(text, "gpt") || strings.Contains(text, "openai") {
			return "openai.chat"
		}
		if strings.Contains(text, "claude") || strings.Contains(text, "anthropic") {
			return "anthropic.chat"
		}
		if strings.Contains(text, "gemini") || strings.Contains(text, "google") {
			return "google.chat"
		}
		return "openai.chat" // default LLM
	case "io":
		if strings.Contains(text, "email") {
			return "notify.email"
		}
		if strings.Contains(text, "slack") {
			return "notify.slack"
		}
		if strings.Contains(text, "webhook") {
			return "http.webhook"
		}
		return "http.request"
	case "human_approval":
		return "approval.gate"
	default:
		return "data.transform"
	}
}

// extractConfig pulls configuration hints from text.
func extractConfig(text string) map[string]interface{} {
	config := make(map[string]interface{})

	// Model references
	if m := modelPattern.FindStringSubmatch(text); len(m) > 1 {
		config["model"] = m[1]
	}

	// Extract quoted strings as prompts
	if m := quotePattern.FindStringSubmatch(text); len(m) > 1 {
		config["prompt"] = m[1]
	}

	return config
}

// extractBudget looks for cost/budget mentions.
func extractBudget(text string) float64 {
	if m := budgetPattern.FindStringSubmatch(text); len(m) > 1 {
		var v float64
		fmt.Sscanf(m[1], "%f", &v)
		return v
	}
	return 0
}

func isComplexDescription(desc string) bool {
	return len(strings.Fields(desc)) > 30
}

// buildWithLLM uses an LLM to generate the workflow from description.
func (b *Builder) buildWithLLM(ctx context.Context, description string) (*BuildResult, error) {
	description = sanitizeDescription(description)
	if description == "" {
		return nil, fmt.Errorf("description is empty after sanitization")
	}

	systemPrompt := `You are a Foundry workflow generator. Given a natural language description,
generate a valid Foundry workflow YAML. Use these step types: inference, io, cpu, human_approval.
Common handlers: openai.chat, anthropic.chat, http.request, data.transform, approval.gate.
Output ONLY valid YAML, no explanation.`

	prompt := fmt.Sprintf("%s\n\nDescription: %s", systemPrompt, description)
	yamlOutput, err := b.llmFunc(ctx, prompt)
	if err != nil {
		// Fallback to pattern matching
		return b.buildWithPatterns(description)
	}

	// Validate the generated YAML
	var wf workflowDef
	if err := yaml.Unmarshal([]byte(yamlOutput), &wf); err != nil {
		return b.buildWithPatterns(description)
	}

	// Validate step types and handlers against allowlists
	if err := validateWorkflowSteps(&wf); err != nil {
		return b.buildWithPatterns(description)
	}

	return &BuildResult{
		WorkflowYAML: yamlOutput,
		StepCount:    len(wf.Steps),
		Description:  description,
	}, nil
}
