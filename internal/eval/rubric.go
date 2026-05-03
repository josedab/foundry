package eval

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"sort"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

// RubricConfig defines a YAML-based evaluation rubric.
type RubricConfig struct {
	Name        string       `yaml:"name"`
	Description string       `yaml:"description,omitempty"`
	Version     string       `yaml:"version,omitempty"`
	Criteria    []Criterion  `yaml:"criteria"`
	QualityGate *QualityGate `yaml:"quality_gate,omitempty"`
}

// Criterion is a single evaluation dimension in a rubric.
type Criterion struct {
	Name        string  `yaml:"name"`
	Description string  `yaml:"description,omitempty"`
	MetricType  string  `yaml:"metric"` // bleu, rouge, exact_match, contains, json_valid, length_range, llm_judge
	Weight      float64 `yaml:"weight"`
	Threshold   float64 `yaml:"threshold,omitempty"`
	Reference   string  `yaml:"reference,omitempty"`
	Keywords    string  `yaml:"keywords,omitempty"`
	MinLength   int     `yaml:"min_length,omitempty"`
	MaxLength   int     `yaml:"max_length,omitempty"`
	Prompt      string  `yaml:"prompt,omitempty"` // for llm_judge
}

// QualityGate defines pass/fail criteria for CI integration.
type QualityGate struct {
	MinOverallScore   float64           `yaml:"min_overall_score"`
	MinCriteriaScores map[string]float64 `yaml:"min_criteria_scores,omitempty"`
	FailAction        string            `yaml:"fail_action"` // fail, warn
	MaxRegressionPct  float64           `yaml:"max_regression_pct,omitempty"`
}

// RubricResult is the output of evaluating against a rubric.
type RubricResult struct {
	RubricName     string           `json:"rubric_name"`
	OverallScore   float64          `json:"overall_score"`
	Passed         bool             `json:"passed"`
	CriteriaResults []CriterionResult `json:"criteria_results"`
	GateResult     *GateResult      `json:"gate_result,omitempty"`
	EvaluatedAt    time.Time        `json:"evaluated_at"`
}

// CriterionResult is the result of evaluating a single criterion.
type CriterionResult struct {
	Name      string  `json:"name"`
	Score     float64 `json:"score"`
	Passed    bool    `json:"passed"`
	Threshold float64 `json:"threshold"`
	Weight    float64 `json:"weight"`
	Message   string  `json:"message,omitempty"`
}

// GateResult is the result of the quality gate check.
type GateResult struct {
	Passed  bool     `json:"passed"`
	Reasons []string `json:"reasons,omitempty"`
}

// LoadRubric loads a rubric from a YAML file.
func LoadRubric(path string) (*RubricConfig, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("reading rubric file: %w", err)
	}

	var rubric RubricConfig
	if err := yaml.Unmarshal(data, &rubric); err != nil {
		return nil, fmt.Errorf("parsing rubric: %w", err)
	}

	if rubric.Name == "" {
		return nil, fmt.Errorf("rubric name is required")
	}
	if len(rubric.Criteria) == 0 {
		return nil, fmt.Errorf("rubric must have at least one criterion")
	}

	return &rubric, nil
}

// EvaluateWithRubric evaluates output against a rubric.
func EvaluateWithRubric(rubric *RubricConfig, output string, logger *slog.Logger) *RubricResult {
	result := &RubricResult{
		RubricName:  rubric.Name,
		Passed:      true,
		EvaluatedAt: time.Now().UTC(),
	}

	var totalWeight float64
	var weightedSum float64

	for _, criterion := range rubric.Criteria {
		cr := evaluateCriterion(criterion, output)
		result.CriteriaResults = append(result.CriteriaResults, cr)

		weight := criterion.Weight
		if weight <= 0 {
			weight = 1.0
		}
		totalWeight += weight
		weightedSum += cr.Score * weight

		if !cr.Passed {
			result.Passed = false
		}
	}

	if totalWeight > 0 {
		result.OverallScore = weightedSum / totalWeight
	}

	// Quality gate check
	if rubric.QualityGate != nil {
		gate := checkQualityGate(rubric.QualityGate, result)
		result.GateResult = gate
		if !gate.Passed && rubric.QualityGate.FailAction == "fail" {
			result.Passed = false
		}
	}

	return result
}

func evaluateCriterion(c Criterion, output string) CriterionResult {
	cr := CriterionResult{
		Name:      c.Name,
		Threshold: c.Threshold,
		Weight:    c.Weight,
		Passed:    true,
	}

	var score float64
	var msg string
	var err error

	switch c.MetricType {
	case "bleu":
		score, msg, err = computeBLEU(output, c.Reference)
	case "rouge":
		score, msg, err = computeROUGE(output, c.Reference)
	case "exact_match":
		score, msg, err = computeExactMatch(output, c.Reference)
	case "contains":
		cfg := map[string]interface{}{"keywords": c.Keywords}
		score, msg, err = computeContains(output, cfg)
	case "json_valid":
		score, msg, err = computeJSONValid(output)
	case "length_range":
		cfg := map[string]interface{}{}
		if c.MinLength > 0 {
			cfg["min"] = c.MinLength
		}
		if c.MaxLength > 0 {
			cfg["max"] = c.MaxLength
		}
		score, msg, err = computeLengthRange(output, cfg)
	default:
		score = 0
		msg = fmt.Sprintf("unknown metric type: %s", c.MetricType)
	}

	cr.Score = score
	if msg != "" {
		cr.Message = msg
	}
	if err != nil {
		cr.Message = err.Error()
		cr.Score = 0
	}

	if c.Threshold > 0 && cr.Score < c.Threshold {
		cr.Passed = false
		if cr.Message == "" {
			cr.Message = fmt.Sprintf("score %.3f below threshold %.3f", cr.Score, c.Threshold)
		}
	}

	return cr
}

func checkQualityGate(gate *QualityGate, result *RubricResult) *GateResult {
	gr := &GateResult{Passed: true}

	if result.OverallScore < gate.MinOverallScore {
		gr.Passed = false
		gr.Reasons = append(gr.Reasons,
			fmt.Sprintf("overall score %.3f below minimum %.3f", result.OverallScore, gate.MinOverallScore))
	}

	for _, cr := range result.CriteriaResults {
		if minScore, ok := gate.MinCriteriaScores[cr.Name]; ok {
			if cr.Score < minScore {
				gr.Passed = false
				gr.Reasons = append(gr.Reasons,
					fmt.Sprintf("criterion %q score %.3f below minimum %.3f", cr.Name, cr.Score, minScore))
			}
		}
	}

	return gr
}

// ModelComparison compares multiple models on the same evaluation task.
type ModelComparison struct {
	Task    string              `json:"task"`
	Results []ModelCompareEntry `json:"results"`
}

// ModelCompareEntry is a single model's result.
type ModelCompareEntry struct {
	Model        string  `json:"model"`
	Provider     string  `json:"provider"`
	Score        float64 `json:"score"`
	LatencyMs    int64   `json:"latency_ms"`
	CostUSD      float64 `json:"cost_usd"`
	InputTokens  int     `json:"input_tokens"`
	OutputTokens int     `json:"output_tokens"`
	Output       string  `json:"output,omitempty"`
}

// CompareModels evaluates multiple models against the same rubric.
func CompareModels(ctx context.Context, rubric *RubricConfig, models []string, prompt string,
	callFn func(ctx context.Context, model, prompt string) (output string, latencyMs int64, costUSD float64, inputTokens, outputTokens int, err error),
	logger *slog.Logger,
) (*ModelComparison, error) {

	comparison := &ModelComparison{Task: rubric.Name}

	for _, model := range models {
		output, latencyMs, costUSD, inputTokens, outputTokens, err := callFn(ctx, model, prompt)
		if err != nil {
			logger.Warn("model evaluation failed",
				slog.String("model", model),
				slog.String("error", err.Error()))
			comparison.Results = append(comparison.Results, ModelCompareEntry{
				Model: model,
				Score: 0,
			})
			continue
		}

		result := EvaluateWithRubric(rubric, output, logger)

		comparison.Results = append(comparison.Results, ModelCompareEntry{
			Model:        model,
			Score:        result.OverallScore,
			LatencyMs:    latencyMs,
			CostUSD:      costUSD,
			InputTokens:  inputTokens,
			OutputTokens: outputTokens,
			Output:       output,
		})
	}

	// Sort by score descending
	sort.Slice(comparison.Results, func(i, j int) bool {
		return comparison.Results[i].Score > comparison.Results[j].Score
	})

	return comparison, nil
}

// FormatRubricResult formats a rubric evaluation for terminal output.
func FormatRubricResult(result *RubricResult) string {
	var sb strings.Builder

	icon := "✓"
	if !result.Passed {
		icon = "✗"
	}

	sb.WriteString(fmt.Sprintf("\n%s Rubric: %s (score: %.3f)\n\n", icon, result.RubricName, result.OverallScore))

	for _, cr := range result.CriteriaResults {
		crIcon := "✓"
		if !cr.Passed {
			crIcon = "✗"
		}
		sb.WriteString(fmt.Sprintf("  %s %-20s score=%.3f weight=%.1f", crIcon, cr.Name, cr.Score, cr.Weight))
		if cr.Threshold > 0 {
			sb.WriteString(fmt.Sprintf(" threshold=%.3f", cr.Threshold))
		}
		if cr.Message != "" {
			sb.WriteString(fmt.Sprintf("  (%s)", cr.Message))
		}
		sb.WriteString("\n")
	}

	if result.GateResult != nil {
		sb.WriteString("\n  Quality Gate: ")
		if result.GateResult.Passed {
			sb.WriteString("PASSED\n")
		} else {
			sb.WriteString("FAILED\n")
			for _, reason := range result.GateResult.Reasons {
				sb.WriteString(fmt.Sprintf("    → %s\n", reason))
			}
		}
	}

	return sb.String()
}

// FormatComparison formats a model comparison for terminal output.
func FormatComparison(comp *ModelComparison) string {
	var sb strings.Builder

	sb.WriteString(fmt.Sprintf("\nModel Comparison: %s\n\n", comp.Task))
	sb.WriteString(fmt.Sprintf("  %-30s %8s %10s %10s\n", "Model", "Score", "Latency", "Cost"))
	sb.WriteString(fmt.Sprintf("  %-30s %8s %10s %10s\n", strings.Repeat("-", 30), "--------", "----------", "----------"))

	for _, entry := range comp.Results {
		sb.WriteString(fmt.Sprintf("  %-30s %8.3f %8dms $%8.4f\n",
			entry.Model, entry.Score, entry.LatencyMs, entry.CostUSD))
	}

	return sb.String()
}

// CIReport generates a CI-compatible report (exit code based).
type CIReport struct {
	Passed     bool            `json:"passed"`
	Results    []RubricResult  `json:"results"`
	Summary    string          `json:"summary"`
	ExitCode   int             `json:"exit_code"`
}

// GenerateCIReport creates a CI report from multiple rubric evaluations.
func GenerateCIReport(results []RubricResult) *CIReport {
	report := &CIReport{Passed: true}

	passed := 0
	failed := 0
	for _, r := range results {
		report.Results = append(report.Results, r)
		if r.Passed {
			passed++
		} else {
			failed++
			report.Passed = false
		}
	}

	report.Summary = fmt.Sprintf("%d/%d evaluations passed", passed, passed+failed)
	if report.Passed {
		report.ExitCode = 0
	} else {
		report.ExitCode = 1
	}

	return report
}

// FormatCIReport formats a CI report as JSON for CI systems.
func FormatCIReport(report *CIReport) string {
	data, _ := json.MarshalIndent(report, "", "  ")
	return string(data)
}
