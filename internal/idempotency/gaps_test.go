package idempotency

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"
)

func TestStartEviction_ContextCancellation(t *testing.T) {
	store := NewInMemoryStore()
	guard := NewGuard(store, 1*time.Millisecond, nil)

	store.Put(context.Background(), &Record{
		Key:       "expired-key",
		State:     StateCompleted,
		ExpiresAt: time.Now().Add(-1 * time.Hour),
	})

	ctx, cancel := context.WithCancel(context.Background())
	guard.StartEviction(ctx)

	// Give goroutine time to start
	time.Sleep(50 * time.Millisecond)
	cancel()
	// Give goroutine time to exit cleanly — no leak
	time.Sleep(50 * time.Millisecond)
}

func TestLogFail_WALEntry(t *testing.T) {
	j := NewJournal(nil)
	walID := j.LogStart("exec-1", "step-1")

	testErr := fmt.Errorf("step failed: timeout")
	j.LogFail(walID, testErr)

	j.mu.Lock()
	if len(j.entries) != 2 {
		t.Fatalf("expected 2 entries, got %d", len(j.entries))
	}
	failEntry := j.entries[1]
	j.mu.Unlock()

	if failEntry.Operation != "fail" {
		t.Errorf("operation = %q, want fail", failEntry.Operation)
	}
	if failEntry.Data == nil {
		t.Error("expected non-nil data containing error info")
	}
}

func TestDelete_RecordRemoval(t *testing.T) {
	store := NewInMemoryStore()
	ctx := context.Background()

	store.Put(ctx, &Record{
		Key:       "key-1",
		State:     StateCompleted,
		ExpiresAt: time.Now().Add(1 * time.Hour),
	})

	if err := store.Delete(ctx, "key-1"); err != nil {
		t.Fatal(err)
	}

	_, err := store.Get(ctx, "key-1")
	if err == nil {
		t.Error("expected error after delete")
	}
}

func TestInMemoryStore_DeleteNonexistent(t *testing.T) {
	store := NewInMemoryStore()
	// Should not panic or error
	if err := store.Delete(context.Background(), "nonexistent"); err != nil {
		t.Errorf("delete nonexistent should not error: %v", err)
	}
}

func TestRecoverIncomplete_AllCompleted(t *testing.T) {
	j := NewJournal(nil)
	id1 := j.LogStart("exec-1", "step-1")
	id2 := j.LogStart("exec-1", "step-2")
	j.LogComplete(id1, []byte("ok"))
	j.LogComplete(id2, []byte("ok"))

	incomplete := j.RecoverIncomplete()
	if len(incomplete) != 0 {
		t.Errorf("expected 0 incomplete, got %d", len(incomplete))
	}
}

func TestRecoverIncomplete_FailedNotIncomplete(t *testing.T) {
	j := NewJournal(nil)
	id1 := j.LogStart("exec-1", "step-1")
	j.LogFail(id1, fmt.Errorf("error"))

	incomplete := j.RecoverIncomplete()
	if len(incomplete) != 0 {
		t.Errorf("failed entries should not be incomplete, got %d", len(incomplete))
	}
}

func TestConcurrentDeleteSafety(t *testing.T) {
	store := NewInMemoryStore()
	ctx := context.Background()

	for i := 0; i < 50; i++ {
		store.Put(ctx, &Record{
			Key:       fmt.Sprintf("key-%d", i),
			State:     StateCompleted,
			ExpiresAt: time.Now().Add(time.Hour),
		})
	}

	var wg sync.WaitGroup
	for i := 0; i < 50; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			store.Delete(ctx, fmt.Sprintf("key-%d", i))
		}(i)
	}
	wg.Wait()

	for i := 0; i < 50; i++ {
		_, err := store.Get(ctx, fmt.Sprintf("key-%d", i))
		if err == nil {
			t.Errorf("key-%d should be deleted", i)
		}
	}
}

func TestGuard_DefaultTTL(t *testing.T) {
	guard := NewGuard(NewInMemoryStore(), 0, nil)
	if guard.ttl != 24*time.Hour {
		t.Errorf("default ttl = %v, want 24h", guard.ttl)
	}
}

func TestKeyGenerator_WithInput(t *testing.T) {
	kg := &KeyGenerator{}
	k1 := kg.Generate("exec-1", "step-1", 1, nil)
	k2 := kg.Generate("exec-1", "step-1", 1, []byte("input"))
	if k1 == k2 {
		t.Error("different input should produce different key")
	}
}
