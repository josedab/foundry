package cloud

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
)

func newTestLifecycleManager(logger *slog.Logger) *TenantLifecycleManager {
	cp := NewControlPlane(logger)
	bp := NewBillingPortal(nil, logger)
	dp := NewDataPlane(logger)
	km := NewAPIKeyManager(logger)
	return NewTenantLifecycleManager(cp, bp, dp, km, logger)
}

func TestOnboard_FullFlow(t *testing.T) {
	tlm := newTestLifecycleManager(slog.Default())
	ctx := context.Background()

	tenant, apiKey, err := tlm.Onboard(ctx, "Acme Corp", "admin@acme.com", "Alice", PlanStarter, "us-west-2")
	if err != nil {
		t.Fatal(err)
	}
	if tenant == nil {
		t.Fatal("expected non-nil tenant")
	}
	if tenant.Name != "Acme Corp" {
		t.Fatalf("expected Acme Corp, got %s", tenant.Name)
	}
	if tenant.Plan != PlanStarter {
		t.Fatalf("expected starter plan, got %s", tenant.Plan)
	}
	if apiKey == "" {
		t.Fatal("expected non-empty API key")
	}

	// Verify onboarding state
	state, err := tlm.GetOnboardingState(ctx, tenant.ID)
	if err != nil {
		t.Fatal(err)
	}
	if state.CompletedAt == nil {
		t.Fatal("expected completed onboarding")
	}

	completed := 0
	for _, step := range state.Steps {
		if step.Status == "completed" {
			completed++
		}
	}
	if completed != 5 {
		t.Fatalf("expected 5 completed steps, got %d", completed)
	}
}

func TestOnboard_Defaults(t *testing.T) {
	tlm := newTestLifecycleManager(slog.Default())
	ctx := context.Background()

	tenant, _, err := tlm.Onboard(ctx, "Test", "test@test.com", "", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if tenant.Plan != PlanFree {
		t.Fatalf("expected free plan default, got %s", tenant.Plan)
	}
}

func TestOnboard_ValidationErrors(t *testing.T) {
	tlm := newTestLifecycleManager(slog.Default())
	ctx := context.Background()

	_, _, err := tlm.Onboard(ctx, "", "test@test.com", "", PlanFree, "")
	if err == nil {
		t.Fatal("expected error for empty name")
	}

	_, _, err = tlm.Onboard(ctx, "Test", "", "", PlanFree, "")
	if err == nil {
		t.Fatal("expected error for empty email")
	}
}

func TestGetOnboardingState_NotFound(t *testing.T) {
	tlm := newTestLifecycleManager(slog.Default())
	_, err := tlm.GetOnboardingState(context.Background(), "nonexistent")
	if err == nil {
		t.Fatal("expected error for nonexistent tenant")
	}
}

func TestSuspend(t *testing.T) {
	tlm := newTestLifecycleManager(slog.Default())
	ctx := context.Background()

	tenant, _, _ := tlm.Onboard(ctx, "Test", "t@t.com", "Owner", PlanFree, "")

	// Deploy a workflow so there's something to suspend
	_, _ = tlm.controlPlane.Deploy(ctx, tenant.ID, "wf1", "1.0", "us-east-1")

	err := tlm.Suspend(ctx, tenant.ID, "payment overdue")
	if err != nil {
		t.Fatal(err)
	}
}

func TestSuspend_NotFound(t *testing.T) {
	tlm := newTestLifecycleManager(slog.Default())
	err := tlm.Suspend(context.Background(), "nonexistent", "test")
	if err == nil {
		t.Fatal("expected error for nonexistent tenant")
	}
}

func TestDeactivate(t *testing.T) {
	tlm := newTestLifecycleManager(slog.Default())
	ctx := context.Background()

	tenant, _, _ := tlm.Onboard(ctx, "Test", "t@t.com", "Owner", PlanFree, "")

	err := tlm.Deactivate(ctx, tenant.ID)
	if err != nil {
		t.Fatal(err)
	}

	// Double deactivation should still work (GetTenant still finds it)
	err = tlm.Deactivate(ctx, tenant.ID)
	if err != nil {
		t.Fatal(err)
	}
}

func TestUpgradePlan(t *testing.T) {
	tlm := newTestLifecycleManager(slog.Default())
	ctx := context.Background()

	tenant, _, _ := tlm.Onboard(ctx, "Test", "t@t.com", "Owner", PlanFree, "")

	err := tlm.UpgradePlan(ctx, tenant.ID, PlanPro)
	if err != nil {
		t.Fatal(err)
	}

	got, _ := tlm.controlPlane.GetTenant(ctx, tenant.ID)
	if got.Plan != PlanPro {
		t.Fatalf("expected pro, got %s", got.Plan)
	}
}

func TestUpgradePlan_NotFound(t *testing.T) {
	tlm := newTestLifecycleManager(slog.Default())
	err := tlm.UpgradePlan(context.Background(), "nonexistent", PlanPro)
	if err == nil {
		t.Fatal("expected error for nonexistent tenant")
	}
}

func TestAuditLog_RecordAndList(t *testing.T) {
	al := NewAuditLog()

	al.Record("t1", "create", "admin", "created tenant")
	al.Record("t1", "upgrade", "admin", "upgraded to pro")
	al.Record("t2", "create", "admin2", "created tenant 2")

	events := al.List("t1", 0)
	if len(events) != 2 {
		t.Fatalf("expected 2 events, got %d", len(events))
	}
	if events[0].Action != "create" {
		t.Fatalf("expected create, got %s", events[0].Action)
	}

	// With limit
	events = al.List("t1", 1)
	if len(events) != 1 {
		t.Fatalf("expected 1 event with limit, got %d", len(events))
	}
	if events[0].Action != "upgrade" {
		t.Fatalf("expected most recent (upgrade), got %s", events[0].Action)
	}

	// Empty tenant
	events = al.List("nonexistent", 0)
	if len(events) != 0 {
		t.Fatalf("expected 0 events, got %d", len(events))
	}
}

func TestAutoScaleWebhook_HandleMetrics(t *testing.T) {
	logger := slog.Default()
	cp := NewControlPlane(logger)
	scaler := NewAutoScaler(logger)
	ctx := context.Background()

	tenant, _ := cp.CreateTenant(ctx, "test", PlanFree)
	dep, _ := cp.Deploy(ctx, tenant.ID, "wf1", "1.0", "us-east-1")

	_ = scaler.SetPolicy(dep.ID, &ScalePolicy{
		MinReplicas: 1,
		MaxReplicas: 5,
		TargetCPU:   70.0,
	})

	asw := NewAutoScaleWebhook(scaler, cp, logger)

	body, _ := json.Marshal(map[string]interface{}{
		"tenant_id":     tenant.ID,
		"deployment_id": dep.ID,
		"cpu_percent":   90.0,
		"replicas":      1,
	})

	req := httptest.NewRequest(http.MethodPost, "/metrics", bytes.NewReader(body))
	w := httptest.NewRecorder()
	asw.HandleMetrics(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", w.Code)
	}

	var resp map[string]interface{}
	json.NewDecoder(w.Body).Decode(&resp)
	if resp["scaled"] != true {
		t.Fatal("expected scaled=true")
	}
}

func TestAutoScaleWebhook_InvalidBody(t *testing.T) {
	asw := NewAutoScaleWebhook(NewAutoScaler(slog.Default()), NewControlPlane(slog.Default()), slog.Default())

	req := httptest.NewRequest(http.MethodPost, "/metrics", bytes.NewReader([]byte("invalid")))
	w := httptest.NewRecorder()
	asw.HandleMetrics(w, req)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", w.Code)
	}
}

func TestHandleHealth(t *testing.T) {
	logger := slog.Default()
	handler := NewCloudAPIHandler(
		NewControlPlane(logger),
		NewBillingPortal(nil, logger),
		NewDataPlane(logger),
		NewAPIKeyManager(logger),
		logger,
	)

	req := httptest.NewRequest(http.MethodGet, "/health", nil)
	w := httptest.NewRecorder()
	handler.HandleHealth(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", w.Code)
	}

	var health HealthCheck
	json.NewDecoder(w.Body).Decode(&health)
	if health.Status != "healthy" {
		t.Fatalf("expected healthy, got %s", health.Status)
	}
}

func TestHandleOnboard(t *testing.T) {
	logger := slog.Default()
	handler := NewCloudAPIHandler(
		NewControlPlane(logger),
		NewBillingPortal(nil, logger),
		NewDataPlane(logger),
		NewAPIKeyManager(logger),
		logger,
	)

	body, _ := json.Marshal(map[string]string{
		"name":  "Test Org",
		"email": "admin@test.com",
	})
	req := httptest.NewRequest(http.MethodPost, "/onboard", bytes.NewReader(body))
	w := httptest.NewRecorder()
	handler.HandleOnboard(w, req)

	if w.Code != http.StatusCreated {
		t.Fatalf("expected 201, got %d: %s", w.Code, w.Body.String())
	}
}

func TestHandleOnboard_MissingFields(t *testing.T) {
	logger := slog.Default()
	handler := NewCloudAPIHandler(
		NewControlPlane(logger),
		NewBillingPortal(nil, logger),
		NewDataPlane(logger),
		NewAPIKeyManager(logger),
		logger,
	)

	body, _ := json.Marshal(map[string]string{"name": "Test"})
	req := httptest.NewRequest(http.MethodPost, "/onboard", bytes.NewReader(body))
	w := httptest.NewRecorder()
	handler.HandleOnboard(w, req)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", w.Code)
	}
}

func TestHandleListRegions(t *testing.T) {
	logger := slog.Default()
	handler := NewCloudAPIHandler(
		NewControlPlane(logger),
		NewBillingPortal(nil, logger),
		NewDataPlane(logger),
		NewAPIKeyManager(logger),
		logger,
	)

	req := httptest.NewRequest(http.MethodGet, "/regions", nil)
	w := httptest.NewRecorder()
	handler.HandleListRegions(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", w.Code)
	}

	var regions []EdgeRegion
	if err := json.NewDecoder(w.Body).Decode(&regions); err != nil {
		t.Fatalf("invalid JSON: %v", err)
	}
	if len(regions) == 0 {
		t.Fatal("expected at least one region")
	}
}

func TestHandleListPlans(t *testing.T) {
	logger := slog.Default()
	handler := NewCloudAPIHandler(
		NewControlPlane(logger),
		NewBillingPortal(nil, logger),
		NewDataPlane(logger),
		NewAPIKeyManager(logger),
		logger,
	)

	req := httptest.NewRequest(http.MethodGet, "/plans", nil)
	w := httptest.NewRecorder()
	handler.HandleListPlans(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", w.Code)
	}

	var plans []map[string]interface{}
	if err := json.NewDecoder(w.Body).Decode(&plans); err != nil {
		t.Fatalf("invalid JSON: %v", err)
	}
	if len(plans) != 4 {
		t.Errorf("expected 4 plans, got %d", len(plans))
	}
}
