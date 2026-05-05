package cloud

import (
	"context"
	"log/slog"
	"testing"
	"time"
)

func TestAPIKeyManager_IssueKey(t *testing.T) {
	km := NewAPIKeyManager(slog.Default())
	ctx := context.Background()

	rawKey, entry, err := km.IssueKey(ctx, "tenant-1", "production", []string{"read", "write"}, nil)
	if err != nil {
		t.Fatal(err)
	}

	if rawKey == "" {
		t.Error("expected non-empty raw key")
	}
	if len(rawKey) < 12 {
		t.Error("raw key too short")
	}
	if entry.TenantID != "tenant-1" {
		t.Errorf("TenantID = %q, want tenant-1", entry.TenantID)
	}
	if entry.Name != "production" {
		t.Errorf("Name = %q, want production", entry.Name)
	}
	if !entry.Active {
		t.Error("expected key to be active")
	}
	if entry.Prefix != rawKey[:12] {
		t.Errorf("Prefix = %q, want %q", entry.Prefix, rawKey[:12])
	}
	if len(entry.Scopes) != 2 {
		t.Errorf("expected 2 scopes, got %d", len(entry.Scopes))
	}
}

func TestAPIKeyManager_IssueKey_Validation(t *testing.T) {
	km := NewAPIKeyManager(slog.Default())
	ctx := context.Background()

	tests := []struct {
		name     string
		tenantID string
		keyName  string
		wantErr  bool
	}{
		{name: "missing tenant", tenantID: "", keyName: "key", wantErr: true},
		{name: "missing name", tenantID: "t1", keyName: "", wantErr: true},
		{name: "valid", tenantID: "t1", keyName: "key", wantErr: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, _, err := km.IssueKey(ctx, tt.tenantID, tt.keyName, nil, nil)
			if (err != nil) != tt.wantErr {
				t.Errorf("error = %v, wantErr %v", err, tt.wantErr)
			}
		})
	}
}

func TestAPIKeyManager_ValidateKey(t *testing.T) {
	km := NewAPIKeyManager(slog.Default())
	ctx := context.Background()

	rawKey, _, err := km.IssueKey(ctx, "tenant-1", "test-key", []string{"read"}, nil)
	if err != nil {
		t.Fatal(err)
	}

	entry, err := km.ValidateKey(ctx, rawKey)
	if err != nil {
		t.Fatal(err)
	}
	if entry.TenantID != "tenant-1" {
		t.Errorf("TenantID = %q, want tenant-1", entry.TenantID)
	}
	if entry.LastUsed.IsZero() {
		t.Error("expected LastUsed to be set after validation")
	}
}

func TestAPIKeyManager_ValidateKey_Invalid(t *testing.T) {
	km := NewAPIKeyManager(slog.Default())
	ctx := context.Background()

	_, err := km.ValidateKey(ctx, "fnd_invalid_key_that_does_not_exist")
	if err == nil {
		t.Error("expected error for invalid key")
	}
}

func TestAPIKeyManager_ValidateKey_Revoked(t *testing.T) {
	km := NewAPIKeyManager(slog.Default())
	ctx := context.Background()

	rawKey, entry, _ := km.IssueKey(ctx, "tenant-1", "revoke-test", nil, nil)
	_ = km.RevokeKey(ctx, entry.ID)

	_, err := km.ValidateKey(ctx, rawKey)
	if err == nil {
		t.Error("expected error for revoked key")
	}
}

func TestAPIKeyManager_ValidateKey_Expired(t *testing.T) {
	km := NewAPIKeyManager(slog.Default())
	ctx := context.Background()

	past := time.Now().Add(-1 * time.Hour)
	rawKey, _, _ := km.IssueKey(ctx, "tenant-1", "expired-key", nil, &past)

	_, err := km.ValidateKey(ctx, rawKey)
	if err == nil {
		t.Error("expected error for expired key")
	}
}

func TestAPIKeyManager_RevokeKey_Active(t *testing.T) {
	km := NewAPIKeyManager(slog.Default())
	ctx := context.Background()

	_, entry, _ := km.IssueKey(ctx, "tenant-1", "to-revoke", nil, nil)

	err := km.RevokeKey(ctx, entry.ID)
	if err != nil {
		t.Fatal(err)
	}

	// Verify key is inactive
	km.mu.RLock()
	for _, e := range km.keys {
		if e.ID == entry.ID && e.Active {
			t.Error("expected key to be inactive after revocation")
		}
	}
	km.mu.RUnlock()
}

func TestAPIKeyManager_RevokeKey_NotFound(t *testing.T) {
	km := NewAPIKeyManager(slog.Default())
	ctx := context.Background()

	err := km.RevokeKey(ctx, "nonexistent-id")
	if err == nil {
		t.Error("expected error for nonexistent key")
	}
}

func TestAPIKeyManager_ListKeys(t *testing.T) {
	km := NewAPIKeyManager(slog.Default())
	ctx := context.Background()

	km.IssueKey(ctx, "tenant-1", "key-a", nil, nil)
	km.IssueKey(ctx, "tenant-1", "key-b", nil, nil)
	km.IssueKey(ctx, "tenant-2", "key-c", nil, nil)

	keys := km.ListKeys(ctx, "tenant-1")
	if len(keys) != 2 {
		t.Errorf("expected 2 keys for tenant-1, got %d", len(keys))
	}

	keys2 := km.ListKeys(ctx, "tenant-2")
	if len(keys2) != 1 {
		t.Errorf("expected 1 key for tenant-2, got %d", len(keys2))
	}

	// Verify sorted by CreatedAt descending
	if len(keys) == 2 && keys[0].CreatedAt.Before(keys[1].CreatedAt) {
		t.Error("expected keys sorted by CreatedAt descending")
	}
}

func TestAPIKeyManager_ListKeys_Empty(t *testing.T) {
	km := NewAPIKeyManager(slog.Default())
	ctx := context.Background()

	keys := km.ListKeys(ctx, "no-such-tenant")
	if len(keys) != 0 {
		t.Errorf("expected 0 keys, got %d", len(keys))
	}
}

func TestAPIKeyManager_KeyHashing(t *testing.T) {
	km := NewAPIKeyManager(slog.Default())
	ctx := context.Background()

	rawKey, entry, _ := km.IssueKey(ctx, "tenant-1", "hash-test", nil, nil)

	// Raw key should NOT be stored; only hash
	if entry.KeyHash == rawKey {
		t.Error("key hash should not equal raw key")
	}
	if entry.KeyHash == "" {
		t.Error("key hash should not be empty")
	}
}

func TestAPIKeyManager_IssueKeyWithExpiry(t *testing.T) {
	km := NewAPIKeyManager(slog.Default())
	ctx := context.Background()

	future := time.Now().Add(24 * time.Hour)
	rawKey, entry, err := km.IssueKey(ctx, "tenant-1", "expiring", nil, &future)
	if err != nil {
		t.Fatal(err)
	}

	if entry.ExpiresAt == nil {
		t.Error("expected ExpiresAt to be set")
	}

	// Key should still be valid
	_, err = km.ValidateKey(ctx, rawKey)
	if err != nil {
		t.Errorf("valid key should pass validation: %v", err)
	}
}
