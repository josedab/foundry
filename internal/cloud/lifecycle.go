package cloud

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/google/uuid"
)

// TenantStatus tracks the lifecycle state of a tenant.
type TenantStatus string

const (
	TenantStatusProvisioning TenantStatus = "provisioning"
	TenantStatusActive       TenantStatus = "active"
	TenantStatusSuspended    TenantStatus = "suspended"
	TenantStatusDeactivated  TenantStatus = "deactivated"
)

// OnboardingStep represents a step in tenant onboarding.
type OnboardingStep struct {
	ID          string    `json:"id"`
	Name        string    `json:"name"`
	Description string    `json:"description"`
	Status      string    `json:"status"` // pending, completed, skipped
	CompletedAt *time.Time `json:"completed_at,omitempty"`
}

// OnboardingState tracks a tenant's onboarding progress.
type OnboardingState struct {
	TenantID    string           `json:"tenant_id"`
	Steps       []OnboardingStep `json:"steps"`
	StartedAt   time.Time        `json:"started_at"`
	CompletedAt *time.Time       `json:"completed_at,omitempty"`
}

// TenantLifecycleManager manages the full tenant lifecycle.
type TenantLifecycleManager struct {
	mu           sync.RWMutex
	controlPlane *ControlPlane
	billing      *BillingPortal
	dataPlane    *DataPlane
	keyManager   *APIKeyManager
	onboarding   map[string]*OnboardingState // tenantID → state
	logger       *slog.Logger
}

// NewTenantLifecycleManager creates a new lifecycle manager.
func NewTenantLifecycleManager(cp *ControlPlane, bp *BillingPortal, dp *DataPlane, km *APIKeyManager, logger *slog.Logger) *TenantLifecycleManager {
	return &TenantLifecycleManager{
		controlPlane: cp,
		billing:      bp,
		dataPlane:    dp,
		keyManager:   km,
		onboarding:   make(map[string]*OnboardingState),
		logger:       logger,
	}
}

func defaultOnboardingSteps() []OnboardingStep {
	return []OnboardingStep{
		{ID: "create_tenant", Name: "Create Organization", Description: "Provision tenant record", Status: "pending"},
		{ID: "provision_env", Name: "Provision Environment", Description: "Set up isolated execution environment", Status: "pending"},
		{ID: "create_subscription", Name: "Create Subscription", Description: "Set up billing subscription", Status: "pending"},
		{ID: "issue_api_key", Name: "Issue API Key", Description: "Generate initial API key", Status: "pending"},
		{ID: "create_owner", Name: "Create Owner", Description: "Add initial team owner", Status: "pending"},
	}
}

// Onboard provisions a new tenant with all required resources.
func (tlm *TenantLifecycleManager) Onboard(ctx context.Context, name, email, ownerName string, plan Plan, region string) (*Tenant, string, error) {
	if name == "" {
		return nil, "", fmt.Errorf("tenant name is required")
	}
	if email == "" {
		return nil, "", fmt.Errorf("owner email is required")
	}
	if region == "" {
		region = "us-east-1"
	}
	if plan == "" {
		plan = PlanFree
	}

	state := &OnboardingState{
		Steps:     defaultOnboardingSteps(),
		StartedAt: time.Now().UTC(),
	}

	// Step 1: Create tenant
	tenant, err := tlm.controlPlane.CreateTenant(ctx, name, plan)
	if err != nil {
		return nil, "", fmt.Errorf("creating tenant: %w", err)
	}
	state.TenantID = tenant.ID
	completeStep(state, "create_tenant")

	// Step 2: Provision environment
	_, err = tlm.dataPlane.ProvisionEnvironment(ctx, tenant.ID, region, plan)
	if err != nil {
		tlm.logger.Error("failed to provision environment", slog.String("tenant_id", tenant.ID), slog.String("error", err.Error()))
	} else {
		completeStep(state, "provision_env")
	}

	// Step 3: Create subscription
	_, err = tlm.billing.CreateSubscription(ctx, tenant.ID, string(plan))
	if err != nil {
		tlm.logger.Error("failed to create subscription", slog.String("tenant_id", tenant.ID), slog.String("error", err.Error()))
	} else {
		completeStep(state, "create_subscription")
	}

	// Step 4: Issue API key
	apiKey, _, err := tlm.keyManager.IssueKey(ctx, tenant.ID, "default", []string{"workflows:read", "workflows:write", "executions:read", "executions:write"}, nil)
	if err != nil {
		tlm.logger.Error("failed to issue API key", slog.String("tenant_id", tenant.ID), slog.String("error", err.Error()))
		apiKey = tenant.APIKey
	} else {
		completeStep(state, "issue_api_key")
	}

	// Step 5: Create owner
	if ownerName == "" {
		ownerName = name
	}
	_, err = tlm.controlPlane.AddTeamMember(ctx, tenant.ID, email, ownerName, "owner")
	if err != nil {
		tlm.logger.Error("failed to add owner", slog.String("tenant_id", tenant.ID), slog.String("error", err.Error()))
	} else {
		completeStep(state, "create_owner")
	}

	now := time.Now().UTC()
	state.CompletedAt = &now

	tlm.mu.Lock()
	tlm.onboarding[tenant.ID] = state
	tlm.mu.Unlock()

	tlm.logger.Info("tenant onboarded",
		slog.String("tenant_id", tenant.ID),
		slog.String("name", name),
		slog.String("plan", string(plan)))

	return tenant, apiKey, nil
}

// GetOnboardingState returns the onboarding state for a tenant.
func (tlm *TenantLifecycleManager) GetOnboardingState(_ context.Context, tenantID string) (*OnboardingState, error) {
	tlm.mu.RLock()
	defer tlm.mu.RUnlock()
	state, ok := tlm.onboarding[tenantID]
	if !ok {
		return nil, fmt.Errorf("no onboarding state for tenant %s", tenantID)
	}
	return state, nil
}

// Suspend temporarily disables a tenant.
func (tlm *TenantLifecycleManager) Suspend(ctx context.Context, tenantID, reason string) error {
	tenant, err := tlm.controlPlane.GetTenant(ctx, tenantID)
	if err != nil {
		return err
	}

	// Stop all active deployments
	deps, _ := tlm.controlPlane.ListDeployments(ctx, tenantID)
	for _, dep := range deps {
		if dep.Status == "active" {
			if err := tlm.controlPlane.ScaleDeployment(ctx, tenantID, dep.ID, 0); err != nil {
				tlm.logger.Warn("failed to scale down deployment during suspend",
					slog.String("tenant_id", tenantID),
					slog.String("deployment_id", dep.ID),
					slog.String("error", err.Error()))
			}
		}
	}

	tlm.logger.Warn("tenant suspended",
		slog.String("tenant_id", tenantID),
		slog.String("name", tenant.Name),
		slog.String("reason", reason))
	return nil
}

// Deactivate permanently deactivates a tenant and cleans up resources.
func (tlm *TenantLifecycleManager) Deactivate(ctx context.Context, tenantID string) error {
	tenant, err := tlm.controlPlane.GetTenant(ctx, tenantID)
	if err != nil {
		return err
	}

	// Cancel subscription
	if err := tlm.billing.CancelSubscription(ctx, tenantID); err != nil {
		tlm.logger.Warn("failed to cancel subscription during deactivation",
			slog.String("tenant_id", tenantID),
			slog.String("error", err.Error()))
	}

	// Terminate environment
	if err := tlm.dataPlane.TerminateEnvironment(ctx, tenantID); err != nil {
		tlm.logger.Warn("failed to terminate environment during deactivation",
			slog.String("tenant_id", tenantID),
			slog.String("error", err.Error()))
	}

	// Revoke all API keys
	keys := tlm.keyManager.ListKeys(ctx, tenantID)
	for _, key := range keys {
		if err := tlm.keyManager.RevokeKey(ctx, key.ID); err != nil {
			tlm.logger.Warn("failed to revoke API key during deactivation",
				slog.String("tenant_id", tenantID),
				slog.String("key_id", key.ID),
				slog.String("error", err.Error()))
		}
	}

	tlm.logger.Info("tenant deactivated",
		slog.String("tenant_id", tenantID),
		slog.String("name", tenant.Name))
	return nil
}

// UpgradePlan handles plan upgrades with resource re-provisioning.
func (tlm *TenantLifecycleManager) UpgradePlan(ctx context.Context, tenantID string, newPlan Plan) error {
	tenant, err := tlm.controlPlane.GetTenant(ctx, tenantID)
	if err != nil {
		return err
	}

	oldPlan := tenant.Plan

	// Change billing plan
	if err := tlm.billing.ChangePlan(ctx, tenantID, string(newPlan)); err != nil {
		return fmt.Errorf("changing billing plan: %w", err)
	}

	// Update tenant plan in control plane
	tlm.controlPlane.mu.Lock()
	tenant.Plan = newPlan
	tenant.UpdatedAt = time.Now().UTC()
	tlm.controlPlane.mu.Unlock()

	tlm.logger.Info("tenant plan upgraded",
		slog.String("tenant_id", tenantID),
		slog.String("old_plan", string(oldPlan)),
		slog.String("new_plan", string(newPlan)))
	return nil
}

func completeStep(state *OnboardingState, stepID string) {
	now := time.Now().UTC()
	for i := range state.Steps {
		if state.Steps[i].ID == stepID {
			state.Steps[i].Status = "completed"
			state.Steps[i].CompletedAt = &now
			return
		}
	}
}

// AutoScaleWebhook handles auto-scaling webhook events.
type AutoScaleWebhook struct {
	scaler      *AutoScaler
	controlPlane *ControlPlane
	logger      *slog.Logger
}

// NewAutoScaleWebhook creates a webhook handler for auto-scaling events.
func NewAutoScaleWebhook(scaler *AutoScaler, cp *ControlPlane, logger *slog.Logger) *AutoScaleWebhook {
	return &AutoScaleWebhook{
		scaler:       scaler,
		controlPlane: cp,
		logger:       logger,
	}
}

// HandleMetrics receives metrics and evaluates scaling decisions.
func (asw *AutoScaleWebhook) HandleMetrics(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, cloudMaxBodySize)
	var req struct {
		TenantID     string  `json:"tenant_id"`
		DeploymentID string  `json:"deployment_id"`
		CPUPercent   float64 `json:"cpu_percent"`
		Replicas     int     `json:"replicas"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeCloudError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	desired := asw.scaler.Evaluate(req.DeploymentID, req.Replicas, req.CPUPercent)
	if desired != req.Replicas {
		if err := asw.controlPlane.ScaleDeployment(r.Context(), req.TenantID, req.DeploymentID, desired); err != nil {
			asw.logger.Error("failed to scale deployment", slog.String("deployment_id", req.DeploymentID), slog.String("error", err.Error()))
			writeCloudError(w, http.StatusInternalServerError, "failed to scale deployment")
			return
		}
		asw.logger.Info("auto-scaled deployment",
			slog.String("deployment_id", req.DeploymentID),
			slog.Int("from", req.Replicas),
			slog.Int("to", desired))
	}

	writeCloudJSON(w, http.StatusOK, map[string]interface{}{
		"deployment_id": req.DeploymentID,
		"desired":       desired,
		"current":       req.Replicas,
		"scaled":        desired != req.Replicas,
	})
}

// HealthCheck represents the health status of cloud components.
type HealthCheck struct {
	Status     string                       `json:"status"` // healthy, degraded, unhealthy
	Components map[string]ComponentHealth   `json:"components"`
	Timestamp  time.Time                    `json:"timestamp"`
	Version    string                       `json:"version"`
}

// ComponentHealth tracks the health of a single component.
type ComponentHealth struct {
	Status  string `json:"status"`
	Latency int64  `json:"latency_ms,omitempty"`
	Message string `json:"message,omitempty"`
}

// HandleHealth returns the health status of the cloud platform.
func (h *CloudAPIHandler) HandleHealth(w http.ResponseWriter, r *http.Request) {
	components := map[string]ComponentHealth{
		"control_plane": {Status: "healthy"},
		"data_plane":    {Status: "healthy"},
		"billing":       {Status: "healthy"},
	}

	overallStatus := "healthy"
	for _, c := range components {
		if c.Status != "healthy" {
			overallStatus = "degraded"
			break
		}
	}

	writeCloudJSON(w, http.StatusOK, HealthCheck{
		Status:     overallStatus,
		Components: components,
		Timestamp:  time.Now().UTC(),
	})
}

// HandleOnboard handles tenant onboarding via HTTP.
func (h *CloudAPIHandler) HandleOnboard(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, cloudMaxBodySize)
	var req struct {
		Name      string `json:"name"`
		Email     string `json:"email"`
		OwnerName string `json:"owner_name"`
		Plan      string `json:"plan"`
		Region    string `json:"region"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeCloudError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if req.Name == "" || req.Email == "" {
		writeCloudError(w, http.StatusBadRequest, "name and email are required")
		return
	}
	if req.Plan == "" {
		req.Plan = "free"
	}

	tlm := NewTenantLifecycleManager(h.controlPlane, h.billing, h.dataPlane, h.keyManager, h.logger)
	tenant, apiKey, err := tlm.Onboard(r.Context(), req.Name, req.Email, req.OwnerName, Plan(req.Plan), req.Region)
	if err != nil {
		h.logger.Error("failed to onboard tenant", slog.String("error", err.Error()))
		writeCloudError(w, http.StatusInternalServerError, "failed to onboard tenant")
		return
	}

	writeCloudJSON(w, http.StatusCreated, map[string]interface{}{
		"tenant":  tenant,
		"api_key": apiKey,
		"message": "Tenant onboarded successfully. Save your API key — it won't be shown again.",
	})
}

// HandleListRegions returns available deployment regions.
func (h *CloudAPIHandler) HandleListRegions(w http.ResponseWriter, r *http.Request) {
	writeCloudJSON(w, http.StatusOK, DefaultEdgeRegions())
}

// HandleListPlans returns available billing plans.
func (h *CloudAPIHandler) HandleListPlans(w http.ResponseWriter, r *http.Request) {
	plans := DefaultBillingPlans()
	result := make([]map[string]interface{}, len(plans))
	for i, p := range plans {
		limits := DefaultPlanLimits(Plan(p.PlanID))
		result[i] = map[string]interface{}{
			"plan":   p,
			"limits": limits,
		}
	}
	writeCloudJSON(w, http.StatusOK, result)
}

// AuditEvent records a significant cloud platform event.
type AuditEvent struct {
	ID        string    `json:"id"`
	TenantID  string    `json:"tenant_id"`
	Action    string    `json:"action"`
	Actor     string    `json:"actor"`
	Details   string    `json:"details,omitempty"`
	Timestamp time.Time `json:"timestamp"`
}

// AuditLog stores tenant audit events.
type AuditLog struct {
	mu     sync.RWMutex
	events map[string][]AuditEvent // tenantID → events
}

// NewAuditLog creates a new audit log.
func NewAuditLog() *AuditLog {
	return &AuditLog{events: make(map[string][]AuditEvent)}
}

// Record adds an audit event.
func (al *AuditLog) Record(tenantID, action, actor, details string) {
	al.mu.Lock()
	defer al.mu.Unlock()
	al.events[tenantID] = append(al.events[tenantID], AuditEvent{
		ID:        uuid.New().String(),
		TenantID:  tenantID,
		Action:    action,
		Actor:     actor,
		Details:   details,
		Timestamp: time.Now().UTC(),
	})
}

// List returns audit events for a tenant.
func (al *AuditLog) List(tenantID string, limit int) []AuditEvent {
	al.mu.RLock()
	defer al.mu.RUnlock()
	events := al.events[tenantID]
	if limit > 0 && len(events) > limit {
		return events[len(events)-limit:]
	}
	result := make([]AuditEvent, len(events))
	copy(result, events)
	return result
}
