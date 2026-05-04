package migrate

import (
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"gopkg.in/yaml.v3"
)

// ---------------------------------------------------------------------------
// BatchConverter
// ---------------------------------------------------------------------------

// BatchConverter processes entire Go modules / projects that use Temporal,
// converting every discoverable workflow to Foundry YAML.
type BatchConverter struct {
	mu     sync.RWMutex
	logger *slog.Logger
	config BatchConfig
	stats  BatchStats
}

// BatchConfig controls how a batch conversion is executed.
type BatchConfig struct {
	Logger *slog.Logger
	// OutputDir is where generated YAML files are written. Empty means dry-run.
	OutputDir string
	// Recursive controls whether subdirectories are scanned.
	Recursive bool
	// ExcludePatterns is a list of directory names to skip (e.g. "vendor").
	ExcludePatterns []string
}

func (c *BatchConfig) logger() *slog.Logger {
	if c != nil && c.Logger != nil {
		return c.Logger
	}
	return slog.Default()
}

// BatchStats tracks aggregate metrics across a batch run.
type BatchStats struct {
	TotalFiles         int
	TemporalFiles      int
	WorkflowsConverted int
	ActivitiesFound    int
	Errors             int
	Duration           time.Duration
}

// NewBatchConverter creates a new BatchConverter.
func NewBatchConverter(cfg BatchConfig) *BatchConverter {
	return &BatchConverter{
		logger: cfg.logger(),
		config: cfg,
	}
}

// ConvertProject scans a project root and converts all Temporal workflows.
func (b *BatchConverter) ConvertProject(root string) (*BatchResult, error) {
	start := time.Now()

	plan, err := b.GeneratePlan(root)
	if err != nil {
		return nil, fmt.Errorf("generating migration plan: %w", err)
	}

	result := &BatchResult{
		ID:        uuid.New().String(),
		Root:      root,
		StartedAt: start,
	}

	converter := NewTemporalConverter()

	for i := range plan.Entries {
		entry := &plan.Entries[i]

		convResult, convErr := converter.ConvertFile(entry.SourcePath)
		if convErr != nil {
			entry.Status = "error"
			entry.Error = convErr.Error()
			result.Warnings = append(result.Warnings, fmt.Sprintf("%s: %v", entry.SourcePath, convErr))
			b.mu.Lock()
			b.stats.Errors++
			b.mu.Unlock()
			continue
		}

		entry.Status = "converted"
		entry.WorkflowCount = len(convResult.Workflows)

		for _, wf := range convResult.Workflows {
			result.Workflows = append(result.Workflows, wf)

			if b.config.OutputDir != "" {
				outPath := filepath.Join(b.config.OutputDir, wf.Name+".yaml")
				if writeErr := os.MkdirAll(filepath.Dir(outPath), 0o755); writeErr != nil {
					result.Warnings = append(result.Warnings, fmt.Sprintf("mkdir %s: %v", outPath, writeErr))
					continue
				}
				if writeErr := os.WriteFile(outPath, []byte(wf.YAML), 0o644); writeErr != nil {
					result.Warnings = append(result.Warnings, fmt.Sprintf("write %s: %v", outPath, writeErr))
				}
			}

			b.mu.Lock()
			b.stats.WorkflowsConverted++
			b.mu.Unlock()
		}

		b.mu.Lock()
		b.stats.ActivitiesFound += convResult.Stats.ActivitiesFound
		b.mu.Unlock()

		result.Warnings = append(result.Warnings, convResult.Warnings...)
	}

	result.Plan = *plan
	result.FinishedAt = time.Now()
	result.Stats = b.currentStats()
	result.Stats.Duration = result.FinishedAt.Sub(start)

	b.logger.Info("batch conversion complete",
		slog.String("root", root),
		slog.Int("workflows", result.Stats.WorkflowsConverted),
		slog.Int("errors", result.Stats.Errors))

	return result, nil
}

func (b *BatchConverter) currentStats() BatchStats {
	b.mu.RLock()
	defer b.mu.RUnlock()
	return b.stats
}

// BatchResult is the output of a full project conversion.
type BatchResult struct {
	ID         string
	Root       string
	Plan       MigrationPlan
	Workflows  []GeneratedWorkflow
	Warnings   []string
	Stats      BatchStats
	StartedAt  time.Time
	FinishedAt time.Time
}

// ---------------------------------------------------------------------------
// MigrationPlan
// ---------------------------------------------------------------------------

// MigrationPlan describes what will (or did) happen during a batch migration.
type MigrationPlan struct {
	ID      string              `yaml:"id"`
	Root    string              `yaml:"root"`
	Entries []MigrationPlanEntry `yaml:"entries"`
}

// MigrationPlanEntry is a single file in the migration plan.
type MigrationPlanEntry struct {
	SourcePath    string `yaml:"source_path"`
	Status        string `yaml:"status"` // pending, converted, skipped, error
	WorkflowCount int    `yaml:"workflow_count,omitempty"`
	Error         string `yaml:"error,omitempty"`
}

// GeneratePlan scans the project and returns a plan without executing.
func (b *BatchConverter) GeneratePlan(root string) (*MigrationPlan, error) {
	plan := &MigrationPlan{
		ID:   uuid.New().String(),
		Root: root,
	}

	err := filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return nil // skip unreadable entries
		}

		if info.IsDir() {
			if b.isExcluded(info.Name()) {
				return filepath.SkipDir
			}
			if !b.config.Recursive && path != root {
				return filepath.SkipDir
			}
			return nil
		}

		if filepath.Ext(path) != ".go" || strings.HasSuffix(path, "_test.go") {
			return nil
		}

		b.mu.Lock()
		b.stats.TotalFiles++
		b.mu.Unlock()

		data, readErr := os.ReadFile(path)
		if readErr != nil {
			return nil
		}
		if !strings.Contains(string(data), "go.temporal.io") {
			plan.Entries = append(plan.Entries, MigrationPlanEntry{
				SourcePath: path,
				Status:     "skipped",
			})
			return nil
		}

		b.mu.Lock()
		b.stats.TemporalFiles++
		b.mu.Unlock()

		plan.Entries = append(plan.Entries, MigrationPlanEntry{
			SourcePath: path,
			Status:     "pending",
		})
		return nil
	})

	return plan, err
}

func (b *BatchConverter) isExcluded(name string) bool {
	for _, pat := range b.config.ExcludePatterns {
		if strings.EqualFold(name, pat) {
			return true
		}
	}
	return false
}

// ---------------------------------------------------------------------------
// CompatibilityReport
// ---------------------------------------------------------------------------

// CompatibilityReport analyses a Temporal codebase and reports which
// patterns can be automatically migrated.
type CompatibilityReport struct {
	ID                  string               `yaml:"id" json:"id"`
	Root                string               `yaml:"root" json:"root"`
	TotalGoFiles        int                  `yaml:"total_go_files" json:"total_go_files"`
	TemporalFiles       int                  `yaml:"temporal_files" json:"temporal_files"`
	SupportedPatterns   []PatternMatch       `yaml:"supported_patterns" json:"supported_patterns"`
	UnsupportedPatterns []PatternMatch       `yaml:"unsupported_patterns" json:"unsupported_patterns"`
	Score               float64              `yaml:"score" json:"score"` // 0-100
	Files               []FileCompatibility  `yaml:"files" json:"files"`
}

// PatternMatch records a detected Temporal SDK usage pattern.
type PatternMatch struct {
	Pattern  string `yaml:"pattern" json:"pattern"`
	Count    int    `yaml:"count" json:"count"`
	FilePath string `yaml:"file_path,omitempty" json:"file_path,omitempty"`
}

// FileCompatibility summarises one file's migration readiness.
type FileCompatibility struct {
	Path       string  `yaml:"path" json:"path"`
	Supported  int     `yaml:"supported" json:"supported"`
	Unsupported int    `yaml:"unsupported" json:"unsupported"`
	Score      float64 `yaml:"score" json:"score"`
}

// supportedPatternDefs are Temporal patterns we can convert.
var supportedPatternDefs = []string{
	"ExecuteActivity",
	"ExecuteChildWorkflow",
	"workflow.Sleep",
	"workflow.NewTimer",
	"RetryPolicy",
	"ActivityOptions",
}

// unsupportedPatternDefs are patterns we cannot yet convert.
var unsupportedPatternDefs = []string{
	"ContinueAsNew",
	"SideEffect",
	"MutableSideEffect",
	"workflow.GetVersion",
	"Selectors",
	"workflow.Go",
}

// AnalyzeCompatibility scans a project and returns a compatibility report.
func AnalyzeCompatibility(root string, recursive bool) (*CompatibilityReport, error) {
	report := &CompatibilityReport{
		ID:   uuid.New().String(),
		Root: root,
	}

	supportedCounts := make(map[string]int)
	unsupportedCounts := make(map[string]int)

	err := filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return nil
		}
		if info.IsDir() {
			if !recursive && path != root {
				return filepath.SkipDir
			}
			base := filepath.Base(path)
			if base == "vendor" || base == ".git" || base == "node_modules" {
				return filepath.SkipDir
			}
			return nil
		}
		if filepath.Ext(path) != ".go" || strings.HasSuffix(path, "_test.go") {
			return nil
		}

		report.TotalGoFiles++

		data, readErr := os.ReadFile(path)
		if readErr != nil {
			return nil
		}
		content := string(data)
		if !strings.Contains(content, "go.temporal.io") {
			return nil
		}

		report.TemporalFiles++

		fc := FileCompatibility{Path: path}

		for _, pat := range supportedPatternDefs {
			count := strings.Count(content, pat)
			if count > 0 {
				supportedCounts[pat] += count
				fc.Supported += count
			}
		}

		for _, pat := range unsupportedPatternDefs {
			count := strings.Count(content, pat)
			if count > 0 {
				unsupportedCounts[pat] += count
				fc.Unsupported += count
			}
		}

		total := fc.Supported + fc.Unsupported
		if total > 0 {
			fc.Score = float64(fc.Supported) / float64(total) * 100
		} else {
			fc.Score = 100 // no patterns detected — trivially compatible
		}

		report.Files = append(report.Files, fc)
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("walking project: %w", err)
	}

	for pat, count := range supportedCounts {
		report.SupportedPatterns = append(report.SupportedPatterns, PatternMatch{
			Pattern: pat,
			Count:   count,
		})
	}
	for pat, count := range unsupportedCounts {
		report.UnsupportedPatterns = append(report.UnsupportedPatterns, PatternMatch{
			Pattern: pat,
			Count:   count,
		})
	}

	totalSupported := 0
	totalUnsupported := 0
	for _, c := range supportedCounts {
		totalSupported += c
	}
	for _, c := range unsupportedCounts {
		totalUnsupported += c
	}
	total := totalSupported + totalUnsupported
	if total > 0 {
		report.Score = float64(totalSupported) / float64(total) * 100
	} else if report.TemporalFiles > 0 {
		report.Score = 100
	}

	return report, nil
}

// ---------------------------------------------------------------------------
// Validation
// ---------------------------------------------------------------------------

// ValidateWorkflow checks that a generated Foundry workflow YAML is
// structurally valid.
func ValidateWorkflow(yamlContent string) []string {
	var issues []string

	var wf foundryWorkflow
	if err := yaml.Unmarshal([]byte(yamlContent), &wf); err != nil {
		return []string{fmt.Sprintf("invalid YAML: %v", err)}
	}

	if wf.Name == "" {
		issues = append(issues, "workflow name is empty")
	}
	if wf.Version == "" {
		issues = append(issues, "workflow version is empty")
	}
	if len(wf.Steps) == 0 {
		issues = append(issues, "workflow has no steps")
	}

	stepIDs := make(map[string]bool)
	for i, step := range wf.Steps {
		if step.ID == "" {
			issues = append(issues, fmt.Sprintf("step %d: id is empty", i))
		} else if stepIDs[step.ID] {
			issues = append(issues, fmt.Sprintf("step %d: duplicate id %q", i, step.ID))
		} else {
			stepIDs[step.ID] = true
		}

		if step.Type == "" {
			issues = append(issues, fmt.Sprintf("step %d (%s): type is empty", i, step.ID))
		}
		if step.Handler == "" {
			issues = append(issues, fmt.Sprintf("step %d (%s): handler is empty", i, step.ID))
		}

		for _, dep := range step.Dependencies {
			if !stepIDs[dep] {
				issues = append(issues, fmt.Sprintf("step %d (%s): dependency %q not defined before this step", i, step.ID, dep))
			}
		}
	}

	return issues
}
