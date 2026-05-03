package identity

import (
	"context"
	"log/slog"
	"sync"
	"testing"
	"time"
)

func newTestManager() *Manager {
	return NewManager(slog.Default())
}

func createTestUser(t *testing.T, m *Manager) *User {
	t.Helper()
	user, err := m.CreateUser(context.Background(), "test@example.com", "Test User", AuthLocal)
	if err != nil {
		t.Fatal(err)
	}
	return user
}

// --- CreateUser ---

func TestCreateUser(t *testing.T) {
	m := newTestManager()
	user, err := m.CreateUser(context.Background(), "alice@example.com", "Alice", AuthLocal)
	if err != nil {
		t.Fatal(err)
	}
	if user.Email != "alice@example.com" {
		t.Errorf("expected email alice@example.com, got %s", user.Email)
	}
	if !user.Active {
		t.Error("expected user to be active")
	}
	if user.ID == "" {
		t.Error("expected non-empty ID")
	}
}

func TestCreateUserDuplicateEmail(t *testing.T) {
	m := newTestManager()
	_, err := m.CreateUser(context.Background(), "alice@example.com", "Alice", AuthLocal)
	if err != nil {
		t.Fatal(err)
	}
	_, err = m.CreateUser(context.Background(), "alice@example.com", "Alice2", AuthOIDC)
	if err == nil {
		t.Error("expected error for duplicate email")
	}
}

// --- GetUser / GetUserByEmail ---

func TestGetUser(t *testing.T) {
	m := newTestManager()
	user := createTestUser(t, m)

	got, err := m.GetUser(user.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Email != user.Email {
		t.Errorf("expected %s, got %s", user.Email, got.Email)
	}
}

func TestGetUserNotFound(t *testing.T) {
	m := newTestManager()
	_, err := m.GetUser("nonexistent")
	if err == nil {
		t.Error("expected error for nonexistent user")
	}
}

func TestGetUserByEmail(t *testing.T) {
	m := newTestManager()
	user := createTestUser(t, m)
	got, err := m.GetUserByEmail(user.Email)
	if err != nil {
		t.Fatal(err)
	}
	if got.ID != user.ID {
		t.Errorf("expected ID %s, got %s", user.ID, got.ID)
	}
}

func TestGetUserByEmailNotFound(t *testing.T) {
	m := newTestManager()
	_, err := m.GetUserByEmail("noone@example.com")
	if err == nil {
		t.Error("expected error for nonexistent email")
	}
}

// --- AssignRole / RemoveRole ---

func TestAssignRole(t *testing.T) {
	m := newTestManager()
	user := createTestUser(t, m)

	if err := m.AssignRole(user.ID, RoleAdmin, "default"); err != nil {
		t.Fatal(err)
	}
	got, _ := m.GetUser(user.ID)
	if len(got.Roles) != 1 {
		t.Fatalf("expected 1 role, got %d", len(got.Roles))
	}
	if got.Roles[0].Role != RoleAdmin || got.Roles[0].Namespace != "default" {
		t.Errorf("unexpected role assignment: %+v", got.Roles[0])
	}
}

func TestAssignRoleDuplicate(t *testing.T) {
	m := newTestManager()
	user := createTestUser(t, m)
	_ = m.AssignRole(user.ID, RoleAdmin, "default")
	err := m.AssignRole(user.ID, RoleAdmin, "default")
	if err != nil {
		t.Error("duplicate assign should be a no-op, not error")
	}
	got, _ := m.GetUser(user.ID)
	if len(got.Roles) != 1 {
		t.Errorf("expected 1 role after duplicate assign, got %d", len(got.Roles))
	}
}

func TestAssignRoleUserNotFound(t *testing.T) {
	m := newTestManager()
	if err := m.AssignRole("nonexistent", RoleAdmin, "default"); err == nil {
		t.Error("expected error")
	}
}

func TestRemoveRole(t *testing.T) {
	m := newTestManager()
	user := createTestUser(t, m)
	_ = m.AssignRole(user.ID, RoleAdmin, "default")
	if err := m.RemoveRole(user.ID, RoleAdmin, "default"); err != nil {
		t.Fatal(err)
	}
	got, _ := m.GetUser(user.ID)
	if len(got.Roles) != 0 {
		t.Errorf("expected 0 roles, got %d", len(got.Roles))
	}
}

func TestRemoveRoleNotFound(t *testing.T) {
	m := newTestManager()
	user := createTestUser(t, m)
	if err := m.RemoveRole(user.ID, RoleAdmin, "default"); err == nil {
		t.Error("expected error removing non-assigned role")
	}
}

func TestRemoveRoleUserNotFound(t *testing.T) {
	m := newTestManager()
	if err := m.RemoveRole("nonexistent", RoleAdmin, "default"); err == nil {
		t.Error("expected error")
	}
}

// --- Authorize ---

func TestAuthorizeAdminFullAccess(t *testing.T) {
	m := newTestManager()
	user := createTestUser(t, m)
	_ = m.AssignRole(user.ID, RoleAdmin, "default")

	tests := []struct {
		resource, action string
		want             bool
	}{
		{"workflows", "create", true},
		{"workflows", "read", true},
		{"workflows", "delete", true},
		{"executions", "execute", true},
		{"users", "manage", true},
		{"api_keys", "manage", true},
	}
	for _, tt := range tests {
		got := m.Authorize(user.ID, tt.resource, tt.action, "default")
		if got != tt.want {
			t.Errorf("Authorize(%s, %s) = %v, want %v", tt.resource, tt.action, got, tt.want)
		}
	}
}

func TestAuthorizeViewerLimitedAccess(t *testing.T) {
	m := newTestManager()
	user := createTestUser(t, m)
	_ = m.AssignRole(user.ID, RoleViewer, "default")

	if !m.Authorize(user.ID, "workflows", "read", "default") {
		t.Error("viewer should read workflows")
	}
	if m.Authorize(user.ID, "workflows", "create", "default") {
		t.Error("viewer should not create workflows")
	}
	if m.Authorize(user.ID, "users", "manage", "default") {
		t.Error("viewer should not manage users")
	}
}

func TestAuthorizeNamespaceWildcard(t *testing.T) {
	m := newTestManager()
	user := createTestUser(t, m)
	_ = m.AssignRole(user.ID, RoleAdmin, "*")

	if !m.Authorize(user.ID, "workflows", "create", "production") {
		t.Error("wildcard namespace should authorize any namespace")
	}
	if !m.Authorize(user.ID, "workflows", "create", "staging") {
		t.Error("wildcard namespace should authorize any namespace")
	}
}

func TestAuthorizeNamespaceMismatch(t *testing.T) {
	m := newTestManager()
	user := createTestUser(t, m)
	_ = m.AssignRole(user.ID, RoleAdmin, "staging")

	if m.Authorize(user.ID, "workflows", "create", "production") {
		t.Error("should not authorize wrong namespace")
	}
}

func TestAuthorizeUserNotFound(t *testing.T) {
	m := newTestManager()
	if m.Authorize("nonexistent", "workflows", "read", "default") {
		t.Error("nonexistent user should not be authorized")
	}
}

func TestAuthorizeInactiveUser(t *testing.T) {
	m := newTestManager()
	user := createTestUser(t, m)
	_ = m.AssignRole(user.ID, RoleAdmin, "*")
	user.Active = false

	if m.Authorize(user.ID, "workflows", "read", "default") {
		t.Error("inactive user should not be authorized")
	}
}

func TestAuthorizeNoRoles(t *testing.T) {
	m := newTestManager()
	user := createTestUser(t, m)
	if m.Authorize(user.ID, "workflows", "read", "default") {
		t.Error("user with no roles should not be authorized")
	}
}

func TestAuthorizeManagePermissionCoversActions(t *testing.T) {
	m := newTestManager()
	user := createTestUser(t, m)
	_ = m.AssignRole(user.ID, RoleAdmin, "default")

	// "manage" action on api_keys should cover "manage" directly
	if !m.Authorize(user.ID, "api_keys", "manage", "default") {
		t.Error("admin should manage api_keys")
	}
}

// --- Sessions ---

func TestCreateSession(t *testing.T) {
	m := newTestManager()
	user := createTestUser(t, m)

	session, err := m.CreateSession(user.ID, "127.0.0.1", "test-agent")
	if err != nil {
		t.Fatal(err)
	}
	if session.Token == "" {
		t.Error("expected non-empty token")
	}
	if session.UserID != user.ID {
		t.Errorf("expected user ID %s, got %s", user.ID, session.UserID)
	}
	if session.IPAddress != "127.0.0.1" {
		t.Errorf("expected IP 127.0.0.1, got %s", session.IPAddress)
	}
}

func TestCreateSessionUserNotFound(t *testing.T) {
	m := newTestManager()
	_, err := m.CreateSession("nonexistent", "127.0.0.1", "test")
	if err == nil {
		t.Error("expected error for nonexistent user")
	}
}

func TestValidateSession(t *testing.T) {
	m := newTestManager()
	user := createTestUser(t, m)
	session, _ := m.CreateSession(user.ID, "127.0.0.1", "test")

	got, err := m.ValidateSession(session.Token)
	if err != nil {
		t.Fatal(err)
	}
	if got.ID != user.ID {
		t.Errorf("expected user ID %s, got %s", user.ID, got.ID)
	}
}

func TestValidateSessionExpired(t *testing.T) {
	m := newTestManager()
	m.sessionTTL = -1 * time.Second // expire immediately
	user := createTestUser(t, m)
	session, _ := m.CreateSession(user.ID, "127.0.0.1", "test")

	_, err := m.ValidateSession(session.Token)
	if err == nil {
		t.Error("expected error for expired session")
	}
}

func TestValidateSessionInvalidToken(t *testing.T) {
	m := newTestManager()
	_, err := m.ValidateSession("invalid-token")
	if err == nil {
		t.Error("expected error for invalid token")
	}
}

func TestValidateSessionInactiveUser(t *testing.T) {
	m := newTestManager()
	user := createTestUser(t, m)
	session, _ := m.CreateSession(user.ID, "127.0.0.1", "test")
	user.Active = false

	_, err := m.ValidateSession(session.Token)
	if err == nil {
		t.Error("expected error for inactive user")
	}
}

func TestRevokeSession(t *testing.T) {
	m := newTestManager()
	user := createTestUser(t, m)
	session, _ := m.CreateSession(user.ID, "127.0.0.1", "test")

	m.RevokeSession(session.ID)

	_, err := m.ValidateSession(session.Token)
	if err == nil {
		t.Error("expected error after revoking session")
	}
}

func TestCleanupExpiredSessions(t *testing.T) {
	m := newTestManager()
	m.sessionTTL = -1 * time.Second
	user := createTestUser(t, m)
	m.CreateSession(user.ID, "127.0.0.1", "test1")
	m.CreateSession(user.ID, "127.0.0.1", "test2")

	deleted := m.CleanupExpiredSessions()
	if deleted != 2 {
		t.Errorf("expected 2 deleted, got %d", deleted)
	}
}

func TestCleanupNoExpiredSessions(t *testing.T) {
	m := newTestManager()
	user := createTestUser(t, m)
	m.CreateSession(user.ID, "127.0.0.1", "test1")

	deleted := m.CleanupExpiredSessions()
	if deleted != 0 {
		t.Errorf("expected 0 deleted, got %d", deleted)
	}
}

// --- API Keys ---

func TestCreateAPIKey(t *testing.T) {
	m := newTestManager()
	user := createTestUser(t, m)
	scopes := []APIScope{{Resource: "workflows", Actions: []string{"read", "create"}}}

	key, rawKey, err := m.CreateAPIKey(user.ID, "test-key", scopes, []string{"default"}, 24*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if key.Name != "test-key" {
		t.Errorf("expected name test-key, got %s", key.Name)
	}
	if rawKey == "" {
		t.Error("expected non-empty raw key")
	}
	if key.KeyPrefix != rawKey[:8] {
		t.Errorf("key prefix mismatch: %s vs %s", key.KeyPrefix, rawKey[:8])
	}
	if !key.Active {
		t.Error("expected key to be active")
	}
	if key.ExpiresAt == nil {
		t.Error("expected expiration to be set")
	}
}

func TestCreateAPIKeyNoTTL(t *testing.T) {
	m := newTestManager()
	user := createTestUser(t, m)
	key, _, err := m.CreateAPIKey(user.ID, "no-ttl", nil, nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	if key.ExpiresAt != nil {
		t.Error("expected no expiration when ttl=0")
	}
}

func TestCreateAPIKeyUserNotFound(t *testing.T) {
	m := newTestManager()
	_, _, err := m.CreateAPIKey("nonexistent", "key", nil, nil, 0)
	if err == nil {
		t.Error("expected error for nonexistent user")
	}
}

func TestValidateAPIKey(t *testing.T) {
	m := newTestManager()
	user := createTestUser(t, m)
	scopes := []APIScope{{Resource: "workflows", Actions: []string{"read"}}}
	_, rawKey, _ := m.CreateAPIKey(user.ID, "test-key", scopes, nil, 24*time.Hour)

	gotUser, gotKey, err := m.ValidateAPIKey(rawKey)
	if err != nil {
		t.Fatal(err)
	}
	if gotUser.ID != user.ID {
		t.Errorf("expected user ID %s, got %s", user.ID, gotUser.ID)
	}
	if gotKey.Name != "test-key" {
		t.Errorf("expected key name test-key, got %s", gotKey.Name)
	}
}

func TestValidateAPIKeyInvalid(t *testing.T) {
	m := newTestManager()
	_, _, err := m.ValidateAPIKey("fnd_invalid_key_value")
	if err == nil {
		t.Error("expected error for invalid API key")
	}
}

func TestValidateAPIKeyExpired(t *testing.T) {
	m := newTestManager()
	user := createTestUser(t, m)
	// Create key with very short TTL then wait for expiry
	_, rawKey, _ := m.CreateAPIKey(user.ID, "test-key", nil, nil, 1*time.Millisecond)
	time.Sleep(10 * time.Millisecond)

	_, _, err := m.ValidateAPIKey(rawKey)
	if err == nil {
		t.Error("expected error for expired API key")
	}
}

func TestValidateAPIKeyRevoked(t *testing.T) {
	m := newTestManager()
	user := createTestUser(t, m)
	key, rawKey, _ := m.CreateAPIKey(user.ID, "test-key", nil, nil, 24*time.Hour)
	_ = m.RevokeAPIKey(key.ID)

	_, _, err := m.ValidateAPIKey(rawKey)
	if err == nil {
		t.Error("expected error for revoked API key")
	}
}

func TestValidateAPIKeyInactiveUser(t *testing.T) {
	m := newTestManager()
	user := createTestUser(t, m)
	_, rawKey, _ := m.CreateAPIKey(user.ID, "key", nil, nil, 24*time.Hour)
	user.Active = false

	_, _, err := m.ValidateAPIKey(rawKey)
	if err == nil {
		t.Error("expected error for inactive user")
	}
}

func TestRevokeAPIKey(t *testing.T) {
	m := newTestManager()
	user := createTestUser(t, m)
	key, _, _ := m.CreateAPIKey(user.ID, "key", nil, nil, 0)
	if err := m.RevokeAPIKey(key.ID); err != nil {
		t.Fatal(err)
	}
	if key.Active {
		t.Error("expected key to be inactive after revoke")
	}
}

func TestRevokeAPIKeyNotFound(t *testing.T) {
	m := newTestManager()
	if err := m.RevokeAPIKey("nonexistent"); err == nil {
		t.Error("expected error for nonexistent key")
	}
}

func TestRotateAPIKey(t *testing.T) {
	m := newTestManager()
	user := createTestUser(t, m)
	oldKey, oldRaw, _ := m.CreateAPIKey(user.ID, "key", []APIScope{{Resource: "workflows", Actions: []string{"read"}}}, []string{"ns1"}, 0)

	newKey, newRaw, err := m.RotateAPIKey(oldKey.ID)
	if err != nil {
		t.Fatal(err)
	}
	if newKey.ID == oldKey.ID {
		t.Error("rotated key should have new ID")
	}
	if newRaw == oldRaw {
		t.Error("rotated key should have new raw key")
	}
	if !newKey.Active {
		t.Error("new key should be active")
	}
	if oldKey.Active {
		t.Error("old key should be inactive")
	}
	if len(newKey.Scopes) != 1 || newKey.Scopes[0].Resource != "workflows" {
		t.Error("rotated key should preserve scopes")
	}
}

func TestRotateAPIKeyNotFound(t *testing.T) {
	m := newTestManager()
	_, _, err := m.RotateAPIKey("nonexistent")
	if err == nil {
		t.Error("expected error for nonexistent key")
	}
}

func TestListAPIKeys(t *testing.T) {
	m := newTestManager()
	user := createTestUser(t, m)
	m.CreateAPIKey(user.ID, "key1", nil, nil, 0)
	m.CreateAPIKey(user.ID, "key2", nil, nil, 0)

	keys := m.ListAPIKeys(user.ID)
	if len(keys) != 2 {
		t.Errorf("expected 2 keys, got %d", len(keys))
	}
}

func TestListAPIKeysEmpty(t *testing.T) {
	m := newTestManager()
	user := createTestUser(t, m)
	keys := m.ListAPIKeys(user.ID)
	if len(keys) != 0 {
		t.Errorf("expected 0 keys, got %d", len(keys))
	}
}

// --- AuthorizeAPIKey (package-level function) ---

func TestAuthorizeAPIKeyValid(t *testing.T) {
	key := &APIKey{
		Active:     true,
		Scopes:     []APIScope{{Resource: "workflows", Actions: []string{"read", "create"}}},
		Namespaces: []string{"default"},
	}
	if !AuthorizeAPIKey(key, "workflows", "read", "default") {
		t.Error("expected authorization")
	}
}

func TestAuthorizeAPIKeyInactive(t *testing.T) {
	key := &APIKey{
		Active: false,
		Scopes: []APIScope{{Resource: "workflows", Actions: []string{"read"}}},
	}
	if AuthorizeAPIKey(key, "workflows", "read", "default") {
		t.Error("inactive key should not authorize")
	}
}

func TestAuthorizeAPIKeyExpired(t *testing.T) {
	expired := time.Now().Add(-1 * time.Hour)
	key := &APIKey{
		Active:    true,
		ExpiresAt: &expired,
		Scopes:    []APIScope{{Resource: "workflows", Actions: []string{"read"}}},
	}
	if AuthorizeAPIKey(key, "workflows", "read", "default") {
		t.Error("expired key should not authorize")
	}
}

func TestAuthorizeAPIKeyNamespaceRestriction(t *testing.T) {
	key := &APIKey{
		Active:     true,
		Scopes:     []APIScope{{Resource: "workflows", Actions: []string{"read"}}},
		Namespaces: []string{"staging"},
	}
	if AuthorizeAPIKey(key, "workflows", "read", "production") {
		t.Error("should not authorize wrong namespace")
	}
	if !AuthorizeAPIKey(key, "workflows", "read", "staging") {
		t.Error("should authorize correct namespace")
	}
}

func TestAuthorizeAPIKeyNamespaceWildcard(t *testing.T) {
	key := &APIKey{
		Active:     true,
		Scopes:     []APIScope{{Resource: "workflows", Actions: []string{"read"}}},
		Namespaces: []string{"*"},
	}
	if !AuthorizeAPIKey(key, "workflows", "read", "any-ns") {
		t.Error("wildcard namespace should authorize any namespace")
	}
}

func TestAuthorizeAPIKeyAllNamespacesWhenEmpty(t *testing.T) {
	key := &APIKey{
		Active: true,
		Scopes: []APIScope{{Resource: "workflows", Actions: []string{"read"}}},
	}
	if !AuthorizeAPIKey(key, "workflows", "read", "any-ns") {
		t.Error("empty namespaces should allow all")
	}
}

func TestAuthorizeAPIKeyWildcardResource(t *testing.T) {
	key := &APIKey{
		Active: true,
		Scopes: []APIScope{{Resource: "*", Actions: []string{"read"}}},
	}
	if !AuthorizeAPIKey(key, "workflows", "read", "default") {
		t.Error("wildcard resource should match any resource")
	}
}

func TestAuthorizeAPIKeyWildcardAction(t *testing.T) {
	key := &APIKey{
		Active: true,
		Scopes: []APIScope{{Resource: "workflows", Actions: []string{"*"}}},
	}
	if !AuthorizeAPIKey(key, "workflows", "delete", "default") {
		t.Error("wildcard action should match any action")
	}
}

func TestAuthorizeAPIKeyWrongResource(t *testing.T) {
	key := &APIKey{
		Active: true,
		Scopes: []APIScope{{Resource: "workflows", Actions: []string{"read"}}},
	}
	if AuthorizeAPIKey(key, "executions", "read", "default") {
		t.Error("should not authorize wrong resource")
	}
}

func TestAuthorizeAPIKeyWrongAction(t *testing.T) {
	key := &APIKey{
		Active: true,
		Scopes: []APIScope{{Resource: "workflows", Actions: []string{"read"}}},
	}
	if AuthorizeAPIKey(key, "workflows", "delete", "default") {
		t.Error("should not authorize wrong action")
	}
}

// --- Teams ---

func TestCreateTeam(t *testing.T) {
	m := newTestManager()
	team, err := m.CreateTeam("eng", "Engineering", []string{"default", "staging"})
	if err != nil {
		t.Fatal(err)
	}
	if team.Name != "eng" {
		t.Errorf("expected name eng, got %s", team.Name)
	}
	if len(team.Namespaces) != 2 {
		t.Errorf("expected 2 namespaces, got %d", len(team.Namespaces))
	}
}

func TestAddTeamMember(t *testing.T) {
	m := newTestManager()
	user := createTestUser(t, m)
	team, _ := m.CreateTeam("eng", "Engineering", []string{"default"})

	if err := m.AddTeamMember(team.ID, user.ID, RoleEditor); err != nil {
		t.Fatal(err)
	}
	if len(team.Members) != 1 {
		t.Fatalf("expected 1 member, got %d", len(team.Members))
	}
	if team.Members[0].UserID != user.ID {
		t.Errorf("expected user ID %s, got %s", user.ID, team.Members[0].UserID)
	}
	// Should auto-assign namespace role
	got, _ := m.GetUser(user.ID)
	found := false
	for _, ra := range got.Roles {
		if ra.Namespace == "default" && ra.Role == RoleEditor {
			found = true
		}
	}
	if !found {
		t.Error("expected auto-assigned namespace role")
	}
}

func TestAddTeamMemberDuplicate(t *testing.T) {
	m := newTestManager()
	user := createTestUser(t, m)
	team, _ := m.CreateTeam("eng", "", nil)
	_ = m.AddTeamMember(team.ID, user.ID, RoleEditor)
	if err := m.AddTeamMember(team.ID, user.ID, RoleEditor); err == nil {
		t.Error("expected error for duplicate member")
	}
}

func TestAddTeamMemberTeamNotFound(t *testing.T) {
	m := newTestManager()
	user := createTestUser(t, m)
	if err := m.AddTeamMember("nonexistent", user.ID, RoleEditor); err == nil {
		t.Error("expected error for nonexistent team")
	}
}

func TestAddTeamMemberUserNotFound(t *testing.T) {
	m := newTestManager()
	team, _ := m.CreateTeam("eng", "", nil)
	if err := m.AddTeamMember(team.ID, "nonexistent", RoleEditor); err == nil {
		t.Error("expected error for nonexistent user")
	}
}

func TestRemoveTeamMember(t *testing.T) {
	m := newTestManager()
	user := createTestUser(t, m)
	team, _ := m.CreateTeam("eng", "", nil)
	_ = m.AddTeamMember(team.ID, user.ID, RoleEditor)

	if err := m.RemoveTeamMember(team.ID, user.ID); err != nil {
		t.Fatal(err)
	}
	if len(team.Members) != 0 {
		t.Errorf("expected 0 members, got %d", len(team.Members))
	}
}

func TestRemoveTeamMemberNotMember(t *testing.T) {
	m := newTestManager()
	user := createTestUser(t, m)
	team, _ := m.CreateTeam("eng", "", nil)
	if err := m.RemoveTeamMember(team.ID, user.ID); err == nil {
		t.Error("expected error removing non-member")
	}
}

func TestRemoveTeamMemberTeamNotFound(t *testing.T) {
	m := newTestManager()
	if err := m.RemoveTeamMember("nonexistent", "user"); err == nil {
		t.Error("expected error for nonexistent team")
	}
}

func TestGetTeam(t *testing.T) {
	m := newTestManager()
	team, _ := m.CreateTeam("eng", "Engineering", nil)
	got, err := m.GetTeam(team.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Name != "eng" {
		t.Errorf("expected eng, got %s", got.Name)
	}
}

func TestGetTeamNotFound(t *testing.T) {
	m := newTestManager()
	_, err := m.GetTeam("nonexistent")
	if err == nil {
		t.Error("expected error")
	}
}

func TestListTeams(t *testing.T) {
	m := newTestManager()
	m.CreateTeam("team1", "", nil)
	m.CreateTeam("team2", "", nil)
	teams := m.ListTeams()
	if len(teams) != 2 {
		t.Errorf("expected 2 teams, got %d", len(teams))
	}
}

// --- Config ---

func TestConfigureOIDC(t *testing.T) {
	m := newTestManager()
	m.ConfigureOIDC(OIDCConfig{
		Issuer:   "https://auth.example.com",
		ClientID: "client-id",
	})
	if m.oidcConfig == nil {
		t.Fatal("expected OIDC config to be set")
	}
	if m.oidcConfig.UsernameClaim != "email" {
		t.Errorf("expected default username claim 'email', got %s", m.oidcConfig.UsernameClaim)
	}
	if m.oidcConfig.GroupsClaim != "groups" {
		t.Errorf("expected default groups claim 'groups', got %s", m.oidcConfig.GroupsClaim)
	}
	if len(m.oidcConfig.Scopes) != 3 {
		t.Errorf("expected 3 default scopes, got %d", len(m.oidcConfig.Scopes))
	}
}

func TestConfigureSAML(t *testing.T) {
	m := newTestManager()
	m.ConfigureSAML(SAMLConfig{
		EntityID: "entity-123",
		SSOURL:   "https://sso.example.com",
	})
	if m.samlConfig == nil {
		t.Fatal("expected SAML config to be set")
	}
	if m.samlConfig.EntityID != "entity-123" {
		t.Errorf("expected entity-123, got %s", m.samlConfig.EntityID)
	}
}

// --- Concurrent Access ---

func TestConcurrentSessionValidation(t *testing.T) {
	m := newTestManager()
	user := createTestUser(t, m)
	session, _ := m.CreateSession(user.ID, "127.0.0.1", "test")

	var wg sync.WaitGroup
	for i := 0; i < 50; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, _ = m.ValidateSession(session.Token)
		}()
	}
	wg.Wait()
}

func TestConcurrentAPIKeyValidation(t *testing.T) {
	m := newTestManager()
	user := createTestUser(t, m)
	_, rawKey, _ := m.CreateAPIKey(user.ID, "key", nil, nil, 24*time.Hour)

	var wg sync.WaitGroup
	for i := 0; i < 50; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, _, _ = m.ValidateAPIKey(rawKey)
		}()
	}
	wg.Wait()
}

// --- Executor Role ---

func TestAuthorizeExecutorRole(t *testing.T) {
	m := newTestManager()
	user := createTestUser(t, m)
	_ = m.AssignRole(user.ID, RoleExecutor, "default")

	if !m.Authorize(user.ID, "executions", "execute", "default") {
		t.Error("executor should execute")
	}
	if !m.Authorize(user.ID, "workflows", "read", "default") {
		t.Error("executor should read workflows")
	}
	if m.Authorize(user.ID, "workflows", "create", "default") {
		t.Error("executor should not create workflows")
	}
	if m.Authorize(user.ID, "workflows", "delete", "default") {
		t.Error("executor should not delete workflows")
	}
}
