// Package cloud provides the control plane for Foundry Cloud — a managed SaaS
// offering with multi-tenant API gateway, team management, usage-based billing,
// and auto-scaling worker pools.
package cloud

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/google/uuid"
)

// Tenant represents a cloud tenant (organization).
type Tenant struct {
	ID          string    `json:"id"`
	Name        string    `json:"name"`
	Plan        Plan      `json:"plan"`
	APIKey      string    `json:"-"`
	SSOProvider string    `json:"sso_provider,omitempty"`
	SSODomain   string    `json:"sso_domain,omitempty"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

// Plan defines the subscription tier.
type Plan string

const (
	PlanFree       Plan = "free"
	PlanStarter    Plan = "starter"
	PlanPro        Plan = "pro"
	PlanEnterprise Plan = "enterprise"
)

// PlanLimits defines per-plan resource limits.
type PlanLimits struct {
	MaxWorkflows       int     `json:"max_workflows"`
	MaxExecutionsPerDay int    `json:"max_executions_per_day"`
	MaxTeamMembers     int     `json:"max_team_members"`
	CostBudgetUSD      float64 `json:"cost_budget_usd"`
	PricePerExecution  float64 `json:"price_per_execution"`
	IncludedExecutions int     `json:"included_executions"`
}

// DefaultPlanLimits returns limits for each plan.
func DefaultPlanLimits(plan Plan) PlanLimits {
	switch plan {
	case PlanFree:
		return PlanLimits{
			MaxWorkflows:        5,
			MaxExecutionsPerDay: 100,
			MaxTeamMembers:      1,
			CostBudgetUSD:       10,
			PricePerExecution:   0,
			IncludedExecutions:  100,
		}
	case PlanStarter:
		return PlanLimits{
			MaxWorkflows:        25,
			MaxExecutionsPerDay: 1000,
			MaxTeamMembers:      5,
			CostBudgetUSD:       100,
			PricePerExecution:   0.01,
			IncludedExecutions:  1000,
		}
	case PlanPro:
		return PlanLimits{
			MaxWorkflows:        100,
			MaxExecutionsPerDay: 10000,
			MaxTeamMembers:      25,
			CostBudgetUSD:       1000,
			PricePerExecution:   0.005,
			IncludedExecutions:  10000,
		}
	case PlanEnterprise:
		return PlanLimits{
			MaxWorkflows:        -1, // unlimited
			MaxExecutionsPerDay: -1,
			MaxTeamMembers:      -1,
			CostBudgetUSD:       -1,
			PricePerExecution:   0.002,
			IncludedExecutions:  100000,
		}
	default:
		return DefaultPlanLimits(PlanFree)
	}
}

// TeamMember represents a user in a tenant.
type TeamMember struct {
	ID       string `json:"id"`
	Email    string `json:"email"`
	Name     string `json:"name"`
	Role     string `json:"role"` // owner, admin, member, viewer
	TenantID string `json:"tenant_id"`
}

// UsageRecord tracks a single execution for billing.
type UsageRecord struct {
	ID          string    `json:"id"`
	TenantID    string    `json:"tenant_id"`
	WorkflowID  string    `json:"workflow_id"`
	ExecutionID string    `json:"execution_id"`
	CostUSD     float64   `json:"cost_usd"`
	DurationMs  int64     `json:"duration_ms"`
	StepCount   int       `json:"step_count"`
	Timestamp   time.Time `json:"timestamp"`
}

// Invoice represents a billing period.
type Invoice struct {
	ID             string    `json:"id"`
	TenantID       string    `json:"tenant_id"`
	PeriodStart    time.Time `json:"period_start"`
	PeriodEnd      time.Time `json:"period_end"`
	TotalExecutions int      `json:"total_executions"`
	TotalCostUSD   float64   `json:"total_cost_usd"`
	AmountDueUSD   float64   `json:"amount_due_usd"`
	Status         string    `json:"status"` // pending, paid, overdue
}

// Deployment represents a deployed workflow in the cloud.
type Deployment struct {
	ID          string    `json:"id"`
	TenantID    string    `json:"tenant_id"`
	WorkflowID  string    `json:"workflow_id"`
	Version     string    `json:"version"`
	Status      string    `json:"status"` // deploying, active, stopped, failed
	Replicas    int       `json:"replicas"`
	Region      string    `json:"region"`
	Endpoint    string    `json:"endpoint"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

// ControlPlane manages the cloud platform operations.
type ControlPlane struct {
	mu          sync.RWMutex
	tenants     map[string]*Tenant
	members     map[string][]TeamMember   // tenantID → members
	usage       map[string][]UsageRecord  // tenantID → usage
	deployments map[string][]*Deployment  // tenantID → deployments
	logger      *slog.Logger
}

// NewControlPlane creates a new cloud control plane.
func NewControlPlane(logger *slog.Logger) *ControlPlane {
	return &ControlPlane{
		tenants:     make(map[string]*Tenant),
		members:     make(map[string][]TeamMember),
		usage:       make(map[string][]UsageRecord),
		deployments: make(map[string][]*Deployment),
		logger:      logger,
	}
}

// CreateTenant provisions a new tenant.
func (cp *ControlPlane) CreateTenant(ctx context.Context, name string, plan Plan) (*Tenant, error) {
	cp.mu.Lock()
	defer cp.mu.Unlock()

	token, err := generateSecureToken()
	if err != nil {
		return nil, fmt.Errorf("creating tenant: %w", err)
	}

	tenant := &Tenant{
		ID:        uuid.New().String(),
		Name:      name,
		Plan:      plan,
		APIKey:    "fnd_" + token,
		CreatedAt: time.Now().UTC(),
		UpdatedAt: time.Now().UTC(),
	}

	cp.tenants[tenant.ID] = tenant
	cp.logger.Info("tenant created",
		slog.String("tenant_id", tenant.ID),
		slog.String("name", name),
		slog.String("plan", string(plan)))
	return tenant, nil
}

// GetTenant retrieves a tenant by ID.
func (cp *ControlPlane) GetTenant(_ context.Context, id string) (*Tenant, error) {
	cp.mu.RLock()
	defer cp.mu.RUnlock()
	t, ok := cp.tenants[id]
	if !ok {
		return nil, fmt.Errorf("tenant %s not found", id)
	}
	return t, nil
}

// AuthenticateByAPIKey finds a tenant by API key using constant-time comparison.
func (cp *ControlPlane) AuthenticateByAPIKey(_ context.Context, apiKey string) (*Tenant, error) {
	cp.mu.RLock()
	defer cp.mu.RUnlock()
	for _, t := range cp.tenants {
		if subtle.ConstantTimeCompare([]byte(t.APIKey), []byte(apiKey)) == 1 {
			return t, nil
		}
	}
	return nil, fmt.Errorf("invalid API key")
}

// AddTeamMember adds a member to a tenant.
func (cp *ControlPlane) AddTeamMember(_ context.Context, tenantID, email, name, role string) (*TeamMember, error) {
	cp.mu.Lock()
	defer cp.mu.Unlock()

	tenant, ok := cp.tenants[tenantID]
	if !ok {
		return nil, fmt.Errorf("tenant %s not found", tenantID)
	}

	limits := DefaultPlanLimits(tenant.Plan)
	if limits.MaxTeamMembers > 0 && len(cp.members[tenantID]) >= limits.MaxTeamMembers {
		return nil, fmt.Errorf("team member limit reached (%d)", limits.MaxTeamMembers)
	}

	switch role {
	case "owner", "admin", "member", "viewer":
	default:
		return nil, fmt.Errorf("invalid role: %s", role)
	}

	member := TeamMember{
		ID:       uuid.New().String(),
		Email:    email,
		Name:     name,
		Role:     role,
		TenantID: tenantID,
	}

	cp.members[tenantID] = append(cp.members[tenantID], member)
	return &member, nil
}

// ListTeamMembers returns all members for a tenant.
func (cp *ControlPlane) ListTeamMembers(_ context.Context, tenantID string) ([]TeamMember, error) {
	cp.mu.RLock()
	defer cp.mu.RUnlock()
	members := cp.members[tenantID]
	result := make([]TeamMember, len(members))
	copy(result, members)
	return result, nil
}

// RecordUsage records an execution for billing.
func (cp *ControlPlane) RecordUsage(_ context.Context, tenantID, workflowID, executionID string, costUSD float64, durationMs int64, stepCount int) error {
	cp.mu.Lock()
	defer cp.mu.Unlock()

	record := UsageRecord{
		ID:          uuid.New().String(),
		TenantID:    tenantID,
		WorkflowID:  workflowID,
		ExecutionID: executionID,
		CostUSD:     costUSD,
		DurationMs:  durationMs,
		StepCount:   stepCount,
		Timestamp:   time.Now().UTC(),
	}

	cp.usage[tenantID] = append(cp.usage[tenantID], record)
	return nil
}

// GetUsageSummary returns usage stats for a tenant in a time range.
func (cp *ControlPlane) GetUsageSummary(_ context.Context, tenantID string, from, to time.Time) (*UsageSummary, error) {
	cp.mu.RLock()
	defer cp.mu.RUnlock()

	summary := &UsageSummary{
		TenantID:    tenantID,
		PeriodStart: from,
		PeriodEnd:   to,
	}

	for _, r := range cp.usage[tenantID] {
		if r.Timestamp.Before(from) || r.Timestamp.After(to) {
			continue
		}
		summary.TotalExecutions++
		summary.TotalCostUSD += r.CostUSD
		summary.TotalDurationMs += r.DurationMs
	}

	tenant, ok := cp.tenants[tenantID]
	if ok {
		limits := DefaultPlanLimits(tenant.Plan)
		billable := summary.TotalExecutions - limits.IncludedExecutions
		if billable < 0 {
			billable = 0
		}
		summary.BillableExecutions = billable
		summary.EstimatedBillUSD = float64(billable) * limits.PricePerExecution
	}

	return summary, nil
}

// UsageSummary aggregates usage for a billing period.
type UsageSummary struct {
	TenantID           string    `json:"tenant_id"`
	PeriodStart        time.Time `json:"period_start"`
	PeriodEnd          time.Time `json:"period_end"`
	TotalExecutions    int       `json:"total_executions"`
	TotalCostUSD       float64   `json:"total_cost_usd"`
	TotalDurationMs    int64     `json:"total_duration_ms"`
	BillableExecutions int       `json:"billable_executions"`
	EstimatedBillUSD   float64   `json:"estimated_bill_usd"`
}

// CheckRateLimit validates that a tenant hasn't exceeded their plan limits.
func (cp *ControlPlane) CheckRateLimit(_ context.Context, tenantID string) error {
	cp.mu.RLock()
	defer cp.mu.RUnlock()

	tenant, ok := cp.tenants[tenantID]
	if !ok {
		return fmt.Errorf("tenant %s not found", tenantID)
	}

	limits := DefaultPlanLimits(tenant.Plan)
	if limits.MaxExecutionsPerDay < 0 {
		return nil // unlimited
	}

	today := time.Now().UTC().Truncate(24 * time.Hour)
	todayCount := 0
	for _, r := range cp.usage[tenantID] {
		if !r.Timestamp.Before(today) {
			todayCount++
		}
	}

	if todayCount >= limits.MaxExecutionsPerDay {
		return fmt.Errorf("daily execution limit reached (%d/%d)", todayCount, limits.MaxExecutionsPerDay)
	}
	return nil
}

// Deploy creates a cloud deployment for a workflow.
func (cp *ControlPlane) Deploy(_ context.Context, tenantID, workflowID, version, region string) (*Deployment, error) {
	cp.mu.Lock()
	defer cp.mu.Unlock()

	if _, ok := cp.tenants[tenantID]; !ok {
		return nil, fmt.Errorf("tenant %s not found", tenantID)
	}

	dep := &Deployment{
		ID:         uuid.New().String(),
		TenantID:   tenantID,
		WorkflowID: workflowID,
		Version:    version,
		Status:     "active",
		Replicas:   1,
		Region:     region,
		Endpoint:   fmt.Sprintf("https://%s.foundry.cloud/v1/workflows/%s", tenantID, workflowID),
		CreatedAt:  time.Now().UTC(),
		UpdatedAt:  time.Now().UTC(),
	}

	cp.deployments[tenantID] = append(cp.deployments[tenantID], dep)
	cp.logger.Info("workflow deployed",
		slog.String("tenant_id", tenantID),
		slog.String("workflow_id", workflowID),
		slog.String("region", region))
	return dep, nil
}

// ListDeployments returns all deployments for a tenant.
func (cp *ControlPlane) ListDeployments(_ context.Context, tenantID string) ([]*Deployment, error) {
	cp.mu.RLock()
	defer cp.mu.RUnlock()
	deps := cp.deployments[tenantID]
	result := make([]*Deployment, len(deps))
	copy(result, deps)
	return result, nil
}

// ScaleDeployment adjusts the replica count.
func (cp *ControlPlane) ScaleDeployment(_ context.Context, tenantID, deploymentID string, replicas int) error {
	cp.mu.Lock()
	defer cp.mu.Unlock()

	if replicas < 0 || replicas > 100 {
		return fmt.Errorf("replicas must be between 0 and 100")
	}

	for _, dep := range cp.deployments[tenantID] {
		if dep.ID == deploymentID {
			dep.Replicas = replicas
			dep.UpdatedAt = time.Now().UTC()
			if replicas == 0 {
				dep.Status = "stopped"
			} else {
				dep.Status = "active"
			}
			return nil
		}
	}
	return fmt.Errorf("deployment %s not found", deploymentID)
}

// AutoScaler manages automatic scaling of deployments.
type AutoScaler struct {
	mu         sync.Mutex
	policies   map[string]*ScalePolicy // deploymentID → policy
	logger     *slog.Logger
}

// ScalePolicy defines auto-scaling rules.
type ScalePolicy struct {
	MinReplicas    int     `json:"min_replicas"`
	MaxReplicas    int     `json:"max_replicas"`
	TargetCPU      float64 `json:"target_cpu_percent"`
	ScaleUpCooldown  time.Duration `json:"scale_up_cooldown"`
	ScaleDownCooldown time.Duration `json:"scale_down_cooldown"`
	LastScaleUp    time.Time `json:"-"`
	LastScaleDown  time.Time `json:"-"`
}

// NewAutoScaler creates a new auto-scaler.
func NewAutoScaler(logger *slog.Logger) *AutoScaler {
	return &AutoScaler{
		policies: make(map[string]*ScalePolicy),
		logger:   logger,
	}
}

// SetPolicy configures auto-scaling for a deployment.
func (as *AutoScaler) SetPolicy(deploymentID string, policy *ScalePolicy) error {
	as.mu.Lock()
	defer as.mu.Unlock()

	if policy.MinReplicas < 0 || policy.MaxReplicas < policy.MinReplicas {
		return fmt.Errorf("invalid replica range: [%d, %d]", policy.MinReplicas, policy.MaxReplicas)
	}
	if policy.ScaleUpCooldown <= 0 {
		policy.ScaleUpCooldown = 60 * time.Second
	}
	if policy.ScaleDownCooldown <= 0 {
		policy.ScaleDownCooldown = 300 * time.Second
	}

	as.policies[deploymentID] = policy
	return nil
}

// Evaluate checks current metrics and returns desired replica count.
func (as *AutoScaler) Evaluate(deploymentID string, currentReplicas int, currentCPU float64) int {
	as.mu.Lock()
	defer as.mu.Unlock()

	policy, ok := as.policies[deploymentID]
	if !ok {
		return currentReplicas
	}

	now := time.Now()
	desired := currentReplicas

	if currentCPU > policy.TargetCPU && now.Sub(policy.LastScaleUp) > policy.ScaleUpCooldown {
		desired = min(currentReplicas+1, policy.MaxReplicas)
		if desired > currentReplicas {
			policy.LastScaleUp = now
		}
	} else if currentCPU < policy.TargetCPU*0.5 && now.Sub(policy.LastScaleDown) > policy.ScaleDownCooldown {
		desired = max(currentReplicas-1, policy.MinReplicas)
		if desired < currentReplicas {
			policy.LastScaleDown = now
		}
	}

	return desired
}

// SSOConfig defines Single Sign-On configuration.
type SSOConfig struct {
	Provider    string `json:"provider"` // google, okta, azure_ad, saml
	Domain      string `json:"domain"`
	ClientID    string `json:"client_id"`
	MetadataURL string `json:"metadata_url,omitempty"`
	Enabled     bool   `json:"enabled"`
}

// ConfigureSSO sets up SSO for a tenant.
func (cp *ControlPlane) ConfigureSSO(_ context.Context, tenantID string, config *SSOConfig) error {
	cp.mu.Lock()
	defer cp.mu.Unlock()

	tenant, ok := cp.tenants[tenantID]
	if !ok {
		return fmt.Errorf("tenant %s not found", tenantID)
	}

	if tenant.Plan != PlanPro && tenant.Plan != PlanEnterprise {
		return fmt.Errorf("SSO requires Pro or Enterprise plan")
	}

	switch config.Provider {
	case "google", "okta", "azure_ad", "saml":
	default:
		return fmt.Errorf("unsupported SSO provider: %s", config.Provider)
	}

	tenant.SSOProvider = config.Provider
	tenant.SSODomain = config.Domain
	tenant.UpdatedAt = time.Now().UTC()
	return nil
}

// generateSecureToken returns a 32-byte hex-encoded cryptographically random token.
func generateSecureToken() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("generating secure token: %w", err)
	}
	return hex.EncodeToString(b), nil
}
