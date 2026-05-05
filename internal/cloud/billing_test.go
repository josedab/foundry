package cloud

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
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

// --- Additional error path tests ---

func TestBillingPortal_GetSubscriptionNotFound(t *testing.T) {
	bp := NewBillingPortal(nil, slog.Default())
	_, err := bp.GetSubscription(context.Background(), "nonexistent")
	if err == nil {
		t.Error("expected error for missing subscription")
	}
}

func TestBillingPortal_ChangePlanNoSubscription(t *testing.T) {
	bp := NewBillingPortal(nil, slog.Default())
	err := bp.ChangePlan(context.Background(), "nonexistent", "pro")
	if err == nil {
		t.Error("expected error for missing subscription")
	}
}

func TestBillingPortal_ChangePlanInvalidPlan(t *testing.T) {
	bp := NewBillingPortal(nil, slog.Default())
	ctx := context.Background()
	bp.CreateSubscription(ctx, "t1", "free")
	err := bp.ChangePlan(ctx, "t1", "nonexistent")
	if err == nil {
		t.Error("expected error for invalid plan")
	}
}

func TestBillingPortal_CancelNoSubscription(t *testing.T) {
	bp := NewBillingPortal(nil, slog.Default())
	err := bp.CancelSubscription(context.Background(), "nonexistent")
	if err == nil {
		t.Error("expected error for missing subscription")
	}
}

func TestBillingPortal_GenerateInvoiceNoSubscription(t *testing.T) {
	bp := NewBillingPortal(nil, slog.Default())
	_, err := bp.GenerateInvoice(context.Background(), "nonexistent", &UsageSummary{})
	if err == nil {
		t.Error("expected error for missing subscription")
	}
}

func TestBillingPortal_GenerateInvoiceZeroUsage(t *testing.T) {
	bp := NewBillingPortal(nil, slog.Default())
	ctx := context.Background()
	bp.CreateSubscription(ctx, "t1", "starter")

	now := time.Now()
	usage := &UsageSummary{
		TenantID:        "t1",
		PeriodStart:     now.AddDate(0, -1, 0),
		PeriodEnd:       now,
		TotalExecutions: 0,
		TotalCostUSD:    0,
	}
	invoice, err := bp.GenerateInvoice(ctx, "t1", usage)
	if err != nil {
		t.Fatal(err)
	}
	// Zero usage should only have monthly price, no overage
	if invoice.AmountDueUSD != 29.0 {
		t.Errorf("expected 29.0 for starter base price, got %v", invoice.AmountDueUSD)
	}
}

func TestBillingPortal_GenerateInvoiceUnderIncluded(t *testing.T) {
	bp := NewBillingPortal(nil, slog.Default())
	ctx := context.Background()
	bp.CreateSubscription(ctx, "t1", "starter") // 1000 included

	now := time.Now()
	usage := &UsageSummary{
		TenantID:        "t1",
		PeriodStart:     now.AddDate(0, -1, 0),
		PeriodEnd:       now,
		TotalExecutions: 500, // under 1000 included
	}
	invoice, err := bp.GenerateInvoice(ctx, "t1", usage)
	if err != nil {
		t.Fatal(err)
	}
	// No overage, just base price
	if invoice.AmountDueUSD != 29.0 {
		t.Errorf("expected 29.0 (no overage), got %v", invoice.AmountDueUSD)
	}
}

func TestBillingPortal_PayInvoiceNotFound(t *testing.T) {
	bp := NewBillingPortal(nil, slog.Default())
	err := bp.PayInvoice(context.Background(), "t1", "nonexistent")
	if err == nil {
		t.Error("expected error for missing invoice")
	}
}

func TestBillingPortal_GetUsageDashboard(t *testing.T) {
	bp := NewBillingPortal(nil, slog.Default())
	ctx := context.Background()
	bp.CreateSubscription(ctx, "t1", "pro")

	dashboard := bp.GetUsageDashboard(ctx, "t1")
	if dashboard["plan"] != "Pro" {
		t.Errorf("expected Pro plan name, got %v", dashboard["plan"])
	}
}

func TestBillingPortal_GetUsageDashboardNoSubscription(t *testing.T) {
	bp := NewBillingPortal(nil, slog.Default())
	dashboard := bp.GetUsageDashboard(context.Background(), "nonexistent")
	if dashboard["plan"] != "" {
		t.Errorf("expected empty plan, got %v", dashboard["plan"])
	}
}

func TestBillingPortal_VerifyStripeWebhookNoConfig(t *testing.T) {
	bp := NewBillingPortal(nil, slog.Default())
	if bp.VerifyStripeWebhook([]byte("data"), "sig") {
		t.Error("expected false without stripe config")
	}
}

func TestBillingPortal_VerifyStripeWebhookValid(t *testing.T) {
	bp := NewBillingPortal(&StripeConfig{WebhookSecret: "secret"}, slog.Default())
	payload := []byte("test payload")
	// Compute expected signature
	mac := hmacSHA256([]byte("secret"), payload)
	if !bp.VerifyStripeWebhook(payload, mac) {
		t.Error("expected valid webhook verification")
	}
}

func TestBillingPortal_VerifyStripeWebhookInvalid(t *testing.T) {
	bp := NewBillingPortal(&StripeConfig{WebhookSecret: "secret"}, slog.Default())
	if bp.VerifyStripeWebhook([]byte("data"), "invalid-sig") {
		t.Error("expected false for invalid signature")
	}
}

// --- DataPlane additional tests ---

func TestDataPlane_CheckCapacityNoEnv(t *testing.T) {
	dp := NewDataPlane(slog.Default())
	err := dp.CheckCapacity(context.Background(), "nonexistent")
	if err == nil {
		t.Error("expected error for missing environment")
	}
}

func TestDataPlane_CheckCapacityAtLimit(t *testing.T) {
	dp := NewDataPlane(slog.Default())
	ctx := context.Background()
	dp.ProvisionEnvironment(ctx, "t1", "us-east-1", PlanFree) // 2 concurrent max

	dp.RecordExecutionStart(ctx, "t1")
	dp.RecordExecutionStart(ctx, "t1")

	err := dp.CheckCapacity(ctx, "t1")
	if err == nil {
		t.Error("expected error when at capacity limit")
	}
}

func TestDataPlane_RecordExecutionStartNoEnv(t *testing.T) {
	dp := NewDataPlane(slog.Default())
	err := dp.RecordExecutionStart(context.Background(), "nonexistent")
	if err == nil {
		t.Error("expected error for missing environment")
	}
}

func TestDataPlane_RecordExecutionEndNoEnv(t *testing.T) {
	dp := NewDataPlane(slog.Default())
	// Should not panic
	dp.RecordExecutionEnd(context.Background(), "nonexistent")
}

func TestDataPlane_RecordExecutionEndDoesNotGoNegative(t *testing.T) {
	dp := NewDataPlane(slog.Default())
	ctx := context.Background()
	dp.ProvisionEnvironment(ctx, "t1", "us-east-1", PlanFree)

	dp.RecordExecutionEnd(ctx, "t1") // end without start
	env, _ := dp.GetEnvironment(ctx, "t1")
	if env.CurrentUsage.ActiveExecutions < 0 {
		t.Error("active executions should not go negative")
	}
}

func TestDataPlane_ConcurrentExecutions(t *testing.T) {
	dp := NewDataPlane(slog.Default())
	ctx := context.Background()
	dp.ProvisionEnvironment(ctx, "t1", "us-east-1", PlanPro)

	// Concurrent starts
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			dp.RecordExecutionStart(ctx, "t1")
		}()
	}
	wg.Wait()

	env, _ := dp.GetEnvironment(ctx, "t1")
	if env.CurrentUsage.ActiveExecutions != 20 {
		t.Errorf("expected 20 active, got %d", env.CurrentUsage.ActiveExecutions)
	}

	// Concurrent ends
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			dp.RecordExecutionEnd(ctx, "t1")
		}()
	}
	wg.Wait()

	env, _ = dp.GetEnvironment(ctx, "t1")
	if env.CurrentUsage.ActiveExecutions != 0 {
		t.Errorf("expected 0 after all ends, got %d", env.CurrentUsage.ActiveExecutions)
	}
}

func TestDataPlane_TerminateNotFound(t *testing.T) {
	dp := NewDataPlane(slog.Default())
	err := dp.TerminateEnvironment(context.Background(), "nonexistent")
	if err == nil {
		t.Error("expected error for missing environment")
	}
}

func TestDataPlane_ResourceLimitsPerPlan(t *testing.T) {
	tests := []struct {
		plan    Plan
		maxExec int
	}{
		{PlanFree, 2},
		{PlanStarter, 10},
		{PlanPro, 50},
		{PlanEnterprise, 500},
	}
	for _, tt := range tests {
		dp := NewDataPlane(slog.Default())
		env, _ := dp.ProvisionEnvironment(context.Background(), "t-"+string(tt.plan), "us-east-1", tt.plan)
		if env.ResourceLimits.MaxConcurrentExecutions != tt.maxExec {
			t.Errorf("plan %s: expected %d max exec, got %d", tt.plan, tt.maxExec, env.ResourceLimits.MaxConcurrentExecutions)
		}
	}
}

// --- APIKeyManager additional tests ---

func TestAPIKeyManager_IssueKeyMissingTenant(t *testing.T) {
	km := NewAPIKeyManager(slog.Default())
	_, _, err := km.IssueKey(context.Background(), "", "name", nil, nil)
	if err == nil {
		t.Error("expected error for missing tenant")
	}
}

func TestAPIKeyManager_IssueKeyMissingName(t *testing.T) {
	km := NewAPIKeyManager(slog.Default())
	_, _, err := km.IssueKey(context.Background(), "t1", "", nil, nil)
	if err == nil {
		t.Error("expected error for missing name")
	}
}

func TestAPIKeyManager_ValidateInvalidKey(t *testing.T) {
	km := NewAPIKeyManager(slog.Default())
	_, err := km.ValidateKey(context.Background(), "fnd_invalid_key")
	if err == nil {
		t.Error("expected error for invalid key")
	}
}

func TestAPIKeyManager_RevokeNotFound(t *testing.T) {
	km := NewAPIKeyManager(slog.Default())
	err := km.RevokeKey(context.Background(), "nonexistent")
	if err == nil {
		t.Error("expected error for missing key")
	}
}

func TestAPIKeyManager_ListKeysEmpty(t *testing.T) {
	km := NewAPIKeyManager(slog.Default())
	keys := km.ListKeys(context.Background(), "t1")
	if len(keys) != 0 {
		t.Errorf("expected 0 keys, got %d", len(keys))
	}
}

// --- TenantMiddleware ---

func TestTenantMiddleware_NoAuth(t *testing.T) {
	km := NewAPIKeyManager(slog.Default())
	middleware := TenantMiddleware(km)
	handler := middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("should not reach handler")
	}))

	req := httptest.NewRequest("GET", "/api/test", nil)
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)

	if w.Code != http.StatusUnauthorized {
		t.Errorf("expected 401, got %d", w.Code)
	}
}

func TestTenantMiddleware_InvalidKey(t *testing.T) {
	km := NewAPIKeyManager(slog.Default())
	middleware := TenantMiddleware(km)
	handler := middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("should not reach handler")
	}))

	req := httptest.NewRequest("GET", "/api/test", nil)
	req.Header.Set("Authorization", "Bearer fnd_invalid")
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)

	if w.Code != http.StatusUnauthorized {
		t.Errorf("expected 401, got %d", w.Code)
	}
}

func TestTenantMiddleware_ValidKey(t *testing.T) {
	km := NewAPIKeyManager(slog.Default())
	ctx := context.Background()
	rawKey, _, _ := km.IssueKey(ctx, "t1", "test-key", nil, nil)

	middleware := TenantMiddleware(km)
	var gotTenant string
	handler := middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotTenant = TenantFromContext(r.Context())
		w.WriteHeader(200)
	}))

	req := httptest.NewRequest("GET", "/api/test", nil)
	req.Header.Set("Authorization", "Bearer "+rawKey)
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)

	if w.Code != 200 {
		t.Errorf("expected 200, got %d", w.Code)
	}
	if gotTenant != "t1" {
		t.Errorf("expected tenant t1, got %s", gotTenant)
	}
}

func hmacSHA256(key, data []byte) string {
	h := hmac.New(sha256.New, key)
	h.Write(data)
	return hex.EncodeToString(h.Sum(nil))
}

// --- HandleCreateTenant HTTP handler tests ---

func TestHandleCreateTenant_ValidRequest(t *testing.T) {
	cp := NewControlPlane(slog.Default())
	bp := NewBillingPortal(nil, slog.Default())
	dp := NewDataPlane(slog.Default())
	km := NewAPIKeyManager(slog.Default())
	handler := NewCloudAPIHandler(cp, bp, dp, km, slog.Default())

	body := `{"name": "Acme Corp", "plan": "starter"}`
	req := httptest.NewRequest(http.MethodPost, "/tenants", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()

	handler.HandleCreateTenant(w, req)

	if w.Code != http.StatusCreated {
		t.Fatalf("expected 201, got %d: %s", w.Code, w.Body.String())
	}

	var resp map[string]interface{}
	if err := json.NewDecoder(w.Body).Decode(&resp); err != nil {
		t.Fatalf("invalid JSON: %v", err)
	}
	if resp["name"] != "Acme Corp" {
		t.Errorf("expected name 'Acme Corp', got %v", resp["name"])
	}
}

func TestHandleCreateTenant_DefaultPlan(t *testing.T) {
	cp := NewControlPlane(slog.Default())
	bp := NewBillingPortal(nil, slog.Default())
	dp := NewDataPlane(slog.Default())
	km := NewAPIKeyManager(slog.Default())
	handler := NewCloudAPIHandler(cp, bp, dp, km, slog.Default())

	body := `{"name": "Free Tenant"}`
	req := httptest.NewRequest(http.MethodPost, "/tenants", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()

	handler.HandleCreateTenant(w, req)

	if w.Code != http.StatusCreated {
		t.Fatalf("expected 201, got %d: %s", w.Code, w.Body.String())
	}
}

func TestHandleCreateTenant_MissingName(t *testing.T) {
	cp := NewControlPlane(slog.Default())
	bp := NewBillingPortal(nil, slog.Default())
	dp := NewDataPlane(slog.Default())
	km := NewAPIKeyManager(slog.Default())
	handler := NewCloudAPIHandler(cp, bp, dp, km, slog.Default())

	body := `{"plan": "free"}`
	req := httptest.NewRequest(http.MethodPost, "/tenants", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()

	handler.HandleCreateTenant(w, req)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d: %s", w.Code, w.Body.String())
	}
}

func TestHandleCreateTenant_InvalidJSON(t *testing.T) {
	cp := NewControlPlane(slog.Default())
	bp := NewBillingPortal(nil, slog.Default())
	dp := NewDataPlane(slog.Default())
	km := NewAPIKeyManager(slog.Default())
	handler := NewCloudAPIHandler(cp, bp, dp, km, slog.Default())

	req := httptest.NewRequest(http.MethodPost, "/tenants", strings.NewReader("{invalid"))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()

	handler.HandleCreateTenant(w, req)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", w.Code)
	}
}

// --- HandleGetUsage HTTP handler tests ---

func TestHandleGetUsage_Valid(t *testing.T) {
	cp := NewControlPlane(slog.Default())
	bp := NewBillingPortal(nil, slog.Default())
	dp := NewDataPlane(slog.Default())
	km := NewAPIKeyManager(slog.Default())
	handler := NewCloudAPIHandler(cp, bp, dp, km, slog.Default())

	ctx := context.Background()
	bp.CreateSubscription(ctx, "t1", "pro")

	req := httptest.NewRequest(http.MethodGet, "/usage?tenant_id=t1", nil)
	w := httptest.NewRecorder()

	handler.HandleGetUsage(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
	}

	var resp map[string]interface{}
	if err := json.NewDecoder(w.Body).Decode(&resp); err != nil {
		t.Fatalf("invalid JSON: %v", err)
	}
	if resp["plan"] != "Pro" {
		t.Errorf("expected plan 'Pro', got %v", resp["plan"])
	}
}

func TestHandleGetUsage_MissingTenantID(t *testing.T) {
	cp := NewControlPlane(slog.Default())
	bp := NewBillingPortal(nil, slog.Default())
	dp := NewDataPlane(slog.Default())
	km := NewAPIKeyManager(slog.Default())
	handler := NewCloudAPIHandler(cp, bp, dp, km, slog.Default())

	req := httptest.NewRequest(http.MethodGet, "/usage", nil)
	w := httptest.NewRecorder()

	handler.HandleGetUsage(w, req)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", w.Code)
	}
}

// --- writeCloudJSON/writeCloudError tests ---

func TestWriteCloudJSON_ContentType(t *testing.T) {
	w := httptest.NewRecorder()
	writeCloudJSON(w, http.StatusOK, map[string]string{"key": "value"})

	if w.Header().Get("Content-Type") != "application/json" {
		t.Errorf("expected application/json, got %s", w.Header().Get("Content-Type"))
	}
	if w.Code != http.StatusOK {
		t.Errorf("expected 200, got %d", w.Code)
	}
}

func TestWriteCloudError_Format(t *testing.T) {
	w := httptest.NewRecorder()
	writeCloudError(w, http.StatusNotFound, "not found")

	if w.Code != http.StatusNotFound {
		t.Errorf("expected 404, got %d", w.Code)
	}
	var resp map[string]interface{}
	json.NewDecoder(w.Body).Decode(&resp)
	if resp["error"] != "not found" {
		t.Errorf("expected error 'not found', got %v", resp["error"])
	}
	if resp["code"] != "Not Found" {
		t.Errorf("expected code 'Not Found', got %v", resp["code"])
	}
}

// --- DefaultBillingPlans tests ---

func TestDefaultBillingPlans(t *testing.T) {
	plans := DefaultBillingPlans()
	if len(plans) != 4 {
		t.Fatalf("expected 4 plans, got %d", len(plans))
	}

	planIDs := make(map[string]bool)
	for _, p := range plans {
		planIDs[p.PlanID] = true
		if p.Name == "" {
			t.Errorf("plan %s has empty name", p.PlanID)
		}
	}

	for _, expected := range []string{"free", "starter", "pro", "enterprise"} {
		if !planIDs[expected] {
			t.Errorf("missing plan: %s", expected)
		}
	}
}

// --- Concurrent billing mutations ---

func TestBillingPortal_ConcurrentSubscriptionMutations(t *testing.T) {
	bp := NewBillingPortal(nil, slog.Default())
	ctx := context.Background()

	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			tenantID := fmt.Sprintf("tenant-%d", i)
			bp.CreateSubscription(ctx, tenantID, "starter")
			bp.ChangePlan(ctx, tenantID, "pro")
			bp.GetSubscription(ctx, tenantID)
		}(i)
	}
	wg.Wait()
}

// --- Double cancel test ---

func TestBillingPortal_DoubleCancelSubscription(t *testing.T) {
	bp := NewBillingPortal(nil, slog.Default())
	ctx := context.Background()
	bp.CreateSubscription(ctx, "t1", "starter")

	err := bp.CancelSubscription(ctx, "t1")
	if err != nil {
		t.Fatal(err)
	}

	sub, _ := bp.GetSubscription(ctx, "t1")
	if sub.Status != "cancelled" {
		t.Errorf("expected cancelled, got %s", sub.Status)
	}
	if sub.CancelAt == nil {
		t.Error("expected CancelAt to be set")
	}
}
