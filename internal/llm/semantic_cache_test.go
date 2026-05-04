package llm

import (
	"context"
	"log/slog"
	"testing"
	"time"
)

func newTestCache(cfg ...CacheConfig) *SemanticCache {
	c := DefaultCacheConfig()
	if len(cfg) > 0 {
		c = cfg[0]
	}
	return NewSemanticCache(c, nil, slog.Default())
}

func TestSemanticCache_StoreAndLookup(t *testing.T) {
	cache := newTestCache()

	req := &Request{
		Model:    "gpt-4o",
		Messages: []Message{{Role: "user", Content: "hello world"}},
	}
	resp := &Response{
		Content:  "Hi there!",
		Model:    "gpt-4o",
		CostUSD:  0.01,
	}

	cache.Store(req, resp)

	// Exact same request should hit
	got, hit := cache.Lookup(context.Background(), req)
	if !hit {
		t.Fatal("expected cache hit")
	}
	if got.Content != "Hi there!" {
		t.Fatalf("got content %q, want %q", got.Content, "Hi there!")
	}
}

func TestSemanticCache_Miss(t *testing.T) {
	cache := newTestCache()

	req := &Request{
		Model:    "gpt-4o",
		Messages: []Message{{Role: "user", Content: "hello world"}},
	}
	_, hit := cache.Lookup(context.Background(), req)
	if hit {
		t.Fatal("expected cache miss")
	}
}

func TestSemanticCache_DifferentModel(t *testing.T) {
	cache := newTestCache()

	req1 := &Request{
		Model:    "gpt-4o",
		Messages: []Message{{Role: "user", Content: "hello"}},
	}
	req2 := &Request{
		Model:    "gpt-4o-mini",
		Messages: []Message{{Role: "user", Content: "hello"}},
	}
	resp := &Response{Content: "test", Model: "gpt-4o"}

	cache.Store(req1, resp)

	_, hit := cache.Lookup(context.Background(), req2)
	if hit {
		t.Fatal("should not hit for different model")
	}
}

func TestSemanticCache_Stats(t *testing.T) {
	cache := newTestCache()

	req := &Request{
		Model:    "gpt-4o",
		Messages: []Message{{Role: "user", Content: "test"}},
	}
	resp := &Response{Content: "result", Model: "gpt-4o"}

	cache.Store(req, resp)

	// Hit
	cache.Lookup(context.Background(), req)
	// Miss
	cache.Lookup(context.Background(), &Request{Model: "gpt-4o", Messages: []Message{{Role: "user", Content: "completely different topic xyz"}}})

	stats := cache.GetStats()
	if stats.Hits != 1 {
		t.Fatalf("expected 1 hit, got %d", stats.Hits)
	}
	if stats.Misses != 1 {
		t.Fatalf("expected 1 miss, got %d", stats.Misses)
	}
	if stats.Entries != 1 {
		t.Fatalf("expected 1 entry, got %d", stats.Entries)
	}
}

func TestSemanticCache_Invalidate(t *testing.T) {
	cache := newTestCache()

	req := &Request{
		Model:    "gpt-4o",
		Messages: []Message{{Role: "user", Content: "hello"}},
	}
	resp := &Response{Content: "world"}
	cache.Store(req, resp)

	// Get the key
	stats := cache.GetStats()
	if stats.Entries != 1 {
		t.Fatal("expected 1 entry")
	}

	cache.InvalidateByModel("gpt-4o")

	stats = cache.GetStats()
	if stats.Entries != 0 {
		t.Fatalf("expected 0 entries after invalidation, got %d", stats.Entries)
	}
}

func TestSemanticCache_Clear(t *testing.T) {
	cache := newTestCache()

	for i := 0; i < 5; i++ {
		req := &Request{Model: "gpt-4o", Messages: []Message{{Role: "user", Content: string(rune('a' + i))}}}
		cache.Store(req, &Response{Content: "resp"})
	}

	stats := cache.GetStats()
	if stats.Entries != 5 {
		t.Fatalf("expected 5 entries, got %d", stats.Entries)
	}

	cache.Clear()

	stats = cache.GetStats()
	if stats.Entries != 0 {
		t.Fatalf("expected 0 entries after clear, got %d", stats.Entries)
	}
}

func TestSemanticCache_TTLExpiry(t *testing.T) {
	config := DefaultCacheConfig()
	config.DefaultTTL = 1 * time.Millisecond
	cache := newTestCache(config)

	req := &Request{Model: "gpt-4o", Messages: []Message{{Role: "user", Content: "test"}}}
	cache.Store(req, &Response{Content: "result"})

	time.Sleep(5 * time.Millisecond)

	_, hit := cache.Lookup(context.Background(), req)
	if hit {
		t.Fatal("expected miss after TTL expiry")
	}
}

func TestSemanticCache_Disabled(t *testing.T) {
	config := DefaultCacheConfig()
	config.Enabled = false
	cache := newTestCache(config)

	req := &Request{Model: "gpt-4o", Messages: []Message{{Role: "user", Content: "test"}}}
	cache.Store(req, &Response{Content: "result"})

	_, hit := cache.Lookup(context.Background(), req)
	if hit {
		t.Fatal("expected miss when cache is disabled")
	}
}
