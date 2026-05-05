package importbridge

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

// MigrationResult extends ImportResult with validation and confidence scoring.
type MigrationResult struct {
	ImportResult
	SourceLanguage   string              `json:"source_language"`
	MigrationScore   float64             `json:"migration_score"` // 0-1 confidence
	ValidationErrors []string            `json:"validation_errors,omitempty"`
	StepMappings     []StepMapping       `json:"step_mappings"`
	UnsupportedFeatures []string         `json:"unsupported_features,omitempty"`
	MigratedAt       time.Time           `json:"migrated_at"`
}

// StepMapping describes how a source step was mapped to a Foundry step.
type StepMapping struct {
	SourceName    string `json:"source_name"`
	FoundryStepID string `json:"foundry_step_id"`
	FoundryType   string `json:"foundry_type"`
	Confidence    float64 `json:"confidence"` // 0-1
	Notes         string  `json:"notes,omitempty"`
}

// EquivalenceReport compares source and target workflow behavior.
type EquivalenceReport struct {
	SourceFormat       string             `json:"source_format"`
	SourceSteps        int                `json:"source_steps"`
	FoundrySteps       int                `json:"foundry_steps"`
	MappedSteps        int                `json:"mapped_steps"`
	UnmappedSteps      int                `json:"unmapped_steps"`
	DependencyMatch    bool               `json:"dependency_match"`
	StructuralScore    float64            `json:"structural_score"`
	OverallConfidence  float64            `json:"overall_confidence"`
	Issues             []EquivalenceIssue `json:"issues,omitempty"`
	GeneratedAt        time.Time          `json:"generated_at"`
}

// EquivalenceIssue describes a potential behavioral difference.
type EquivalenceIssue struct {
	Severity    string `json:"severity"` // warning, error
	StepID      string `json:"step_id,omitempty"`
	Description string `json:"description"`
	Suggestion  string `json:"suggestion,omitempty"`
}

// MigrationPlan is the full migration plan for a directory.
type MigrationPlan struct {
	SourceDir      string            `json:"source_dir"`
	SourceFormat   SourceFormat      `json:"source_format"`
	FilesFound     int               `json:"files_found"`
	Migrations     []MigrationResult `json:"migrations"`
	OverallScore   float64           `json:"overall_score"`
	TotalSteps     int               `json:"total_steps"`
	TotalWarnings  int               `json:"total_warnings"`
	CreatedAt      time.Time         `json:"created_at"`
}

// MigrateWithValidation converts a workflow and validates the result.
func MigrateWithValidation(source SourceFormat, definition []byte) (*MigrationResult, error) {
	result, err := Import(source, definition)
	if err != nil {
		return nil, fmt.Errorf("import failed: %w", err)
	}

	mr := &MigrationResult{
		ImportResult: *result,
		MigratedAt:   time.Now().UTC(),
	}

	// Detect source language
	mr.SourceLanguage = detectLanguage(definition)

	// Build step mappings
	var parsed foundryWorkflow
	if err := yaml.Unmarshal([]byte(result.FoundryYAML), &parsed); err == nil {
		for _, step := range parsed.Steps {
			confidence := 0.8
			notes := ""

			if step.Handler == "" {
				confidence = 0.5
				notes = "No handler mapping found; requires manual configuration"
			}
			if step.Type == "cpu" && step.Handler == "" {
				confidence = 0.3
				notes = "Generic CPU step; original logic needs manual porting"
			}

			mr.StepMappings = append(mr.StepMappings, StepMapping{
				SourceName:    step.ID,
				FoundryStepID: step.ID,
				FoundryType:   step.Type,
				Confidence:    confidence,
				Notes:         notes,
			})
		}
	}

	// Validate the generated YAML
	mr.ValidationErrors = validateMigratedYAML(result.FoundryYAML)

	// Compute migration score
	mr.MigrationScore = computeMigrationScore(mr)

	// Check for unsupported features
	mr.UnsupportedFeatures = detectUnsupportedFeatures(source, definition)

	return mr, nil
}

// ValidateEquivalence checks structural equivalence between source and migrated output.
func ValidateEquivalence(source SourceFormat, sourceData []byte, foundryYAML string) (*EquivalenceReport, error) {
	report := &EquivalenceReport{
		SourceFormat: string(source),
		GeneratedAt:  time.Now().UTC(),
	}

	// Parse the foundry output
	var foundry foundryWorkflow
	if err := yaml.Unmarshal([]byte(foundryYAML), &foundry); err != nil {
		return nil, fmt.Errorf("parsing foundry YAML: %w", err)
	}
	report.FoundrySteps = len(foundry.Steps)

	// Count source steps
	sourceSteps := countSourceSteps(source, sourceData)
	report.SourceSteps = sourceSteps

	// Check mapping coverage
	report.MappedSteps = len(foundry.Steps)
	report.UnmappedSteps = sourceSteps - len(foundry.Steps)
	if report.UnmappedSteps < 0 {
		report.UnmappedSteps = 0
	}

	// Verify dependency integrity
	report.DependencyMatch = verifyDependencies(foundry)

	// Compute structural score
	mappingRatio := 0.0
	if sourceSteps > 0 {
		mappingRatio = float64(report.MappedSteps) / float64(sourceSteps)
	}
	depScore := 0.0
	if report.DependencyMatch {
		depScore = 1.0
	}
	report.StructuralScore = (mappingRatio*0.6 + depScore*0.4)

	// Check for issues
	for _, step := range foundry.Steps {
		if step.Handler == "" {
			report.Issues = append(report.Issues, EquivalenceIssue{
				Severity:    "warning",
				StepID:      step.ID,
				Description: "Step has no handler mapping",
				Suggestion:  "Manually assign an appropriate handler",
			})
		}
		if step.Type == "" {
			report.Issues = append(report.Issues, EquivalenceIssue{
				Severity:    "error",
				StepID:      step.ID,
				Description: "Step has no type assigned",
				Suggestion:  "Set type to inference, io, cpu, or human_approval",
			})
		}
	}

	// Check for dangling dependencies
	stepIDs := make(map[string]bool)
	for _, step := range foundry.Steps {
		stepIDs[step.ID] = true
	}
	for _, step := range foundry.Steps {
		for _, dep := range step.Dependencies {
			if !stepIDs[dep] {
				report.Issues = append(report.Issues, EquivalenceIssue{
					Severity:    "error",
					StepID:      step.ID,
					Description: fmt.Sprintf("Dependency %q references unknown step", dep),
					Suggestion:  "Remove or fix the dependency reference",
				})
			}
		}
	}

	// Overall confidence
	issuesPenalty := float64(len(report.Issues)) * 0.1
	report.OverallConfidence = report.StructuralScore - issuesPenalty
	if report.OverallConfidence < 0 {
		report.OverallConfidence = 0
	}
	if report.OverallConfidence > 1 {
		report.OverallConfidence = 1
	}

	return report, nil
}

// MigrateDirectory migrates all workflow files from a source directory.
func MigrateDirectory(sourceDir string, format SourceFormat, validate bool) (*MigrationPlan, error) {
	plan := &MigrationPlan{
		SourceDir:    sourceDir,
		SourceFormat: format,
		CreatedAt:    time.Now().UTC(),
	}

	extensions := getExtensions(format)

	var files []string
	err := filepath.Walk(sourceDir, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return nil
		}
		if info.IsDir() {
			return nil
		}
		for _, ext := range extensions {
			if strings.HasSuffix(path, ext) {
				files = append(files, path)
			}
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("scanning directory: %w", err)
	}

	plan.FilesFound = len(files)

	for _, file := range files {
		data, err := os.ReadFile(file)
		if err != nil {
			plan.TotalWarnings++
			continue
		}

		result, err := MigrateWithValidation(format, data)
		if err != nil {
			plan.TotalWarnings++
			continue
		}

		plan.Migrations = append(plan.Migrations, *result)
		plan.TotalSteps += result.StepCount
		plan.TotalWarnings += len(result.Warnings)
	}

	// Compute overall score
	if len(plan.Migrations) > 0 {
		totalScore := 0.0
		for _, m := range plan.Migrations {
			totalScore += m.MigrationScore
		}
		plan.OverallScore = totalScore / float64(len(plan.Migrations))
	}

	return plan, nil
}

// FormatMigrationReport generates a human-readable migration report.
func FormatMigrationReport(result *MigrationResult) string {
	var sb strings.Builder

	icon := "✓"
	if result.MigrationScore < 0.5 {
		icon = "✗"
	} else if result.MigrationScore < 0.8 {
		icon = "⚠"
	}

	sb.WriteString(fmt.Sprintf("%s Migration from %s (confidence: %.0f%%)\n", icon, result.Source, result.MigrationScore*100))
	sb.WriteString(fmt.Sprintf("  Language: %s\n", result.SourceLanguage))
	sb.WriteString(fmt.Sprintf("  Steps mapped: %d\n", result.StepCount))

	if len(result.Warnings) > 0 {
		sb.WriteString("  Warnings:\n")
		for _, w := range result.Warnings {
			sb.WriteString(fmt.Sprintf("    ⚠ %s\n", w))
		}
	}

	if len(result.ValidationErrors) > 0 {
		sb.WriteString("  Validation Errors:\n")
		for _, e := range result.ValidationErrors {
			sb.WriteString(fmt.Sprintf("    ✗ %s\n", e))
		}
	}

	if len(result.UnsupportedFeatures) > 0 {
		sb.WriteString("  Unsupported features:\n")
		for _, f := range result.UnsupportedFeatures {
			sb.WriteString(fmt.Sprintf("    → %s\n", f))
		}
	}

	sb.WriteString("  Step Mappings:\n")
	for _, m := range result.StepMappings {
		confIcon := "✓"
		if m.Confidence < 0.5 {
			confIcon = "✗"
		} else if m.Confidence < 0.8 {
			confIcon = "~"
		}
		sb.WriteString(fmt.Sprintf("    %s %s → %s (%s, %.0f%%)", confIcon, m.SourceName, m.FoundryStepID, m.FoundryType, m.Confidence*100))
		if m.Notes != "" {
			sb.WriteString(fmt.Sprintf("  [%s]", m.Notes))
		}
		sb.WriteString("\n")
	}

	return sb.String()
}

// FormatEquivalenceReport formats an equivalence report for display.
func FormatEquivalenceReport(report *EquivalenceReport) string {
	var sb strings.Builder

	sb.WriteString(fmt.Sprintf("Equivalence Report (confidence: %.0f%%)\n", report.OverallConfidence*100))
	sb.WriteString(fmt.Sprintf("  Source steps: %d → Foundry steps: %d\n", report.SourceSteps, report.FoundrySteps))
	sb.WriteString(fmt.Sprintf("  Mapped: %d, Unmapped: %d\n", report.MappedSteps, report.UnmappedSteps))
	sb.WriteString(fmt.Sprintf("  Dependency integrity: %v\n", report.DependencyMatch))
	sb.WriteString(fmt.Sprintf("  Structural score: %.2f\n", report.StructuralScore))

	if len(report.Issues) > 0 {
		sb.WriteString("  Issues:\n")
		for _, issue := range report.Issues {
			sb.WriteString(fmt.Sprintf("    [%s] %s", issue.Severity, issue.Description))
			if issue.StepID != "" {
				sb.WriteString(fmt.Sprintf(" (step: %s)", issue.StepID))
			}
			if issue.Suggestion != "" {
				sb.WriteString(fmt.Sprintf(" → %s", issue.Suggestion))
			}
			sb.WriteString("\n")
		}
	}

	return sb.String()
}

// --- Helpers ---

func detectLanguage(data []byte) string {
	content := string(data)

	// Check for Go-specific patterns
	goPatterns := []string{"func ", "package ", "import (", "go.temporal.io"}
	for _, p := range goPatterns {
		if strings.Contains(content, p) {
			return "go"
		}
	}

	// Check for Python-specific patterns
	pyPatterns := []string{"def ", "import ", "from ", "@workflow.defn", "class ", "async def"}
	for _, p := range pyPatterns {
		if strings.Contains(content, p) {
			return "python"
		}
	}

	// Check for TypeScript/JavaScript patterns
	tsPatterns := []string{"export ", "async function", "import {", "const ", "interface ", "=>"}
	for _, p := range tsPatterns {
		if strings.Contains(content, p) {
			return "typescript"
		}
	}

	// Default to yaml/json
	if strings.HasPrefix(strings.TrimSpace(content), "{") {
		return "json"
	}
	return "yaml"
}

func validateMigratedYAML(yamlStr string) []string {
	var errors []string

	var wf foundryWorkflow
	if err := yaml.Unmarshal([]byte(yamlStr), &wf); err != nil {
		errors = append(errors, fmt.Sprintf("Invalid YAML: %s", err.Error()))
		return errors
	}

	if wf.Name == "" {
		errors = append(errors, "Workflow name is empty")
	}
	if len(wf.Steps) == 0 {
		errors = append(errors, "No steps defined")
	}

	stepIDs := make(map[string]bool)
	for _, step := range wf.Steps {
		if step.ID == "" {
			errors = append(errors, "Step has empty ID")
			continue
		}
		if stepIDs[step.ID] {
			errors = append(errors, fmt.Sprintf("Duplicate step ID: %s", step.ID))
		}
		stepIDs[step.ID] = true
	}

	// Verify dependencies reference valid steps
	for _, step := range wf.Steps {
		for _, dep := range step.Dependencies {
			if !stepIDs[dep] {
				errors = append(errors, fmt.Sprintf("Step %q depends on unknown step %q", step.ID, dep))
			}
		}
	}

	return errors
}

func computeMigrationScore(mr *MigrationResult) float64 {
	if mr.StepCount == 0 {
		return 0
	}

	score := 1.0

	// Deduct for warnings
	score -= float64(len(mr.Warnings)) * 0.05

	// Deduct for validation errors
	score -= float64(len(mr.ValidationErrors)) * 0.15

	// Deduct for low-confidence mappings
	for _, m := range mr.StepMappings {
		if m.Confidence < 0.5 {
			score -= 0.1
		}
	}

	// Deduct for unsupported features
	score -= float64(len(mr.UnsupportedFeatures)) * 0.1

	if score < 0 {
		score = 0
	}
	return score
}

func detectUnsupportedFeatures(source SourceFormat, data []byte) []string {
	content := string(data)
	var unsupported []string

	switch source {
	case FormatTemporal:
		patterns := map[string]string{
			"signals":         "Temporal Signals (use webhooks instead)",
			"queries":         "Temporal Queries (use API polling instead)",
			"child_workflows": "Temporal Child Workflows (use sub_workflow steps)",
			"saga":            "Temporal Saga pattern (use compensating steps)",
			"cron_schedule":   "Temporal Cron Schedules (use schedule field)",
		}
		for pattern, desc := range patterns {
			if strings.Contains(strings.ToLower(content), pattern) {
				unsupported = append(unsupported, desc)
			}
		}
	case FormatAirflow:
		patterns := map[string]string{
			"xcom":           "Airflow XCom (use step outputs/inputs)",
			"sensor":         "Airflow Sensors (use polling steps)",
			"subdagoperator": "Airflow SubDAGs (use sub_workflow steps)",
			"pool":           "Airflow Pools (use worker pool config)",
		}
		for pattern, desc := range patterns {
			if strings.Contains(strings.ToLower(content), pattern) {
				unsupported = append(unsupported, desc)
			}
		}
	}

	return unsupported
}

func countSourceSteps(source SourceFormat, data []byte) int {
	switch source {
	case FormatTemporal:
		var tw temporalWorkflow
		if tryUnmarshal(data, &tw) == nil {
			return len(tw.Activities)
		}
	case FormatAirflow:
		var dag airflowDAG
		if tryUnmarshal(data, &dag) == nil {
			return len(dag.Tasks)
		}
	case FormatArgo:
		var aw argoWorkflow
		if tryUnmarshal(data, &aw) == nil {
			return len(aw.Spec.Templates)
		}
	case FormatGitHubActions:
		var gw githubWorkflow
		if tryUnmarshal(data, &gw) == nil {
			return len(gw.Jobs)
		}
	}
	return 0
}

func verifyDependencies(wf foundryWorkflow) bool {
	stepIDs := make(map[string]bool)
	for _, step := range wf.Steps {
		stepIDs[step.ID] = true
	}
	for _, step := range wf.Steps {
		for _, dep := range step.Dependencies {
			if !stepIDs[dep] {
				return false
			}
		}
	}
	return true
}

func getExtensions(format SourceFormat) []string {
	switch format {
	case FormatTemporal:
		return []string{".go", ".py", ".ts", ".json", ".yaml", ".yml"}
	case FormatAirflow:
		return []string{".py", ".json", ".yaml", ".yml"}
	case FormatArgo:
		return []string{".yaml", ".yml", ".json"}
	case FormatGitHubActions:
		return []string{".yaml", ".yml"}
	default:
		return []string{".yaml", ".yml", ".json"}
	}
}

// GoTemporalConverter converts Go Temporal workflow source code patterns.
type GoTemporalConverter struct{}

// ExtractWorkflowDef extracts a workflow definition from Go Temporal source.
func (c *GoTemporalConverter) ExtractWorkflowDef(goSource string) (*temporalWorkflow, []string) {
	wf := &temporalWorkflow{}
	var warnings []string

	// Extract workflow name from function signatures
	re := regexp.MustCompile(`func\s+(\w+)\s*\(ctx workflow\.Context`)
	matches := re.FindStringSubmatch(goSource)
	if len(matches) > 1 {
		wf.Name = matches[1]
	}

	// Extract activity calls
	activityRe := regexp.MustCompile(`workflow\.ExecuteActivity\(ctx,\s*(\w+)`)
	actMatches := activityRe.FindAllStringSubmatch(goSource, -1)
	for _, match := range actMatches {
		if len(match) > 1 {
			wf.Activities = append(wf.Activities, temporalActivity{
				Name: match[1],
				Type: "cpu",
			})
		}
	}

	if wf.Name == "" {
		wf.Name = "unnamed-workflow"
		warnings = append(warnings, "Could not detect workflow name from Go source")
	}

	return wf, warnings
}

// ConvertGoSource converts Go Temporal source code to Foundry YAML.
func (c *GoTemporalConverter) ConvertGoSource(goSource string) (*MigrationResult, error) {
	wf, extractWarnings := c.ExtractWorkflowDef(goSource)

	data, err := json.Marshal(wf)
	if err != nil {
		return nil, fmt.Errorf("marshaling extracted workflow: %w", err)
	}

	result, err := MigrateWithValidation(FormatTemporal, data)
	if err != nil {
		return nil, err
	}

	result.SourceLanguage = "go"
	result.Warnings = append(result.Warnings, extractWarnings...)

	return result, nil
}
