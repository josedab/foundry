package eval

import (
	"context"
	"log/slog"
	"testing"
)

func TestBLEU(t *testing.T) {
	score, detail, err := computeBLEU("the cat sat on the mat", "the cat is on the mat")
	if err != nil {
		t.Fatal(err)
	}
	if score < 0.5 || score > 1.0 {
		t.Errorf("expected BLEU score 0.5-1.0, got %f (%s)", score, detail)
	}
}

func TestBLEUEmptyReference(t *testing.T) {
	_, _, err := computeBLEU("output", "")
	if err == nil {
		t.Error("expected error for empty reference")
	}
}

func TestROUGE(t *testing.T) {
	score, detail, err := computeROUGE("the cat sat on the mat", "the cat is on the mat")
	if err != nil {
		t.Fatal(err)
	}
	if score < 0.5 || score > 1.0 {
		t.Errorf("expected ROUGE score 0.5-1.0, got %f (%s)", score, detail)
	}
}

func TestExactMatch(t *testing.T) {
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
