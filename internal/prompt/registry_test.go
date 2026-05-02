package prompt

import (
	"testing"
)

func TestRegisterAndGetTemplate(t *testing.T) {
	r := NewRegistry()
	tmpl, err := r.RegisterTemplate("greeting", "Hello, {{name}}!", map[string]string{"lang": "en"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if tmpl.Name != "greeting" || tmpl.Version != 1 {
		t.Fatalf("expected greeting v1, got %s v%d", tmpl.Name, tmpl.Version)
	}

	got, err := r.GetTemplate(tmpl.ID)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got.Content != "Hello, {{name}}!" {
		t.Fatalf("unexpected content: %s", got.Content)
	}
}

func TestTemplateVersioning(t *testing.T) {
	r := NewRegistry()
	v1, _ := r.RegisterTemplate("prompt", "version 1", nil)
	v2, _ := r.RegisterTemplate("prompt", "version 2", nil)

	if v2.Version != 2 {
		t.Fatalf("expected version 2, got %d", v2.Version)
	}

	// v1 should be deactivated
	got, _ := r.GetTemplate(v1.ID)
	if got.IsActive {
		t.Fatal("v1 should be deactivated")
	}

	// Active should be v2
	active, err := r.GetActiveTemplate("prompt")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if active.ID != v2.ID {
		t.Fatalf("expected active to be v2")
	}

	versions := r.ListTemplateVersions("prompt")
	if len(versions) != 2 {
		t.Fatalf("expected 2 versions, got %d", len(versions))
	}
}

func TestRegisterTemplateValidation(t *testing.T) {
	r := NewRegistry()
	if _, err := r.RegisterTemplate("", "content", nil); err == nil {
		t.Fatal("expected error for empty name")
	}
	if _, err := r.RegisterTemplate("name", "", nil); err == nil {
		t.Fatal("expected error for empty content")
	}
}

func TestExperimentLifecycle(t *testing.T) {
	r := NewRegistry()
	t1, _ := r.RegisterTemplate("a", "prompt A", nil)
	t2, _ := r.RegisterTemplate("b", "prompt B", nil)

	variants := []Variant{
		{Name: "control", TemplateID: t1.ID, Weight: 0.5},
		{Name: "treatment", TemplateID: t2.ID, Weight: 0.5},
	}
	exp, err := r.CreateExperiment("test-exp", "testing", variants)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if exp.Status != "draft" {
		t.Fatalf("expected draft, got %s", exp.Status)
	}

	if err := r.StartExperiment(exp.ID); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// Select variant many times — both should be reachable
	seen := make(map[string]bool)
	for i := 0; i < 100; i++ {
		v, tmpl, err := r.SelectVariant(exp.ID)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		seen[v.Name] = true
		if tmpl == nil {
			t.Fatal("expected non-nil template")
		}
	}
	if !seen["control"] || !seen["treatment"] {
		t.Fatal("expected both variants to be selected at least once")
	}

	// Record results
	err = r.RecordResult(ExperimentResult{
		ExperimentID: exp.ID,
		VariantID:    exp.Variants[0].ID,
		Success:      true,
		LatencyMs:    100,
		CostUSD:      0.01,
		Score:        0.9,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	stats, err := r.GetExperimentStats(exp.ID)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(stats) != 2 {
		t.Fatalf("expected 2 variant stats, got %d", len(stats))
	}

	if err := r.CompleteExperiment(exp.ID); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestExperimentValidation(t *testing.T) {
	r := NewRegistry()
	t1, _ := r.RegisterTemplate("x", "content", nil)

	// Need at least 2 variants
	_, err := r.CreateExperiment("bad", "", []Variant{
		{Name: "only", TemplateID: t1.ID, Weight: 1.0},
	})
	if err == nil {
		t.Fatal("expected error for single variant")
	}

	// Weights must sum to 1
	t2, _ := r.RegisterTemplate("y", "content2", nil)
	_, err = r.CreateExperiment("bad", "", []Variant{
		{Name: "a", TemplateID: t1.ID, Weight: 0.3},
		{Name: "b", TemplateID: t2.ID, Weight: 0.3},
	})
	if err == nil {
		t.Fatal("expected error for weights not summing to 1")
	}
}

func TestListTemplates(t *testing.T) {
	r := NewRegistry()
	r.RegisterTemplate("alpha", "content", nil)
	r.RegisterTemplate("beta", "content", nil)
	r.RegisterTemplate("gamma", "content", nil)

	names := r.ListTemplates()
	if len(names) != 3 {
		t.Fatalf("expected 3 template names, got %d", len(names))
	}
}

func TestListTemplates_Empty(t *testing.T) {
	r := NewRegistry()
	names := r.ListTemplates()
	if len(names) != 0 {
		t.Errorf("expected 0 templates, got %d", len(names))
	}
}

func TestGetExperiment(t *testing.T) {
	r := NewRegistry()
	t1, _ := r.RegisterTemplate("a", "content", nil)
	t2, _ := r.RegisterTemplate("b", "content", nil)

	exp, _ := r.CreateExperiment("test", "", []Variant{
		{Name: "a", TemplateID: t1.ID, Weight: 0.5},
		{Name: "b", TemplateID: t2.ID, Weight: 0.5},
	})

	got, err := r.GetExperiment(exp.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Name != "test" {
		t.Errorf("expected test, got %s", got.Name)
	}
}

func TestGetExperiment_NotFound(t *testing.T) {
	r := NewRegistry()
	_, err := r.GetExperiment("nonexistent")
	if err == nil {
		t.Error("expected error for missing experiment")
	}
}

func TestListExperiments(t *testing.T) {
	r := NewRegistry()
	t1, _ := r.RegisterTemplate("a", "content", nil)
	t2, _ := r.RegisterTemplate("b", "content", nil)

	r.CreateExperiment("exp1", "", []Variant{
		{Name: "a", TemplateID: t1.ID, Weight: 0.5},
		{Name: "b", TemplateID: t2.ID, Weight: 0.5},
	})
	r.CreateExperiment("exp2", "", []Variant{
		{Name: "c", TemplateID: t1.ID, Weight: 0.5},
		{Name: "d", TemplateID: t2.ID, Weight: 0.5},
	})

	exps := r.ListExperiments()
	if len(exps) != 2 {
		t.Fatalf("expected 2 experiments, got %d", len(exps))
	}
}

func TestListExperiments_Empty(t *testing.T) {
	r := NewRegistry()
	exps := r.ListExperiments()
	if len(exps) != 0 {
		t.Errorf("expected 0, got %d", len(exps))
	}
}

func TestSelectVariant_NotRunning(t *testing.T) {
	r := NewRegistry()
	t1, _ := r.RegisterTemplate("a", "content", nil)
	t2, _ := r.RegisterTemplate("b", "content", nil)

	exp, _ := r.CreateExperiment("draft-exp", "", []Variant{
		{Name: "a", TemplateID: t1.ID, Weight: 0.5},
		{Name: "b", TemplateID: t2.ID, Weight: 0.5},
	})

	_, _, err := r.SelectVariant(exp.ID)
	if err == nil {
		t.Error("expected error for non-running experiment")
	}
}

func TestSelectVariant_NotFound(t *testing.T) {
	r := NewRegistry()
	_, _, err := r.SelectVariant("nonexistent")
	if err == nil {
		t.Error("expected error for missing experiment")
	}
}

func TestStartExperiment_AlreadyRunning(t *testing.T) {
	r := NewRegistry()
	t1, _ := r.RegisterTemplate("a", "content", nil)
	t2, _ := r.RegisterTemplate("b", "content", nil)

	exp, _ := r.CreateExperiment("exp", "", []Variant{
		{Name: "a", TemplateID: t1.ID, Weight: 0.5},
		{Name: "b", TemplateID: t2.ID, Weight: 0.5},
	})

	_ = r.StartExperiment(exp.ID)
	err := r.StartExperiment(exp.ID)
	if err == nil {
		t.Error("expected error for starting already-running experiment")
	}
}

func TestStartExperiment_NotFound(t *testing.T) {
	r := NewRegistry()
	err := r.StartExperiment("nonexistent")
	if err == nil {
		t.Error("expected error for missing experiment")
	}
}

func TestCompleteExperiment_OnDraft(t *testing.T) {
	r := NewRegistry()
	t1, _ := r.RegisterTemplate("a", "content", nil)
	t2, _ := r.RegisterTemplate("b", "content", nil)

	exp, _ := r.CreateExperiment("exp", "", []Variant{
		{Name: "a", TemplateID: t1.ID, Weight: 0.5},
		{Name: "b", TemplateID: t2.ID, Weight: 0.5},
	})

	err := r.CompleteExperiment(exp.ID)
	if err == nil {
		t.Error("expected error for completing draft experiment")
	}
}

func TestCompleteExperiment_NotFound(t *testing.T) {
	r := NewRegistry()
	err := r.CompleteExperiment("nonexistent")
	if err == nil {
		t.Error("expected error for missing experiment")
	}
}

func TestRecordResult_NonexistentExperiment(t *testing.T) {
	r := NewRegistry()
	err := r.RecordResult(ExperimentResult{ExperimentID: "nonexistent"})
	if err == nil {
		t.Error("expected error for missing experiment")
	}
}

func TestCreateExperiment_EmptyName(t *testing.T) {
	r := NewRegistry()
	t1, _ := r.RegisterTemplate("a", "content", nil)
	t2, _ := r.RegisterTemplate("b", "content", nil)

	_, err := r.CreateExperiment("", "", []Variant{
		{Name: "a", TemplateID: t1.ID, Weight: 0.5},
		{Name: "b", TemplateID: t2.ID, Weight: 0.5},
	})
	if err == nil {
		t.Error("expected error for empty experiment name")
	}
}

func TestCreateExperiment_InvalidWeight(t *testing.T) {
	r := NewRegistry()
	t1, _ := r.RegisterTemplate("a", "content", nil)
	t2, _ := r.RegisterTemplate("b", "content", nil)

	_, err := r.CreateExperiment("exp", "", []Variant{
		{Name: "a", TemplateID: t1.ID, Weight: 0},
		{Name: "b", TemplateID: t2.ID, Weight: 1.0},
	})
	if err == nil {
		t.Error("expected error for zero weight")
	}
}

func TestCreateExperiment_MissingTemplate(t *testing.T) {
	r := NewRegistry()
	t1, _ := r.RegisterTemplate("a", "content", nil)

	_, err := r.CreateExperiment("exp", "", []Variant{
		{Name: "a", TemplateID: t1.ID, Weight: 0.5},
		{Name: "b", TemplateID: "nonexistent", Weight: 0.5},
	})
	if err == nil {
		t.Error("expected error for missing template")
	}
}

func TestGetExperimentStats_NotFound(t *testing.T) {
	r := NewRegistry()
	_, err := r.GetExperimentStats("nonexistent")
	if err == nil {
		t.Error("expected error")
	}
}

func TestGetTemplate_NotFound(t *testing.T) {
	r := NewRegistry()
	_, err := r.GetTemplate("nonexistent")
	if err == nil {
		t.Error("expected error for missing template")
	}
}

func TestGetActiveTemplate_NotFound(t *testing.T) {
	r := NewRegistry()
	_, err := r.GetActiveTemplate("nonexistent")
	if err == nil {
		t.Error("expected error for missing template name")
	}
}
