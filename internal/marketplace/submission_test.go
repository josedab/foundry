package marketplace

import (
	"context"
	"log/slog"
	"testing"
)

func TestSubmit_Valid(t *testing.T) {
	store := NewInMemoryTemplateStore()
	registry := NewRegistry(store, slog.Default())
	pipeline := NewSubmissionPipeline(registry, slog.Default())
	ctx := context.Background()

	pkg := TemplatePackage{
		Manifest:   Manifest{Name: "my-template", Version: "1.0.0", Category: CategoryAI, Author: "alice"},
		Definition: "name: test\nsteps: []",
	}

	sub, err := pipeline.Submit(ctx, pkg, "alice")
	if err != nil {
		t.Fatal(err)
	}
	if sub.Status != "pending" {
		t.Fatalf("expected pending, got %s", sub.Status)
	}
	if sub.SubmitterID != "alice" {
		t.Fatalf("expected alice, got %s", sub.SubmitterID)
	}
	if sub.ID == "" {
		t.Fatal("expected non-empty ID")
	}
}

func TestSubmit_ValidationFailure(t *testing.T) {
	store := NewInMemoryTemplateStore()
	registry := NewRegistry(store, slog.Default())
	pipeline := NewSubmissionPipeline(registry, slog.Default())

	// Missing name
	_, err := pipeline.Submit(context.Background(), TemplatePackage{
		Manifest:   Manifest{Version: "1.0.0"},
		Definition: "steps: []",
	}, "bob")
	if err == nil {
		t.Fatal("expected validation error for missing name")
	}

	// Missing definition
	_, err = pipeline.Submit(context.Background(), TemplatePackage{
		Manifest: Manifest{Name: "test"},
	}, "bob")
	if err == nil {
		t.Fatal("expected validation error for missing definition")
	}
}

func TestApproveSubmission(t *testing.T) {
	store := NewInMemoryTemplateStore()
	registry := NewRegistry(store, slog.Default())
	pipeline := NewSubmissionPipeline(registry, slog.Default())
	ctx := context.Background()

	pkg := TemplatePackage{
		Manifest:   Manifest{Name: "approved-template", Version: "1.0.0", Category: CategoryAI, Author: "alice"},
		Definition: "name: approved\nsteps: []",
	}
	sub, _ := pipeline.Submit(ctx, pkg, "alice")

	err := pipeline.ApproveSubmission(ctx, sub.ID, "Looks good!")
	if err != nil {
		t.Fatal(err)
	}

	pipeline.mu.RLock()
	approved := pipeline.submissions[sub.ID]
	pipeline.mu.RUnlock()

	if approved.Status != "approved" {
		t.Fatalf("expected approved, got %s", approved.Status)
	}
	if approved.ReviewNotes != "Looks good!" {
		t.Fatalf("expected review notes, got %s", approved.ReviewNotes)
	}
	if approved.ReviewedAt == nil {
		t.Fatal("expected ReviewedAt to be set")
	}
}

func TestApproveSubmission_NotFound(t *testing.T) {
	store := NewInMemoryTemplateStore()
	registry := NewRegistry(store, slog.Default())
	pipeline := NewSubmissionPipeline(registry, slog.Default())

	err := pipeline.ApproveSubmission(context.Background(), "nonexistent", "notes")
	if err == nil {
		t.Fatal("expected error for nonexistent submission")
	}
}

func TestRejectSubmission(t *testing.T) {
	store := NewInMemoryTemplateStore()
	registry := NewRegistry(store, slog.Default())
	pipeline := NewSubmissionPipeline(registry, slog.Default())
	ctx := context.Background()

	pkg := TemplatePackage{
		Manifest:   Manifest{Name: "reject-me", Version: "1.0.0", Category: CategoryAI, Author: "bob"},
		Definition: "name: reject\nsteps: []",
	}
	sub, _ := pipeline.Submit(ctx, pkg, "bob")

	err := pipeline.RejectSubmission(ctx, sub.ID, "Not up to standards")
	if err != nil {
		t.Fatal(err)
	}

	pipeline.mu.RLock()
	rejected := pipeline.submissions[sub.ID]
	pipeline.mu.RUnlock()

	if rejected.Status != "rejected" {
		t.Fatalf("expected rejected, got %s", rejected.Status)
	}
}

func TestRejectSubmission_NotFound(t *testing.T) {
	pipeline := NewSubmissionPipeline(NewRegistry(NewInMemoryTemplateStore(), slog.Default()), slog.Default())
	err := pipeline.RejectSubmission(context.Background(), "nonexistent", "notes")
	if err == nil {
		t.Fatal("expected error for nonexistent submission")
	}
}

func TestListPendingSubmissions(t *testing.T) {
	store := NewInMemoryTemplateStore()
	registry := NewRegistry(store, slog.Default())
	pipeline := NewSubmissionPipeline(registry, slog.Default())
	ctx := context.Background()

	if pending := pipeline.ListPendingSubmissions(); len(pending) != 0 {
		t.Fatalf("expected 0 pending, got %d", len(pending))
	}

	pkg1 := TemplatePackage{
		Manifest:   Manifest{Name: "t1", Version: "1.0", Category: CategoryAI, Author: "a"},
		Definition: "steps: []",
	}
	pkg2 := TemplatePackage{
		Manifest:   Manifest{Name: "t2", Version: "1.0", Category: CategoryAI, Author: "b"},
		Definition: "steps: []",
	}
	sub1, _ := pipeline.Submit(ctx, pkg1, "a")
	pipeline.Submit(ctx, pkg2, "b")

	if pending := pipeline.ListPendingSubmissions(); len(pending) != 2 {
		t.Fatalf("expected 2 pending, got %d", len(pending))
	}

	// Approve one
	pipeline.ApproveSubmission(ctx, sub1.ID, "ok")

	if pending := pipeline.ListPendingSubmissions(); len(pending) != 1 {
		t.Fatalf("expected 1 pending after approve, got %d", len(pending))
	}
}

func TestValidatePackage(t *testing.T) {
	tests := []struct {
		name     string
		pkg      TemplatePackage
		valid    bool
		hasWarn  bool
	}{
		{
			name:  "valid package",
			pkg:   TemplatePackage{Manifest: Manifest{Name: "test", Version: "1.0", Description: "desc"}, Definition: "steps: []"},
			valid: true,
		},
		{
			name:  "missing name",
			pkg:   TemplatePackage{Manifest: Manifest{Version: "1.0"}, Definition: "steps: []"},
			valid: false,
		},
		{
			name:  "missing definition",
			pkg:   TemplatePackage{Manifest: Manifest{Name: "test"}},
			valid: false,
		},
		{
			name:    "missing version warning",
			pkg:     TemplatePackage{Manifest: Manifest{Name: "test"}, Definition: "steps: []"},
			valid:   true,
			hasWarn: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := ValidatePackage(tt.pkg)
			if result.Valid != tt.valid {
				t.Errorf("expected valid=%v, got %v (errors: %v)", tt.valid, result.Valid, result.Errors)
			}
			if tt.hasWarn && len(result.Warnings) == 0 {
				t.Error("expected warnings")
			}
		})
	}
}

func TestMoreBuiltinTemplates(t *testing.T) {
	templates := MoreBuiltinTemplates()
	if len(templates) != 4 {
		t.Fatalf("expected 4 builtin templates, got %d", len(templates))
	}
	for _, tmpl := range templates {
		if tmpl.ID == "" || tmpl.Name == "" || tmpl.Author != "foundry" {
			t.Errorf("invalid builtin template: %+v", tmpl)
		}
	}
}
