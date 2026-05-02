package marketplace

import (
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"testing"
	"time"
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

func TestDeploy_Success(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))
	store := NewInMemoryTemplateStore()
	registry := NewRegistry(store, logger)
	registry.localDir = t.TempDir()

	ctx := context.Background()
	tmpl, _ := registry.Publish(ctx, Manifest{
		Name: "deploy-test", Version: "1.0", Description: "test", Author: "test",
	}, "name: deploy-test\nsteps: []")

	outputPath := filepath.Join(t.TempDir(), "output.yaml")
	if err := registry.Deploy(ctx, tmpl.ID, outputPath); err != nil {
		t.Fatalf("Deploy: %v", err)
	}

	data, err := os.ReadFile(outputPath)
	if err != nil {
		t.Fatalf("read deployed file: %v", err)
	}
	if string(data) != "name: deploy-test\nsteps: []" {
		t.Errorf("unexpected content: %s", data)
	}
}

func TestDeploy_WriteFileFails(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))
	store := NewInMemoryTemplateStore()
	registry := NewRegistry(store, logger)

	ctx := context.Background()
	tmpl, _ := registry.Publish(ctx, Manifest{
		Name: "fail-test", Version: "1.0", Description: "test", Author: "test",
	}, "definition")

	// Try to write to a path where the parent is a file, not directory
	tmpFile := filepath.Join(t.TempDir(), "afile")
	os.WriteFile(tmpFile, []byte("not a dir"), 0o644)
	outputPath := filepath.Join(tmpFile, "sub", "output.yaml")

	err := registry.Deploy(ctx, tmpl.ID, outputPath)
	if err == nil {
		t.Fatal("expected error when MkdirAll fails")
	}
}

func TestDeploy_TemplateNotFound(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))
	store := NewInMemoryTemplateStore()
	registry := NewRegistry(store, logger)

	err := registry.Deploy(context.Background(), "nonexistent", "/tmp/out.yaml")
	if err == nil {
		t.Fatal("expected error for nonexistent template")
	}
}

func TestListLocal_EmptyDirectory(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))
	store := NewInMemoryTemplateStore()
	registry := NewRegistry(store, logger)
	registry.localDir = t.TempDir()

	templates, err := registry.ListLocal()
	if err != nil {
		t.Fatalf("ListLocal: %v", err)
	}
	if len(templates) != 0 {
		t.Errorf("expected 0 templates in empty dir, got %d", len(templates))
	}
}

func TestListLocal_WithTemplates(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))
	store := NewInMemoryTemplateStore()
	registry := NewRegistry(store, logger)
	dir := t.TempDir()
	registry.localDir = dir

	os.WriteFile(filepath.Join(dir, "wf1.yaml"), []byte("test"), 0o644)
	os.WriteFile(filepath.Join(dir, "wf2.yml"), []byte("test"), 0o644)
	os.WriteFile(filepath.Join(dir, "readme.txt"), []byte("test"), 0o644)

	templates, err := registry.ListLocal()
	if err != nil {
		t.Fatalf("ListLocal: %v", err)
	}
	if len(templates) != 2 {
		t.Errorf("expected 2 yaml templates, got %d: %v", len(templates), templates)
	}
}

func TestTruncate(t *testing.T) {
	tests := []struct {
		input  string
		maxLen int
		want   string
	}{
		{"short", 10, "short"},
		{"exactly10!", 10, "exactly10!"},
		{"this is too long", 10, "this is..."},
		{"abc", 3, "abc"},
		{"abcd", 3, "..."},
	}
	for _, tt := range tests {
		got := truncate(tt.input, tt.maxLen)
		if got != tt.want {
			t.Errorf("truncate(%q, %d) = %q, want %q", tt.input, tt.maxLen, got, tt.want)
		}
	}
}

func TestSearch_DefaultLimit(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))
	store := NewInMemoryTemplateStore()
	registry := NewRegistry(store, logger)

	ctx := context.Background()
	// Search with limit=0 should default to 20
	results, err := registry.Search(ctx, Filter{Limit: 0})
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if results == nil {
		// No templates, that's fine — just verifying no error with limit=0
		return
	}
}

func TestInMemoryStore_Update(t *testing.T) {
	store := NewInMemoryTemplateStore()
	ctx := context.Background()

	tmpl := &Template{ID: "t1", Name: "original", Version: "1.0"}
	store.Create(ctx, tmpl)

	tmpl.Name = "updated"
	store.Update(ctx, tmpl)

	got, err := store.Get(ctx, "t1")
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if got.Name != "updated" {
		t.Errorf("expected updated name, got %s", got.Name)
	}
}

func TestInMemoryStore_Delete(t *testing.T) {
	store := NewInMemoryTemplateStore()
	ctx := context.Background()

	tmpl := &Template{ID: "t1", Name: "delete-me"}
	store.Create(ctx, tmpl)
	store.Delete(ctx, "t1")

	_, err := store.Get(ctx, "t1")
	if err == nil {
		t.Fatal("expected error after delete")
	}
}

func TestInMemoryStore_ListSorting(t *testing.T) {
	store := NewInMemoryTemplateStore()
	ctx := context.Background()

	store.Create(ctx, &Template{ID: "1", Name: "beta", Downloads: 10, Rating: 3.0, CreatedAt: time.Now().Add(-time.Hour)})
	store.Create(ctx, &Template{ID: "2", Name: "alpha", Downloads: 50, Rating: 5.0, CreatedAt: time.Now()})

	// Sort by downloads
	results, _ := store.List(ctx, Filter{SortBy: "downloads", Limit: 10})
	if len(results) != 2 || results[0].Name != "alpha" {
		t.Errorf("expected alpha first by downloads")
	}

	// Sort by rating
	results, _ = store.List(ctx, Filter{SortBy: "rating", Limit: 10})
	if len(results) != 2 || results[0].Rating != 5.0 {
		t.Errorf("expected highest rating first")
	}

	// Sort by name
	results, _ = store.List(ctx, Filter{SortBy: "name", Limit: 10})
	if len(results) != 2 || results[0].Name != "alpha" {
		t.Errorf("expected alpha first by name")
	}
}
