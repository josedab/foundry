package cloud

import (
	"context"
	"log/slog"
	"testing"
	"time"
)

func TestStartTrial(t *testing.T) {
	ftm := NewFreeTierManager(slog.Default())
	ctx := context.Background()

	trial, err := ftm.StartTrial(ctx, "t1")
	if err != nil {
		t.Fatal(err)
	}
	if trial.TenantID != "t1" {
		t.Errorf("expected t1, got %s", trial.TenantID)
	}
	if trial.Status != TrialStatusActive {
		t.Errorf("expected active, got %s", trial.Status)
	}
	if trial.ID == "" {
		t.Error("expected non-empty ID")
	}
	if trial.ExpiresAt.Before(trial.StartedAt) {
		t.Error("expiry should be after start")
	}
}

func TestStartTrialDuplicate(t *testing.T) {
	ftm := NewFreeTierManager(slog.Default())
	ctx := context.Background()

	_, _ = ftm.StartTrial(ctx, "t1")
	_, err := ftm.StartTrial(ctx, "t1")
	if err == nil {
		t.Error("expected error for duplicate trial")
	}
}

func TestGetTrialInfo(t *testing.T) {
	ftm := NewFreeTierManager(slog.Default())
	ctx := context.Background()

	_, _ = ftm.StartTrial(ctx, "t1")
	trial, err := ftm.GetTrialInfo(ctx, "t1")
	if err != nil {
		t.Fatal(err)
	}
	if trial.TenantID != "t1" {
		t.Errorf("expected t1, got %s", trial.TenantID)
	}
}

func TestGetTrialInfoNotFound(t *testing.T) {
	ftm := NewFreeTierManager(slog.Default())
	ctx := context.Background()
	_, err := ftm.GetTrialInfo(ctx, "nonexistent")
	if err == nil {
		t.Error("expected error for nonexistent trial")
	}
}

func TestCheckTrialExpirationActive(t *testing.T) {
	ftm := NewFreeTierManager(slog.Default())
	ctx := context.Background()

	_, _ = ftm.StartTrial(ctx, "t1")
	expired, err := ftm.CheckTrialExpiration(ctx, "t1")
	if err != nil {
		t.Fatal(err)
	}
	if expired {
		t.Error("trial should not be expired yet")
	}
}

func TestCheckTrialExpirationExpired(t *testing.T) {
	ftm := NewFreeTierManager(slog.Default())
	ctx := context.Background()

	_, _ = ftm.StartTrial(ctx, "t1")

	// Force expiration by setting ExpiresAt to the past
	ftm.mu.Lock()
	ftm.trials["t1"].ExpiresAt = time.Now().UTC().Add(-1 * time.Hour)
	ftm.mu.Unlock()

	expired, err := ftm.CheckTrialExpiration(ctx, "t1")
	if err != nil {
		t.Fatal(err)
	}
	if !expired {
		t.Error("trial should be expired")
	}

	// Check status is updated
	trial, _ := ftm.GetTrialInfo(ctx, "t1")
	if trial.Status != TrialStatusExpired {
		t.Errorf("expected expired status, got %s", trial.Status)
	}
}

func TestCheckTrialExpirationNotFound(t *testing.T) {
	ftm := NewFreeTierManager(slog.Default())
	ctx := context.Background()
	_, err := ftm.CheckTrialExpiration(ctx, "nonexistent")
	if err == nil {
		t.Error("expected error for nonexistent trial")
	}
}

func TestMarkTrialUpgraded(t *testing.T) {
	ftm := NewFreeTierManager(slog.Default())
	ctx := context.Background()

	_, _ = ftm.StartTrial(ctx, "t1")
	err := ftm.MarkTrialUpgraded(ctx, "t1")
	if err != nil {
		t.Fatal(err)
	}

	trial, _ := ftm.GetTrialInfo(ctx, "t1")
	if trial.Status != TrialStatusUpgraded {
		t.Errorf("expected upgraded, got %s", trial.Status)
	}
	if trial.UpgradedAt == nil {
		t.Error("expected UpgradedAt to be set")
	}
}

func TestMarkTrialUpgradedNotFound(t *testing.T) {
	ftm := NewFreeTierManager(slog.Default())
	ctx := context.Background()
	err := ftm.MarkTrialUpgraded(ctx, "nonexistent")
	if err == nil {
		t.Error("expected error for nonexistent trial")
	}
}

func TestCheckFeatureAccess(t *testing.T) {
	ftm := NewFreeTierManager(slog.Default())
	ctx := context.Background()

	ftm.RegisterTenant(ctx, "free-t", PlanFree)
	ftm.RegisterTenant(ctx, "starter-t", PlanStarter)
	ftm.RegisterTenant(ctx, "pro-t", PlanPro)
	ftm.RegisterTenant(ctx, "enterprise-t", PlanEnterprise)

	// SSO requires Pro
	err := ftm.CheckFeatureAccess(ctx, "free-t", "sso")
	if err == nil {
		t.Error("expected error: free plan should not have SSO")
	}
	err = ftm.CheckFeatureAccess(ctx, "starter-t", "sso")
	if err == nil {
		t.Error("expected error: starter plan should not have SSO")
	}
	err = ftm.CheckFeatureAccess(ctx, "pro-t", "sso")
	if err != nil {
		t.Errorf("pro plan should have SSO: %v", err)
	}
	err = ftm.CheckFeatureAccess(ctx, "enterprise-t", "sso")
	if err != nil {
		t.Errorf("enterprise plan should have SSO: %v", err)
	}

	// advanced_analytics requires Starter
	err = ftm.CheckFeatureAccess(ctx, "free-t", "advanced_analytics")
	if err == nil {
		t.Error("expected error: free plan should not have advanced_analytics")
	}
	err = ftm.CheckFeatureAccess(ctx, "starter-t", "advanced_analytics")
	if err != nil {
		t.Errorf("starter plan should have advanced_analytics: %v", err)
	}

	// Unknown feature allowed by default
	err = ftm.CheckFeatureAccess(ctx, "free-t", "basic_feature")
	if err != nil {
		t.Errorf("unknown features should be allowed: %v", err)
	}
}

func TestCheckFeatureAccessUnregistered(t *testing.T) {
	ftm := NewFreeTierManager(slog.Default())
	ctx := context.Background()
	err := ftm.CheckFeatureAccess(ctx, "unknown", "sso")
	if err == nil {
		t.Error("expected error for unregistered tenant")
	}
}

func TestGetUpgradePrompt(t *testing.T) {
	ftm := NewFreeTierManager(slog.Default())
	ctx := context.Background()
	ftm.RegisterTenant(ctx, "t1", PlanFree)

	prompt, err := ftm.GetUpgradePrompt(ctx, "t1", "workflow limit reached")
	if err != nil {
		t.Fatal(err)
	}
	if prompt.CurrentPlan != PlanFree {
		t.Errorf("expected free, got %s", prompt.CurrentPlan)
	}
	if prompt.SuggestedPlan != PlanStarter {
		t.Errorf("expected starter suggestion, got %s", prompt.SuggestedPlan)
	}
	if prompt.Reason != "workflow limit reached" {
		t.Errorf("expected reason, got %s", prompt.Reason)
	}
}

func TestGetUpgradePromptUnregistered(t *testing.T) {
	ftm := NewFreeTierManager(slog.Default())
	ctx := context.Background()
	_, err := ftm.GetUpgradePrompt(ctx, "unknown", "test")
	if err == nil {
		t.Error("expected error for unregistered tenant")
	}
}

func TestEnforceWorkflowQuota(t *testing.T) {
	ftm := NewFreeTierManager(slog.Default())
	ctx := context.Background()
	ftm.RegisterTenant(ctx, "t1", PlanFree)

	// Free plan: 5 workflows
	for i := 0; i < 5; i++ {
		err := ftm.EnforceWorkflowQuota(ctx, "t1")
		if err != nil {
			t.Fatalf("should allow workflow %d: %v", i+1, err)
		}
		ftm.IncrementWorkflows(ctx, "t1")
	}

	err := ftm.EnforceWorkflowQuota(ctx, "t1")
	if err == nil {
		t.Error("expected quota error at workflow 6")
	}
}

func TestEnforceExecutionQuota(t *testing.T) {
	ftm := NewFreeTierManager(slog.Default())
	ctx := context.Background()
	ftm.RegisterTenant(ctx, "t1", PlanFree)

	// Free plan: 100 executions/day
	for i := 0; i < 100; i++ {
		ftm.IncrementExecutions(ctx, "t1")
	}

	err := ftm.EnforceExecutionQuota(ctx, "t1")
	if err == nil {
		t.Error("expected quota error at execution 101")
	}
}

func TestEnforceTeamMemberQuota(t *testing.T) {
	ftm := NewFreeTierManager(slog.Default())
	ctx := context.Background()
	ftm.RegisterTenant(ctx, "t1", PlanFree)

	// Free plan: 1 team member
	ftm.IncrementTeamMembers(ctx, "t1")
	err := ftm.EnforceTeamMemberQuota(ctx, "t1")
	if err == nil {
		t.Error("expected quota error at 2nd team member")
	}
}

func TestEnforceQuotaUnlimited(t *testing.T) {
	ftm := NewFreeTierManager(slog.Default())
	ctx := context.Background()
	ftm.RegisterTenant(ctx, "t1", PlanEnterprise)

	for i := 0; i < 1000; i++ {
		ftm.IncrementWorkflows(ctx, "t1")
	}

	err := ftm.EnforceWorkflowQuota(ctx, "t1")
	if err != nil {
		t.Errorf("enterprise should have unlimited workflows: %v", err)
	}
}

func TestResetDailyQuotas(t *testing.T) {
	ftm := NewFreeTierManager(slog.Default())
	ctx := context.Background()
	ftm.RegisterTenant(ctx, "t1", PlanFree)

	for i := 0; i < 100; i++ {
		ftm.IncrementExecutions(ctx, "t1")
	}

	ftm.ResetDailyQuotas(ctx, "t1")

	err := ftm.EnforceExecutionQuota(ctx, "t1")
	if err != nil {
		t.Errorf("expected no error after reset: %v", err)
	}
}

func TestGetQuota(t *testing.T) {
	ftm := NewFreeTierManager(slog.Default())
	ctx := context.Background()
	ftm.RegisterTenant(ctx, "t1", PlanStarter)

	ftm.IncrementWorkflows(ctx, "t1")
	ftm.IncrementWorkflows(ctx, "t1")
	ftm.IncrementExecutions(ctx, "t1")

	q, err := ftm.GetQuota(ctx, "t1")
	if err != nil {
		t.Fatal(err)
	}
	if q.Workflows != 2 {
		t.Errorf("expected 2 workflows, got %d", q.Workflows)
	}
	if q.Executions != 1 {
		t.Errorf("expected 1 execution, got %d", q.Executions)
	}
}

func TestGetQuotaNotFound(t *testing.T) {
	ftm := NewFreeTierManager(slog.Default())
	ctx := context.Background()
	_, err := ftm.GetQuota(ctx, "unknown")
	if err == nil {
		t.Error("expected error for unregistered tenant")
	}
}

func TestUpdatePlan(t *testing.T) {
	ftm := NewFreeTierManager(slog.Default())
	ctx := context.Background()
	ftm.RegisterTenant(ctx, "t1", PlanFree)

	// SSO blocked on free
	err := ftm.CheckFeatureAccess(ctx, "t1", "sso")
	if err == nil {
		t.Error("expected error for free plan SSO")
	}

	// Upgrade to Pro
	ftm.UpdatePlan(ctx, "t1", PlanPro)

	// SSO now allowed
	err = ftm.CheckFeatureAccess(ctx, "t1", "sso")
	if err != nil {
		t.Errorf("expected SSO access after upgrade: %v", err)
	}
}

func TestPlanMeetsMinimum(t *testing.T) {
	tests := []struct {
		current  Plan
		minimum  Plan
		expected bool
	}{
		{PlanFree, PlanFree, true},
		{PlanFree, PlanStarter, false},
		{PlanStarter, PlanStarter, true},
		{PlanStarter, PlanFree, true},
		{PlanPro, PlanStarter, true},
		{PlanEnterprise, PlanPro, true},
		{PlanStarter, PlanEnterprise, false},
	}

	for _, tt := range tests {
		got := planMeetsMinimum(tt.current, tt.minimum)
		if got != tt.expected {
			t.Errorf("planMeetsMinimum(%s, %s) = %v, want %v", tt.current, tt.minimum, got, tt.expected)
		}
	}
}

func TestSuggestUpgrade(t *testing.T) {
	if suggestUpgrade(PlanFree) != PlanStarter {
		t.Error("free should suggest starter")
	}
	if suggestUpgrade(PlanStarter) != PlanPro {
		t.Error("starter should suggest pro")
	}
	if suggestUpgrade(PlanPro) != PlanEnterprise {
		t.Error("pro should suggest enterprise")
	}
	if suggestUpgrade(PlanEnterprise) != PlanEnterprise {
		t.Error("enterprise should suggest enterprise")
	}
}
