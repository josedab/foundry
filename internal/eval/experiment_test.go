package eval

import (
	"log/slog"
	"math"
	"testing"
)

func TestCreateExperiment(t *testing.T) {
	mgr := NewExperimentManager(slog.Default())

	variants := []Variant{
		{Name: "control", Weight: 0.5, Overrides: map[string]interface{}{"model": "gpt-4o"}},
		{Name: "treatment", Weight: 0.5, Overrides: map[string]interface{}{"model": "gpt-4o-mini"}},
	}

	exp, err := mgr.CreateExperiment("model-test", "wf-1", "Test GPT-4o vs mini", variants)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if exp.Name != "model-test" {
		t.Fatalf("expected model-test, got %s", exp.Name)
	}
	if exp.Status != ExperimentPending {
		t.Fatalf("expected pending, got %s", exp.Status)
	}
	if len(exp.Variants) != 2 {
		t.Fatalf("expected 2 variants, got %d", len(exp.Variants))
	}
}

func TestExperimentTooFewVariants(t *testing.T) {
	mgr := NewExperimentManager(slog.Default())
	_, err := mgr.CreateExperiment("test", "wf-1", "", []Variant{{Name: "solo"}})
	if err == nil {
		t.Fatal("should fail with fewer than 2 variants")
	}
}

func TestRecordAndComplete(t *testing.T) {
	mgr := NewExperimentManager(slog.Default())
	variants := []Variant{
		{Name: "control", Weight: 0.5},
		{Name: "treatment", Weight: 0.5},
	}

	exp, _ := mgr.CreateExperiment("test", "wf-1", "", variants)

	// Record results
	for i := 0; i < 10; i++ {
		mgr.RecordVariantResult(exp.ID, "control", 0.8, 0.01, 100, true)
		mgr.RecordVariantResult(exp.ID, "treatment", 0.85, 0.005, 80, true)
	}

	exp, _ = mgr.GetExperiment(exp.ID)
	if exp.Status != ExperimentRunning {
		t.Fatalf("expected running, got %s", exp.Status)
	}

	control := exp.Results["control"]
	if control.SampleSize != 10 {
		t.Fatalf("expected 10 samples, got %d", control.SampleSize)
	}
	if math.Abs(control.MeanScore-0.8) > 0.001 {
		t.Fatalf("expected mean 0.8, got %f", control.MeanScore)
	}

	completed, _ := mgr.CompleteExperiment(exp.ID)
	if completed.Status != ExperimentCompleted {
		t.Fatalf("expected completed, got %s", completed.Status)
	}
}

func TestSignificanceTesting(t *testing.T) {
	mgr := NewExperimentManager(slog.Default())
	variants := []Variant{
		{Name: "control", Weight: 0.5},
		{Name: "treatment", Weight: 0.5},
	}

	exp, _ := mgr.CreateExperiment("sig-test", "wf-1", "", variants)

	// Add clearly different results
	for i := 0; i < 50; i++ {
		mgr.RecordVariantResult(exp.ID, "control", 0.5, 0.01, 100, true)
		mgr.RecordVariantResult(exp.ID, "treatment", 0.9, 0.005, 80, true)
	}

	result, err := mgr.TestSignificance(exp.ID, "control", "treatment", 0.95)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !result.IsSignificant {
		t.Fatal("expected significant difference with large effect size")
	}
	if result.Improvement <= 0 {
		t.Fatal("expected positive improvement")
	}
}

func TestChiSquaredTest(t *testing.T) {
	// Clear difference: 90% vs 50% pass rate
	chiSq, pValue := ChiSquaredTest(90, 10, 50, 50)
	if chiSq <= 0 {
		t.Fatal("chi-squared should be positive")
	}
	if pValue >= 0.05 {
		t.Fatalf("expected significant p-value, got %f", pValue)
	}

	// No difference
	chiSq2, pValue2 := ChiSquaredTest(50, 50, 50, 50)
	if chiSq2 != 0 {
		t.Fatalf("expected zero chi-squared for identical distributions, got %f", chiSq2)
	}
	_ = pValue2
}

func TestMeanAndStdDev(t *testing.T) {
	values := []float64{2, 4, 4, 4, 5, 5, 7, 9}
	m := mean(values)
	if math.Abs(m-5.0) > 0.001 {
		t.Fatalf("expected mean 5.0, got %f", m)
	}

	sd := stddev(values)
	if sd <= 0 {
		t.Fatal("stddev should be positive")
	}
}

func TestListExperiments(t *testing.T) {
	mgr := NewExperimentManager(slog.Default())
	variants := []Variant{{Name: "a", Weight: 0.5}, {Name: "b", Weight: 0.5}}

	mgr.CreateExperiment("exp-1", "wf-1", "", variants)
	mgr.CreateExperiment("exp-2", "wf-2", "", variants)

	exps := mgr.ListExperiments()
	if len(exps) != 2 {
		t.Fatalf("expected 2 experiments, got %d", len(exps))
	}
}
