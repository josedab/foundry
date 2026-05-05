package cloud

import (
	"context"
	"fmt"

	"github.com/google/uuid"
)

// TeamMember represents a user in a tenant.
type TeamMember struct {
	ID       string `json:"id"`
	Email    string `json:"email"`
	Name     string `json:"name"`
	Role     string `json:"role"` // owner, admin, member, viewer
	TenantID string `json:"tenant_id"`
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
