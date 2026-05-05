package identity

import (
	"context"
	"log/slog"
	"testing"
	"time"
)

func TestAPIKey_CreateAndValidate(t *testing.T) {
	m := NewManager(slog.Default())
	user, _ := m.CreateUser(context.Background(), "alice@example.com", "Alice", AuthLocal)

	scopes := []APIScope{{Resource: "workflows", Actions: []string{"read", "create"}}}
	key, rawKey, err := m.CreateAPIKey(user.ID, "dev-key", scopes, nil, 0)
	if err != nil {
		t.Fatal(err)
	}

	if key.ID == "" {
		t.Error("expected non-empty key ID")
	}
	if rawKey == "" || len(rawKey) < 8 {
		t.Error("expected non-empty raw key with prefix")
	}
	if key.KeyPrefix != rawKey[:8] {
		t.Errorf("KeyPrefix = %q, want %q", key.KeyPrefix, rawKey[:8])
	}
	if key.UserID != user.ID {
		t.Errorf("UserID = %q, want %q", key.UserID, user.ID)
	}
	if !key.Active {
		t.Error("expected key to be active")
	}

	// Validate the key
	validatedUser, validatedKey, err := m.ValidateAPIKey(rawKey)
	if err != nil {
		t.Fatal(err)
	}
	if validatedUser.ID != user.ID {
		t.Errorf("validated user ID = %q, want %q", validatedUser.ID, user.ID)
	}
	if validatedKey.ID != key.ID {
		t.Errorf("validated key ID = %q, want %q", validatedKey.ID, key.ID)
	}
	if validatedKey.LastUsedAt == nil {
		t.Error("expected LastUsedAt to be set after validation")
	}
}

func TestAPIKey_CreateForNonexistentUser(t *testing.T) {
	m := NewManager(slog.Default())

	_, _, err := m.CreateAPIKey("nonexistent", "key", nil, nil, 0)
	if err == nil {
		t.Error("expected error for nonexistent user")
	}
}

func TestAPIKey_ValidateInvalidKey(t *testing.T) {
	m := NewManager(slog.Default())

	_, _, err := m.ValidateAPIKey("fnd_invalid_key")
	if err == nil {
		t.Error("expected error for invalid key")
	}
}

func TestAPIKey_ValidateDisabledKey(t *testing.T) {
	m := NewManager(slog.Default())
	user, _ := m.CreateUser(context.Background(), "bob@example.com", "Bob", AuthLocal)

	key, rawKey, _ := m.CreateAPIKey(user.ID, "disable-test", nil, nil, 0)
	_ = m.RevokeAPIKey(key.ID)

	_, _, err := m.ValidateAPIKey(rawKey)
	if err == nil {
		t.Error("expected error for disabled key")
	}
}

func TestAPIKey_ValidateExpiredKey(t *testing.T) {
	m := NewManager(slog.Default())
	user, _ := m.CreateUser(context.Background(), "carol@example.com", "Carol", AuthLocal)

	// Create key with very short TTL in the past
	_, rawKey, _ := m.CreateAPIKey(user.ID, "expired-test", nil, nil, 1*time.Nanosecond)
	time.Sleep(2 * time.Millisecond)

	_, _, err := m.ValidateAPIKey(rawKey)
	if err == nil {
		t.Error("expected error for expired key")
	}
}

func TestAPIKey_ValidateInactiveUser(t *testing.T) {
	m := NewManager(slog.Default())
	user, _ := m.CreateUser(context.Background(), "dan@example.com", "Dan", AuthLocal)
	_, rawKey, _ := m.CreateAPIKey(user.ID, "inactive-user-test", nil, nil, 0)

	// Deactivate user
	m.mu.Lock()
	m.users[user.ID].Active = false
	m.mu.Unlock()

	_, _, err := m.ValidateAPIKey(rawKey)
	if err == nil {
		t.Error("expected error for inactive user")
	}
}

func TestAPIKey_Revoke(t *testing.T) {
	m := NewManager(slog.Default())
	user, _ := m.CreateUser(context.Background(), "eve@example.com", "Eve", AuthLocal)

	key, _, _ := m.CreateAPIKey(user.ID, "revoke-test", nil, nil, 0)

	err := m.RevokeAPIKey(key.ID)
	if err != nil {
		t.Fatal(err)
	}

	m.mu.RLock()
	revokedKey := m.apiKeys[key.ID]
	m.mu.RUnlock()

	if revokedKey.Active {
		t.Error("expected key to be inactive after revocation")
	}
}

func TestAPIKey_RevokeNotFound(t *testing.T) {
	m := NewManager(slog.Default())

	err := m.RevokeAPIKey("nonexistent")
	if err == nil {
		t.Error("expected error for nonexistent key")
	}
}

func TestAPIKey_Rotate(t *testing.T) {
	m := NewManager(slog.Default())
	user, _ := m.CreateUser(context.Background(), "frank@example.com", "Frank", AuthLocal)

	scopes := []APIScope{{Resource: "executions", Actions: []string{"read"}}}
	oldKey, oldRawKey, _ := m.CreateAPIKey(user.ID, "rotate-test", scopes, []string{"ns-1"}, 0)

	newKey, newRawKey, err := m.RotateAPIKey(oldKey.ID)
	if err != nil {
		t.Fatal(err)
	}

	// Old key should be disabled
	_, _, err = m.ValidateAPIKey(oldRawKey)
	if err == nil {
		t.Error("expected old key to be invalid after rotation")
	}

	// New key should work
	validatedUser, _, err := m.ValidateAPIKey(newRawKey)
	if err != nil {
		t.Fatalf("new key should be valid: %v", err)
	}
	if validatedUser.ID != user.ID {
		t.Errorf("user ID = %q, want %q", validatedUser.ID, user.ID)
	}

	// New key should inherit scopes and namespaces
	if len(newKey.Scopes) != len(scopes) {
		t.Errorf("expected %d scopes, got %d", len(scopes), len(newKey.Scopes))
	}
	if len(newKey.Namespaces) != 1 || newKey.Namespaces[0] != "ns-1" {
		t.Errorf("expected namespaces [ns-1], got %v", newKey.Namespaces)
	}
}

func TestAPIKey_RotateNotFound(t *testing.T) {
	m := NewManager(slog.Default())

	_, _, err := m.RotateAPIKey("nonexistent")
	if err == nil {
		t.Error("expected error for nonexistent key")
	}
}

func TestAPIKey_ListKeys(t *testing.T) {
	m := NewManager(slog.Default())
	user1, _ := m.CreateUser(context.Background(), "user1@example.com", "User1", AuthLocal)
	user2, _ := m.CreateUser(context.Background(), "user2@example.com", "User2", AuthLocal)

	m.CreateAPIKey(user1.ID, "key-a", nil, nil, 0)
	m.CreateAPIKey(user1.ID, "key-b", nil, nil, 0)
	m.CreateAPIKey(user2.ID, "key-c", nil, nil, 0)

	keys1 := m.ListAPIKeys(user1.ID)
	if len(keys1) != 2 {
		t.Errorf("expected 2 keys for user1, got %d", len(keys1))
	}

	keys2 := m.ListAPIKeys(user2.ID)
	if len(keys2) != 1 {
		t.Errorf("expected 1 key for user2, got %d", len(keys2))
	}

	keysNone := m.ListAPIKeys("nonexistent")
	if len(keysNone) != 0 {
		t.Errorf("expected 0 keys for nonexistent user, got %d", len(keysNone))
	}
}

func TestAuthorizeAPIKey_ScopeMatching(t *testing.T) {
	tests := []struct {
		name      string
		scopes    []APIScope
		nsList    []string
		resource  string
		action    string
		namespace string
		want      bool
	}{
		{
			name:      "exact match",
			scopes:    []APIScope{{Resource: "workflows", Actions: []string{"read"}}},
			resource:  "workflows",
			action:    "read",
			namespace: "default",
			want:      true,
		},
		{
			name:      "action not allowed",
			scopes:    []APIScope{{Resource: "workflows", Actions: []string{"read"}}},
			resource:  "workflows",
			action:    "delete",
			namespace: "default",
			want:      false,
		},
		{
			name:      "resource not allowed",
			scopes:    []APIScope{{Resource: "workflows", Actions: []string{"read"}}},
			resource:  "executions",
			action:    "read",
			namespace: "default",
			want:      false,
		},
		{
			name:      "wildcard resource",
			scopes:    []APIScope{{Resource: "*", Actions: []string{"read"}}},
			resource:  "workflows",
			action:    "read",
			namespace: "default",
			want:      true,
		},
		{
			name:      "wildcard action",
			scopes:    []APIScope{{Resource: "workflows", Actions: []string{"*"}}},
			resource:  "workflows",
			action:    "delete",
			namespace: "default",
			want:      true,
		},
		{
			name:      "namespace restriction - allowed",
			scopes:    []APIScope{{Resource: "workflows", Actions: []string{"read"}}},
			nsList:    []string{"prod"},
			resource:  "workflows",
			action:    "read",
			namespace: "prod",
			want:      true,
		},
		{
			name:      "namespace restriction - denied",
			scopes:    []APIScope{{Resource: "workflows", Actions: []string{"read"}}},
			nsList:    []string{"prod"},
			resource:  "workflows",
			action:    "read",
			namespace: "staging",
			want:      false,
		},
		{
			name:      "namespace wildcard",
			scopes:    []APIScope{{Resource: "workflows", Actions: []string{"read"}}},
			nsList:    []string{"*"},
			resource:  "workflows",
			action:    "read",
			namespace: "any-ns",
			want:      true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			key := &APIKey{
				Active:     true,
				Scopes:     tt.scopes,
				Namespaces: tt.nsList,
			}
			got := AuthorizeAPIKey(key, tt.resource, tt.action, tt.namespace)
			if got != tt.want {
				t.Errorf("AuthorizeAPIKey() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestAuthorizeAPIKey_InactiveKey(t *testing.T) {
	key := &APIKey{
		Active: false,
		Scopes: []APIScope{{Resource: "*", Actions: []string{"*"}}},
	}
	if AuthorizeAPIKey(key, "workflows", "read", "default") {
		t.Error("inactive key should not authorize")
	}
}

func TestAuthorizeAPIKey_ExpiredKey(t *testing.T) {
	past := time.Now().Add(-1 * time.Hour)
	key := &APIKey{
		Active:    true,
		ExpiresAt: &past,
		Scopes:    []APIScope{{Resource: "*", Actions: []string{"*"}}},
	}
	if AuthorizeAPIKey(key, "workflows", "read", "default") {
		t.Error("expired key should not authorize")
	}
}

func TestAPIKey_CreateWithTTL(t *testing.T) {
	m := NewManager(slog.Default())
	user, _ := m.CreateUser(context.Background(), "ttl@example.com", "TTL", AuthLocal)

	key, _, err := m.CreateAPIKey(user.ID, "ttl-key", nil, nil, 24*time.Hour)
	if err != nil {
		t.Fatal(err)
	}

	if key.ExpiresAt == nil {
		t.Error("expected ExpiresAt to be set with TTL")
	}
	if time.Until(*key.ExpiresAt) < 23*time.Hour {
		t.Error("expected ExpiresAt to be ~24h from now")
	}
}

func TestAPIKey_CreateWithoutTTL(t *testing.T) {
	m := NewManager(slog.Default())
	user, _ := m.CreateUser(context.Background(), "nottl@example.com", "NoTTL", AuthLocal)

	key, _, err := m.CreateAPIKey(user.ID, "no-ttl-key", nil, nil, 0)
	if err != nil {
		t.Fatal(err)
	}

	if key.ExpiresAt != nil {
		t.Error("expected ExpiresAt to be nil without TTL")
	}
}
