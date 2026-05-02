package secrets

import (
	"context"
	"log/slog"
	"testing"
	"time"
)

func newTestVault(t *testing.T) *Vault {
	t.Helper()
	v, err := NewVault("test-master-key-1234", slog.Default())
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
