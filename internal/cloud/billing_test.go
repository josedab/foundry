package cloud

import (
	"context"
	"log/slog"
	"testing"
	"time"
)

func TestBillingPortal_CreateSubscription(t *testing.T) {
	bp := NewBillingPortal(nil, slog.Default())
	ctx := context.Background()

	sub, err := bp.CreateSubscription(ctx, "tenant1", "pro")
	if err != nil {
		t.Fatal(err)
	}
	if sub.PlanID != "pro" {
		t.Errorf("expected pro, got %s", sub.PlanID)
	}
	if sub.Status != "active" {
		t.Errorf("expected active, got %s", sub.Status)
	}

	// Duplicate should fail
	_, err = bp.CreateSubscription(ctx, "tenant1", "starter")
	if err == nil {
		t.Error("expected error for duplicate subscription")
	}
}

func TestBillingPortal_ChangePlan(t *testing.T) {
	bp := NewBillingPortal(nil, slog.Default())
	ctx := context.Background()
	_, _ = bp.CreateSubscription(ctx, "t1", "starter")

	err := bp.ChangePlan(ctx, "t1", "pro")
	if err != nil {
		t.Fatal(err)
	}

	sub, _ := bp.GetSubscription(ctx, "t1")
	if sub.PlanID != "pro" {
		t.Errorf("expected pro, got %s", sub.PlanID)
	}
}

func TestBillingPortal_CancelSubscription(t *testing.T) {
	bp := NewBillingPortal(nil, slog.Default())
	ctx := context.Background()
	_, _ = bp.CreateSubscription(ctx, "t1", "starter")

	err := bp.CancelSubscription(ctx, "t1")
	if err != nil {
		t.Fatal(err)
	}

	sub, _ := bp.GetSubscription(ctx, "t1")
	if sub.Status != "cancelled" {
		t.Errorf("expected cancelled, got %s", sub.Status)
	}
}

func TestBillingPortal_GenerateInvoice(t *testing.T) {
	bp := NewBillingPortal(nil, slog.Default())
	ctx := context.Background()
	_, _ = bp.CreateSubscription(ctx, "t1", "starter")

	now := time.Now()
	usage := &UsageSummary{
		TenantID:        "t1",
		PeriodStart:     now.AddDate(0, -1, 0),
		PeriodEnd:       now,
		TotalExecutions: 1500,
		TotalCostUSD:    15.0,
	}

	invoice, err := bp.GenerateInvoice(ctx, "t1", usage)
	if err != nil {
		t.Fatal(err)
	}
	if invoice.AmountDueUSD <= 0 {
		t.Error("expected positive invoice amount")
	}

	// List invoices
	invoices, _ := bp.ListInvoices(ctx, "t1")
	if len(invoices) != 1 {
		t.Errorf("expected 1 invoice, got %d", len(invoices))
	}

	// Pay invoice
	err = bp.PayInvoice(ctx, "t1", invoice.ID)
	if err != nil {
		t.Fatal(err)
	}
}

func TestBillingPortal_PaymentMethod(t *testing.T) {
	bp := NewBillingPortal(nil, slog.Default())
	ctx := context.Background()

	err := bp.SetPaymentMethod(ctx, &PaymentMethod{
		TenantID: "t1",
		Type:     "card",
		Last4:    "4242",
		Brand:    "visa",
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestDataPlane_ProvisionAndCheck(t *testing.T) {
	dp := NewDataPlane(slog.Default())
	ctx := context.Background()

	env, err := dp.ProvisionEnvironment(ctx, "t1", "us-east-1", PlanPro)
	if err != nil {
		t.Fatal(err)
	}
	if env.ResourceLimits.MaxConcurrentExecutions != 50 {
		t.Errorf("expected 50, got %d", env.ResourceLimits.MaxConcurrentExecutions)
	}

	// Check capacity
	err = dp.CheckCapacity(ctx, "t1")
	if err != nil {
		t.Fatal(err)
	}

	// Record executions
	_ = dp.RecordExecutionStart(ctx, "t1")
	retrieved, _ := dp.GetEnvironment(ctx, "t1")
	if retrieved.CurrentUsage.ActiveExecutions != 1 {
		t.Errorf("expected 1, got %d", retrieved.CurrentUsage.ActiveExecutions)
	}

	dp.RecordExecutionEnd(ctx, "t1")
	retrieved, _ = dp.GetEnvironment(ctx, "t1")
	if retrieved.CurrentUsage.ActiveExecutions != 0 {
		t.Errorf("expected 0, got %d", retrieved.CurrentUsage.ActiveExecutions)
	}
}

func TestDataPlane_Duplicate(t *testing.T) {
	dp := NewDataPlane(slog.Default())
	ctx := context.Background()
	_, _ = dp.ProvisionEnvironment(ctx, "t1", "us-east-1", PlanFree)
	_, err := dp.ProvisionEnvironment(ctx, "t1", "us-west-2", PlanFree)
	if err == nil {
		t.Error("expected error for duplicate environment")
	}
}

func TestDataPlane_Terminate(t *testing.T) {
	dp := NewDataPlane(slog.Default())
	ctx := context.Background()
	_, _ = dp.ProvisionEnvironment(ctx, "t1", "us-east-1", PlanFree)
	err := dp.TerminateEnvironment(ctx, "t1")
	if err != nil {
		t.Fatal(err)
	}
	_, err = dp.GetEnvironment(ctx, "t1")
	if err == nil {
		t.Error("expected error after termination")
	}
}

func TestAPIKeyManager_IssueAndValidate(t *testing.T) {
	km := NewAPIKeyManager(slog.Default())
	ctx := context.Background()

	rawKey, entry, err := km.IssueKey(ctx, "t1", "production", []string{"read", "write"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if rawKey == "" {
		t.Fatal("expected API key")
	}
	if entry.Prefix == "" {
		t.Error("expected key prefix")
	}

	// Validate
	validated, err := km.ValidateKey(ctx, rawKey)
	if err != nil {
		t.Fatal(err)
	}
	if validated.TenantID != "t1" {
		t.Errorf("expected t1, got %s", validated.TenantID)
	}

	// List keys
	keys := km.ListKeys(ctx, "t1")
	if len(keys) != 1 {
		t.Errorf("expected 1 key, got %d", len(keys))
	}
}

func TestAPIKeyManager_RevokeKey(t *testing.T) {
	km := NewAPIKeyManager(slog.Default())
	ctx := context.Background()

	rawKey, entry, _ := km.IssueKey(ctx, "t1", "temp", nil, nil)
	_ = km.RevokeKey(ctx, entry.ID)

	_, err := km.ValidateKey(ctx, rawKey)
	if err == nil {
		t.Error("expected error for revoked key")
	}
}

func TestAPIKeyManager_ExpiredKey(t *testing.T) {
	km := NewAPIKeyManager(slog.Default())
	ctx := context.Background()

	past := time.Now().Add(-1 * time.Hour)
	rawKey, _, _ := km.IssueKey(ctx, "t1", "expired", nil, &past)

	_, err := km.ValidateKey(ctx, rawKey)
	if err == nil {
		t.Error("expected error for expired key")
	}
}

func TestDefaultEdgeRegions(t *testing.T) {
	regions := DefaultEdgeRegions()
	if len(regions) == 0 {
		t.Fatal("expected edge regions")
	}
	for _, r := range regions {
		if r.ID == "" || r.Name == "" {
			t.Error("expected non-empty region fields")
		}
	}
}

func TestTenantFromContext(t *testing.T) {
	ctx := context.WithValue(context.Background(), tenantContextKey, "t1")
	if TenantFromContext(ctx) != "t1" {
		t.Error("expected t1")
	}
	if TenantFromContext(context.Background()) != "" {
		t.Error("expected empty for missing context")
	}
}

func TestBillingPortal_InvalidPlan(t *testing.T) {
	bp := NewBillingPortal(nil, slog.Default())
	_, err := bp.CreateSubscription(context.Background(), "t1", "nonexistent")
	if err == nil {
		t.Error("expected error for invalid plan")
	}
}
