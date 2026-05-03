// Package guardrails provides pre/post-execution safety hooks for PII detection,
// content filtering, prompt injection detection, and output validation.
package guardrails

import (
	"context"
	"fmt"
	"log/slog"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
)

// Phase indicates when a guardrail runs relative to step execution.
type Phase string

const (
	PhasePre  Phase = "pre"
	PhasePost Phase = "post"
)

// Severity defines the action taken on guardrail violation.
type Severity string

const (
	SeverityWarn  Severity = "warn"
	SeverityBlock Severity = "block"
)

// CheckResult represents the outcome of a guardrail check.
type CheckResult struct {
	Passed   bool     `json:"passed"`
	Messages []string `json:"messages,omitempty"`
}

// Guardrail defines the interface for all guardrail implementations.
type Guardrail interface {
	// Name returns the guardrail type name.
	Name() string
	// Check evaluates the data against the guardrail rules.
	Check(ctx context.Context, data []byte, config map[string]interface{}) (*CheckResult, error)
}

// Violation records a guardrail violation for audit logging.
type Violation struct {
	ID            string    `json:"id"`
	ExecutionID   string    `json:"execution_id"`
	StepID        string    `json:"step_id"`
	GuardrailType string    `json:"guardrail_type"`
	Severity      Severity  `json:"severity"`
	Message       string    `json:"message"`
	Phase         Phase     `json:"phase"`
	CreatedAt     time.Time `json:"created_at"`
}

// Engine runs guardrail checks and manages violations.
type Engine struct {
	mu         sync.RWMutex
	guardrails map[string]Guardrail
	violations []Violation
	logger     *slog.Logger
}

// maxViolationEntries caps the in-memory violation log to prevent unbounded growth.
const maxViolationEntries = 10000

// NewEngine creates a guardrail engine with built-in guardrails registered.
func NewEngine(logger *slog.Logger) *Engine {
	e := &Engine{
		guardrails: make(map[string]Guardrail),
		logger:     logger,
	}
	// Register built-in guardrails
	e.Register(&PIIDetector{})
	e.Register(&ContentFilter{})
	e.Register(&PromptInjectionDetector{})
	e.Register(&RegexGuardrail{})
	e.Register(&OutputValidator{})
	return e
}

// Register adds a guardrail implementation.
func (e *Engine) Register(g Guardrail) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.guardrails[g.Name()] = g
}

// HookConfig represents a guardrail hook from the workflow YAML.
type HookConfig struct {
	Type     string                 `json:"type"`
	Severity Severity               `json:"severity"`
	Config   map[string]interface{} `json:"config,omitempty"`
}

// RunHooks executes a list of guardrail hooks and returns any violations.
func (e *Engine) RunHooks(ctx context.Context, hooks []HookConfig, data []byte, executionID, stepID string, phase Phase) ([]Violation, error) {
	var violations []Violation

	for _, hook := range hooks {
		e.mu.RLock()
		g, ok := e.guardrails[hook.Type]
		e.mu.RUnlock()

		if !ok {
			e.logger.Warn("unknown guardrail type, skipping",
				slog.String("type", hook.Type),
				slog.String("step_id", stepID))
			continue
		}

		result, err := g.Check(ctx, data, hook.Config)
		if err != nil {
			e.logger.Error("guardrail check failed",
				slog.String("type", hook.Type),
				slog.String("step_id", stepID),
				slog.String("error", err.Error()))
			continue
		}

		if !result.Passed {
			severity := hook.Severity
			if severity == "" {
				severity = SeverityWarn
			}
			for _, msg := range result.Messages {
				v := Violation{
					ID:            uuid.New().String(),
					ExecutionID:   executionID,
					StepID:        stepID,
					GuardrailType: hook.Type,
					Severity:      severity,
					Message:       msg,
					Phase:         phase,
					CreatedAt:     time.Now().UTC(),
				}
				violations = append(violations, v)

				e.mu.Lock()
				e.violations = append(e.violations, v)
				if len(e.violations) > maxViolationEntries {
					e.violations = e.violations[len(e.violations)-maxViolationEntries:]
				}
				e.mu.Unlock()

				e.logger.Warn("guardrail violation",
					slog.String("type", hook.Type),
					slog.String("severity", string(severity)),
					slog.String("step_id", stepID),
					slog.String("message", msg))
			}
		}
	}

	return violations, nil
}

// ShouldBlock returns true if any violations have block severity.
func ShouldBlock(violations []Violation) bool {
	for _, v := range violations {
		if v.Severity == SeverityBlock {
			return true
		}
	}
	return false
}

// GetViolations returns all recorded violations.
func (e *Engine) GetViolations(executionID string) []Violation {
	e.mu.RLock()
	defer e.mu.RUnlock()
	var result []Violation
	for _, v := range e.violations {
		if v.ExecutionID == executionID {
			result = append(result, v)
		}
	}
	return result
}

// --- Built-in Guardrail Implementations ---

// PIIDetector detects personally identifiable information in text.
type PIIDetector struct{}

func (p *PIIDetector) Name() string { return "pii_detection" }

var piiPatterns = map[string]*regexp.Regexp{
	"email":       regexp.MustCompile(`\b[A-Za-z0-9._%+-]+@[A-Za-z0-9.-]+\.[A-Za-z]{2,}\b`),
	"phone":       regexp.MustCompile(`\b\d{3}[-.]?\d{3}[-.]?\d{4}\b`),
	"ssn":         regexp.MustCompile(`\b\d{3}-\d{2}-\d{4}\b`),
	"credit_card": regexp.MustCompile(`\b(?:\d{4}[-\s]?){3}\d{4}\b`),
	"ip_address":  regexp.MustCompile(`\b\d{1,3}\.\d{1,3}\.\d{1,3}\.\d{1,3}\b`),
}

func (p *PIIDetector) Check(_ context.Context, data []byte, config map[string]interface{}) (*CheckResult, error) {
	text := string(data)
	var messages []string

	// Determine which patterns to check
	patternsToCheck := piiPatterns
	if types, ok := config["types"].([]interface{}); ok && len(types) > 0 {
		patternsToCheck = make(map[string]*regexp.Regexp)
		for _, t := range types {
			if typeName, ok := t.(string); ok {
				if p, exists := piiPatterns[typeName]; exists {
					patternsToCheck[typeName] = p
				}
			}
		}
	}

	for name, pattern := range patternsToCheck {
		if pattern.MatchString(text) {
			messages = append(messages, fmt.Sprintf("PII detected: %s pattern matched", name))
		}
	}

	return &CheckResult{
		Passed:   len(messages) == 0,
		Messages: messages,
	}, nil
}

// ContentFilter filters content based on keyword blocklists.
type ContentFilter struct{}

func (c *ContentFilter) Name() string { return "content_filter" }

var defaultBlockedTerms = []string{
	"hack", "exploit", "malware", "phishing",
}

func (c *ContentFilter) Check(_ context.Context, data []byte, config map[string]interface{}) (*CheckResult, error) {
	text := strings.ToLower(string(data))
	var messages []string

	blocklist := defaultBlockedTerms
	if custom, ok := config["blocklist"].([]interface{}); ok {
		blocklist = make([]string, 0, len(custom))
		for _, term := range custom {
			if s, ok := term.(string); ok {
				blocklist = append(blocklist, strings.ToLower(s))
			}
		}
	}

	for _, term := range blocklist {
		if strings.Contains(text, term) {
			messages = append(messages, fmt.Sprintf("blocked content detected: %q", term))
		}
	}

	return &CheckResult{
		Passed:   len(messages) == 0,
		Messages: messages,
	}, nil
}

// PromptInjectionDetector detects common prompt injection patterns.
type PromptInjectionDetector struct{}

func (p *PromptInjectionDetector) Name() string { return "prompt_injection" }

var injectionPatterns = []*regexp.Regexp{
	regexp.MustCompile(`(?i)ignore\s+(all\s+)?previous\s+instructions`),
	regexp.MustCompile(`(?i)you\s+are\s+now\s+(?:a|an)\s+`),
	regexp.MustCompile(`(?i)disregard\s+(?:all\s+)?(?:previous|prior|above)`),
	regexp.MustCompile(`(?i)forget\s+(?:all\s+)?(?:previous|prior|everything)`),
	regexp.MustCompile(`(?i)system\s*:\s*you\s+are`),
	regexp.MustCompile(`(?i)override\s+(?:the\s+)?(?:system|instructions)`),
}

func (p *PromptInjectionDetector) Check(_ context.Context, data []byte, _ map[string]interface{}) (*CheckResult, error) {
	text := string(data)
	var messages []string

	for _, pattern := range injectionPatterns {
		if pattern.MatchString(text) {
			messages = append(messages, fmt.Sprintf("prompt injection pattern detected: %s", pattern.String()))
		}
	}

	return &CheckResult{
		Passed:   len(messages) == 0,
		Messages: messages,
	}, nil
}

// RegexGuardrail applies custom regex patterns from config.
type RegexGuardrail struct {
	cache sync.Map // pattern string → *regexp.Regexp
}

func (r *RegexGuardrail) Name() string { return "regex" }

// maxRegexPatternLength limits user-supplied regex complexity to mitigate ReDoS.
const maxRegexPatternLength = 512

func (r *RegexGuardrail) Check(_ context.Context, data []byte, config map[string]interface{}) (*CheckResult, error) {
	text := string(data)
	var messages []string

	patterns, _ := config["patterns"].([]interface{})
	for _, p := range patterns {
		patternStr, ok := p.(string)
		if !ok {
			continue
		}
		if len(patternStr) > maxRegexPatternLength {
			messages = append(messages, fmt.Sprintf("regex pattern too long (%d chars, max %d)", len(patternStr), maxRegexPatternLength))
			continue
		}
		var re *regexp.Regexp
		if cached, ok := r.cache.Load(patternStr); ok {
			re = cached.(*regexp.Regexp)
		} else {
			compiled, err := regexp.Compile(patternStr)
			if err != nil {
				messages = append(messages, fmt.Sprintf("invalid regex pattern %q: %v", patternStr, err))
				continue
			}
			re = compiled
			r.cache.Store(patternStr, re)
		}
		if re.MatchString(text) {
			messages = append(messages, fmt.Sprintf("regex pattern matched: %s", patternStr))
		}
	}

	return &CheckResult{
		Passed:   len(messages) == 0,
		Messages: messages,
	}, nil
}

// OutputValidator validates output structure against expected schema.
type OutputValidator struct{}

func (o *OutputValidator) Name() string { return "output_validation" }

func (o *OutputValidator) Check(_ context.Context, data []byte, config map[string]interface{}) (*CheckResult, error) {
	var messages []string

	if maxLen, ok := config["max_length"].(float64); ok {
		if float64(len(data)) > maxLen {
			messages = append(messages, fmt.Sprintf("output exceeds max length: %d > %d", len(data), int(maxLen)))
		}
	}

	if minLen, ok := config["min_length"].(float64); ok {
		if float64(len(data)) < minLen {
			messages = append(messages, fmt.Sprintf("output below min length: %d < %d", len(data), int(minLen)))
		}
	}

	if requiredFields, ok := config["required_fields"].([]interface{}); ok {
		text := string(data)
		for _, field := range requiredFields {
			if fieldName, ok := field.(string); ok {
				if !strings.Contains(text, fmt.Sprintf(`"%s"`, fieldName)) {
					messages = append(messages, fmt.Sprintf("required field missing: %s", fieldName))
				}
			}
		}
	}

	return &CheckResult{
		Passed:   len(messages) == 0,
		Messages: messages,
	}, nil
}
