// Package identity provides enterprise identity and access control including
// SSO via OIDC/SAML 2.0, JWT token validation, RBAC with namespace-scoped
// permissions, team workspaces, and API key rotation with scoped keys.
package identity

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"log/slog"
	"strings"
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
	Provider    AuthProvider       `json:"provider"` // local, oidc, saml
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

// OIDCConfig configures OIDC identity provider integration.
type OIDCConfig struct {
	Issuer       string   `json:"issuer"`
	ClientID     string   `json:"client_id"`
	ClientSecret string   `json:"client_secret"`
	RedirectURL  string   `json:"redirect_url"`
	Scopes       []string `json:"scopes"`
	UsernameClaim string  `json:"username_claim,omitempty"` // default: "email"
	GroupsClaim   string  `json:"groups_claim,omitempty"`   // default: "groups"
}

// SAMLConfig configures SAML 2.0 identity provider integration.
type SAMLConfig struct {
	EntityID          string `json:"entity_id"`
	SSOURL            string `json:"sso_url"`
	Certificate       string `json:"certificate"`
	NameIDFormat      string `json:"name_id_format,omitempty"`
	AssertionConsumerURL string `json:"assertion_consumer_url"`
}

// Session represents an authenticated user session.
type Session struct {
	ID          string     `json:"id"`
	UserID      string     `json:"user_id"`
	Token       string     `json:"token"`
	ExpiresAt   time.Time  `json:"expires_at"`
	CreatedAt   time.Time  `json:"created_at"`
	LastActiveAt time.Time `json:"last_active_at"`
	IPAddress   string     `json:"ip_address,omitempty"`
	UserAgent   string     `json:"user_agent,omitempty"`
}

// APIKey represents a scoped API key with expiration.
type APIKey struct {
	ID          string      `json:"id"`
	Name        string      `json:"name"`
	KeyHash     string      `json:"-"` // SHA-256 hash of the key
	KeyPrefix   string      `json:"key_prefix"` // first 8 chars for identification
	UserID      string      `json:"user_id"`
	Scopes      []APIScope  `json:"scopes"`
	Namespaces  []string    `json:"namespaces,omitempty"` // empty = all namespaces
	ExpiresAt   *time.Time  `json:"expires_at,omitempty"`
	LastUsedAt  *time.Time  `json:"last_used_at,omitempty"`
	Active      bool        `json:"active"`
	CreatedAt   time.Time   `json:"created_at"`
}

// APIScope defines what an API key can do.
type APIScope struct {
	Resource string `json:"resource"`
	Actions  []string `json:"actions"`
}

// Team represents a group of users with shared workflow access.
type Team struct {
	ID          string           `json:"id"`
	Name        string           `json:"name"`
	Description string           `json:"description,omitempty"`
	Members     []TeamMember     `json:"members"`
	Namespaces  []string         `json:"namespaces"`
	CreatedAt   time.Time        `json:"created_at"`
	UpdatedAt   time.Time        `json:"updated_at"`
}

// TeamMember is a user within a team.
type TeamMember struct {
	UserID  string `json:"user_id"`
	Role    Role   `json:"role"`
	AddedAt time.Time `json:"added_at"`
}

// Manager handles identity, authentication, and authorization.
type Manager struct {
	mu           sync.RWMutex
	users        map[string]*User       // id → user
	byEmail      map[string]string      // email → id
	sessions     map[string]*Session    // sessionID → session
	apiKeys      map[string]*APIKey     // id → key
	apiKeysByHash map[string]string     // keyHash → id
	teams        map[string]*Team       // id → team
	oidcConfig   *OIDCConfig
	samlConfig   *SAMLConfig
	sessionTTL   time.Duration
	logger       *slog.Logger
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

// ConfigureOIDC sets up OIDC authentication.
func (m *Manager) ConfigureOIDC(config OIDCConfig) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if config.UsernameClaim == "" {
		config.UsernameClaim = "email"
	}
	if config.GroupsClaim == "" {
		config.GroupsClaim = "groups"
	}
	if len(config.Scopes) == 0 {
		config.Scopes = []string{"openid", "profile", "email"}
	}
	m.oidcConfig = &config
	m.logger.Info("OIDC configured", slog.String("issuer", config.Issuer))
}

// ConfigureSAML sets up SAML 2.0 authentication.
func (m *Manager) ConfigureSAML(config SAMLConfig) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.samlConfig = &config
	m.logger.Info("SAML configured", slog.String("entity_id", config.EntityID))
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

// CreateSession creates a new authenticated session.
func (m *Manager) CreateSession(userID, ipAddress, userAgent string) (*Session, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	user, ok := m.users[userID]
	if !ok {
		return nil, fmt.Errorf("user %q not found", userID)
	}

	now := time.Now().UTC()
	user.LastLoginAt = &now

	session := &Session{
		ID:           uuid.New().String(),
		UserID:       userID,
		Token:        generateToken(),
		ExpiresAt:    now.Add(m.sessionTTL),
		CreatedAt:    now,
		LastActiveAt: now,
		IPAddress:    ipAddress,
		UserAgent:    userAgent,
	}

	m.sessions[session.ID] = session
	return session, nil
}

// ValidateSession checks if a session token is valid and returns the user.
func (m *Manager) ValidateSession(token string) (*User, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	for _, session := range m.sessions {
		if session.Token == token {
			if time.Now().After(session.ExpiresAt) {
				return nil, fmt.Errorf("session expired")
			}
			user, ok := m.users[session.UserID]
			if !ok || !user.Active {
				return nil, fmt.Errorf("user not found or inactive")
			}
			session.LastActiveAt = time.Now().UTC()
			return user, nil
		}
	}
	return nil, fmt.Errorf("invalid session token")
}

// RevokeSession invalidates a session.
func (m *Manager) RevokeSession(sessionID string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.sessions, sessionID)
}

// CreateAPIKey creates a new scoped API key.
func (m *Manager) CreateAPIKey(userID, name string, scopes []APIScope, namespaces []string, ttl time.Duration) (*APIKey, string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	if _, ok := m.users[userID]; !ok {
		return nil, "", fmt.Errorf("user %q not found", userID)
	}

	rawKey := generateAPIKey()
	keyHash := hashKey(rawKey)

	now := time.Now().UTC()
	key := &APIKey{
		ID:         uuid.New().String(),
		Name:       name,
		KeyHash:    keyHash,
		KeyPrefix:  rawKey[:8],
		UserID:     userID,
		Scopes:     scopes,
		Namespaces: namespaces,
		Active:     true,
		CreatedAt:  now,
	}

	if ttl > 0 {
		exp := now.Add(ttl)
		key.ExpiresAt = &exp
	}

	m.apiKeys[key.ID] = key
	m.apiKeysByHash[keyHash] = key.ID

	m.logger.Info("API key created",
		slog.String("key_id", key.ID),
		slog.String("user_id", userID),
		slog.String("prefix", key.KeyPrefix))

	return key, rawKey, nil
}

// ValidateAPIKey validates an API key and returns the associated user.
func (m *Manager) ValidateAPIKey(rawKey string) (*User, *APIKey, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	keyHash := hashKey(rawKey)
	keyID, ok := m.apiKeysByHash[keyHash]
	if !ok {
		return nil, nil, fmt.Errorf("invalid API key")
	}

	key := m.apiKeys[keyID]
	if !key.Active {
		return nil, nil, fmt.Errorf("API key is disabled")
	}
	if key.ExpiresAt != nil && time.Now().After(*key.ExpiresAt) {
		return nil, nil, fmt.Errorf("API key has expired")
	}

	user, ok := m.users[key.UserID]
	if !ok || !user.Active {
		return nil, nil, fmt.Errorf("associated user not found or inactive")
	}

	now := time.Now().UTC()
	key.LastUsedAt = &now
	return user, key, nil
}

// RotateAPIKey rotates an API key, disabling the old one and creating a new one.
func (m *Manager) RotateAPIKey(keyID string) (*APIKey, string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	oldKey, ok := m.apiKeys[keyID]
	if !ok {
		return nil, "", fmt.Errorf("API key %q not found", keyID)
	}

	// Disable old key
	oldKey.Active = false
	delete(m.apiKeysByHash, oldKey.KeyHash)

	// Create new key with same scopes
	rawKey := generateAPIKey()
	keyHash := hashKey(rawKey)
	now := time.Now().UTC()

	newKey := &APIKey{
		ID:         uuid.New().String(),
		Name:       oldKey.Name,
		KeyHash:    keyHash,
		KeyPrefix:  rawKey[:8],
		UserID:     oldKey.UserID,
		Scopes:     oldKey.Scopes,
		Namespaces: oldKey.Namespaces,
		Active:     true,
		CreatedAt:  now,
		ExpiresAt:  oldKey.ExpiresAt,
	}

	m.apiKeys[newKey.ID] = newKey
	m.apiKeysByHash[keyHash] = newKey.ID

	m.logger.Info("API key rotated",
		slog.String("old_key_id", keyID),
		slog.String("new_key_id", newKey.ID))

	return newKey, rawKey, nil
}

// RevokeAPIKey disables an API key.
func (m *Manager) RevokeAPIKey(keyID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	key, ok := m.apiKeys[keyID]
	if !ok {
		return fmt.Errorf("API key %q not found", keyID)
	}
	key.Active = false
	delete(m.apiKeysByHash, key.KeyHash)
	return nil
}

// ListAPIKeys returns all API keys for a user (without exposing the key value).
func (m *Manager) ListAPIKeys(userID string) []*APIKey {
	m.mu.RLock()
	defer m.mu.RUnlock()
	var result []*APIKey
	for _, key := range m.apiKeys {
		if key.UserID == userID {
			result = append(result, key)
		}
	}
	return result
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

// CleanupExpiredSessions removes expired sessions.
func (m *Manager) CleanupExpiredSessions() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	now := time.Now()
	deleted := 0
	for id, session := range m.sessions {
		if now.After(session.ExpiresAt) {
			delete(m.sessions, id)
			deleted++
		}
	}
	return deleted
}

func generateToken() string {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		panic("crypto/rand.Read failed: " + err.Error())
	}
	return hex.EncodeToString(b)
}

func generateAPIKey() string {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		panic("crypto/rand.Read failed: " + err.Error())
	}
	return "fnd_" + hex.EncodeToString(b)
}

func hashKey(key string) string {
	h := sha256.Sum256([]byte(key))
	return hex.EncodeToString(h[:])
}

// AuthorizeAPIKey checks if an API key has permission for a specific action.
func AuthorizeAPIKey(key *APIKey, resource, action, namespace string) bool {
	if !key.Active {
		return false
	}
	if key.ExpiresAt != nil && time.Now().After(*key.ExpiresAt) {
		return false
	}

	// Check namespace restriction
	if len(key.Namespaces) > 0 {
		found := false
		for _, ns := range key.Namespaces {
			if ns == namespace || ns == "*" {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}

	// Check scopes
	for _, scope := range key.Scopes {
		if scope.Resource == resource || scope.Resource == "*" {
			for _, a := range scope.Actions {
				if a == action || a == "*" {
					return true
				}
			}
		}
	}

	return false
}

// suppress unused import warnings
var _ = strings.Contains
