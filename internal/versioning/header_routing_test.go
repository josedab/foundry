package versioning

import (
	"log/slog"
	"net/http"
	"testing"

	"github.com/foundry-ai/foundry/internal/model"
)

func TestHeaderRouter_ExplicitVersion(t *testing.T) {
	vs := NewVersionStore(slog.Default())
	router := NewHeaderRouter(vs)

	wf := &model.Workflow{ID: "wf-v1", Name: "test", Version: "1.0.0"}
	if err := vs.Store(wf); err != nil {
		t.Fatal(err)
	}
	wf2 := &model.Workflow{ID: "wf-v2", Name: "test", Version: "2.0.0"}
	if err := vs.Store(wf2); err != nil {
		t.Fatal(err)
	}

	// Explicit version header
	headers := http.Header{}
	headers.Set("X-Foundry-Version", "1.0.0")
	id, err := router.RouteWithHeaders("test", headers)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if id != "wf-v1" {
		t.Fatalf("expected wf-v1, got %s", id)
	}
}

func TestHeaderRouter_FallbackToCanary(t *testing.T) {
	vs := NewVersionStore(slog.Default())
	router := NewHeaderRouter(vs)

	wf := &model.Workflow{ID: "wf-1", Name: "test", Version: "1.0.0"}
	if err := vs.Store(wf); err != nil {
		t.Fatal(err)
	}

	// No headers - falls back to canary/latest
	id, err := router.RouteWithHeaders("test", http.Header{})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if id != "wf-1" {
		t.Fatalf("expected wf-1, got %s", id)
	}
}

func TestHeaderRouter_UnknownWorkflow(t *testing.T) {
	vs := NewVersionStore(slog.Default())
	router := NewHeaderRouter(vs)

	_, err := router.RouteWithHeaders("nonexistent", http.Header{})
	if err == nil {
		t.Fatal("expected error for nonexistent workflow")
	}
}
