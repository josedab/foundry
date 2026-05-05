package cloud

import (
	"context"
	"log/slog"
	"testing"
	"time"
)

func TestCreateTenant(t *testing.T) {
	cp := NewControlPlane(slog.Default())
	ctx := context.Background()

	tenant, err := cp.CreateTenant(ctx, "Acme Corp", PlanPro)
	if err != nil {
		t.Fatal(err)
	}
	if tenant.Name != "Acme Corp" {
		t.Errorf("expected Acme Corp, got %s", tenant.Name)
	}
	if tenant.Plan != PlanPro {
		t.Errorf("expected pro plan, got %s", tenant.Plan)
	}
	if tenant.APIKey == "" {
		t.Error("expected non-empty API key")
	}

	// Retrieve
	got, err := cp.GetTenant(ctx, tenant.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.ID != tenant.ID {
		t.Errorf("tenant ID mismatch")
	}
}

func TestAuthenticateByAPIKey(t *testing.T) {
	cp := NewControlPlane(slog.Default())
	ctx := context.Background()

	tenant, _ := cp.CreateTenant(ctx, "Test", PlanStarter)

	got, err := cp.AuthenticateByAPIKey(ctx, tenant.APIKey)
	if err != nil {
		t.Fatal(err)
	}
	if got.ID != tenant.ID {
		t.Error("expected same tenant")
	}

	_, err = cp.AuthenticateByAPIKey(ctx, "invalid-key")
	if err == nil {
		t.Error("expected error for invalid key")
	}
}

func TestTeamMembers(t *testing.T) {
	cp := NewControlPlane(slog.Default())
	ctx := context.Background()

	tenant, _ := cp.CreateTenant(ctx, "Test", PlanStarter)

	member, err := cp.AddTeamMember(ctx, tenant.ID, "alice@example.com", "Alice", "admin")
	if err != nil {
		t.Fatal(err)
	}
	if member.Email != "alice@example.com" {
		t.Errorf("expected alice@example.com, got %s", member.Email)
	}

	members, _ := cp.ListTeamMembers(ctx, tenant.ID)
	if len(members) != 1 {
		t.Errorf("expected 1 member, got %d", len(members))
	}

	// Invalid role
	_, err = cp.AddTeamMember(ctx, tenant.ID, "bob@example.com", "Bob", "superadmin")
	if err == nil {
		t.Error("expected error for invalid role")
	}
}

func TestUsageAndBilling(t *testing.T) {
	cp := NewControlPlane(slog.Default())
	ctx := context.Background()

	tenant, _ := cp.CreateTenant(ctx, "Test", PlanStarter)

	_ = cp.RecordUsage(ctx, tenant.ID, "wf-1", "exec-1", 0.05, 1000, 3)
	_ = cp.RecordUsage(ctx, tenant.ID, "wf-1", "exec-2", 0.03, 800, 2)

	from := time.Now().UTC().Add(-1 * time.Hour)
	to := time.Now().UTC().Add(1 * time.Hour)

	summary, err := cp.GetUsageSummary(ctx, tenant.ID, from, to)
	if err != nil {
		t.Fatal(err)
	}
	if summary.TotalExecutions != 2 {
		t.Errorf("expected 2 executions, got %d", summary.TotalExecutions)
	}
	if summary.TotalCostUSD != 0.08 {
		t.Errorf("expected cost 0.08, got %f", summary.TotalCostUSD)
	}
}

func TestRateLimit(t *testing.T) {
	cp := NewControlPlane(slog.Default())
	ctx := context.Background()

	tenant, _ := cp.CreateTenant(ctx, "Test", PlanFree)

	// Fill up daily limit
	for i := 0; i < 100; i++ {
		_ = cp.RecordUsage(ctx, tenant.ID, "wf-1", "exec", 0.01, 100, 1)
	}

	err := cp.CheckRateLimit(ctx, tenant.ID)
	if err == nil {
		t.Error("expected rate limit error")
	}
}

func TestDeployment(t *testing.T) {
	cp := NewControlPlane(slog.Default())
	ctx := context.Background()

	tenant, _ := cp.CreateTenant(ctx, "Test", PlanPro)

	dep, err := cp.Deploy(ctx, tenant.ID, "wf-1", "v1", "us-east-1")
	if err != nil {
		t.Fatal(err)
	}
	if dep.Status != "active" {
		t.Errorf("expected active, got %s", dep.Status)
	}
	if dep.Endpoint == "" {
		t.Error("expected non-empty endpoint")
	}

	deps, _ := cp.ListDeployments(ctx, tenant.ID)
	if len(deps) != 1 {
		t.Fatalf("expected 1 deployment, got %d", len(deps))
	}

	// Scale
	err = cp.ScaleDeployment(ctx, tenant.ID, dep.ID, 3)
	if err != nil {
		t.Fatal(err)
	}

	// Scale to 0 (stop)
	err = cp.ScaleDeployment(ctx, tenant.ID, dep.ID, 0)
	if err != nil {
		t.Fatal(err)
	}

	// Invalid scale
	err = cp.ScaleDeployment(ctx, tenant.ID, dep.ID, 200)
	if err == nil {
		t.Error("expected error for replicas > 100")
	}
}

func TestAutoScaler(t *testing.T) {
	as := NewAutoScaler(slog.Default())

	policy := &ScalePolicy{
		MinReplicas:       1,
		MaxReplicas:       10,
		TargetCPU:         70,
		ScaleUpCooldown:   0, // no cooldown for testing
		ScaleDownCooldown: 0,
	}
	if err := as.SetPolicy("dep-1", policy); err != nil {
		t.Fatal(err)
	}

	// High CPU → scale up
	desired := as.Evaluate("dep-1", 2, 90)
	if desired != 3 {
		t.Errorf("expected 3, got %d", desired)
	}

	// Low CPU → scale down
	desired = as.Evaluate("dep-1", 5, 20)
	if desired != 4 {
		t.Errorf("expected 4, got %d", desired)
	}

	// Normal CPU → no change
	desired = as.Evaluate("dep-1", 3, 60)
	if desired != 3 {
		t.Errorf("expected 3, got %d", desired)
	}
}

func TestSSO(t *testing.T) {
	cp := NewControlPlane(slog.Default())
	ctx := context.Background()

	freeTenant, _ := cp.CreateTenant(ctx, "Free", PlanFree)
	err := cp.ConfigureSSO(ctx, freeTenant.ID, &SSOConfig{Provider: "google", Domain: "example.com"})
	if err == nil {
		t.Error("expected error for free plan SSO")
	}

	proTenant, _ := cp.CreateTenant(ctx, "Pro", PlanPro)
	err = cp.ConfigureSSO(ctx, proTenant.ID, &SSOConfig{Provider: "google", Domain: "example.com"})
	if err != nil {
		t.Fatal(err)
	}
}

func TestPlanLimits(t *testing.T) {
	limits := DefaultPlanLimits(PlanEnterprise)
	if limits.MaxWorkflows != -1 {
		t.Error("enterprise should have unlimited workflows")
	}

	limits = DefaultPlanLimits(PlanFree)
	if limits.MaxWorkflows != 5 {
		t.Errorf("free should have 5 workflows, got %d", limits.MaxWorkflows)
	}
}

func TestDefaultPlanLimits_AllPlans(t *testing.T) {
	plans := []Plan{PlanFree, PlanStarter, PlanPro, PlanEnterprise}
	for _, p := range plans {
		limits := DefaultPlanLimits(p)
		if limits.IncludedExecutions <= 0 {
			t.Errorf("plan %s: expected positive included executions", p)
		}
	}

	// Unknown plan defaults to free
	limits := DefaultPlanLimits(Plan("unknown"))
	freeLimits := DefaultPlanLimits(PlanFree)
	if limits.MaxWorkflows != freeLimits.MaxWorkflows {
		t.Errorf("unknown plan should default to free limits")
	}
}

func TestTeamMembers_DuplicateEmail(t *testing.T) {
	cp := NewControlPlane(slog.Default())
	ctx := context.Background()
	tenant, _ := cp.CreateTenant(ctx, "Test", PlanPro)

	_, err := cp.AddTeamMember(ctx, tenant.ID, "alice@example.com", "Alice", "admin")
	if err != nil {
		t.Fatal(err)
	}

	// Adding same email again is allowed (no uniqueness constraint in ControlPlane)
	_, err = cp.AddTeamMember(ctx, tenant.ID, "alice@example.com", "Alice 2", "member")
	if err != nil {
		t.Fatal(err)
	}

	members, _ := cp.ListTeamMembers(ctx, tenant.ID)
	if len(members) != 2 {
		t.Errorf("expected 2 members, got %d", len(members))
	}
}

func TestTeamMembers_NonexistentTenant(t *testing.T) {
	cp := NewControlPlane(slog.Default())
	_, err := cp.AddTeamMember(context.Background(), "nonexistent", "a@b.com", "A", "member")
	if err == nil {
		t.Error("expected error for nonexistent tenant")
	}
}

func TestTeamMembers_Empty(t *testing.T) {
	cp := NewControlPlane(slog.Default())
	ctx := context.Background()
	tenant, _ := cp.CreateTenant(ctx, "Test", PlanFree)

	members, err := cp.ListTeamMembers(ctx, tenant.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(members) != 0 {
		t.Errorf("expected 0 members, got %d", len(members))
	}
}

func TestTeamMembers_PlanLimit(t *testing.T) {
	cp := NewControlPlane(slog.Default())
	ctx := context.Background()
	tenant, _ := cp.CreateTenant(ctx, "Test", PlanFree) // max 1 member

	_, err := cp.AddTeamMember(ctx, tenant.ID, "a@b.com", "A", "member")
	if err != nil {
		t.Fatal(err)
	}

	_, err = cp.AddTeamMember(ctx, tenant.ID, "b@b.com", "B", "member")
	if err == nil {
		t.Error("expected error for exceeding member limit")
	}
}

func TestUsageSummary_DateFilter(t *testing.T) {
	cp := NewControlPlane(slog.Default())
	ctx := context.Background()
	tenant, _ := cp.CreateTenant(ctx, "Test", PlanStarter)

	_ = cp.RecordUsage(ctx, tenant.ID, "wf-1", "exec-1", 0.05, 1000, 3)

	// Future range should have no results
	futureFrom := time.Now().UTC().Add(24 * time.Hour)
	futureTo := futureFrom.Add(24 * time.Hour)
	summary, _ := cp.GetUsageSummary(ctx, tenant.ID, futureFrom, futureTo)
	if summary.TotalExecutions != 0 {
		t.Errorf("expected 0 executions in future range, got %d", summary.TotalExecutions)
	}
}

func TestCheckRateLimit_UnderLimit(t *testing.T) {
	cp := NewControlPlane(slog.Default())
	ctx := context.Background()
	tenant, _ := cp.CreateTenant(ctx, "Test", PlanFree) // 100/day

	_ = cp.RecordUsage(ctx, tenant.ID, "wf-1", "exec-1", 0.01, 100, 1)

	err := cp.CheckRateLimit(ctx, tenant.ID)
	if err != nil {
		t.Fatalf("expected no error with 1/100 usage: %v", err)
	}
}

func TestCheckRateLimit_NonexistentTenant(t *testing.T) {
	cp := NewControlPlane(slog.Default())
	err := cp.CheckRateLimit(context.Background(), "nonexistent")
	if err == nil {
		t.Error("expected error for nonexistent tenant")
	}
}

func TestDeploy_NonexistentTenant(t *testing.T) {
	cp := NewControlPlane(slog.Default())
	_, err := cp.Deploy(context.Background(), "nonexistent", "wf-1", "v1", "us-east-1")
	if err == nil {
		t.Error("expected error for nonexistent tenant")
	}
}

func TestListDeployments_Empty(t *testing.T) {
	cp := NewControlPlane(slog.Default())
	deps, err := cp.ListDeployments(context.Background(), "nonexistent")
	if err != nil {
		t.Fatal(err)
	}
	if len(deps) != 0 {
		t.Errorf("expected 0 deployments, got %d", len(deps))
	}
}

func TestScaleDeployment_Negative(t *testing.T) {
	cp := NewControlPlane(slog.Default())
	ctx := context.Background()
	tenant, _ := cp.CreateTenant(ctx, "Test", PlanPro)
	dep, _ := cp.Deploy(ctx, tenant.ID, "wf-1", "v1", "us-east-1")

	err := cp.ScaleDeployment(ctx, tenant.ID, dep.ID, -1)
	if err == nil {
		t.Error("expected error for negative replicas")
	}
}

func TestScaleDeployment_Zero(t *testing.T) {
	cp := NewControlPlane(slog.Default())
	ctx := context.Background()
	tenant, _ := cp.CreateTenant(ctx, "Test", PlanPro)
	dep, _ := cp.Deploy(ctx, tenant.ID, "wf-1", "v1", "us-east-1")

	err := cp.ScaleDeployment(ctx, tenant.ID, dep.ID, 0)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// Verify status changed to stopped
	deps, _ := cp.ListDeployments(ctx, tenant.ID)
	if deps[0].Status != "stopped" {
		t.Errorf("expected stopped, got %s", deps[0].Status)
	}
}

func TestScaleDeployment_NotFound(t *testing.T) {
	cp := NewControlPlane(slog.Default())
	ctx := context.Background()
	tenant, _ := cp.CreateTenant(ctx, "Test", PlanPro)

	err := cp.ScaleDeployment(ctx, tenant.ID, "nonexistent", 5)
	if err == nil {
		t.Error("expected error for missing deployment")
	}
}
