package composition

import (
	"context"
	"io"
	"log/slog"
	"testing"

	"github.com/foundry-ai/foundry/internal/model"
)

func testLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

var validComponentYAML = `
name: sentiment-analyzer
version: "1.0"
description: Analyzes text sentiment
author: test
tags: [nlp, sentiment]
inputs:
  - name: text
    type: string
    required: true
outputs:
  - name: sentiment
    type: string
steps:
  - id: analyze
    name: Analyze Sentiment
    type: inference
    handler: openai.chat
    config:
      model: gpt-4o
`

// --- ParseComponent Tests ---

func TestParseComponent_Valid(t *testing.T) {
	comp, err := ParseComponent([]byte(validComponentYAML))
	if err != nil {
		t.Fatal(err)
	}
	if comp.Name != "sentiment-analyzer" {
		t.Errorf("expected name sentiment-analyzer, got %s", comp.Name)
	}
	if comp.Version != "1.0" {
		t.Errorf("expected version 1.0, got %s", comp.Version)
	}
	if len(comp.Inputs) != 1 || comp.Inputs[0].Name != "text" {
		t.Error("expected 1 input named text")
	}
	if len(comp.Steps) != 1 {
		t.Error("expected 1 step")
	}
}

func TestParseComponent_MissingName(t *testing.T) {
	yaml := `
version: "1.0"
steps:
  - id: s1
    name: step
    type: cpu
    handler: test
`
	_, err := ParseComponent([]byte(yaml))
	if err == nil {
		t.Error("expected error for missing name")
	}
}

func TestParseComponent_MissingSteps(t *testing.T) {
	yaml := `
name: no-steps
version: "1.0"
`
	_, err := ParseComponent([]byte(yaml))
	if err == nil {
		t.Error("expected error for missing steps")
	}
}

func TestParseComponent_InvalidYAML(t *testing.T) {
	_, err := ParseComponent([]byte("not: [valid: yaml: data"))
	if err == nil {
		t.Error("expected error for invalid YAML")
	}
}

func TestParseComponent_WithConstraints(t *testing.T) {
	yaml := `
name: constrained
version: "2.0"
steps:
  - id: s1
    name: step
    type: cpu
    handler: test
constraints:
  min_foundry_version: "0.5.0"
  required_providers: [openai, anthropic]
`
	comp, err := ParseComponent([]byte(yaml))
	if err != nil {
		t.Fatal(err)
	}
	if comp.Constraints == nil {
		t.Fatal("expected constraints")
	}
	if comp.Constraints.MinFoundryVersion != "0.5.0" {
		t.Errorf("expected min version 0.5.0, got %s", comp.Constraints.MinFoundryVersion)
	}
}

// --- InMemoryComponentStore Tests ---

func TestInMemoryComponentStore_SaveAndGet(t *testing.T) {
	s := NewInMemoryComponentStore()
	ctx := context.Background()

	comp := &Component{ID: "c1", Name: "test", Version: "1.0", Published: true}
	if err := s.SaveComponent(ctx, comp); err != nil {
		t.Fatal(err)
	}

	got, err := s.GetComponent(ctx, "test", "1.0")
	if err != nil {
		t.Fatal(err)
	}
	if got.ID != "c1" {
		t.Errorf("expected c1, got %s", got.ID)
	}
}

func TestInMemoryComponentStore_GetByID(t *testing.T) {
	s := NewInMemoryComponentStore()
	ctx := context.Background()

	_ = s.SaveComponent(ctx, &Component{ID: "c1", Name: "test", Version: "1.0"})
	got, err := s.GetComponentByID(ctx, "c1")
	if err != nil {
		t.Fatal(err)
	}
	if got.Name != "test" {
		t.Errorf("expected test, got %s", got.Name)
	}

	_, err = s.GetComponentByID(ctx, "nonexistent")
	if err == nil {
		t.Error("expected error")
	}
}

func TestInMemoryComponentStore_GetLatest(t *testing.T) {
	s := NewInMemoryComponentStore()
	ctx := context.Background()

	_ = s.SaveComponent(ctx, &Component{ID: "c1", Name: "test", Version: "1.0"})
	got, err := s.GetComponent(ctx, "test", "latest")
	if err != nil {
		t.Fatal(err)
	}
	if got.ID != "c1" {
		t.Errorf("expected c1 for latest, got %s", got.ID)
	}
}

func TestInMemoryComponentStore_NotFound(t *testing.T) {
	s := NewInMemoryComponentStore()
	ctx := context.Background()

	_, err := s.GetComponent(ctx, "nonexistent", "1.0")
	if err == nil {
		t.Error("expected error")
	}

	_ = s.SaveComponent(ctx, &Component{ID: "c1", Name: "test", Version: "1.0"})
	_, err = s.GetComponent(ctx, "test", "2.0")
	if err == nil {
		t.Error("expected error for wrong version")
	}
}

func TestInMemoryComponentStore_Delete(t *testing.T) {
	s := NewInMemoryComponentStore()
	ctx := context.Background()

	_ = s.SaveComponent(ctx, &Component{ID: "c1", Name: "test", Version: "1.0"})
	if err := s.DeleteComponent(ctx, "c1"); err != nil {
		t.Fatal(err)
	}
	_, err := s.GetComponentByID(ctx, "c1")
	if err == nil {
		t.Error("expected error after delete")
	}

	if err := s.DeleteComponent(ctx, "nonexistent"); err == nil {
		t.Error("expected error for nonexistent")
	}
}

func TestInMemoryComponentStore_IncrementDownloads(t *testing.T) {
	s := NewInMemoryComponentStore()
	ctx := context.Background()

	_ = s.SaveComponent(ctx, &Component{ID: "c1", Name: "test", Version: "1.0"})
	_ = s.IncrementDownloads(ctx, "c1")
	_ = s.IncrementDownloads(ctx, "c1")

	got, _ := s.GetComponentByID(ctx, "c1")
	if got.Downloads != 2 {
		t.Errorf("expected 2 downloads, got %d", got.Downloads)
	}
}

func TestInMemoryComponentStore_ListComponents(t *testing.T) {
	s := NewInMemoryComponentStore()
	ctx := context.Background()

	_ = s.SaveComponent(ctx, &Component{ID: "c1", Name: "analyzer", Description: "Text analysis", Tags: []string{"nlp"}, Published: true})
	_ = s.SaveComponent(ctx, &Component{ID: "c2", Name: "translator", Description: "Translation", Tags: []string{"nlp", "i18n"}, Published: true})
	_ = s.SaveComponent(ctx, &Component{ID: "c3", Name: "private", Published: false})

	// Query by name
	results, _ := s.ListComponents(ctx, "analyzer", nil, 10, 0)
	if len(results) != 1 {
		t.Errorf("expected 1 result for analyzer query, got %d", len(results))
	}

	// Query by tag
	results, _ = s.ListComponents(ctx, "", []string{"nlp"}, 10, 0)
	if len(results) != 2 {
		t.Errorf("expected 2 results for nlp tag, got %d", len(results))
	}

	// Pagination
	results, _ = s.ListComponents(ctx, "", nil, 1, 0)
	if len(results) != 1 {
		t.Errorf("expected 1 result with limit 1, got %d", len(results))
	}

	// Offset beyond results
	results, _ = s.ListComponents(ctx, "", nil, 10, 100)
	if len(results) != 0 {
		t.Errorf("expected 0 results with high offset, got %d", len(results))
	}
}

// --- Registry Tests ---

func TestRegistry_Publish(t *testing.T) {
	store := NewInMemoryComponentStore()
	reg := NewRegistry(store, testLogger())

	comp, err := reg.Publish(context.Background(), []byte(validComponentYAML))
	if err != nil {
		t.Fatal(err)
	}
	if comp.Name != "sentiment-analyzer" {
		t.Errorf("expected sentiment-analyzer, got %s", comp.Name)
	}
	if !comp.Published {
		t.Error("expected published to be true")
	}
	if comp.ID == "" {
		t.Error("expected generated ID")
	}
}

func TestRegistry_Publish_InvalidYAML(t *testing.T) {
	store := NewInMemoryComponentStore()
	reg := NewRegistry(store, testLogger())

	_, err := reg.Publish(context.Background(), []byte("invalid"))
	if err == nil {
		t.Error("expected error for invalid YAML")
	}
}

func TestRegistry_Resolve(t *testing.T) {
	store := NewInMemoryComponentStore()
	reg := NewRegistry(store, testLogger())

	_, _ = reg.Publish(context.Background(), []byte(validComponentYAML))

	comp, err := reg.Resolve(context.Background(), ComponentRef{Name: "sentiment-analyzer", Version: "1.0"})
	if err != nil {
		t.Fatal(err)
	}
	if comp.Downloads != 1 {
		t.Errorf("expected 1 download after resolve, got %d", comp.Downloads)
	}
}

func TestRegistry_Resolve_NotFound(t *testing.T) {
	store := NewInMemoryComponentStore()
	reg := NewRegistry(store, testLogger())

	_, err := reg.Resolve(context.Background(), ComponentRef{Name: "nonexistent"})
	if err == nil {
		t.Error("expected error for nonexistent component")
	}
}

func TestRegistry_Inline(t *testing.T) {
	store := NewInMemoryComponentStore()
	reg := NewRegistry(store, testLogger())
	ctx := context.Background()

	_, _ = reg.Publish(ctx, []byte(validComponentYAML))

	wf := &model.Workflow{
		ID:   "wf-1",
		Name: "test-workflow",
		Steps: []model.Step{
			{ID: "s1", Name: "Existing Step"},
		},
	}

	refs := []ComponentRef{
		{Name: "sentiment-analyzer", Version: "1.0", Alias: "sent"},
	}

	result, instances, err := reg.Inline(ctx, wf, refs)
	if err != nil {
		t.Fatal(err)
	}

	// Original step + inlined step
	if len(result.Steps) != 2 {
		t.Errorf("expected 2 steps, got %d", len(result.Steps))
	}
	if result.Steps[1].ID != "sent.analyze" {
		t.Errorf("expected prefixed step ID sent.analyze, got %s", result.Steps[1].ID)
	}
	if len(instances) != 1 {
		t.Errorf("expected 1 instance, got %d", len(instances))
	}
}

func TestRegistry_Inline_DependencyRewriting(t *testing.T) {
	store := NewInMemoryComponentStore()
	ctx := context.Background()

	// Manually save a component with internal dependencies
	comp := &Component{
		ID: "c1", Name: "multi-step", Version: "1.0", Published: true,
		Steps: []model.Step{
			{ID: "step1", Name: "First"},
			{ID: "step2", Name: "Second", Dependencies: []string{"step1"}},
		},
	}
	_ = store.SaveComponent(ctx, comp)

	reg := NewRegistry(store, testLogger())
	wf := &model.Workflow{ID: "wf-1", Name: "test"}

	refs := []ComponentRef{{Name: "multi-step", Version: "1.0", Alias: "ms"}}
	result, _, err := reg.Inline(ctx, wf, refs)
	if err != nil {
		t.Fatal(err)
	}

	// Check dependencies are prefixed
	for _, step := range result.Steps {
		if step.ID == "ms.step2" {
			if len(step.Dependencies) == 0 || step.Dependencies[0] != "ms.step1" {
				t.Errorf("expected prefixed dependency ms.step1, got %v", step.Dependencies)
			}
		}
	}
}

func TestRegistry_Search(t *testing.T) {
	store := NewInMemoryComponentStore()
	reg := NewRegistry(store, testLogger())
	ctx := context.Background()

	_, _ = reg.Publish(ctx, []byte(validComponentYAML))

	results, err := reg.Search(ctx, "sentiment", nil, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(results) != 1 {
		t.Errorf("expected 1 result, got %d", len(results))
	}
}

// --- Helper function tests ---

func TestContains(t *testing.T) {
	tests := []struct {
		s, substr string
		want      bool
	}{
		{"hello world", "world", true},
		{"hello", "xyz", false},
		{"", "", true},
		{"hello", "", true},
	}
	for _, tt := range tests {
		if got := contains(tt.s, tt.substr); got != tt.want {
			t.Errorf("contains(%q, %q) = %v, want %v", tt.s, tt.substr, got, tt.want)
		}
	}
}

func TestHasAnyTag(t *testing.T) {
	if !hasAnyTag([]string{"a", "b", "c"}, []string{"b"}) {
		t.Error("expected true")
	}
	if hasAnyTag([]string{"a", "b"}, []string{"x"}) {
		t.Error("expected false")
	}
}
