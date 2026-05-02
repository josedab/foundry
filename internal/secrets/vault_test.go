package secrets

import (
	"context"
	"log/slog"
	"strings"
	"testing"
	"time"
)

func newTestVault(t *testing.T) *Vault {
	t.Helper()
	v, err := NewVault("test-master-key-1234-long-enough!!", slog.Default())
	if err != nil {
		t.Fatalf("creating vault: %v", err)
	}
	return v
}

func TestSetAndGetSecret(t *testing.T) {
	v := newTestVault(t)
	ctx := context.Background()

	meta, err := v.SetSecret(ctx, "prod", "api-key", "sk-12345", "OpenAI key", time.Time{})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if meta.Name != "api-key" || meta.Namespace != "prod" || meta.Version != 1 {
		t.Fatalf("unexpected metadata: %+v", meta)
	}

	val, err := v.GetSecret(ctx, "prod", "api-key")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if val != "sk-12345" {
		t.Fatalf("expected sk-12345, got %s", val)
	}
}

func TestSecretVersioning(t *testing.T) {
	v := newTestVault(t)
	ctx := context.Background()

	v.SetSecret(ctx, "ns", "token", "v1-value", "", time.Time{})
	meta, _ := v.SetSecret(ctx, "ns", "token", "v2-value", "", time.Time{})

	if meta.Version != 2 {
		t.Fatalf("expected version 2, got %d", meta.Version)
	}

	val, _ := v.GetSecret(ctx, "ns", "token")
	if val != "v2-value" {
		t.Fatalf("expected v2-value, got %s", val)
	}
}

func TestSecretExpiration(t *testing.T) {
	v := newTestVault(t)
	ctx := context.Background()

	expired := time.Now().Add(-1 * time.Hour)
	v.SetSecret(ctx, "ns", "expired-key", "value", "", expired)

	_, err := v.GetSecret(ctx, "ns", "expired-key")
	if err == nil {
		t.Fatal("expected error for expired secret")
	}
}

func TestSecretNamespaceIsolation(t *testing.T) {
	v := newTestVault(t)
	ctx := context.Background()

	v.SetSecret(ctx, "team-a", "key", "value-a", "", time.Time{})
	v.SetSecret(ctx, "team-b", "key", "value-b", "", time.Time{})

	valA, _ := v.GetSecret(ctx, "team-a", "key")
	valB, _ := v.GetSecret(ctx, "team-b", "key")

	if valA != "value-a" || valB != "value-b" {
		t.Fatalf("namespace isolation failed: a=%s, b=%s", valA, valB)
	}
}

func TestDeleteSecret(t *testing.T) {
	v := newTestVault(t)
	ctx := context.Background()

	v.SetSecret(ctx, "ns", "deleteme", "val", "", time.Time{})
	if err := v.DeleteSecret(ctx, "ns", "deleteme"); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if _, err := v.GetSecret(ctx, "ns", "deleteme"); err == nil {
		t.Fatal("expected error after delete")
	}
}

func TestListSecrets(t *testing.T) {
	v := newTestVault(t)
	ctx := context.Background()

	v.SetSecret(ctx, "ns", "a", "v1", "", time.Time{})
	v.SetSecret(ctx, "ns", "b", "v2", "", time.Time{})
	v.SetSecret(ctx, "other", "c", "v3", "", time.Time{})

	list := v.ListSecrets(ctx, "ns")
	if len(list) != 2 {
		t.Fatalf("expected 2, got %d", len(list))
	}
}

func TestVaultValidation(t *testing.T) {
	if _, err := NewVault("short", slog.Default()); err == nil {
		t.Fatal("expected error for short master key")
	}

	v := newTestVault(t)
	ctx := context.Background()

	if _, err := v.SetSecret(ctx, "", "name", "val", "", time.Time{}); err == nil {
		t.Fatal("expected error for empty namespace")
	}
	if _, err := v.SetSecret(ctx, "ns", "", "val", "", time.Time{}); err == nil {
		t.Fatal("expected error for empty name")
	}
	if _, err := v.SetSecret(ctx, "ns", "name", "", "", time.Time{}); err == nil {
		t.Fatal("expected error for empty value")
	}
}

func TestAuditLog(t *testing.T) {
	v := newTestVault(t)
	ctx := context.Background()

	v.SetSecret(ctx, "ns", "key", "val", "", time.Time{})
	v.GetSecret(ctx, "ns", "key")

	log := v.AuditLog()
	if len(log) < 2 {
		t.Fatalf("expected at least 2 audit entries, got %d", len(log))
	}
	if log[0].Action != "set" || log[1].Action != "get" {
		t.Fatalf("unexpected audit actions: %s, %s", log[0].Action, log[1].Action)
	}
}

func TestGetSecretBase64_Success(t *testing.T) {
	v := newTestVault(t)
	ctx := context.Background()

	v.SetSecret(ctx, "ns", "key", "hello-world", "", time.Time{})

	b64, err := v.GetSecretBase64(ctx, "ns", "key")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	expected := "aGVsbG8td29ybGQ=" // base64("hello-world")
	if b64 != expected {
		t.Errorf("expected %s, got %s", expected, b64)
	}
}

func TestGetSecretBase64_NotFound(t *testing.T) {
	v := newTestVault(t)
	ctx := context.Background()

	_, err := v.GetSecretBase64(ctx, "ns", "nonexistent")
	if err == nil {
		t.Fatal("expected error for nonexistent secret")
	}
}

func TestGetSecret_ExpiredTTL(t *testing.T) {
	v := newTestVault(t)
	ctx := context.Background()

	// Set with short TTL
	expires := time.Now().Add(-1 * time.Millisecond)
	v.SetSecret(ctx, "ns", "ttl-key", "secret-val", "", expires)

	_, err := v.GetSecret(ctx, "ns", "ttl-key")
	if err == nil {
		t.Fatal("expected error for expired secret")
	}
	if !strings.Contains(err.Error(), "expired") {
		t.Errorf("expected expired error, got: %v", err)
	}
}

func TestRotateSecret_PreservesMetadata(t *testing.T) {
	v := newTestVault(t)
	ctx := context.Background()

	meta1, _ := v.SetSecret(ctx, "ns", "rotate-key", "original", "API key", time.Time{})
	originalID := meta1.ID

	meta2, err := v.RotateSecret(ctx, "ns", "rotate-key", "rotated-value")
	if err != nil {
		t.Fatalf("rotate: %v", err)
	}

	// Same secret ID, version incremented
	if meta2.ID != originalID {
		t.Errorf("expected same ID after rotation, got %s", meta2.ID)
	}
	if meta2.Version != 2 {
		t.Errorf("expected version 2, got %d", meta2.Version)
	}

	val, _ := v.GetSecret(ctx, "ns", "rotate-key")
	if val != "rotated-value" {
		t.Errorf("expected rotated-value, got %s", val)
	}
}

func TestListSecrets_MixedExpiredValid(t *testing.T) {
	v := newTestVault(t)
	ctx := context.Background()

	v.SetSecret(ctx, "ns", "valid", "val1", "", time.Time{})
	v.SetSecret(ctx, "ns", "expired", "val2", "", time.Now().Add(-time.Hour))
	v.SetSecret(ctx, "ns", "also-valid", "val3", "", time.Now().Add(time.Hour))

	list := v.ListSecrets(ctx, "ns")
	if len(list) != 3 {
		t.Errorf("expected 3 secrets in list (including expired), got %d", len(list))
	}

	// But getting the expired one should fail
	_, err := v.GetSecret(ctx, "ns", "expired")
	if err == nil {
		t.Error("expected error getting expired secret")
	}
}

func TestGetSecret_NotFound(t *testing.T) {
	v := newTestVault(t)
	_, err := v.GetSecret(context.Background(), "ns", "nonexistent")
	if err == nil {
		t.Fatal("expected error for nonexistent secret")
	}
}

func TestDeleteSecret_NotFound(t *testing.T) {
	v := newTestVault(t)
	err := v.DeleteSecret(context.Background(), "ns", "nonexistent")
	if err == nil {
		t.Fatal("expected error for nonexistent secret")
	}
}

func TestGetSecret_ValidExpiration(t *testing.T) {
	v := newTestVault(t)
	ctx := context.Background()

	// Set with future expiration — should succeed
	expires := time.Now().Add(time.Hour)
	v.SetSecret(ctx, "ns", "future-key", "val", "", expires)

	val, err := v.GetSecret(ctx, "ns", "future-key")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if val != "val" {
		t.Errorf("expected val, got %s", val)
	}
}
