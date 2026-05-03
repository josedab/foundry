// Package eval provides a built-in evaluation framework for assessing LLM output
// quality using configurable metrics (BLEU, ROUGE, semantic similarity, LLM-as-judge)
// and gating workflow progression on quality thresholds.
package eval

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/foundry-ai/foundry/internal/configutil"
	"github.com/foundry-ai/foundry/internal/llm"
)

// MetricType defines the type of evaluation metric.
type MetricType string

const (
	MetricBLEU               MetricType = "bleu"
	MetricROUGE              MetricType = "rouge"
	MetricSemanticSimilarity MetricType = "semantic_similarity"
	MetricLLMJudge           MetricType = "llm_judge"
	MetricExactMatch         MetricType = "exact_match"
	MetricContains           MetricType = "contains"
	MetricJSONValid          MetricType = "json_valid"
	MetricLengthRange        MetricType = "length_range"
)

// EvalConfig configures an evaluation step.
type EvalConfig struct {
	Metrics          []MetricConfig `yaml:"metrics" json:"metrics"`
	QualityThreshold float64        `yaml:"quality_threshold" json:"quality_threshold"`
	Reference        string         `yaml:"reference,omitempty" json:"reference,omitempty"`
	FailAction       string         `yaml:"fail_action,omitempty" json:"fail_action,omitempty"` // block, warn, retry
	JudgeModel       string         `yaml:"judge_model,omitempty" json:"judge_model,omitempty"`
}

// MetricConfig configures a single evaluation metric.
type MetricConfig struct {
	Type      MetricType             `yaml:"type" json:"type"`
	Weight    float64                `yaml:"weight,omitempty" json:"weight,omitempty"`
	Threshold float64                `yaml:"threshold,omitempty" json:"threshold,omitempty"`
	Config    map[string]interface{} `yaml:"config,omitempty" json:"config,omitempty"`
}

// EvalResult holds the complete evaluation result.
type EvalResult struct {
	OverallScore  float64        `json:"overall_score"`
	Passed        bool           `json:"passed"`
	Threshold     float64        `json:"threshold"`
	MetricResults []MetricResult `json:"metric_results"`
	Timestamp     time.Time      `json:"timestamp"`
}

// MetricResult holds a single metric's evaluation result.
type MetricResult struct {
	Type   MetricType `json:"type"`
	Score  float64    `json:"score"`
	Passed bool       `json:"passed"`
	Detail string     `json:"detail,omitempty"`
}

// Evaluator runs evaluation metrics against LLM output.
type Evaluator struct {
	registry *llm.Registry
	logger   *slog.Logger
}

// NewEvaluator creates a new evaluator.
func NewEvaluator(registry *llm.Registry, logger *slog.Logger) *Evaluator {
	return &Evaluator{registry: registry, logger: logger}
}

// Evaluate runs all configured metrics and returns the aggregated result.
func (e *Evaluator) Evaluate(ctx context.Context, config *EvalConfig, output, reference string) (*EvalResult, error) {
	if len(config.Metrics) == 0 {
		return nil, fmt.Errorf("at least one metric is required")
	}

	if reference == "" {
		reference = config.Reference
	}

	results := make([]MetricResult, len(config.Metrics))
	totalWeight := 0.0
	weightedScore := 0.0

	for i, mc := range config.Metrics {
		weight := mc.Weight
		if weight <= 0 {
			weight = 1.0
		}

		score, detail, err := e.evaluateMetric(ctx, mc, output, reference)
		if err != nil {
			results[i] = MetricResult{
				Type:   mc.Type,
				Score:  0,
				Passed: false,
				Detail: fmt.Sprintf("error: %s", err.Error()),
			}
		} else {
			passed := true
			if mc.Threshold > 0 {
				passed = score >= mc.Threshold
			}
			results[i] = MetricResult{
				Type:   mc.Type,
				Score:  score,
				Passed: passed,
				Detail: detail,
			}
		}

		totalWeight += weight
		weightedScore += results[i].Score * weight
	}

	overallScore := weightedScore / totalWeight
	threshold := config.QualityThreshold
	if threshold <= 0 {
		threshold = 0.5
	}

	return &EvalResult{
		OverallScore:  overallScore,
		Passed:        overallScore >= threshold,
		Threshold:     threshold,
		MetricResults: results,
		Timestamp:     time.Now().UTC(),
	}, nil
}

// evaluateMetric runs a single metric.
func (e *Evaluator) evaluateMetric(ctx context.Context, mc MetricConfig, output, reference string) (float64, string, error) {
	switch mc.Type {
	case MetricBLEU:
		return computeBLEU(output, reference)
	case MetricROUGE:
		return computeROUGE(output, reference)
	case MetricSemanticSimilarity:
		return e.computeSemanticSimilarity(ctx, mc, output, reference)
	case MetricLLMJudge:
		return e.computeLLMJudge(ctx, mc, output, reference)
	case MetricExactMatch:
		return computeExactMatch(output, reference)
	case MetricContains:
		return computeContains(output, mc.Config)
	case MetricJSONValid:
		return computeJSONValid(output)
	case MetricLengthRange:
		return computeLengthRange(output, mc.Config)
	default:
		return 0, "", fmt.Errorf("unknown metric type: %s", mc.Type)
	}
}

// computeSemanticSimilarity uses an LLM to judge similarity.
func (e *Evaluator) computeSemanticSimilarity(ctx context.Context, mc MetricConfig, output, reference string) (float64, string, error) {
	if reference == "" {
		return 0, "no reference", fmt.Errorf("semantic similarity requires a reference")
	}

	judgeModel, _ := mc.Config["model"].(string)
	if judgeModel == "" {
		judgeModel = "openai/gpt-4o-mini"
	}

	prompt := fmt.Sprintf(
		`Rate the semantic similarity between these two texts on a scale of 0.0 to 1.0.
Reply ONLY with a JSON object: {"score": <float>, "reasoning": "..."}

Text A: %s

Text B: %s`, output, reference)

	resp, err := e.registry.Call(ctx, &llm.Request{
		Model:       judgeModel,
		Messages:    []llm.Message{{Role: "user", Content: prompt}},
		MaxTokens:   256,
		Temperature: 0.0,
	})
	if err != nil {
		return 0, "", fmt.Errorf("LLM call failed: %w", err)
	}

	var result struct {
		Score     float64 `json:"score"`
		Reasoning string  `json:"reasoning"`
	}
	if err := json.Unmarshal([]byte(resp.Content), &result); err != nil {
		return 0, resp.Content, fmt.Errorf("failed to parse similarity score: %w", err)
	}

	return clampScore(result.Score), result.Reasoning, nil
}

// computeLLMJudge uses an LLM to evaluate output quality.
func (e *Evaluator) computeLLMJudge(ctx context.Context, mc MetricConfig, output, reference string) (float64, string, error) {
	judgeModel, _ := mc.Config["model"].(string)
	if judgeModel == "" {
		judgeModel = "openai/gpt-4o-mini"
	}

	criteria, _ := mc.Config["criteria"].(string)
	if criteria == "" {
		criteria = "accuracy, completeness, clarity, and relevance"
	}

	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("Evaluate the following output on these criteria: %s\n\n", criteria))
	sb.WriteString(fmt.Sprintf("Output:\n%s\n\n", output))
	if reference != "" {
		sb.WriteString(fmt.Sprintf("Expected/Reference:\n%s\n\n", reference))
	}
	sb.WriteString(`Reply ONLY with a JSON object: {"score": <0.0-1.0>, "reasoning": "..."}`)

	resp, err := e.registry.Call(ctx, &llm.Request{
		Model:       judgeModel,
		Messages:    []llm.Message{{Role: "user", Content: sb.String()}},
		MaxTokens:   512,
		Temperature: 0.1,
	})
	if err != nil {
		return 0, "", fmt.Errorf("LLM judge call failed: %w", err)
	}

	var result struct {
		Score     float64 `json:"score"`
		Reasoning string  `json:"reasoning"`
	}
	if err := json.Unmarshal([]byte(resp.Content), &result); err != nil {
		return 0, resp.Content, fmt.Errorf("failed to parse judge score: %w", err)
	}

	return clampScore(result.Score), result.Reasoning, nil
}

// ParseConfig extracts EvalConfig from a step's config map.
func ParseConfig(config map[string]interface{}) (*EvalConfig, error) {
	ec := &EvalConfig{}

	if threshold, ok := config["quality_threshold"].(float64); ok {
		ec.QualityThreshold = threshold
	}
	ec.Reference = configutil.String(config, "reference", "")
	ec.FailAction = configutil.String(config, "fail_action", "")
	ec.JudgeModel = configutil.String(config, "judge_model", "")

	metricsRaw, ok := config["metrics"]
	if !ok {
		return nil, fmt.Errorf("eval config requires 'metrics' list")
	}

	metricsList, ok := metricsRaw.([]interface{})
	if !ok {
		return nil, fmt.Errorf("'metrics' must be a list")
	}

	for _, item := range metricsList {
		mc := MetricConfig{Weight: 1.0}
		switch v := item.(type) {
		case string:
			mc.Type = MetricType(v)
		case map[string]interface{}:
			if t, ok := v["type"].(string); ok {
				mc.Type = MetricType(t)
			}
			if w, ok := v["weight"].(float64); ok {
				mc.Weight = w
			}
			if th, ok := v["threshold"].(float64); ok {
				mc.Threshold = th
			}
			if cfg, ok := v["config"].(map[string]interface{}); ok {
				mc.Config = cfg
			}
		default:
			return nil, fmt.Errorf("invalid metric entry")
		}
		ec.Metrics = append(ec.Metrics, mc)
	}

	return ec, nil
}

// Validate checks the eval config for correctness.
func (c *EvalConfig) Validate() error {
	if len(c.Metrics) == 0 {
		return fmt.Errorf("at least one metric is required")
	}
	for _, m := range c.Metrics {
		switch m.Type {
		case MetricBLEU, MetricROUGE, MetricSemanticSimilarity, MetricLLMJudge,
			MetricExactMatch, MetricContains, MetricJSONValid, MetricLengthRange:
		default:
			return fmt.Errorf("unknown metric type: %s", m.Type)
		}
	}
	if c.QualityThreshold < 0 || c.QualityThreshold > 1 {
		return fmt.Errorf("quality_threshold must be between 0 and 1")
	}
	switch c.FailAction {
	case "", "block", "warn", "retry":
	default:
		return fmt.Errorf("unknown fail_action: %s", c.FailAction)
	}
	return nil
}
