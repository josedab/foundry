package composition

import (
	"context"
	"io"
	"log/slog"
	"testing"

	"github.com/foundry-ai/foundry/internal/model"
)

func templateTestLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

// --- ParseWorkflowTemplate Tests ---

var validTemplateYAML = `
name: rag-pipeline
version: "1.0"
description: RAG pipeline template
params:
  - name: model
    type: string
    required: true
  - name: temperature
    type: number
    default: 0.7
  - name: provider
    type: string
    default: openai
    validation:
      enum: [openai, anthropic]
steps:
  - id: retrieve
    name: Retrieve Documents
    type: io
    handler: vector.search
    config:
      query: "${query}"
  - id: generate
    name: Generate Response
    type: inference
    handler: "${provider}.chat"
    dependencies: [retrieve]
    config:
      model: "${model}"
      temperature: "${temperature}"
`

func TestParseWorkflowTemplate_Valid(t *testing.T) {
	tmpl, err := ParseWorkflowTemplate([]byte(validTemplateYAML))
	if err != nil {
		t.Fatal(err)
	}
	if tmpl.Name != "rag-pipeline" {
		t.Errorf("expected name rag-pipeline, got %s", tmpl.Name)
	}
	if tmpl.Version != "1.0" {
		t.Errorf("expected version 1.0, got %s", tmpl.Version)
	}
	if len(tmpl.Params) != 3 {
		t.Errorf("expected 3 params, got %d", len(tmpl.Params))
	}
	if len(tmpl.Steps) != 2 {
		t.Errorf("expected 2 steps, got %d", len(tmpl.Steps))
	}
}

func TestParseWorkflowTemplate_MissingName(t *testing.T) {
	yml := `
version: "1.0"
steps:
  - id: s1
    name: step
    type: cpu
    handler: test
`
	_, err := ParseWorkflowTemplate([]byte(yml))
	if err == nil {
		t.Error("expected error for missing name")
	}
}

func TestParseWorkflowTemplate_MissingStepsAndExtends(t *testing.T) {
	yml := `
name: empty
version: "1.0"
`
	_, err := ParseWorkflowTemplate([]byte(yml))
	if err == nil {
		t.Error("expected error for missing steps and extends")
	}
}

func TestParseWorkflowTemplate_InvalidYAML(t *testing.T) {
	_, err := ParseWorkflowTemplate([]byte("not: [valid: yaml: data"))
	if err == nil {
		t.Error("expected error for invalid YAML")
	}
}

func TestParseWorkflowTemplate_WithExtends(t *testing.T) {
	yml := `
name: custom-rag
version: "2.0"
extends: rag-pipeline
steps:
  - id: postprocess
    name: Post Process
    type: cpu
    handler: custom.process
`
	tmpl, err := ParseWorkflowTemplate([]byte(yml))
	if err != nil {
		t.Fatal(err)
	}
	if tmpl.Extends != "rag-pipeline" {
		t.Errorf("expected extends rag-pipeline, got %s", tmpl.Extends)
	}
}

func TestParseWorkflowTemplate_WithValidation(t *testing.T) {
	yml := `
name: validated
version: "1.0"
params:
  - name: count
    type: number
    required: true
    validation:
      min_value: 1
      max_value: 100
  - name: mode
    type: string
    validation:
      enum: [fast, balanced, quality]
steps:
  - id: s1
    name: step
    type: cpu
    handler: test
`
	tmpl, err := ParseWorkflowTemplate([]byte(yml))
	if err != nil {
		t.Fatal(err)
	}
	if tmpl.Params[0].Validation == nil {
		t.Fatal("expected validation on first param")
	}
	if tmpl.Params[0].Validation.MinValue == nil || *tmpl.Params[0].Validation.MinValue != 1 {
		t.Error("expected min_value 1")
	}
	if len(tmpl.Params[1].Validation.Enum) != 3 {
		t.Error("expected 3 enum values")
	}
}

// --- StepLibrary Tests ---

func TestStepLibrary_RegisterAndGet(t *testing.T) {
	sl := NewStepLibrary()

	entry := &StepLibraryEntry{
		Name:        "log-step",
		Description: "Standard logging step",
		Tags:        []string{"utility"},
		Step: model.Step{
			ID:      "log",
			Name:    "Log Output",
			Type:    model.StepType("io"),
			Handler: "logger.write",
			Config:  map[string]interface{}{"level": "info"},
		},
	}

	if err := sl.Register(entry); err != nil {
		t.Fatal(err)
	}
	if entry.ID == "" {
		t.Error("expected generated ID")
	}

	got, err := sl.Get("log-step")
	if err != nil {
		t.Fatal(err)
	}
	if got.Name != "log-step" {
		t.Errorf("expected log-step, got %s", got.Name)
	}
	if got.Step.Handler != "logger.write" {
		t.Errorf("expected handler logger.write, got %s", got.Step.Handler)
	}
}

func TestStepLibrary_RegisterMissingName(t *testing.T) {
	sl := NewStepLibrary()
	err := sl.Register(&StepLibraryEntry{})
	if err == nil {
		t.Error("expected error for missing name")
	}
}

func TestStepLibrary_GetNotFound(t *testing.T) {
	sl := NewStepLibrary()
	_, err := sl.Get("nonexistent")
	if err == nil {
		t.Error("expected error for nonexistent entry")
	}
}

func TestStepLibrary_List(t *testing.T) {
	sl := NewStepLibrary()
	_ = sl.Register(&StepLibraryEntry{
		Name: "log-step",
		Tags: []string{"utility"},
		Step: model.Step{ID: "log", Name: "Log", Type: "io", Handler: "logger.write"},
	})
	_ = sl.Register(&StepLibraryEntry{
		Name: "validate-step",
		Tags: []string{"validation"},
		Step: model.Step{ID: "val", Name: "Validate", Type: "cpu", Handler: "validator.run"},
	})

	all := sl.List(nil)
	// 6 built-in entries + 2 registered = 8
	if len(all) != 8 {
		t.Errorf("expected 8 entries (6 built-in + 2 registered), got %d", len(all))
	}

	filtered := sl.List([]string{"utility"})
	if len(filtered) != 1 {
		t.Errorf("expected 1 entry with tag utility, got %d", len(filtered))
	}
}

func TestStepLibrary_Delete(t *testing.T) {
	sl := NewStepLibrary()
	_ = sl.Register(&StepLibraryEntry{
		Name: "delete-me",
		Step: model.Step{ID: "d", Name: "Delete", Type: "cpu", Handler: "test"},
	})

	if err := sl.Delete("delete-me"); err != nil {
		t.Fatal(err)
	}
	_, err := sl.Get("delete-me")
	if err == nil {
		t.Error("expected error after delete")
	}

	if err := sl.Delete("nonexistent"); err == nil {
		t.Error("expected error for nonexistent entry")
	}
}

// --- ExtendsResolver Tests ---

func TestExtendsResolver_RegisterAndGet(t *testing.T) {
	er := NewExtendsResolver(templateTestLogger())

	tmpl := &WorkflowTemplate{
		Name:    "base",
		Version: "1.0",
		Steps:   []model.Step{{ID: "s1", Name: "Step1", Type: "cpu", Handler: "test"}},
	}

	if err := er.RegisterTemplate(tmpl); err != nil {
		t.Fatal(err)
	}

	got, err := er.GetTemplate("base")
	if err != nil {
		t.Fatal(err)
	}
	if got.Name != "base" {
		t.Errorf("expected base, got %s", got.Name)
	}
}

func TestExtendsResolver_RegisterMissingName(t *testing.T) {
	er := NewExtendsResolver(templateTestLogger())
	err := er.RegisterTemplate(&WorkflowTemplate{})
	if err == nil {
		t.Error("expected error for missing name")
	}
}

func TestExtendsResolver_GetNotFound(t *testing.T) {
	er := NewExtendsResolver(templateTestLogger())
	_, err := er.GetTemplate("nonexistent")
	if err == nil {
		t.Error("expected error for nonexistent template")
	}
}

func TestExtendsResolver_NoExtends(t *testing.T) {
	er := NewExtendsResolver(templateTestLogger())
	tmpl := &WorkflowTemplate{
		Name:  "standalone",
		Steps: []model.Step{{ID: "s1", Name: "Step1", Type: "cpu"}},
	}

	resolved, err := er.Resolve(tmpl)
	if err != nil {
		t.Fatal(err)
	}
	if resolved.Name != "standalone" {
		t.Errorf("expected standalone, got %s", resolved.Name)
	}
}

func TestExtendsResolver_SimpleExtends(t *testing.T) {
	er := NewExtendsResolver(templateTestLogger())

	base := &WorkflowTemplate{
		Name:        "base",
		Version:     "1.0",
		Description: "Base pipeline",
		Params: []TemplateParam{
			{Name: "model", Type: "string", Required: true},
		},
		Steps: []model.Step{
			{ID: "s1", Name: "Step1", Type: "inference", Handler: "openai.chat"},
			{ID: "s2", Name: "Step2", Type: "io", Handler: "io.write", Dependencies: []string{"s1"}},
		},
		Defaults: map[string]interface{}{"model": "gpt-4o"},
	}
	_ = er.RegisterTemplate(base)

	derived := &WorkflowTemplate{
		Name:    "custom",
		Version: "2.0",
		Extends: "base",
		Params: []TemplateParam{
			{Name: "format", Type: "string", Default: "json"},
		},
		Steps: []model.Step{
			// Override s2 from base
			{ID: "s2", Name: "Custom Step2", Type: "io", Handler: "custom.write"},
			// New step
			{ID: "s3", Name: "Step3", Type: "cpu", Handler: "cpu.process", Dependencies: []string{"s2"}},
		},
		Defaults: map[string]interface{}{"format": "json"},
	}

	resolved, err := er.Resolve(derived)
	if err != nil {
		t.Fatal(err)
	}

	if resolved.Name != "custom" {
		t.Errorf("expected name custom, got %s", resolved.Name)
	}
	if resolved.Description != "Base pipeline" {
		t.Errorf("expected inherited description, got %s", resolved.Description)
	}

	// Should have 3 steps: s1 (from base), s2 (overridden), s3 (new)
	if len(resolved.Steps) != 3 {
		t.Fatalf("expected 3 steps, got %d", len(resolved.Steps))
	}
	if resolved.Steps[0].ID != "s1" {
		t.Errorf("expected s1, got %s", resolved.Steps[0].ID)
	}
	if resolved.Steps[1].ID != "s2" || resolved.Steps[1].Handler != "custom.write" {
		t.Errorf("expected s2 with custom.write, got %s/%s", resolved.Steps[1].ID, resolved.Steps[1].Handler)
	}
	if resolved.Steps[2].ID != "s3" {
		t.Errorf("expected s3, got %s", resolved.Steps[2].ID)
	}

	// Params should be merged: model (from base) + format (from derived)
	if len(resolved.Params) != 2 {
		t.Errorf("expected 2 params, got %d", len(resolved.Params))
	}

	// Defaults should be merged
	if resolved.Defaults["model"] != "gpt-4o" {
		t.Errorf("expected model default gpt-4o, got %v", resolved.Defaults["model"])
	}
	if resolved.Defaults["format"] != "json" {
		t.Errorf("expected format default json, got %v", resolved.Defaults["format"])
	}
}

func TestExtendsResolver_BaseNotFound(t *testing.T) {
	er := NewExtendsResolver(templateTestLogger())
	derived := &WorkflowTemplate{
		Name:    "orphan",
		Extends: "nonexistent",
	}

	_, err := er.Resolve(derived)
	if err == nil {
		t.Error("expected error for missing base template")
	}
}

func TestExtendsResolver_ChainedExtends(t *testing.T) {
	er := NewExtendsResolver(templateTestLogger())

	grandparent := &WorkflowTemplate{
		Name:  "grandparent",
		Steps: []model.Step{{ID: "s1", Name: "GP Step", Type: "cpu", Handler: "gp.handler"}},
	}
	_ = er.RegisterTemplate(grandparent)

	parent := &WorkflowTemplate{
		Name:    "parent",
		Extends: "grandparent",
		Steps:   []model.Step{{ID: "s2", Name: "P Step", Type: "io", Handler: "p.handler"}},
	}
	_ = er.RegisterTemplate(parent)

	child := &WorkflowTemplate{
		Name:    "child",
		Extends: "parent",
		Steps:   []model.Step{{ID: "s3", Name: "C Step", Type: "inference", Handler: "c.handler"}},
	}

	resolved, err := er.Resolve(child)
	if err != nil {
		t.Fatal(err)
	}

	// Should have all 3 steps from the chain
	if len(resolved.Steps) != 3 {
		t.Errorf("expected 3 steps from chained extends, got %d", len(resolved.Steps))
	}
}

// --- TemplateEngine Tests ---

func TestTemplateEngine_RegisterTemplate(t *testing.T) {
	store := NewInMemoryComponentStore()
	reg := NewRegistry(store, templateTestLogger())
	engine := NewTemplateEngine(reg, templateTestLogger())

	tmpl, err := ParseWorkflowTemplate([]byte(validTemplateYAML))
	if err != nil {
		t.Fatal(err)
	}

	if err := engine.RegisterTemplate(tmpl); err != nil {
		t.Fatal(err)
	}

	got, err := engine.GetTemplate("rag-pipeline")
	if err != nil {
		t.Fatal(err)
	}
	if got.Name != "rag-pipeline" {
		t.Errorf("expected rag-pipeline, got %s", got.Name)
	}
	if got.ID == "" {
		t.Error("expected generated ID")
	}
}

func TestTemplateEngine_RegisterTemplateMissingName(t *testing.T) {
	engine := NewTemplateEngine(nil, templateTestLogger())
	err := engine.RegisterTemplate(&WorkflowTemplate{})
	if err == nil {
		t.Error("expected error for missing name")
	}
}

func TestTemplateEngine_RegisterTemplateNoStepsOrExtends(t *testing.T) {
	engine := NewTemplateEngine(nil, templateTestLogger())
	err := engine.RegisterTemplate(&WorkflowTemplate{Name: "empty"})
	if err == nil {
		t.Error("expected error for no steps or extends")
	}
}

func TestTemplateEngine_GetTemplateNotFound(t *testing.T) {
	engine := NewTemplateEngine(nil, templateTestLogger())
	_, err := engine.GetTemplate("nonexistent")
	if err == nil {
		t.Error("expected error for nonexistent template")
	}
}

func TestTemplateEngine_Instantiate(t *testing.T) {
	engine := NewTemplateEngine(nil, templateTestLogger())
	ctx := context.Background()

	tmpl, _ := ParseWorkflowTemplate([]byte(validTemplateYAML))
	_ = engine.RegisterTemplate(tmpl)

	instance, err := engine.Instantiate(ctx, "rag-pipeline", map[string]interface{}{
		"model":       "gpt-4o",
		"temperature": 0.5,
		"provider":    "openai",
		"query":       "test query",
	})
	if err != nil {
		t.Fatal(err)
	}

	if instance.TemplateName != "rag-pipeline" {
		t.Errorf("expected template name rag-pipeline, got %s", instance.TemplateName)
	}
	if instance.Workflow == nil {
		t.Fatal("expected workflow")
	}
	if len(instance.Workflow.Steps) != 2 {
		t.Errorf("expected 2 steps, got %d", len(instance.Workflow.Steps))
	}
	if instance.ID == "" {
		t.Error("expected generated instance ID")
	}

	// Verify parameter substitution in config
	genStep := instance.Workflow.Steps[1]
	if genStep.Config["model"] != "gpt-4o" {
		t.Errorf("expected model gpt-4o in config, got %v", genStep.Config["model"])
	}
	if genStep.Config["temperature"] != "0.5" {
		t.Errorf("expected temperature 0.5 in config, got %v", genStep.Config["temperature"])
	}
}

func TestTemplateEngine_InstantiateWithDefaults(t *testing.T) {
	engine := NewTemplateEngine(nil, templateTestLogger())
	ctx := context.Background()

	tmpl, _ := ParseWorkflowTemplate([]byte(validTemplateYAML))
	_ = engine.RegisterTemplate(tmpl)

	// Only provide required param; temperature and provider should use defaults
	instance, err := engine.Instantiate(ctx, "rag-pipeline", map[string]interface{}{
		"model": "gpt-4o",
	})
	if err != nil {
		t.Fatal(err)
	}

	if instance.Params["temperature"] != 0.7 {
		t.Errorf("expected default temperature 0.7, got %v", instance.Params["temperature"])
	}
	if instance.Params["provider"] != "openai" {
		t.Errorf("expected default provider openai, got %v", instance.Params["provider"])
	}
}

func TestTemplateEngine_InstantiateMissingRequired(t *testing.T) {
	engine := NewTemplateEngine(nil, templateTestLogger())
	ctx := context.Background()

	tmpl, _ := ParseWorkflowTemplate([]byte(validTemplateYAML))
	_ = engine.RegisterTemplate(tmpl)

	// model is required
	_, err := engine.Instantiate(ctx, "rag-pipeline", map[string]interface{}{})
	if err == nil {
		t.Error("expected error for missing required parameter")
	}
}

func TestTemplateEngine_InstantiateInvalidEnum(t *testing.T) {
	engine := NewTemplateEngine(nil, templateTestLogger())
	ctx := context.Background()

	tmpl, _ := ParseWorkflowTemplate([]byte(validTemplateYAML))
	_ = engine.RegisterTemplate(tmpl)

	_, err := engine.Instantiate(ctx, "rag-pipeline", map[string]interface{}{
		"model":    "gpt-4o",
		"provider": "invalid-provider",
	})
	if err == nil {
		t.Error("expected error for invalid enum value")
	}
}

func TestTemplateEngine_InstantiateNotFound(t *testing.T) {
	engine := NewTemplateEngine(nil, templateTestLogger())
	_, err := engine.Instantiate(context.Background(), "nonexistent", nil)
	if err == nil {
		t.Error("expected error for nonexistent template")
	}
}

func TestTemplateEngine_InstantiateWithExtends(t *testing.T) {
	engine := NewTemplateEngine(nil, templateTestLogger())
	ctx := context.Background()

	// Register base template
	base := &WorkflowTemplate{
		Name:    "base-pipeline",
		Version: "1.0",
		Params: []TemplateParam{
			{Name: "model", Type: "string", Default: "gpt-4o"},
		},
		Steps: []model.Step{
			{ID: "s1", Name: "Base Step", Type: "inference", Handler: "openai.chat",
				Config: map[string]interface{}{"model": "${model}"}},
		},
	}
	_ = engine.RegisterTemplate(base)

	// Register derived template
	derived := &WorkflowTemplate{
		Name:    "extended-pipeline",
		Version: "2.0",
		Extends: "base-pipeline",
		Params: []TemplateParam{
			{Name: "output_format", Type: "string", Default: "json"},
		},
		Steps: []model.Step{
			{ID: "s2", Name: "Format Step", Type: "cpu", Handler: "formatter",
				Config:       map[string]interface{}{"format": "${output_format}"},
				Dependencies: []string{"s1"}},
		},
	}
	_ = engine.RegisterTemplate(derived)

	instance, err := engine.Instantiate(ctx, "extended-pipeline", map[string]interface{}{})
	if err != nil {
		t.Fatal(err)
	}

	if len(instance.Workflow.Steps) != 2 {
		t.Fatalf("expected 2 steps, got %d", len(instance.Workflow.Steps))
	}
	if instance.Workflow.Steps[0].Config["model"] != "gpt-4o" {
		t.Errorf("expected model gpt-4o, got %v", instance.Workflow.Steps[0].Config["model"])
	}
	if instance.Workflow.Steps[1].Config["format"] != "json" {
		t.Errorf("expected format json, got %v", instance.Workflow.Steps[1].Config["format"])
	}
}

func TestTemplateEngine_InstantiateWithStepLibrary(t *testing.T) {
	engine := NewTemplateEngine(nil, templateTestLogger())
	ctx := context.Background()

	// Register a step in the library
	_ = engine.StepLibrary().Register(&StepLibraryEntry{
		Name: "standard-logger",
		Step: model.Step{
			ID:      "log",
			Name:    "Log",
			Type:    "io",
			Handler: "logger.write",
			Config:  map[string]interface{}{"level": "info"},
		},
	})

	// Template that uses a library step
	tmpl := &WorkflowTemplate{
		Name:    "with-lib-step",
		Version: "1.0",
		Steps: []model.Step{
			{ID: "process", Name: "Process", Type: "cpu", Handler: "processor.run"},
			{
				ID:           "log-output",
				Name:         "Log Output",
				Type:         "io",
				Uses:         "lib:standard-logger",
				Dependencies: []string{"process"},
				Config:       map[string]interface{}{"level": "debug"},
			},
		},
	}
	_ = engine.RegisterTemplate(tmpl)

	instance, err := engine.Instantiate(ctx, "with-lib-step", nil)
	if err != nil {
		t.Fatal(err)
	}

	logStep := instance.Workflow.Steps[1]
	if logStep.Handler != "logger.write" {
		t.Errorf("expected handler from library, got %s", logStep.Handler)
	}
	if logStep.Config["level"] != "debug" {
		t.Errorf("expected overridden level debug, got %v", logStep.Config["level"])
	}
	if logStep.Uses != "" {
		t.Errorf("expected Uses cleared after resolution, got %s", logStep.Uses)
	}
	if len(logStep.Dependencies) == 0 || logStep.Dependencies[0] != "process" {
		t.Errorf("expected preserved dependencies, got %v", logStep.Dependencies)
	}
}

func TestTemplateEngine_InstantiateStepLibNotFound(t *testing.T) {
	engine := NewTemplateEngine(nil, templateTestLogger())
	ctx := context.Background()

	tmpl := &WorkflowTemplate{
		Name:    "bad-lib-ref",
		Version: "1.0",
		Steps: []model.Step{
			{ID: "s1", Name: "Step", Type: "io", Uses: "lib:nonexistent"},
		},
	}
	_ = engine.RegisterTemplate(tmpl)

	_, err := engine.Instantiate(ctx, "bad-lib-ref", nil)
	if err == nil {
		t.Error("expected error for missing step library entry")
	}
}

// --- Parameter Validation Tests ---

func TestResolveParams_Defaults(t *testing.T) {
	params := []TemplateParam{
		{Name: "a", Type: "string", Default: "hello"},
		{Name: "b", Type: "number", Default: 42},
	}

	resolved, err := resolveParams(params, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if resolved["a"] != "hello" {
		t.Errorf("expected a=hello, got %v", resolved["a"])
	}
	if resolved["b"] != 42 {
		t.Errorf("expected b=42, got %v", resolved["b"])
	}
}

func TestResolveParams_Override(t *testing.T) {
	params := []TemplateParam{
		{Name: "a", Type: "string", Default: "hello"},
	}

	resolved, err := resolveParams(params, nil, map[string]interface{}{"a": "world"})
	if err != nil {
		t.Fatal(err)
	}
	if resolved["a"] != "world" {
		t.Errorf("expected a=world, got %v", resolved["a"])
	}
}

func TestResolveParams_RequiredMissing(t *testing.T) {
	params := []TemplateParam{
		{Name: "required_param", Type: "string", Required: true},
	}

	_, err := resolveParams(params, nil, nil)
	if err == nil {
		t.Error("expected error for missing required param")
	}
}

func TestResolveParams_EnumValidation(t *testing.T) {
	params := []TemplateParam{
		{Name: "mode", Type: "string", Validation: &ParamValidation{
			Enum: []string{"fast", "slow"},
		}},
	}

	_, err := resolveParams(params, nil, map[string]interface{}{"mode": "invalid"})
	if err == nil {
		t.Error("expected error for invalid enum value")
	}

	resolved, err := resolveParams(params, nil, map[string]interface{}{"mode": "fast"})
	if err != nil {
		t.Fatal(err)
	}
	if resolved["mode"] != "fast" {
		t.Errorf("expected mode=fast, got %v", resolved["mode"])
	}
}

func TestResolveParams_MinMaxValidation(t *testing.T) {
	min := 1.0
	max := 100.0
	params := []TemplateParam{
		{Name: "count", Type: "number", Validation: &ParamValidation{
			MinValue: &min,
			MaxValue: &max,
		}},
	}

	_, err := resolveParams(params, nil, map[string]interface{}{"count": 0})
	if err == nil {
		t.Error("expected error for value below minimum")
	}

	_, err = resolveParams(params, nil, map[string]interface{}{"count": 101})
	if err == nil {
		t.Error("expected error for value above maximum")
	}

	resolved, err := resolveParams(params, nil, map[string]interface{}{"count": 50})
	if err != nil {
		t.Fatal(err)
	}
	if resolved["count"] != 50 {
		t.Errorf("expected count=50, got %v", resolved["count"])
	}
}

func TestResolveParams_PatternValidation(t *testing.T) {
	params := []TemplateParam{
		{Name: "email", Type: "string", Validation: &ParamValidation{
			Pattern: `^[a-z]+@[a-z]+\.[a-z]+$`,
		}},
	}

	_, err := resolveParams(params, nil, map[string]interface{}{"email": "not-an-email"})
	if err == nil {
		t.Error("expected error for invalid pattern")
	}

	_, err = resolveParams(params, nil, map[string]interface{}{"email": "test@example.com"})
	if err != nil {
		t.Fatalf("expected valid email to pass: %v", err)
	}
}

func TestResolveParams_DefaultsPriority(t *testing.T) {
	params := []TemplateParam{
		{Name: "x", Type: "string", Default: "param-default"},
	}
	defaults := map[string]interface{}{"x": "template-default"}

	// Param-level default should NOT override template-level default (template defaults applied first)
	resolved, err := resolveParams(params, defaults, nil)
	if err != nil {
		t.Fatal(err)
	}
	if resolved["x"] != "template-default" {
		t.Errorf("expected template-default, got %v", resolved["x"])
	}
}

// --- substituteParams Tests ---

func TestSubstituteParams_Simple(t *testing.T) {
	config := map[string]interface{}{
		"model":  "${model_name}",
		"prompt": "Hello ${user}",
	}
	params := map[string]interface{}{
		"model_name": "gpt-4o",
		"user":       "Alice",
	}

	result := substituteParams(config, params)
	if result["model"] != "gpt-4o" {
		t.Errorf("expected gpt-4o, got %v", result["model"])
	}
	if result["prompt"] != "Hello Alice" {
		t.Errorf("expected Hello Alice, got %v", result["prompt"])
	}
}

func TestSubstituteParams_Nested(t *testing.T) {
	config := map[string]interface{}{
		"outer": map[string]interface{}{
			"inner": "${value}",
		},
	}
	params := map[string]interface{}{"value": "resolved"}

	result := substituteParams(config, params)
	outer := result["outer"].(map[string]interface{})
	if outer["inner"] != "resolved" {
		t.Errorf("expected resolved, got %v", outer["inner"])
	}
}

func TestSubstituteParams_Array(t *testing.T) {
	config := map[string]interface{}{
		"items": []interface{}{"${a}", "${b}"},
	}
	params := map[string]interface{}{"a": "x", "b": "y"}

	result := substituteParams(config, params)
	items := result["items"].([]interface{})
	if items[0] != "x" || items[1] != "y" {
		t.Errorf("expected [x, y], got %v", items)
	}
}

func TestSubstituteParams_UnresolvedRef(t *testing.T) {
	config := map[string]interface{}{
		"model": "${undefined_param}",
	}

	result := substituteParams(config, nil)
	if result["model"] != "${undefined_param}" {
		t.Errorf("expected unresolved ref preserved, got %v", result["model"])
	}
}

func TestSubstituteParams_Nil(t *testing.T) {
	result := substituteParams(nil, nil)
	if result != nil {
		t.Errorf("expected nil, got %v", result)
	}
}

func TestSubstituteParams_NonStringValue(t *testing.T) {
	config := map[string]interface{}{
		"count": 42,
		"flag":  true,
	}
	result := substituteParams(config, nil)
	if result["count"] != 42 {
		t.Errorf("expected 42, got %v", result["count"])
	}
	if result["flag"] != true {
		t.Errorf("expected true, got %v", result["flag"])
	}
}

// --- Helper function tests ---

func TestParseUsesName(t *testing.T) {
	tests := []struct {
		input string
		want  string
	}{
		{"rag-pipeline@1.2", "rag-pipeline"},
		{"rag-pipeline", "rag-pipeline"},
		{"pkg@2.0.1", "pkg"},
	}
	for _, tt := range tests {
		got := parseUsesName(tt.input)
		if got != tt.want {
			t.Errorf("parseUsesName(%q) = %q, want %q", tt.input, got, tt.want)
		}
	}
}

func TestParseUsesVersion(t *testing.T) {
	tests := []struct {
		input string
		want  string
	}{
		{"rag-pipeline@1.2", "1.2"},
		{"rag-pipeline", ""},
		{"pkg@2.0.1", "2.0.1"},
	}
	for _, tt := range tests {
		got := parseUsesVersion(tt.input)
		if got != tt.want {
			t.Errorf("parseUsesVersion(%q) = %q, want %q", tt.input, got, tt.want)
		}
	}
}

func TestToFloat64(t *testing.T) {
	tests := []struct {
		input interface{}
		want  float64
		ok    bool
	}{
		{42.0, 42.0, true},
		{float32(3.14), 3.140000104904175, true},
		{10, 10.0, true},
		{int64(99), 99.0, true},
		{"string", 0, false},
		{nil, 0, false},
	}
	for _, tt := range tests {
		got, ok := toFloat64(tt.input)
		if ok != tt.ok {
			t.Errorf("toFloat64(%v) ok = %v, want %v", tt.input, ok, tt.ok)
		}
		if ok && got != tt.want {
			t.Errorf("toFloat64(%v) = %v, want %v", tt.input, got, tt.want)
		}
	}
}

// --- mergeParams / mergeSteps Tests ---

func TestMergeParams(t *testing.T) {
	base := []TemplateParam{
		{Name: "a", Type: "string", Default: "base-a"},
		{Name: "b", Type: "number"},
	}
	derived := []TemplateParam{
		{Name: "b", Type: "number", Default: 99},
		{Name: "c", Type: "boolean"},
	}

	result := mergeParams(base, derived)
	if len(result) != 3 {
		t.Fatalf("expected 3 params, got %d", len(result))
	}
	if result[0].Name != "a" || result[0].Default != "base-a" {
		t.Errorf("expected a with base-a default")
	}
	if result[1].Name != "b" || result[1].Default != 99 {
		t.Errorf("expected b overridden with default 99")
	}
	if result[2].Name != "c" {
		t.Errorf("expected c appended")
	}
}

func TestMergeSteps(t *testing.T) {
	base := []model.Step{
		{ID: "s1", Name: "Base1", Handler: "h1"},
		{ID: "s2", Name: "Base2", Handler: "h2"},
	}
	derived := []model.Step{
		{ID: "s2", Name: "Override2", Handler: "h2-new"},
		{ID: "s3", Name: "New3", Handler: "h3"},
	}

	result := mergeSteps(base, derived)
	if len(result) != 3 {
		t.Fatalf("expected 3 steps, got %d", len(result))
	}
	if result[1].Handler != "h2-new" {
		t.Errorf("expected s2 overridden, got handler %s", result[1].Handler)
	}
	if result[2].ID != "s3" {
		t.Errorf("expected s3 appended, got %s", result[2].ID)
	}
}
