package cloud

import (
	"context"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/google/uuid"
)

// TrialStatus represents the state of a free tier trial.
type TrialStatus string

const (
	TrialStatusActive  TrialStatus = "active"
	TrialStatusExpired TrialStatus = "expired"
	TrialStatusUpgraded TrialStatus = "upgraded"
)

// TrialInfo holds trial period details for a tenant.
type TrialInfo struct {
	ID         string      `json:"id"`
	TenantID   string      `json:"tenant_id"`
	Status     TrialStatus `json:"status"`
	StartedAt  time.Time   `json:"started_at"`
	ExpiresAt  time.Time   `json:"expires_at"`
	UpgradedAt *time.Time  `json:"upgraded_at,omitempty"`
}

// FeatureGate defines which features are available per plan.
type FeatureGate struct {
	Feature string `json:"feature"`
	MinPlan Plan   `json:"min_plan"`
}

// ResourceQuota tracks resource consumption against limits.
type ResourceQuota struct {
	TenantID    string `json:"tenant_id"`
	Workflows   int    `json:"workflows"`
	Executions  int    `json:"executions"`
	TeamMembers int    `json:"team_members"`
}

// UpgradePrompt is returned when a tenant hits a free tier limit.
type UpgradePrompt struct {
	TenantID      string `json:"tenant_id"`
	Reason        string `json:"reason"`
	CurrentPlan   Plan   `json:"current_plan"`
	SuggestedPlan Plan   `json:"suggested_plan"`
	Feature       string `json:"feature,omitempty"`
}

// FreeTierManager enforces free tier limits, manages trials, and handles
// feature gating and resource quota enforcement.
type FreeTierManager struct {
	mu            sync.RWMutex
	trials        map[string]*TrialInfo     // tenantID → trial
	quotas        map[string]*ResourceQuota // tenantID → quota
	featureGates  []FeatureGate
	tenants       map[string]Plan           // tenantID → plan
	trialDuration time.Duration
	logger        *slog.Logger
}

// NewFreeTierManager creates a new free tier manager with default settings.
func NewFreeTierManager(logger *slog.Logger) *FreeTierManager {
	return &FreeTierManager{
		trials:        make(map[string]*TrialInfo),
		quotas:        make(map[string]*ResourceQuota),
		tenants:       make(map[string]Plan),
		featureGates:  defaultFeatureGates(),
		trialDuration: 14 * 24 * time.Hour, // 14-day trial
		logger:        logger,
	}
}

func defaultFeatureGates() []FeatureGate {
	return []FeatureGate{
		{Feature: "sso", MinPlan: PlanPro},
		{Feature: "custom_domains", MinPlan: PlanPro},
		{Feature: "advanced_analytics", MinPlan: PlanStarter},
		{Feature: "priority_support", MinPlan: PlanPro},
		{Feature: "audit_logs", MinPlan: PlanStarter},
		{Feature: "multi_region", MinPlan: PlanEnterprise},
		{Feature: "dedicated_infrastructure", MinPlan: PlanEnterprise},
		{Feature: "api_access", MinPlan: PlanStarter},
	}
}

// RegisterTenant registers a tenant's plan and initializes quota tracking.
func (ftm *FreeTierManager) RegisterTenant(_ context.Context, tenantID string, plan Plan) {
	ftm.mu.Lock()
	defer ftm.mu.Unlock()
	ftm.tenants[tenantID] = plan
	if _, ok := ftm.quotas[tenantID]; !ok {
		ftm.quotas[tenantID] = &ResourceQuota{TenantID: tenantID}
	}
}

// StartTrial begins a free trial period for a tenant.
func (ftm *FreeTierManager) StartTrial(_ context.Context, tenantID string) (*TrialInfo, error) {
	ftm.mu.Lock()
	defer ftm.mu.Unlock()

	if existing, ok := ftm.trials[tenantID]; ok {
		return nil, fmt.Errorf("free_tier: tenant %s already has a trial (status: %s)", tenantID, existing.Status)
	}

	now := time.Now().UTC()
	trial := &TrialInfo{
		ID:        uuid.New().String(),
		TenantID:  tenantID,
		Status:    TrialStatusActive,
		StartedAt: now,
		ExpiresAt: now.Add(ftm.trialDuration),
	}

	ftm.trials[tenantID] = trial
	ftm.logger.Info("trial started",
		slog.String("tenant_id", tenantID),
		slog.Time("expires_at", trial.ExpiresAt))
	return trial, nil
}

// GetTrialInfo returns the trial information for a tenant.
func (ftm *FreeTierManager) GetTrialInfo(_ context.Context, tenantID string) (*TrialInfo, error) {
	ftm.mu.RLock()
	defer ftm.mu.RUnlock()
	trial, ok := ftm.trials[tenantID]
	if !ok {
		return nil, fmt.Errorf("free_tier: no trial found for tenant %s", tenantID)
	}
	return trial, nil
}

// CheckTrialExpiration checks if a tenant's trial has expired and updates status.
func (ftm *FreeTierManager) CheckTrialExpiration(_ context.Context, tenantID string) (bool, error) {
	ftm.mu.Lock()
	defer ftm.mu.Unlock()

	trial, ok := ftm.trials[tenantID]
	if !ok {
		return false, fmt.Errorf("free_tier: no trial found for tenant %s", tenantID)
	}

	if trial.Status != TrialStatusActive {
		return trial.Status == TrialStatusExpired, nil
	}

	if time.Now().UTC().After(trial.ExpiresAt) {
		trial.Status = TrialStatusExpired
		ftm.logger.Warn("trial expired",
			slog.String("tenant_id", tenantID))
		return true, nil
	}
	return false, nil
}

// MarkTrialUpgraded marks a trial as upgraded when the tenant selects a paid plan.
func (ftm *FreeTierManager) MarkTrialUpgraded(_ context.Context, tenantID string) error {
	ftm.mu.Lock()
	defer ftm.mu.Unlock()

	trial, ok := ftm.trials[tenantID]
	if !ok {
		return fmt.Errorf("free_tier: no trial found for tenant %s", tenantID)
	}

	now := time.Now().UTC()
	trial.Status = TrialStatusUpgraded
	trial.UpgradedAt = &now
	ftm.logger.Info("trial upgraded",
		slog.String("tenant_id", tenantID))
	return nil
}

// CheckFeatureAccess returns an error if the tenant's plan does not include the feature.
func (ftm *FreeTierManager) CheckFeatureAccess(_ context.Context, tenantID, feature string) error {
	ftm.mu.RLock()
	defer ftm.mu.RUnlock()

	plan, ok := ftm.tenants[tenantID]
	if !ok {
		return fmt.Errorf("free_tier: tenant %s not registered", tenantID)
	}

	for _, gate := range ftm.featureGates {
		if gate.Feature == feature {
			if !planMeetsMinimum(plan, gate.MinPlan) {
				return fmt.Errorf("free_tier: feature %s requires %s plan or higher", feature, gate.MinPlan)
			}
			return nil
		}
	}
	// Unknown features are allowed by default
	return nil
}

// GetUpgradePrompt generates an upgrade prompt when a tenant hits plan limits.
func (ftm *FreeTierManager) GetUpgradePrompt(_ context.Context, tenantID, reason string) (*UpgradePrompt, error) {
	ftm.mu.RLock()
	defer ftm.mu.RUnlock()

	plan, ok := ftm.tenants[tenantID]
	if !ok {
		return nil, fmt.Errorf("free_tier: tenant %s not registered", tenantID)
	}

	suggested := suggestUpgrade(plan)
	prompt := &UpgradePrompt{
		TenantID:      tenantID,
		Reason:        reason,
		CurrentPlan:   plan,
		SuggestedPlan: suggested,
	}

	ftm.logger.Info("upgrade prompt generated",
		slog.String("tenant_id", tenantID),
		slog.String("reason", reason),
		slog.String("suggested_plan", string(suggested)))
	return prompt, nil
}

// EnforceWorkflowQuota checks if the tenant can create another workflow.
func (ftm *FreeTierManager) EnforceWorkflowQuota(_ context.Context, tenantID string) error {
	ftm.mu.RLock()
	defer ftm.mu.RUnlock()

	plan, ok := ftm.tenants[tenantID]
	if !ok {
		return fmt.Errorf("free_tier: tenant %s not registered", tenantID)
	}

	limits := DefaultPlanLimits(plan)
	if limits.MaxWorkflows < 0 {
		return nil // unlimited
	}

	quota := ftm.quotas[tenantID]
	if quota == nil {
		return nil
	}
	if quota.Workflows >= limits.MaxWorkflows {
		return fmt.Errorf("free_tier: workflow limit reached (%d/%d)", quota.Workflows, limits.MaxWorkflows)
	}
	return nil
}

// EnforceExecutionQuota checks if the tenant can run another execution today.
func (ftm *FreeTierManager) EnforceExecutionQuota(_ context.Context, tenantID string) error {
	ftm.mu.RLock()
	defer ftm.mu.RUnlock()

	plan, ok := ftm.tenants[tenantID]
	if !ok {
		return fmt.Errorf("free_tier: tenant %s not registered", tenantID)
	}

	limits := DefaultPlanLimits(plan)
	if limits.MaxExecutionsPerDay < 0 {
		return nil // unlimited
	}

	quota := ftm.quotas[tenantID]
	if quota == nil {
		return nil
	}
	if quota.Executions >= limits.MaxExecutionsPerDay {
		return fmt.Errorf("free_tier: daily execution limit reached (%d/%d)", quota.Executions, limits.MaxExecutionsPerDay)
	}
	return nil
}

// EnforceTeamMemberQuota checks if the tenant can add another team member.
func (ftm *FreeTierManager) EnforceTeamMemberQuota(_ context.Context, tenantID string) error {
	ftm.mu.RLock()
	defer ftm.mu.RUnlock()

	plan, ok := ftm.tenants[tenantID]
	if !ok {
		return fmt.Errorf("free_tier: tenant %s not registered", tenantID)
	}

	limits := DefaultPlanLimits(plan)
	if limits.MaxTeamMembers < 0 {
		return nil // unlimited
	}

	quota := ftm.quotas[tenantID]
	if quota == nil {
		return nil
	}
	if quota.TeamMembers >= limits.MaxTeamMembers {
		return fmt.Errorf("free_tier: team member limit reached (%d/%d)", quota.TeamMembers, limits.MaxTeamMembers)
	}
	return nil
}

// IncrementWorkflows increments the workflow count for quota tracking.
func (ftm *FreeTierManager) IncrementWorkflows(_ context.Context, tenantID string) {
	ftm.mu.Lock()
	defer ftm.mu.Unlock()
	if q, ok := ftm.quotas[tenantID]; ok {
		q.Workflows++
	}
}

// IncrementExecutions increments the execution count for quota tracking.
func (ftm *FreeTierManager) IncrementExecutions(_ context.Context, tenantID string) {
	ftm.mu.Lock()
	defer ftm.mu.Unlock()
	if q, ok := ftm.quotas[tenantID]; ok {
		q.Executions++
	}
}

// IncrementTeamMembers increments the team member count for quota tracking.
func (ftm *FreeTierManager) IncrementTeamMembers(_ context.Context, tenantID string) {
	ftm.mu.Lock()
	defer ftm.mu.Unlock()
	if q, ok := ftm.quotas[tenantID]; ok {
		q.TeamMembers++
	}
}

// ResetDailyQuotas resets daily execution counters for a tenant.
func (ftm *FreeTierManager) ResetDailyQuotas(_ context.Context, tenantID string) {
	ftm.mu.Lock()
	defer ftm.mu.Unlock()
	if q, ok := ftm.quotas[tenantID]; ok {
		q.Executions = 0
	}
}

// GetQuota returns the current resource quota for a tenant.
func (ftm *FreeTierManager) GetQuota(_ context.Context, tenantID string) (*ResourceQuota, error) {
	ftm.mu.RLock()
	defer ftm.mu.RUnlock()
	q, ok := ftm.quotas[tenantID]
	if !ok {
		return nil, fmt.Errorf("free_tier: tenant %s not registered", tenantID)
	}
	cp := *q
	return &cp, nil
}

// UpdatePlan updates the tenant's plan for feature gating and quota enforcement.
func (ftm *FreeTierManager) UpdatePlan(_ context.Context, tenantID string, newPlan Plan) {
	ftm.mu.Lock()
	defer ftm.mu.Unlock()
	ftm.tenants[tenantID] = newPlan
	ftm.logger.Info("plan updated",
		slog.String("tenant_id", tenantID),
		slog.String("plan", string(newPlan)))
}

// planMeetsMinimum returns true if the tenant's plan meets the minimum required plan.
func planMeetsMinimum(current, minimum Plan) bool {
	return planRank(current) >= planRank(minimum)
}

func planRank(p Plan) int {
	switch p {
	case PlanFree:
		return 0
	case PlanStarter:
		return 1
	case PlanPro:
		return 2
	case PlanEnterprise:
		return 3
	default:
		return 0
	}
}

func suggestUpgrade(current Plan) Plan {
	switch current {
	case PlanFree:
		return PlanStarter
	case PlanStarter:
		return PlanPro
	case PlanPro:
		return PlanEnterprise
	default:
		return PlanEnterprise
	}
}
