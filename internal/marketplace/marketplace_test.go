package marketplace

import (
	"context"
	"log/slog"
	"os"
	"testing"
)

func TestPublishAndSearch(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))
	store := NewInMemoryTemplateStore()
	registry := NewRegistry(store, logger)

	ctx := context.Background()

	// Publish templates
	_, err := registry.Publish(ctx, Manifest{
		Name:        "test-rag",
		Version:     "1.0",
		Description: "A RAG pipeline",
		Author:      "tester",
		Category:    CategoryAI,
		Tags:        []string{"rag", "ai"},
	}, "name: test-rag\nsteps: []")
	if err != nil {
		t.Fatalf("Publish failed: %v", err)
	}

	_, err = registry.Publish(ctx, Manifest{
		Name:        "data-etl",
		Version:     "2.0",
		Description: "ETL data pipeline",
		Author:      "tester",
		Category:    CategoryDataPipeline,
		Tags:        []string{"etl", "data"},
	}, "name: data-etl\nsteps: []")
	if err != nil {
		t.Fatalf("Publish failed: %v", err)
	}

	// Search all
	results, err := registry.Search(ctx, Filter{Limit: 10})
	if err != nil {
		t.Fatalf("Search failed: %v", err)
	}
	if len(results) != 2 {
		t.Errorf("expected 2 results, got %d", len(results))
	}

	// Search by category
	results, err = registry.Search(ctx, Filter{Category: CategoryAI, Limit: 10})
	if err != nil {
		t.Fatalf("Search by category failed: %v", err)
	}
	if len(results) != 1 {
		t.Errorf("expected 1 AI result, got %d", len(results))
	}

	// Search by query
	results, err = registry.Search(ctx, Filter{Query: "RAG", Limit: 10})
	if err != nil {
		t.Fatalf("Search by query failed: %v", err)
	}
	if len(results) != 1 {
		t.Errorf("expected 1 RAG result, got %d", len(results))
	}

	// Search by tag
	results, err = registry.Search(ctx, Filter{Tags: []string{"etl"}, Limit: 10})
	if err != nil {
		t.Fatalf("Search by tag failed: %v", err)
	}
	if len(results) != 1 {
		t.Errorf("expected 1 ETL result, got %d", len(results))
	}
}

func TestPublishValidation(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))
	store := NewInMemoryTemplateStore()
	registry := NewRegistry(store, logger)

	_, err := registry.Publish(context.Background(), Manifest{}, "definition")
	if err == nil {
		t.Error("expected error for empty name")
	}

	_, err = registry.Publish(context.Background(), Manifest{Name: "test"}, "")
	if err == nil {
		t.Error("expected error for empty definition")
	}
}

func TestFormatTemplateList(t *testing.T) {
	templates := []*Template{
		{ID: "id1", Name: "test-template", Category: "ai", Author: "me", Downloads: 42},
	}
	output := FormatTemplateList(templates)
	if output == "" {
		t.Error("expected non-empty output")
	}

	emptyOutput := FormatTemplateList(nil)
	if emptyOutput == "" {
		t.Error("expected non-empty output for nil")
	}
}

func TestBuiltinTemplates(t *testing.T) {
	builtins := BuiltinTemplates()
	if len(builtins) != 2 {
		t.Errorf("expected 2 builtin templates, got %d", len(builtins))
	}
}
