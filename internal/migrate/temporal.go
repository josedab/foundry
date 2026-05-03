// Package migrate provides converters from other workflow systems to Foundry YAML.
package migrate

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

// TemporalConverter converts Temporal workflow Go source to Foundry YAML.
type TemporalConverter struct {
	warnings []string
	stats    ConversionStats
}

// ConversionStats tracks conversion metrics.
type ConversionStats struct {
	FilesProcessed     int
	WorkflowsFound     int
	ActivitiesFound    int
	PatternsConverted  int
	PatternsSkipped    int
	ChildWorkflows     int
	TimersConverted    int
}

// ConversionResult contains the output of a Temporal-to-Foundry migration.
type ConversionResult struct {
	Workflows []GeneratedWorkflow
	Warnings  []string
	Stats     ConversionStats
}

// GeneratedWorkflow is a single converted workflow.
type GeneratedWorkflow struct {
	Name       string
	SourceFile string
	YAML       string
}

type foundryWorkflow struct {
	Name        string        `yaml:"name"`
	Version     string        `yaml:"version"`
	Description string        `yaml:"description,omitempty"`
	CostBudget  float64       `yaml:"cost_budget,omitempty"`
	Steps       []foundryStep `yaml:"steps"`
}

type foundryStep struct {
	ID           string                 `yaml:"id"`
	Name         string                 `yaml:"name"`
	Type         string                 `yaml:"type"`
	Handler      string                 `yaml:"handler"`
	Dependencies []string               `yaml:"dependencies,omitempty"`
	Config       map[string]interface{} `yaml:"config,omitempty"`
	Timeout      string                 `yaml:"timeout,omitempty"`
	RetryPolicy  *foundryRetry          `yaml:"retry_policy,omitempty"`
}

type foundryRetry struct {
	MaxAttempts     int    `yaml:"max_attempts"`
	InitialInterval string `yaml:"initial_interval"`
	MaxInterval     string `yaml:"max_interval,omitempty"`
	BackoffFactor   float64 `yaml:"backoff_factor"`
}

// NewTemporalConverter creates a new converter.
func NewTemporalConverter() *TemporalConverter {
	return &TemporalConverter{}
}

// ConvertFile converts a single Go file containing Temporal workflows.
func (c *TemporalConverter) ConvertFile(path string) (*ConversionResult, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("reading file: %w", err)
	}
	return c.Convert(string(data), filepath.Base(path))
}

// ConvertDirectory converts all Go files in a directory.
func (c *TemporalConverter) ConvertDirectory(dir string) (*ConversionResult, error) {
	result := &ConversionResult{}

	err := filepath.Walk(dir, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if info.IsDir() || filepath.Ext(path) != ".go" {
			return nil
		}

		// Quick check if file contains Temporal imports
		data, err := os.ReadFile(path)
		if err != nil {
			return nil
		}
		if !strings.Contains(string(data), "go.temporal.io") {
			return nil
		}

		fileResult, err := c.Convert(string(data), path)
		if err != nil {
			c.warnings = append(c.warnings, fmt.Sprintf("%s: %v", path, err))
			return nil
		}

		result.Workflows = append(result.Workflows, fileResult.Workflows...)
		result.Warnings = append(result.Warnings, fileResult.Warnings...)
		result.Stats.FilesProcessed += fileResult.Stats.FilesProcessed
		result.Stats.WorkflowsFound += fileResult.Stats.WorkflowsFound
		result.Stats.ActivitiesFound += fileResult.Stats.ActivitiesFound
		result.Stats.PatternsConverted += fileResult.Stats.PatternsConverted
		result.Stats.PatternsSkipped += fileResult.Stats.PatternsSkipped
		return nil
	})

	result.Warnings = append(result.Warnings, c.warnings...)
	return result, err
}

// Convert parses Go source containing Temporal workflows and produces Foundry YAML.
func (c *TemporalConverter) Convert(source, filename string) (*ConversionResult, error) {
	result := &ConversionResult{}
	c.stats.FilesProcessed++

	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, filename, source, parser.ParseComments)
	if err != nil {
		return nil, fmt.Errorf("parsing Go source: %w", err)
	}

	// Check for Temporal imports
	if !hasTemporalImport(file) {
		return result, nil
	}

	// Find workflow functions
	workflows := c.findWorkflowFunctions(file, source)
	c.stats.WorkflowsFound += len(workflows)

	for _, wf := range workflows {
		genWf, err := c.convertWorkflow(wf, source, filename)
		if err != nil {
			result.Warnings = append(result.Warnings, fmt.Sprintf("workflow %s: %v", wf.name, err))
			c.stats.PatternsSkipped++
			continue
		}
		result.Workflows = append(result.Workflows, *genWf)
		c.stats.PatternsConverted++
	}

	result.Stats = c.stats
	result.Warnings = append(result.Warnings, c.warnings...)
	return result, nil
}

type temporalWorkflow struct {
	name        string
	funcDecl    *ast.FuncDecl
	activities  []temporalActivity
	childWfs    []string
	hasTimer    bool
	retryPolicy *temporalRetry
}

type temporalActivity struct {
	name       string
	funcName   string
	hasRetry   bool
	timeout    string
	retryPolicy *temporalRetry
	deps       []string
}

type temporalRetry struct {
	maxAttempts     int
	initialInterval time.Duration
	maxInterval     time.Duration
	backoffFactor   float64
}

func hasTemporalImport(file *ast.File) bool {
	for _, imp := range file.Imports {
		if imp.Path != nil && strings.Contains(imp.Path.Value, "go.temporal.io") {
			return true
		}
	}
	return false
}

func (c *TemporalConverter) findWorkflowFunctions(file *ast.File, source string) []temporalWorkflow {
	var workflows []temporalWorkflow

	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Type.Params == nil {
			continue
		}

		// Check if first parameter is workflow.Context
		if isWorkflowContext(fn) {
			wf := temporalWorkflow{
				name:     fn.Name.Name,
				funcDecl: fn,
			}
			wf.activities = c.extractActivities(fn, source)
			wf.hasTimer = c.hasTimerPattern(fn, source)
			workflows = append(workflows, wf)
		}
	}
	return workflows
}

func isWorkflowContext(fn *ast.FuncDecl) bool {
	if fn.Type.Params == nil || len(fn.Type.Params.List) == 0 {
		return false
	}
	firstParam := fn.Type.Params.List[0]
	paramType := fmt.Sprintf("%s", firstParam.Type)
	return strings.Contains(paramType, "Context") // workflow.Context
}

func (c *TemporalConverter) extractActivities(fn *ast.FuncDecl, source string) []temporalActivity {
	var activities []temporalActivity
	activityIndex := 0

	// Extract the function body source
	if fn.Body == nil {
		return activities
	}

	// Pattern matching for common Temporal patterns
	bodySource := extractBody(fn, source)

	// Match workflow.ExecuteActivity patterns
	activityPattern := regexp.MustCompile(`(?:workflow\.)?ExecuteActivity\((?:ctx|actCtx)[^,]*,\s*(\w+(?:\.\w+)?)`)
	matches := activityPattern.FindAllStringSubmatch(bodySource, -1)

	prevActivityID := ""
	for _, match := range matches {
		activityName := match[1]
		activityID := toKebabCase(activityName)

		act := temporalActivity{
			name:     activityName,
			funcName: activityName,
		}

		// Check for activity options (retry, timeout)
		act.retryPolicy = c.extractRetryPolicy(bodySource, activityName)
		act.timeout = c.extractTimeout(bodySource)

		// Sequential dependency: each activity depends on the previous
		if prevActivityID != "" {
			act.deps = []string{prevActivityID}
		}

		activities = append(activities, act)
		prevActivityID = activityID
		activityIndex++
		c.stats.ActivitiesFound++
	}

	// Match workflow.ExecuteChildWorkflow patterns
	childPattern := regexp.MustCompile(`workflow\.ExecuteChildWorkflow\((?:ctx|childCtx)[^,]*,\s*(\w+)`)
	childMatches := childPattern.FindAllStringSubmatch(bodySource, -1)
	for _, match := range childMatches {
		childName := match[1]
		act := temporalActivity{
			name:     childName,
			funcName: childName,
		}
		if prevActivityID != "" {
			act.deps = []string{prevActivityID}
		}
		activities = append(activities, act)
		c.stats.ChildWorkflows++
	}

	return activities
}

func (c *TemporalConverter) hasTimerPattern(fn *ast.FuncDecl, source string) bool {
	body := extractBody(fn, source)
	return strings.Contains(body, "workflow.Sleep") ||
		strings.Contains(body, "workflow.NewTimer")
}

func (c *TemporalConverter) extractRetryPolicy(body, _ string) *temporalRetry {
	retry := &temporalRetry{
		maxAttempts:     3,
		initialInterval: time.Second,
		maxInterval:     30 * time.Second,
		backoffFactor:   2.0,
	}

	// Match MaximumAttempts
	maxAttemptPattern := regexp.MustCompile(`MaximumAttempts:\s*(\d+)`)
	if m := maxAttemptPattern.FindStringSubmatch(body); len(m) > 1 {
		fmt.Sscanf(m[1], "%d", &retry.maxAttempts)
		return retry
	}

	// Match InitialInterval
	intervalPattern := regexp.MustCompile(`InitialInterval:\s*([\w.*]+)`)
	if m := intervalPattern.FindStringSubmatch(body); len(m) > 1 {
		return retry
	}

	return nil
}

func (c *TemporalConverter) extractTimeout(body string) string {
	// Match StartToCloseTimeout
	pattern := regexp.MustCompile(`StartToCloseTimeout:\s*([\w.*]+)`)
	if m := pattern.FindStringSubmatch(body); len(m) > 1 {
		return parseGoDuration(m[1])
	}
	// Match ScheduleToCloseTimeout
	pattern2 := regexp.MustCompile(`ScheduleToCloseTimeout:\s*([\w.*]+)`)
	if m := pattern2.FindStringSubmatch(body); len(m) > 1 {
		return parseGoDuration(m[1])
	}
	return ""
}

func (c *TemporalConverter) convertWorkflow(wf temporalWorkflow, source, filename string) (*GeneratedWorkflow, error) {
	fw := foundryWorkflow{
		Name:        toKebabCase(wf.name),
		Version:     "1.0",
		Description: fmt.Sprintf("Converted from Temporal workflow %s (%s)", wf.name, filename),
	}

	if len(wf.activities) == 0 {
		c.warnings = append(c.warnings, fmt.Sprintf("workflow %s: no activities found, creating placeholder", wf.name))
		fw.Steps = append(fw.Steps, foundryStep{
			ID:      "placeholder",
			Name:    wf.name,
			Type:    "cpu",
			Handler: "custom." + toKebabCase(wf.name),
			Config: map[string]interface{}{
				"note": "Placeholder — review and configure manually",
			},
		})
	}

	for i, act := range wf.activities {
		step := foundryStep{
			ID:      toKebabCase(act.funcName),
			Name:    act.name,
			Type:    inferStepType(act.funcName),
			Handler: "custom." + toKebabCase(act.funcName),
		}

		if len(act.deps) > 0 {
			step.Dependencies = act.deps
		}

		if act.timeout != "" {
			step.Timeout = act.timeout
		}

		if act.retryPolicy != nil {
			step.RetryPolicy = &foundryRetry{
				MaxAttempts:     act.retryPolicy.maxAttempts,
				InitialInterval: act.retryPolicy.initialInterval.String(),
				BackoffFactor:   act.retryPolicy.backoffFactor,
			}
			if act.retryPolicy.maxInterval > 0 {
				step.RetryPolicy.MaxInterval = act.retryPolicy.maxInterval.String()
			}
		}

		_ = i
		fw.Steps = append(fw.Steps, step)
	}

	data, err := yaml.Marshal(fw)
	if err != nil {
		return nil, fmt.Errorf("marshaling YAML: %w", err)
	}

	// Add header comment
	header := fmt.Sprintf("# Auto-generated by foundry migrate temporal\n# Source: %s\n# Generated: %s\n\n",
		filename, time.Now().UTC().Format(time.RFC3339))

	return &GeneratedWorkflow{
		Name:       fw.Name,
		SourceFile: filename,
		YAML:       header + string(data),
	}, nil
}

func extractBody(fn *ast.FuncDecl, source string) string {
	if fn.Body == nil {
		return ""
	}
	start := int(fn.Body.Pos()) - 1
	end := int(fn.Body.End()) - 1
	if start < 0 || end > len(source) || start >= end {
		return ""
	}
	return source[start:end]
}

func toKebabCase(s string) string {
	// Insert hyphens before uppercase letters
	var result []rune
	for i, r := range s {
		if i > 0 && r >= 'A' && r <= 'Z' {
			result = append(result, '-')
		}
		result = append(result, r)
	}
	return strings.ToLower(string(result))
}

func inferStepType(funcName string) string {
	lower := strings.ToLower(funcName)
	switch {
	case strings.Contains(lower, "llm") || strings.Contains(lower, "generate") ||
		strings.Contains(lower, "chat") || strings.Contains(lower, "complete") ||
		strings.Contains(lower, "inference") || strings.Contains(lower, "predict"):
		return "inference"
	case strings.Contains(lower, "fetch") || strings.Contains(lower, "download") ||
		strings.Contains(lower, "upload") || strings.Contains(lower, "http") ||
		strings.Contains(lower, "api") || strings.Contains(lower, "read") ||
		strings.Contains(lower, "write") || strings.Contains(lower, "send") ||
		strings.Contains(lower, "notify") || strings.Contains(lower, "email"):
		return "io"
	case strings.Contains(lower, "approve") || strings.Contains(lower, "review") ||
		strings.Contains(lower, "human"):
		return "human_approval"
	default:
		return "cpu"
	}
}

func parseGoDuration(s string) string {
	s = strings.TrimSpace(s)
	// Handle patterns like "10 * time.Second" or "time.Minute"
	s = strings.ReplaceAll(s, " ", "")
	s = strings.ReplaceAll(s, "time.Second", "s")
	s = strings.ReplaceAll(s, "time.Minute", "m")
	s = strings.ReplaceAll(s, "time.Hour", "h")
	s = strings.ReplaceAll(s, "time.Millisecond", "ms")
	s = strings.ReplaceAll(s, "*", "")
	if s == "" {
		return "30s"
	}
	return s
}

// FormatStats returns a human-readable summary of conversion stats.
func (s ConversionStats) FormatStats() string {
	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("Files processed:     %d\n", s.FilesProcessed))
	sb.WriteString(fmt.Sprintf("Workflows found:     %d\n", s.WorkflowsFound))
	sb.WriteString(fmt.Sprintf("Activities found:    %d\n", s.ActivitiesFound))
	sb.WriteString(fmt.Sprintf("Patterns converted:  %d\n", s.PatternsConverted))
	if s.PatternsSkipped > 0 {
		sb.WriteString(fmt.Sprintf("Patterns skipped:    %d\n", s.PatternsSkipped))
	}
	if s.ChildWorkflows > 0 {
		sb.WriteString(fmt.Sprintf("Child workflows:     %d\n", s.ChildWorkflows))
	}
	return sb.String()
}
