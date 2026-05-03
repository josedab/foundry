package eval

import (
	"context"
	"fmt"
	"log/slog"
	"testing"

	"github.com/foundry-ai/foundry/internal/llm"
)

func TestBLEU(t *testing.T) {
	t.Parallel()
	score, detail, err := computeBLEU("the cat sat on the mat", "the cat is on the mat")
	if err != nil {
		t.Fatal(err)
	}
	if score < 0.5 || score > 1.0 {
		t.Errorf("expected BLEU score 0.5-1.0, got %f (%s)", score, detail)
	}
}

func TestBLEUEmptyReference(t *testing.T) {
	t.Parallel()
	_, _, err := computeBLEU("output", "")
	if err == nil {
		t.Error("expected error for empty reference")
	}
}

func TestROUGE(t *testing.T) {
	t.Parallel()
	score, detail, err := computeROUGE("the cat sat on the mat", "the cat is on the mat")
	if err != nil {
		t.Fatal(err)
	}
	if score < 0.5 || score > 1.0 {
		t.Errorf("expected ROUGE score 0.5-1.0, got %f (%s)", score, detail)
	}
}

func TestExactMatch(t *testing.T) {
	t.Parallel()
	score, _, _ := computeExactMatch("hello world", "hello world")
	if score != 1.0 {
		t.Error("exact match should score 1.0")
	}
	score, _, _ = computeExactMatch("hello", "world")
	if score != 0.0 {
		t.Error("non-match should score 0.0")
	}
}

func TestContains(t *testing.T) {
	t.Parallel()
	config := map[string]interface{}{
		"keywords": []interface{}{"paris", "france"},
	}
	score, detail, err := computeContains("Paris is the capital of France", config)
	if err != nil {
		t.Fatal(err)
	}
	if score != 1.0 {
		t.Errorf("expected 1.0, got %f (%s)", score, detail)
	}

	score, _, _ = computeContains("Berlin is a city", config)
	if score != 0.0 {
		t.Errorf("expected 0.0, got %f", score)
	}
}

func TestJSONValid(t *testing.T) {
	t.Parallel()
	score, _, _ := computeJSONValid(`{"key": "value"}`)
	if score != 1.0 {
		t.Error("valid JSON should score 1.0")
	}
	score, _, _ = computeJSONValid("not json")
	if score != 0.0 {
		t.Error("invalid JSON should score 0.0")
	}
}

func TestLengthRange(t *testing.T) {
	t.Parallel()
	config := map[string]interface{}{
		"min": float64(5),
		"max": float64(100),
	}
	score, _, _ := computeLengthRange("hello world", config)
	if score != 1.0 {
		t.Error("length in range should score 1.0")
	}
	score, _, _ = computeLengthRange("hi", config)
	if score != 0.0 {
		t.Error("length below min should score 0.0")
	}
}

func TestEvaluate(t *testing.T) {
	t.Parallel()
	evaluator := NewEvaluator(nil, slog.Default())
	config := &EvalConfig{
		Metrics: []MetricConfig{
			{Type: MetricExactMatch, Weight: 1.0},
			{Type: MetricJSONValid, Weight: 1.0},
		},
		QualityThreshold: 0.5,
	}

	result, err := evaluator.Evaluate(context.Background(), config, `{"answer": "hello"}`, `{"answer": "hello"}`)
	if err != nil {
		t.Fatal(err)
	}
	if !result.Passed {
		t.Error("expected evaluation to pass")
	}
	if result.OverallScore != 1.0 {
		t.Errorf("expected score 1.0, got %f", result.OverallScore)
	}
	if len(result.MetricResults) != 2 {
		t.Errorf("expected 2 metric results, got %d", len(result.MetricResults))
	}
}

func TestEvaluateFailsThreshold(t *testing.T) {
	t.Parallel()
	evaluator := NewEvaluator(nil, slog.Default())
	config := &EvalConfig{
		Metrics: []MetricConfig{
			{Type: MetricExactMatch, Weight: 1.0},
		},
		QualityThreshold: 0.9,
	}

	result, err := evaluator.Evaluate(context.Background(), config, "hello", "world")
	if err != nil {
		t.Fatal(err)
	}
	if result.Passed {
		t.Error("expected evaluation to fail threshold")
	}
}

func TestParseConfig(t *testing.T) {
	t.Parallel()
	config := map[string]interface{}{
		"quality_threshold": 0.8,
		"fail_action":       "block",
		"metrics": []interface{}{
			"exact_match",
			map[string]interface{}{
				"type":   "contains",
				"weight": 2.0,
				"config": map[string]interface{}{
					"keywords": []interface{}{"test"},
				},
			},
		},
	}

	ec, err := ParseConfig(config)
	if err != nil {
		t.Fatal(err)
	}
	if ec.QualityThreshold != 0.8 {
		t.Errorf("expected threshold 0.8, got %f", ec.QualityThreshold)
	}
	if len(ec.Metrics) != 2 {
		t.Fatalf("expected 2 metrics, got %d", len(ec.Metrics))
	}
	if ec.Metrics[1].Weight != 2.0 {
		t.Errorf("expected weight 2.0, got %f", ec.Metrics[1].Weight)
	}
}

func TestValidate(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		config  EvalConfig
		wantErr bool
	}{
		{
			name:    "no metrics",
			config:  EvalConfig{},
			wantErr: true,
		},
		{
			name: "unknown metric",
			config: EvalConfig{
				Metrics: []MetricConfig{{Type: "unknown"}},
			},
			wantErr: true,
		},
		{
			name: "invalid threshold",
			config: EvalConfig{
				Metrics:          []MetricConfig{{Type: MetricExactMatch}},
				QualityThreshold: 1.5,
			},
			wantErr: true,
		},
		{
			name: "invalid fail_action",
			config: EvalConfig{
				Metrics:    []MetricConfig{{Type: MetricExactMatch}},
				FailAction: "crash",
			},
			wantErr: true,
		},
		{
			name: "valid config",
			config: EvalConfig{
				Metrics:          []MetricConfig{{Type: MetricBLEU}, {Type: MetricROUGE}},
				QualityThreshold: 0.8,
				FailAction:       "block",
			},
			wantErr: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.config.Validate()
			if (err != nil) != tt.wantErr {
				t.Errorf("Validate() error = %v, wantErr %v", err, tt.wantErr)
			}
		})
	}
}

func TestEvalDashboard(t *testing.T) {
	t.Parallel()
	dash := NewEvalDashboard(100)

	result := &EvalResult{
		OverallScore: 0.9,
		Passed:       true,
	}
	dash.Record("wf-1", "v1", "exec-1", "step-1", result)
	dash.Record("wf-1", "v2", "exec-2", "step-1", &EvalResult{OverallScore: 0.7, Passed: true})

	history := dash.GetHistory("wf-1")
	if len(history) != 2 {
		t.Fatalf("expected 2 records, got %d", len(history))
	}

	avg := dash.AverageScore("wf-1")
	if avg != 0.8 {
		t.Errorf("expected avg 0.8, got %f", avg)
	}

	comp := dash.CompareVersions("wf-1")
	if comp["v1"] != 0.9 {
		t.Errorf("expected v1 avg 0.9, got %f", comp["v1"])
	}
	if comp["v2"] != 0.7 {
		t.Errorf("expected v2 avg 0.7, got %f", comp["v2"])
	}
}

func TestEvaluateMetric_Dispatch(t *testing.T) {
	t.Parallel()
	evaluator := NewEvaluator(nil, slog.Default())
	ctx := context.Background()

	tests := []struct {
		metric    MetricType
		output    string
		reference string
		wantErr   bool
	}{
		{MetricExactMatch, "hello", "hello", false},
		{MetricJSONValid, `{"a":1}`, "", false},
		{MetricContains, "test", "", true}, // no keywords config
		{MetricLengthRange, "hello", "", false},
		{MetricBLEU, "the cat", "the cat", false},
		{MetricROUGE, "the cat", "the cat", false},
		{MetricType("unknown"), "test", "test", true},
	}

	for _, tt := range tests {
		t.Run(string(tt.metric), func(t *testing.T) {
			mc := MetricConfig{Type: tt.metric, Weight: 1.0}
			_, _, err := evaluator.evaluateMetric(ctx, mc, tt.output, tt.reference)
			if (err != nil) != tt.wantErr {
				t.Errorf("evaluateMetric(%s) error = %v, wantErr %v", tt.metric, err, tt.wantErr)
			}
		})
	}
}

func TestComputeSemanticSimilarity_WithMockLLM(t *testing.T) {
	t.Parallel()
	registry := llm.NewRegistry(slog.Default())
	registry.Register(&evalMockProvider{
		content: `{"score": 0.85, "reasoning": "similar texts"}`,
	})
	evaluator := NewEvaluator(registry, slog.Default())

	score, detail, err := evaluator.computeSemanticSimilarity(
		context.Background(),
		MetricConfig{Config: map[string]interface{}{"model": "mock/mock-model"}},
		"hello world", "hello earth",
	)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if score != 0.85 {
		t.Errorf("expected 0.85, got %f", score)
	}
	if detail != "similar texts" {
		t.Errorf("expected 'similar texts', got %s", detail)
	}
}

func TestComputeSemanticSimilarity_NoReference(t *testing.T) {
	t.Parallel()
	evaluator := NewEvaluator(nil, slog.Default())
	_, _, err := evaluator.computeSemanticSimilarity(
		context.Background(),
		MetricConfig{},
		"hello", "",
	)
	if err == nil {
		t.Fatal("expected error for no reference")
	}
}

func TestComputeSemanticSimilarity_InvalidJSON(t *testing.T) {
	t.Parallel()
	registry := llm.NewRegistry(slog.Default())
	registry.Register(&evalMockProvider{content: "not json"})
	evaluator := NewEvaluator(registry, slog.Default())

	_, _, err := evaluator.computeSemanticSimilarity(
		context.Background(),
		MetricConfig{Config: map[string]interface{}{"model": "mock/mock-model"}},
		"hello", "world",
	)
	if err == nil {
		t.Fatal("expected error for invalid JSON response")
	}
}

func TestComputeLLMJudge_WithMockLLM(t *testing.T) {
	t.Parallel()
	registry := llm.NewRegistry(slog.Default())
	registry.Register(&evalMockProvider{
		content: `{"score": 0.9, "reasoning": "good output"}`,
	})
	evaluator := NewEvaluator(registry, slog.Default())

	score, detail, err := evaluator.computeLLMJudge(
		context.Background(),
		MetricConfig{Config: map[string]interface{}{"model": "mock/mock-model"}},
		"test output", "expected",
	)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if score != 0.9 {
		t.Errorf("expected 0.9, got %f", score)
	}
	if detail != "good output" {
		t.Errorf("expected 'good output', got %s", detail)
	}
}

func TestComputeLLMJudge_InvalidScore(t *testing.T) {
	t.Parallel()
	registry := llm.NewRegistry(slog.Default())
	registry.Register(&evalMockProvider{content: "not valid json"})
	evaluator := NewEvaluator(registry, slog.Default())

	_, _, err := evaluator.computeLLMJudge(
		context.Background(),
		MetricConfig{Config: map[string]interface{}{"model": "mock/mock-model"}},
		"output", "",
	)
	if err == nil {
		t.Fatal("expected error for invalid JSON score")
	}
}

func TestClampScore(t *testing.T) {
	t.Parallel()
	tests := []struct {
		input    float64
		expected float64
	}{
		{-0.5, 0},
		{0.0, 0},
		{0.5, 0.5},
		{1.0, 1.0},
		{1.5, 1.0},
	}
	for _, tt := range tests {
		got := clampScore(tt.input)
		if got != tt.expected {
			t.Errorf("clampScore(%f) = %f, want %f", tt.input, got, tt.expected)
		}
	}
}

func TestEvaluate_WeightedMultiMetric(t *testing.T) {
	t.Parallel()
	evaluator := NewEvaluator(nil, slog.Default())
	config := &EvalConfig{
		Metrics: []MetricConfig{
			{Type: MetricExactMatch, Weight: 2.0}, // 0.0 * 2.0 = 0
			{Type: MetricJSONValid, Weight: 1.0},  // 1.0 * 1.0 = 1
		},
		QualityThreshold: 0.5,
	}

	result, err := evaluator.Evaluate(context.Background(), config, `{"key":"val"}`, "different reference")
	if err != nil {
		t.Fatal(err)
	}
	// Expected: (0.0 * 2.0 + 1.0 * 1.0) / (2.0 + 1.0) = 1/3 ≈ 0.333
	if result.OverallScore < 0.3 || result.OverallScore > 0.4 {
		t.Errorf("expected ~0.333, got %f", result.OverallScore)
	}
	if result.Passed {
		t.Error("expected not passed with threshold 0.5")
	}
}

func TestEvaluate_ThresholdBoundary(t *testing.T) {
	t.Parallel()
	evaluator := NewEvaluator(nil, slog.Default())
	config := &EvalConfig{
		Metrics: []MetricConfig{
			{Type: MetricExactMatch, Weight: 1.0},
		},
		QualityThreshold: 1.0,
	}

	result, _ := evaluator.Evaluate(context.Background(), config, "hello", "hello")
	if !result.Passed {
		t.Error("expected pass when score exactly at threshold")
	}
}

func TestEvaluate_EmptyMetrics(t *testing.T) {
	t.Parallel()
	evaluator := NewEvaluator(nil, slog.Default())
	config := &EvalConfig{Metrics: []MetricConfig{}}

	_, err := evaluator.Evaluate(context.Background(), config, "test", "test")
	if err == nil {
		t.Fatal("expected error for empty metrics list")
	}
}

func TestEvaluate_DefaultThreshold(t *testing.T) {
	t.Parallel()
	evaluator := NewEvaluator(nil, slog.Default())
	config := &EvalConfig{
		Metrics: []MetricConfig{
			{Type: MetricExactMatch, Weight: 1.0},
		},
		// QualityThreshold not set → should default to 0.5
	}

	result, _ := evaluator.Evaluate(context.Background(), config, "hello", "hello")
	if result.Threshold != 0.5 {
		t.Errorf("expected default threshold 0.5, got %f", result.Threshold)
	}
}

func TestEvaluate_MetricWithThreshold(t *testing.T) {
	t.Parallel()
	evaluator := NewEvaluator(nil, slog.Default())
	config := &EvalConfig{
		Metrics: []MetricConfig{
			{Type: MetricExactMatch, Weight: 1.0, Threshold: 0.5},
		},
		QualityThreshold: 0.0, // low overall threshold
	}

	result, _ := evaluator.Evaluate(context.Background(), config, "hello", "world")
	if result.MetricResults[0].Passed {
		t.Error("expected metric to fail individual threshold")
	}
}

func TestEvalDashboard_MaxSize(t *testing.T) {
	t.Parallel()
	dash := NewEvalDashboard(3)

	for i := 0; i < 5; i++ {
		dash.Record("wf-1", "v1", fmt.Sprintf("exec-%d", i), "step-1",
			&EvalResult{OverallScore: float64(i) * 0.1})
	}

	history := dash.GetHistory("wf-1")
	if len(history) != 3 {
		t.Fatalf("expected 3 records (max size), got %d", len(history))
	}
}

func TestEvalDashboard_AverageScore_NoRecords(t *testing.T) {
	t.Parallel()
	dash := NewEvalDashboard(100)
	avg := dash.AverageScore("nonexistent")
	if avg != 0 {
		t.Errorf("expected 0 for no records, got %f", avg)
	}
}

func TestEvalDashboard_CompareVersions_NoRecords(t *testing.T) {
	t.Parallel()
	dash := NewEvalDashboard(100)
	comp := dash.CompareVersions("nonexistent")
	if len(comp) != 0 {
		t.Errorf("expected empty map, got %d entries", len(comp))
	}
}

// --- Rubric Tests ---

func TestEvaluateWithRubric_ExactMatch(t *testing.T) {
	t.Parallel()
	rubric := &RubricConfig{
		Name: "test-rubric",
		Criteria: []Criterion{
			{Name: "match", MetricType: "exact_match", Weight: 1.0, Reference: "hello world", Threshold: 1.0},
		},
	}
	result := EvaluateWithRubric(rubric, "hello world", slog.Default())
	if !result.Passed {
		t.Error("expected rubric to pass")
	}
	if result.OverallScore != 1.0 {
		t.Errorf("expected score 1.0, got %f", result.OverallScore)
	}
}

func TestEvaluateWithRubric_FailsThreshold(t *testing.T) {
	t.Parallel()
	rubric := &RubricConfig{
		Name: "test-rubric",
		Criteria: []Criterion{
			{Name: "match", MetricType: "exact_match", Weight: 1.0, Reference: "expected", Threshold: 0.5},
		},
	}
	result := EvaluateWithRubric(rubric, "different", slog.Default())
	if result.Passed {
		t.Error("expected rubric to fail")
	}
}

func TestEvaluateWithRubric_JSONValid(t *testing.T) {
	t.Parallel()
	rubric := &RubricConfig{
		Name: "json-rubric",
		Criteria: []Criterion{
			{Name: "valid-json", MetricType: "json_valid", Weight: 1.0},
		},
	}
	result := EvaluateWithRubric(rubric, `{"key":"value"}`, slog.Default())
	if !result.Passed {
		t.Error("expected valid JSON to pass")
	}
}

func TestEvaluateWithRubric_LengthRange(t *testing.T) {
	t.Parallel()
	rubric := &RubricConfig{
		Name: "length-rubric",
		Criteria: []Criterion{
			{Name: "length", MetricType: "length_range", Weight: 1.0, MinLength: 5, MaxLength: 100},
		},
	}
	result := EvaluateWithRubric(rubric, "hello world", slog.Default())
	if !result.Passed {
		t.Error("expected length in range to pass")
	}
}

func TestEvaluateWithRubric_UnknownMetric(t *testing.T) {
	t.Parallel()
	rubric := &RubricConfig{
		Name: "unknown-rubric",
		Criteria: []Criterion{
			{Name: "unknown", MetricType: "nonexistent_metric", Weight: 1.0},
		},
	}
	result := EvaluateWithRubric(rubric, "output", slog.Default())
	if result.OverallScore != 0 {
		t.Errorf("expected 0 score for unknown metric, got %f", result.OverallScore)
	}
}

func TestEvaluateWithRubric_QualityGatePasses(t *testing.T) {
	t.Parallel()
	rubric := &RubricConfig{
		Name: "gated-rubric",
		Criteria: []Criterion{
			{Name: "match", MetricType: "exact_match", Weight: 1.0, Reference: "hello"},
		},
		QualityGate: &QualityGate{
			MinOverallScore: 0.5,
			FailAction:      "fail",
		},
	}
	result := EvaluateWithRubric(rubric, "hello", slog.Default())
	if !result.Passed {
		t.Error("expected quality gate to pass")
	}
	if result.GateResult == nil {
		t.Fatal("expected gate result")
	}
	if !result.GateResult.Passed {
		t.Error("expected gate to pass")
	}
}

func TestEvaluateWithRubric_QualityGateFails(t *testing.T) {
	t.Parallel()
	rubric := &RubricConfig{
		Name: "gated-rubric",
		Criteria: []Criterion{
			{Name: "match", MetricType: "exact_match", Weight: 1.0, Reference: "expected"},
		},
		QualityGate: &QualityGate{
			MinOverallScore: 0.9,
			FailAction:      "fail",
		},
	}
	result := EvaluateWithRubric(rubric, "different", slog.Default())
	if result.Passed {
		t.Error("expected quality gate to cause failure")
	}
}

func TestEvaluateWithRubric_QualityGateWarnOnly(t *testing.T) {
	t.Parallel()
	rubric := &RubricConfig{
		Name: "warn-rubric",
		Criteria: []Criterion{
			{Name: "match", MetricType: "exact_match", Weight: 1.0, Reference: "expected"},
		},
		QualityGate: &QualityGate{
			MinOverallScore: 0.9,
			FailAction:      "warn",
		},
	}
	result := EvaluateWithRubric(rubric, "different", slog.Default())
	// With warn, gate doesn't cause overall failure
	if result.GateResult != nil && result.GateResult.Passed {
		t.Error("expected gate to detect issue")
	}
}

func TestEvaluateWithRubric_MultiCriteria(t *testing.T) {
	t.Parallel()
	rubric := &RubricConfig{
		Name: "multi-rubric",
		Criteria: []Criterion{
			{Name: "json", MetricType: "json_valid", Weight: 2.0},
			{Name: "match", MetricType: "exact_match", Weight: 1.0, Reference: "different"},
		},
	}
	result := EvaluateWithRubric(rubric, `{"key":"value"}`, slog.Default())
	if len(result.CriteriaResults) != 2 {
		t.Errorf("expected 2 criteria results, got %d", len(result.CriteriaResults))
	}
	// JSON valid = 1.0 * 2.0, exact match = 0.0 * 1.0 → overall = 2/3 ≈ 0.667
	if result.OverallScore < 0.6 || result.OverallScore > 0.7 {
		t.Errorf("expected ~0.667, got %f", result.OverallScore)
	}
}

func TestEvaluateWithRubric_DefaultWeight(t *testing.T) {
	t.Parallel()
	rubric := &RubricConfig{
		Name: "default-weight",
		Criteria: []Criterion{
			{Name: "match", MetricType: "exact_match", Weight: 0, Reference: "hello"}, // 0 → defaults to 1.0
		},
	}
	result := EvaluateWithRubric(rubric, "hello", slog.Default())
	if result.OverallScore != 1.0 {
		t.Errorf("expected 1.0, got %f", result.OverallScore)
	}
}

func TestLoadRubric_NonexistentFile(t *testing.T) {
	t.Parallel()
	_, err := LoadRubric("/nonexistent/path.yaml")
	if err == nil {
		t.Error("expected error for nonexistent file")
	}
}

func TestFormatRubricResult(t *testing.T) {
	t.Parallel()
	result := &RubricResult{
		RubricName:   "test",
		OverallScore: 0.85,
		Passed:       true,
		CriteriaResults: []CriterionResult{
			{Name: "accuracy", Score: 0.9, Passed: true},
		},
	}
	formatted := FormatRubricResult(result)
	if formatted == "" {
		t.Error("expected non-empty formatted result")
	}
}

func TestGenerateCIReport(t *testing.T) {
	t.Parallel()
	results := []RubricResult{
		{RubricName: "r1", OverallScore: 0.9, Passed: true},
		{RubricName: "r2", OverallScore: 0.3, Passed: false},
	}
	report := GenerateCIReport(results)
	if report == nil {
		t.Fatal("expected non-nil report")
	}
}

// evalMockProvider implements llm.LLMProvider for eval tests.
type evalMockProvider struct {
	content string
}

func (m *evalMockProvider) Name() llm.Provider   { return "mock" }
func (m *evalMockProvider) Models() []string      { return []string{"mock-model"} }
func (m *evalMockProvider) Call(ctx context.Context, req *llm.Request) (*llm.Response, error) {
	return &llm.Response{Content: m.content, Provider: "mock", Model: req.Model}, nil
}
func (m *evalMockProvider) CallStream(ctx context.Context, req *llm.Request, onChunk func(llm.StreamChunk)) (*llm.Response, error) {
	return m.Call(ctx, req)
}
