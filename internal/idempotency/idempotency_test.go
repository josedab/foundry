package idempotency

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestGuard_ExactlyOnce(t *testing.T) {
	store := NewInMemoryStore()
	guard := NewGuard(store, time.Hour, nil)

	callCount := 0
	fn := func(ctx context.Context) ([]byte, float64, error) {
		callCount++
		return []byte(`{"result": "ok"}`), 0.05, nil
	}

	// First execution
	result, cost, err := guard.Execute(context.Background(), "exec-1", "step-1", 1, nil, fn)
	if err != nil {
		t.Fatalf("first execution failed: %v", err)
	}
	if callCount != 1 {
		t.Fatalf("expected 1 call, got %d", callCount)
	}
	if cost != 0.05 {
		t.Fatalf("expected cost 0.05, got %f", cost)
	}

	// Second execution with same key — should return cached result
	result2, cost2, err := guard.Execute(context.Background(), "exec-1", "step-1", 1, nil, fn)
	if err != nil {
		t.Fatalf("second execution failed: %v", err)
	}
	if callCount != 1 {
		t.Fatalf("expected 1 call (cached), got %d", callCount)
	}
	if string(result) != string(result2) {
		t.Fatalf("results differ: %s vs %s", result, result2)
	}
	if cost2 != 0.05 {
		t.Fatalf("expected cached cost 0.05, got %f", cost2)
	}
}

func TestGuard_RetryOnFailure(t *testing.T) {
	store := NewInMemoryStore()
	guard := NewGuard(store, time.Hour, nil)

	callCount := 0
	fn := func(ctx context.Context) ([]byte, float64, error) {
		callCount++
		if callCount == 1 {
			return nil, 0, errors.New("transient error")
		}
		return []byte(`{"result": "ok"}`), 0.05, nil
	}

	// First attempt — fails
	_, _, err := guard.Execute(context.Background(), "exec-1", "step-1", 1, nil, fn)
	if err == nil {
		t.Fatal("expected error on first attempt")
	}

	// Retry (same key) — should re-execute since previous failed
	result, _, err := guard.Execute(context.Background(), "exec-1", "step-1", 1, nil, fn)
	if err != nil {
		t.Fatalf("retry failed: %v", err)
	}
	if string(result) != `{"result": "ok"}` {
		t.Fatalf("unexpected result: %s", result)
	}
}

func TestKeyGenerator_Deterministic(t *testing.T) {
	kg := &KeyGenerator{}
	key1 := kg.Generate("exec-1", "step-1", 1, []byte("input"))
	key2 := kg.Generate("exec-1", "step-1", 1, []byte("input"))

	if key1 != key2 {
		t.Fatalf("keys should be deterministic: %s != %s", key1, key2)
	}

	key3 := kg.Generate("exec-1", "step-1", 2, []byte("input"))
	if key1 == key3 {
		t.Fatal("different attempts should produce different keys")
	}
}

func TestJournal_CrashRecovery(t *testing.T) {
	journal := NewJournal(nil)

	// Start two operations
	id1 := journal.LogStart("exec-1", "step-1")
	id2 := journal.LogStart("exec-1", "step-2")

	// Complete one
	journal.LogComplete(id1, []byte("done"))

	// Recover incomplete
	incomplete := journal.RecoverIncomplete()
	if len(incomplete) != 1 {
		t.Fatalf("expected 1 incomplete, got %d", len(incomplete))
	}
	if incomplete[0].ID != id2 {
		t.Fatalf("expected incomplete ID %s, got %s", id2, incomplete[0].ID)
	}
}

func TestInMemoryStore_CleanExpired(t *testing.T) {
	store := NewInMemoryStore()
	ctx := context.Background()

	// Add an expired record
	err := store.Put(ctx, &Record{
		Key:       "expired-key",
		State:     StateCompleted,
		ExpiresAt: time.Now().Add(-time.Hour),
	})
	if err != nil {
		t.Fatalf("put failed: %v", err)
	}

	// Add a valid record
	err = store.Put(ctx, &Record{
		Key:       "valid-key",
		State:     StateCompleted,
		ExpiresAt: time.Now().Add(time.Hour),
	})
	if err != nil {
		t.Fatalf("put failed: %v", err)
	}

	cleaned, err := store.CleanExpired(ctx)
	if err != nil {
		t.Fatalf("clean failed: %v", err)
	}
	if cleaned != 1 {
		t.Fatalf("expected 1 cleaned, got %d", cleaned)
	}

	// Verify valid record still exists
	_, err = store.Get(ctx, "valid-key")
	if err != nil {
		t.Fatal("valid record should still exist")
	}

	// Verify expired record is gone
	_, err = store.Get(ctx, "expired-key")
	if err == nil {
		t.Fatal("expired record should be gone")
	}
}
