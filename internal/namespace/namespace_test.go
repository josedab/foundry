package namespace

import (
	"context"
	"log/slog"
	"os"
	"testing"
	"time"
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

	// Workflow quota (CheckWorkflowQuota atomically checks and increments)
	if err := checker.CheckWorkflowQuota(ctx, "ns-1"); err != nil {
		t.Errorf("unexpected workflow quota error: %v", err)
	}
	// First check incremented to 1, add 2 more to reach limit of 3
	checker.RecordWorkflowCreated("ns-1")
	checker.RecordWorkflowCreated("ns-1")
	if err := checker.CheckWorkflowQuota(ctx, "ns-1"); err == nil {
		t.Error("expected workflow quota exceeded error")
	}

	// Execution quota (CheckExecutionQuota atomically checks and increments)
	if err := checker.CheckExecutionQuota(ctx, "ns-1"); err != nil {
		t.Errorf("unexpected execution quota error: %v", err)
	}
	// First check incremented to 1, add 1 more to reach limit of 2
	checker.RecordExecutionStarted("ns-1")
	if err := checker.CheckExecutionQuota(ctx, "ns-1"); err == nil {
		t.Error("expected execution quota exceeded error")
	}
	checker.RecordExecutionCompleted("ns-1")
	if err := checker.CheckExecutionQuota(ctx, "ns-1"); err != nil {
		t.Error("expected execution quota available after completion")
	}

	// Cost quota (CheckCostQuota atomically checks and increments)
	if err := checker.CheckCostQuota(ctx, "ns-1", 0.5); err != nil {
		t.Errorf("unexpected cost quota error: %v", err)
	}
	// First check added 0.5, add 0.3 more, then check with 0.5 should exceed 1.0
	checker.RecordCost("ns-1", 0.3)
	if err := checker.CheckCostQuota(ctx, "ns-1", 0.5); err == nil {
		t.Error("expected cost quota exceeded error")
	}

	// Rate limit (CheckRateLimit atomically checks and increments)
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

func TestCheckWorkflowQuota_NoUsageRecord(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))
	store := NewInMemoryNamespaceStore()
	ns := &Namespace{
		ID: "ns-new", Name: "new-tenant", Enabled: true,
		MaxWorkflows: 10, MaxConcurrentExecs: 5,
	}
	store.Create(context.Background(), ns)

	checker := NewQuotaChecker(store, logger)
	// No usage recorded yet — should pass
	if err := checker.CheckWorkflowQuota(context.Background(), "ns-new"); err != nil {
		t.Errorf("expected nil when no usage, got: %v", err)
	}
}

func TestCheckExecutionQuota_NilUsage(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))
	store := NewInMemoryNamespaceStore()
	ns := &Namespace{
		ID: "ns-nil", Name: "nil-tenant", Enabled: true,
		MaxConcurrentExecs: 5, MaxWorkflows: 10,
	}
	store.Create(context.Background(), ns)

	checker := NewQuotaChecker(store, logger)
	if err := checker.CheckExecutionQuota(context.Background(), "ns-nil"); err != nil {
		t.Errorf("expected nil when usage is nil, got: %v", err)
	}
}

func TestRecordExecutionCompleted_NilUsage(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))
	store := NewInMemoryNamespaceStore()
	checker := NewQuotaChecker(store, logger)

	// Should not panic when no usage exists
	checker.RecordExecutionCompleted("nonexistent")

	usage := checker.GetUsage("nonexistent")
	if usage.ActiveExecutions != 0 {
		t.Errorf("expected 0 active executions, got %d", usage.ActiveExecutions)
	}
}

func TestStartRateLimitReset_ContextCancellation(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))
	store := NewInMemoryNamespaceStore()
	checker := NewQuotaChecker(store, logger)

	ctx, cancel := context.WithCancel(context.Background())
	checker.StartRateLimitReset(ctx)
	cancel()
	// Goroutine should exit — no panic, no leak
	// Allow goroutine to complete
	time.Sleep(10 * time.Millisecond)
}

func TestGetNamespace_NonExistent(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))
	store := NewInMemoryNamespaceStore()
	mgr := NewManager(store, logger)

	_, err := mgr.Get(context.Background(), "nonexistent")
	if err == nil {
		t.Fatal("expected error for nonexistent namespace")
	}
}

func TestConcurrentQuotaOperations(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))
	store := NewInMemoryNamespaceStore()
	ns := &Namespace{
		ID: "ns-race", Name: "race-tenant", Enabled: true,
		MaxConcurrentExecs: 1000, MaxWorkflows: 1000, MaxCostBudget: 1000,
		RateLimitRPM: 1000,
	}
	store.Create(context.Background(), ns)

	checker := NewQuotaChecker(store, logger)
	ctx := context.Background()

	done := make(chan struct{})
	for i := 0; i < 50; i++ {
		go func() {
			defer func() { done <- struct{}{} }()
			checker.RecordExecutionStarted("ns-race")
			checker.CheckExecutionQuota(ctx, "ns-race")
			checker.RecordCost("ns-race", 0.01)
			checker.RecordRequest("ns-race")
			checker.RecordExecutionCompleted("ns-race")
		}()
	}
	for i := 0; i < 50; i++ {
		<-done
	}

	usage := checker.GetUsage("ns-race")
	if usage.TotalCost < 0.49 {
		t.Errorf("expected ~0.50 cost, got %f", usage.TotalCost)
	}
}

func TestCreateNamespace_EmptyName(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))
	store := NewInMemoryNamespaceStore()
	mgr := NewManager(store, logger)

	_, err := mgr.Create(context.Background(), "")
	if err == nil {
		t.Fatal("expected error for empty name")
	}
}
