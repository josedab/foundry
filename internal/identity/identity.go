// Package identity provides enterprise identity and access control including
// SSO via OIDC/SAML 2.0, JWT token validation, RBAC with namespace-scoped
// permissions, team workspaces, and API key rotation with scoped keys.
//
// Domain logic is organized across files:
//   - identity.go: Core types (User, Role, Permission), Manager, and RBAC
//   - sso.go: OIDC/SAML configuration and token generation helpers
//   - api_keys.go: API key CRUD, validation, rotation, and authorization
//   - sessions.go: Session creation, validation, and cleanup
//   - teams.go: Team management and member operations
package identity

import (
	"context"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/google/uuid"
)

// Role defines the access level for a user.
type Role string

const (
	RoleAdmin    Role = "admin"
	RoleEditor   Role = "editor"
	RoleViewer   Role = "viewer"
	RoleExecutor Role = "executor"
)

// Permission defines a specific action on a resource type.
type Permission struct {
	Resource string `json:"resource"` // workflows, executions, namespaces, users, api_keys
	Action   string `json:"action"`   // create, read, update, delete, execute, manage
}

// RolePermissions maps each role to its allowed permissions.
var RolePermissions = map[Role][]Permission{
	RoleAdmin: {
		{Resource: "workflows", Action: "create"},
		{Resource: "workflows", Action: "read"},
		{Resource: "workflows", Action: "update"},
		{Resource: "workflows", Action: "delete"},
		{Resource: "executions", Action: "create"},
		{Resource: "executions", Action: "read"},
		{Resource: "executions", Action: "update"},
		{Resource: "executions", Action: "delete"},
		{Resource: "executions", Action: "execute"},
		{Resource: "namespaces", Action: "manage"},
		{Resource: "users", Action: "manage"},
		{Resource: "api_keys", Action: "manage"},
	},
	RoleEditor: {
		{Resource: "workflows", Action: "create"},
		{Resource: "workflows", Action: "read"},
		{Resource: "workflows", Action: "update"},
		{Resource: "workflows", Action: "delete"},
		{Resource: "executions", Action: "create"},
		{Resource: "executions", Action: "read"},
		{Resource: "executions", Action: "execute"},
	},
	RoleViewer: {
		{Resource: "workflows", Action: "read"},
		{Resource: "executions", Action: "read"},
	},
	RoleExecutor: {
		{Resource: "workflows", Action: "read"},
		{Resource: "executions", Action: "create"},
		{Resource: "executions", Action: "read"},
		{Resource: "executions", Action: "execute"},
	},
}

// User represents an authenticated user.
type User struct {
	ID          string            `json:"id"`
	Email       string            `json:"email"`
	Name        string            `json:"name"`
	Provider    AuthProvider      `json:"provider"` // local, oidc, saml
	ExternalID  string            `json:"external_id,omitempty"`
	Roles       []RoleAssignment  `json:"roles"`
	Teams       []string          `json:"teams"`
	Active      bool              `json:"active"`
	LastLoginAt *time.Time        `json:"last_login_at,omitempty"`
	CreatedAt   time.Time         `json:"created_at"`
	UpdatedAt   time.Time         `json:"updated_at"`
	Metadata    map[string]string `json:"metadata,omitempty"`
}

// RoleAssignment binds a role to a namespace scope.
type RoleAssignment struct {
	Role      Role   `json:"role"`
	Namespace string `json:"namespace"` // "*" for global
}

// AuthProvider identifies the authentication method.
type AuthProvider string

const (
	AuthLocal AuthProvider = "local"
	AuthOIDC  AuthProvider = "oidc"
	AuthSAML  AuthProvider = "saml"
)

// Manager handles identity, authentication, and authorization.
type Manager struct {
	mu            sync.RWMutex
	users         map[string]*User    // id → user
	byEmail       map[string]string   // email → id
	sessions      map[string]*Session // sessionID → session
	apiKeys       map[string]*APIKey  // id → key
	apiKeysByHash map[string]string   // keyHash → id
	teams         map[string]*Team    // id → team
	oidcConfig    *OIDCConfig
	samlConfig    *SAMLConfig
	sessionTTL    time.Duration
	logger        *slog.Logger
}

// NewManager creates a new identity manager.
func NewManager(logger *slog.Logger) *Manager {
	return &Manager{
		users:         make(map[string]*User),
		byEmail:       make(map[string]string),
		sessions:      make(map[string]*Session),
		apiKeys:       make(map[string]*APIKey),
		apiKeysByHash: make(map[string]string),
		teams:         make(map[string]*Team),
		sessionTTL:    24 * time.Hour,
		logger:        logger,
	}
}

// CreateUser creates a new user.
func (m *Manager) CreateUser(ctx context.Context, email, name string, provider AuthProvider) (*User, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	if _, exists := m.byEmail[email]; exists {
		return nil, fmt.Errorf("user with email %q already exists", email)
	}

	now := time.Now().UTC()
	user := &User{
		ID:        uuid.New().String(),
		Email:     email,
		Name:      name,
		Provider:  provider,
		Active:    true,
		CreatedAt: now,
		UpdatedAt: now,
	}

	m.users[user.ID] = user
	m.byEmail[email] = user.ID
	return user, nil
}

// GetUser retrieves a user by ID.
func (m *Manager) GetUser(id string) (*User, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	user, ok := m.users[id]
	if !ok {
		return nil, fmt.Errorf("user %q not found", id)
	}
	return user, nil
}

// GetUserByEmail retrieves a user by email.
func (m *Manager) GetUserByEmail(email string) (*User, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	id, ok := m.byEmail[email]
	if !ok {
		return nil, fmt.Errorf("user with email %q not found", email)
	}
	return m.users[id], nil
}

// AssignRole assigns a role to a user in a namespace.
func (m *Manager) AssignRole(userID string, role Role, namespace string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	user, ok := m.users[userID]
	if !ok {
		return fmt.Errorf("user %q not found", userID)
	}

	// Check for duplicate
	for _, ra := range user.Roles {
		if ra.Role == role && ra.Namespace == namespace {
			return nil // already assigned
		}
	}

	user.Roles = append(user.Roles, RoleAssignment{Role: role, Namespace: namespace})
	user.UpdatedAt = time.Now().UTC()
	return nil
}

// RemoveRole removes a role assignment from a user.
func (m *Manager) RemoveRole(userID string, role Role, namespace string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	user, ok := m.users[userID]
	if !ok {
		return fmt.Errorf("user %q not found", userID)
	}

	for i, ra := range user.Roles {
		if ra.Role == role && ra.Namespace == namespace {
			user.Roles = append(user.Roles[:i], user.Roles[i+1:]...)
			user.UpdatedAt = time.Now().UTC()
			return nil
		}
	}
	return fmt.Errorf("role assignment not found")
}

// Authorize checks if a user has permission to perform an action on a resource in a namespace.
func (m *Manager) Authorize(userID, resource, action, namespace string) bool {
	m.mu.RLock()
	defer m.mu.RUnlock()

	user, ok := m.users[userID]
	if !ok || !user.Active {
		return false
	}

	for _, ra := range user.Roles {
		if ra.Namespace != "*" && ra.Namespace != namespace {
			continue
		}
		perms, ok := RolePermissions[ra.Role]
		if !ok {
			continue
		}
		for _, p := range perms {
			if p.Resource == resource && (p.Action == action || p.Action == "manage") {
				return true
			}
		}
	}

	return false
}
