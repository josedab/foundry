package identity

import (
	"fmt"
	"time"

	"github.com/google/uuid"
)

// Team represents a group of users with shared workflow access.
type Team struct {
	ID          string       `json:"id"`
	Name        string       `json:"name"`
	Description string       `json:"description,omitempty"`
	Members     []TeamMember `json:"members"`
	Namespaces  []string     `json:"namespaces"`
	CreatedAt   time.Time    `json:"created_at"`
	UpdatedAt   time.Time    `json:"updated_at"`
}

// TeamMember is a user within a team.
type TeamMember struct {
	UserID  string    `json:"user_id"`
	Role    Role      `json:"role"`
	AddedAt time.Time `json:"added_at"`
}

// CreateTeam creates a new team.
func (m *Manager) CreateTeam(name, description string, namespaces []string) (*Team, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	now := time.Now().UTC()
	team := &Team{
		ID:          uuid.New().String(),
		Name:        name,
		Description: description,
		Namespaces:  namespaces,
		CreatedAt:   now,
		UpdatedAt:   now,
	}
	m.teams[team.ID] = team
	return team, nil
}

// AddTeamMember adds a user to a team.
func (m *Manager) AddTeamMember(teamID, userID string, role Role) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	team, ok := m.teams[teamID]
	if !ok {
		return fmt.Errorf("team %q not found", teamID)
	}

	user, ok := m.users[userID]
	if !ok {
		return fmt.Errorf("user %q not found", userID)
	}

	// Check for duplicate
	for _, member := range team.Members {
		if member.UserID == userID {
			return fmt.Errorf("user is already a team member")
		}
	}

	team.Members = append(team.Members, TeamMember{
		UserID:  userID,
		Role:    role,
		AddedAt: time.Now().UTC(),
	})
	team.UpdatedAt = time.Now().UTC()

	// Add team to user
	user.Teams = append(user.Teams, teamID)

	// Auto-assign namespace roles
	for _, ns := range team.Namespaces {
		user.Roles = append(user.Roles, RoleAssignment{Role: role, Namespace: ns})
	}

	return nil
}

// RemoveTeamMember removes a user from a team.
func (m *Manager) RemoveTeamMember(teamID, userID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	team, ok := m.teams[teamID]
	if !ok {
		return fmt.Errorf("team %q not found", teamID)
	}

	for i, member := range team.Members {
		if member.UserID == userID {
			team.Members = append(team.Members[:i], team.Members[i+1:]...)
			team.UpdatedAt = time.Now().UTC()
			return nil
		}
	}
	return fmt.Errorf("user is not a team member")
}

// GetTeam returns a team by ID.
func (m *Manager) GetTeam(id string) (*Team, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	team, ok := m.teams[id]
	if !ok {
		return nil, fmt.Errorf("team %q not found", id)
	}
	return team, nil
}

// ListTeams returns all teams.
func (m *Manager) ListTeams() []*Team {
	m.mu.RLock()
	defer m.mu.RUnlock()
	var result []*Team
	for _, t := range m.teams {
		result = append(result, t)
	}
	return result
}
