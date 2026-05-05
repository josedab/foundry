// Package cloud provides the control plane for Foundry Cloud — a managed SaaS
// offering with multi-tenant API gateway, team management, usage-based billing,
// and auto-scaling worker pools.
//
// Domain logic is organized across files:
//   - cloud.go: Core types (Tenant, Plan, ControlPlane) and authentication
//   - teams.go: TeamMember management
//   - usage.go: UsageRecord, Invoice, billing, and rate limiting
//   - deployments.go: Deployment CRUD and scaling
//   - autoscaling.go: AutoScaler and ScalePolicy
//   - api_key.go: API key issuance, validation, and revocation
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
