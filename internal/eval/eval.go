// Package eval provides a built-in evaluation framework for assessing LLM output
// quality using configurable metrics (BLEU, ROUGE, semantic similarity, LLM-as-judge)
// and gating workflow progression on quality thresholds.
package eval

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"math"
	"strings"
	"sync"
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

// computeBLEU calculates a simplified BLEU score (unigram precision).
func computeBLEU(output, reference string) (float64, string, error) {
	if reference == "" {
		return 0, "no reference provided", fmt.Errorf("BLEU requires a reference")
	}

	outTokens := tokenize(output)
	refTokens := tokenize(reference)

	if len(outTokens) == 0 {
		return 0, "empty output", nil
	}

	refCounts := make(map[string]int)
	for _, t := range refTokens {
		refCounts[t]++
	}

	matches := 0
	for _, t := range outTokens {
		if refCounts[t] > 0 {
			matches++
			refCounts[t]--
		}
	}

	precision := float64(matches) / float64(len(outTokens))

	// Brevity penalty
	bp := 1.0
	if len(outTokens) < len(refTokens) {
		bp = math.Exp(1 - float64(len(refTokens))/float64(len(outTokens)))
	}

	score := bp * precision
	return score, fmt.Sprintf("precision=%.3f bp=%.3f matches=%d/%d", precision, bp, matches, len(outTokens)), nil
}

// computeROUGE calculates ROUGE-L (longest common subsequence) F1 score.
func computeROUGE(output, reference string) (float64, string, error) {
	if reference == "" {
		return 0, "no reference provided", fmt.Errorf("ROUGE requires a reference")
	}

	outTokens := tokenize(output)
	refTokens := tokenize(reference)

	if len(outTokens) == 0 || len(refTokens) == 0 {
		return 0, "empty output or reference", nil
	}

	lcsLen := longestCommonSubsequence(outTokens, refTokens)
	precision := float64(lcsLen) / float64(len(outTokens))
	recall := float64(lcsLen) / float64(len(refTokens))

	if precision+recall == 0 {
		return 0, "no overlap", nil
	}

	f1 := 2 * precision * recall / (precision + recall)
	return f1, fmt.Sprintf("lcs=%d precision=%.3f recall=%.3f", lcsLen, precision, recall), nil
}

func longestCommonSubsequence(a, b []string) int {
	m, n := len(a), len(b)
	dp := make([][]int, m+1)
	for i := range dp {
		dp[i] = make([]int, n+1)
	}
	for i := 1; i <= m; i++ {
		for j := 1; j <= n; j++ {
			if a[i-1] == b[j-1] {
				dp[i][j] = dp[i-1][j-1] + 1
			} else {
				dp[i][j] = max(dp[i-1][j], dp[i][j-1])
			}
		}
	}
	return dp[m][n]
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

func computeExactMatch(output, reference string) (float64, string, error) {
	if strings.TrimSpace(output) == strings.TrimSpace(reference) {
		return 1.0, "exact match", nil
	}
	return 0.0, "no match", nil
}

func computeContains(output string, config map[string]interface{}) (float64, string, error) {
	keywords, ok := config["keywords"].([]interface{})
	if !ok || len(keywords) == 0 {
		return 0, "no keywords configured", fmt.Errorf("contains metric requires keywords config")
	}

	matches := 0
	lower := strings.ToLower(output)
	for _, kw := range keywords {
		if s, ok := kw.(string); ok && strings.Contains(lower, strings.ToLower(s)) {
			matches++
		}
	}

	score := float64(matches) / float64(len(keywords))
	return score, fmt.Sprintf("%d/%d keywords found", matches, len(keywords)), nil
}

func computeJSONValid(output string) (float64, string, error) {
	var js json.RawMessage
	if err := json.Unmarshal([]byte(strings.TrimSpace(output)), &js); err != nil {
		return 0.0, "invalid JSON", nil
	}
	return 1.0, "valid JSON", nil
}

func computeLengthRange(output string, config map[string]interface{}) (float64, string, error) {
	minLen := 0
	maxLen := math.MaxInt32
	if v, ok := config["min"].(float64); ok {
		minLen = int(v)
	}
	if v, ok := config["max"].(float64); ok {
		maxLen = int(v)
	}

	length := len(output)
	if length >= minLen && length <= maxLen {
		return 1.0, fmt.Sprintf("length %d within [%d, %d]", length, minLen, maxLen), nil
	}
	return 0.0, fmt.Sprintf("length %d outside [%d, %d]", length, minLen, maxLen), nil
}

func tokenize(text string) []string {
	text = strings.ToLower(text)
	return strings.Fields(text)
}

func clampScore(score float64) float64 {
	if score < 0 {
		return 0
	}
	if score > 1 {
		return 1
	}
	return score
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

// EvalDashboard tracks evaluation scores over time for trend analysis.
type EvalDashboard struct {
	mu      sync.RWMutex
	records map[string][]EvalRecord // workflowID → evaluation records
	maxSize int
}

// EvalRecord stores evaluation results with version context.
type EvalRecord struct {
	WorkflowID    string      `json:"workflow_id"`
	Version       string      `json:"version"`
	ExecutionID   string      `json:"execution_id"`
	StepID        string      `json:"step_id"`
	Result        *EvalResult `json:"result"`
	RecordedAt    time.Time   `json:"recorded_at"`
}

// NewEvalDashboard creates a new eval dashboard.
func NewEvalDashboard(maxSize int) *EvalDashboard {
	if maxSize <= 0 {
		maxSize = 10000
	}
	return &EvalDashboard{
		records: make(map[string][]EvalRecord),
		maxSize: maxSize,
	}
}

// Record stores an evaluation result.
func (d *EvalDashboard) Record(workflowID, version, executionID, stepID string, result *EvalResult) {
	d.mu.Lock()
	defer d.mu.Unlock()

	record := EvalRecord{
		WorkflowID:  workflowID,
		Version:     version,
		ExecutionID: executionID,
		StepID:      stepID,
		Result:      result,
		RecordedAt:  time.Now().UTC(),
	}

	recs := d.records[workflowID]
	if len(recs) >= d.maxSize {
		recs = recs[1:]
	}
	d.records[workflowID] = append(recs, record)
}

// GetHistory returns evaluation history for a workflow.
func (d *EvalDashboard) GetHistory(workflowID string) []EvalRecord {
	d.mu.RLock()
	defer d.mu.RUnlock()
	recs := d.records[workflowID]
	result := make([]EvalRecord, len(recs))
	copy(result, recs)
	return result
}

// AverageScore computes the average overall score for a workflow.
func (d *EvalDashboard) AverageScore(workflowID string) float64 {
	d.mu.RLock()
	defer d.mu.RUnlock()

	recs := d.records[workflowID]
	if len(recs) == 0 {
		return 0
	}

	total := 0.0
	for _, r := range recs {
		total += r.Result.OverallScore
	}
	return total / float64(len(recs))
}

// CompareVersions returns average scores grouped by version.
func (d *EvalDashboard) CompareVersions(workflowID string) map[string]float64 {
	d.mu.RLock()
	defer d.mu.RUnlock()

	versionScores := make(map[string][]float64)
	for _, r := range d.records[workflowID] {
		versionScores[r.Version] = append(versionScores[r.Version], r.Result.OverallScore)
	}

	result := make(map[string]float64)
	for version, scores := range versionScores {
		total := 0.0
		for _, s := range scores {
			total += s
		}
		result[version] = total / float64(len(scores))
	}
	return result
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
