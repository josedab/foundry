package namespace

import (
	"context"
	"log/slog"
	"os"
	"testing"
)

func TestNamespaceManager(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))
	store := NewInMemoryNamespaceStore()
	mgr := NewManager(store, logger)

	ctx := context.Background()

	// Create
	ns, err := mgr.Create(ctx, "test-tenant")
	if err != nil {
		t.Fatalf("Create failed: %v", err)
	}
	if ns.Name != "test-tenant" {
		t.Errorf("expected name 'test-tenant', got %q", ns.Name)
	}
	if ns.APIKey == "" {
		t.Error("expected non-empty API key")
	}
	if !ns.Enabled {
		t.Error("expected enabled namespace")
	}

	// Duplicate
	_, err = mgr.Create(ctx, "test-tenant")
	if err == nil {
		t.Error("expected error for duplicate namespace")
	}

	// Get
	got, err := mgr.Get(ctx, ns.ID)
	if err != nil {
		t.Fatalf("Get failed: %v", err)
	}
	if got.Name != ns.Name {
		t.Errorf("expected %q, got %q", ns.Name, got.Name)
	}

	// List
	list, err := mgr.List(ctx)
	if err != nil {
		t.Fatalf("List failed: %v", err)
	}
	if len(list) != 1 {
		t.Errorf("expected 1 namespace, got %d", len(list))
	}

	// Update
	ns.MaxCostBudget = 200.0
	if err := mgr.Update(ctx, ns); err != nil {
		t.Fatalf("Update failed: %v", err)
	}

	// Delete
	if err := mgr.Delete(ctx, ns.ID); err != nil {
		t.Fatalf("Delete failed: %v", err)
	}
	list, _ = mgr.List(ctx)
	if len(list) != 0 {
		t.Error("expected 0 namespaces after delete")
	}
}

func TestQuotaChecker(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))
	store := NewInMemoryNamespaceStore()

	ns := &Namespace{
		ID:                 "ns-1",
		Name:               "tenant-1",
		MaxConcurrentExecs: 2,
		MaxCostBudget:      1.0,
		MaxWorkflows:       3,
		RateLimitRPM:       5,
		Enabled:            true,
	}
	store.Create(context.Background(), ns)

	checker := NewQuotaChecker(store, logger)
	ctx := context.Background()

	// Workflow quota
	if err := checker.CheckWorkflowQuota(ctx, "ns-1"); err != nil {
		t.Errorf("unexpected workflow quota error: %v", err)
	}
	checker.RecordWorkflowCreated("ns-1")
	checker.RecordWorkflowCreated("ns-1")
	checker.RecordWorkflowCreated("ns-1")
	if err := checker.CheckWorkflowQuota(ctx, "ns-1"); err == nil {
		t.Error("expected workflow quota exceeded error")
	}

	// Execution quota
	if err := checker.CheckExecutionQuota(ctx, "ns-1"); err != nil {
		t.Errorf("unexpected execution quota error: %v", err)
	}
	checker.RecordExecutionStarted("ns-1")
	checker.RecordExecutionStarted("ns-1")
	if err := checker.CheckExecutionQuota(ctx, "ns-1"); err == nil {
		t.Error("expected execution quota exceeded error")
	}
	checker.RecordExecutionCompleted("ns-1")
	if err := checker.CheckExecutionQuota(ctx, "ns-1"); err != nil {
		t.Error("expected execution quota available after completion")
	}

	// Cost quota
	if err := checker.CheckCostQuota(ctx, "ns-1", 0.5); err != nil {
		t.Errorf("unexpected cost quota error: %v", err)
	}
	checker.RecordCost("ns-1", 0.8)
	if err := checker.CheckCostQuota(ctx, "ns-1", 0.5); err == nil {
		t.Error("expected cost quota exceeded error")
	}

	// Rate limit
	for i := 0; i < 5; i++ {
		checker.RecordRequest("ns-1")
	}
	if err := checker.CheckRateLimit(ctx, "ns-1"); err == nil {
		t.Error("expected rate limit exceeded error")
	}
	checker.ResetRateLimits()
	if err := checker.CheckRateLimit(ctx, "ns-1"); err != nil {
		t.Error("expected rate limit available after reset")
	}
}

func TestDisabledNamespace(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))
	store := NewInMemoryNamespaceStore()

	ns := &Namespace{
		ID:      "ns-disabled",
		Name:    "disabled-tenant",
		Enabled: false,
		MaxConcurrentExecs: 10,
		MaxWorkflows: 100,
	}
	store.Create(context.Background(), ns)

	checker := NewQuotaChecker(store, logger)

	if err := checker.CheckWorkflowQuota(context.Background(), "ns-disabled"); err == nil {
		t.Error("expected error for disabled namespace")
	}
	if err := checker.CheckExecutionQuota(context.Background(), "ns-disabled"); err == nil {
		t.Error("expected error for disabled namespace")
	}
}

func TestGetUsage(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))
	store := NewInMemoryNamespaceStore()
	checker := NewQuotaChecker(store, logger)

	// Non-existent namespace usage
	usage := checker.GetUsage("nonexistent")
	if usage.NamespaceID != "nonexistent" {
		t.Error("expected empty usage for nonexistent namespace")
	}

	// Record and check
	checker.RecordExecutionStarted("ns-1")
	checker.RecordCost("ns-1", 0.5)
	usage = checker.GetUsage("ns-1")
	if usage.ActiveExecutions != 1 {
		t.Errorf("expected 1 active execution, got %d", usage.ActiveExecutions)
	}
	if usage.TotalCost != 0.5 {
		t.Errorf("expected cost 0.5, got %f", usage.TotalCost)
	}
}
