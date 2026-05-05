package engine

import (
	"testing"
	"time"
)

func TestInMemoryStepCache_ExactMatch(t *testing.T) {
	config := CacheConfig{
		Enabled:             true,
		SimilarityThreshold: 0.95,
		TTL:                 1 * time.Hour,
		MaxEntries:          100,
	}
	cache := NewInMemoryStepCache(config)

	key := CacheKey{StepID: "step1", Handler: "openai/chat", Model: "gpt-4o", Input: "hello world"}
	entry := &CacheEntry{Output: []byte(`{"result":"ok"}`), CostUSD: 0.01, Model: "gpt-4o"}

	cache.Put(key, entry)

	got, hit := cache.Get(key)
	if !hit {
		t.Fatal("expected cache hit")
	}
	if string(got.Output) != `{"result":"ok"}` {
		t.Fatalf("unexpected output: %s", string(got.Output))
	}

	stats := cache.Stats()
	if stats.Hits != 1 {
		t.Fatalf("expected 1 hit, got %d", stats.Hits)
	}
	if stats.Entries != 1 {
		t.Fatalf("expected 1 entry, got %d", stats.Entries)
	}
}

func TestInMemoryStepCache_Miss(t *testing.T) {
	config := DefaultCacheConfig()
	config.Enabled = true
	cache := NewInMemoryStepCache(config)

	key := CacheKey{StepID: "step1", Handler: "openai/chat", Input: "hello"}
	_, hit := cache.Get(key)
	if hit {
		t.Fatal("expected cache miss")
	}

	stats := cache.Stats()
	if stats.Misses != 1 {
		t.Fatalf("expected 1 miss, got %d", stats.Misses)
	}
}

func TestInMemoryStepCache_Expiry(t *testing.T) {
	config := CacheConfig{
		Enabled:             true,
		SimilarityThreshold: 0.95,
		TTL:                 1 * time.Millisecond,
		MaxEntries:          100,
	}
	cache := NewInMemoryStepCache(config)

	key := CacheKey{StepID: "step1", Handler: "handler1", Input: "test"}
	cache.Put(key, &CacheEntry{Output: []byte("out"), CostUSD: 0.01})

	time.Sleep(5 * time.Millisecond)

	_, hit := cache.Get(key)
	if hit {
		t.Fatal("expected cache miss after expiry")
	}
}

func TestInMemoryStepCache_MaxEntries(t *testing.T) {
	config := CacheConfig{
		Enabled:             true,
		SimilarityThreshold: 0.95,
		TTL:                 1 * time.Hour,
		MaxEntries:          2,
	}
	cache := NewInMemoryStepCache(config)

	for i := 0; i < 5; i++ {
		key := CacheKey{StepID: "step", Handler: "h", Input: string(rune('a' + i))}
		cache.Put(key, &CacheEntry{Output: []byte("out"), CostUSD: 0.01})
	}

	stats := cache.Stats()
	if stats.Entries > 2 {
		t.Fatalf("expected at most 2 entries, got %d", stats.Entries)
	}
}

func TestInMemoryStepCache_Invalidate(t *testing.T) {
	config := DefaultCacheConfig()
	config.Enabled = true
	cache := NewInMemoryStepCache(config)

	key := CacheKey{StepID: "step1", Handler: "h1", Input: "test"}
	cache.Put(key, &CacheEntry{Output: []byte("out"), CostUSD: 0.01})

	cache.Invalidate(key.Hash())

	_, hit := cache.Get(key)
	if hit {
		t.Fatal("expected cache miss after invalidation")
	}
}

func TestNoOpStepCache(t *testing.T) {
	cache := &NoOpStepCache{}
	key := CacheKey{StepID: "s1", Handler: "h1", Input: "test"}

	cache.Put(key, &CacheEntry{Output: []byte("out")})
	_, hit := cache.Get(key)
	if hit {
		t.Fatal("NoOp cache should never hit")
	}
	cache.Invalidate("hash")
	stats := cache.Stats()
	if stats.Entries != 0 {
		t.Fatal("NoOp cache should have 0 entries")
	}
}

func TestCosineSimilarity(t *testing.T) {
	a := tokenize("hello world test")
	b := tokenize("hello world test")
	score := cosineSimilarity(a, b)
	if score < 0.999 {
		t.Fatalf("identical tokens should have similarity ~1.0, got %f", score)
	}

	c := tokenize("completely different tokens here")
	score2 := cosineSimilarity(a, c)
	if score2 >= 0.5 {
		t.Fatalf("different tokens should have low similarity, got %f", score2)
	}

	score3 := cosineSimilarity(nil, a)
	if score3 != 0 {
		t.Fatalf("empty tokens should have similarity 0, got %f", score3)
	}
}

func TestBuildCacheKey(t *testing.T) {
	config := map[string]interface{}{"model": "gpt-4o", "temperature": 0.5}
	key := BuildCacheKey("step1", "openai/chat", config, []byte("input data"))

	if key.StepID != "step1" {
		t.Fatalf("expected step1, got %s", key.StepID)
	}
	if key.Model != "gpt-4o" {
		t.Fatalf("expected gpt-4o, got %s", key.Model)
	}
	if key.Hash() == "" {
		t.Fatal("hash should not be empty")
	}
}

func TestEvictExpired(t *testing.T) {
	config := CacheConfig{
		Enabled:             true,
		SimilarityThreshold: 0.95,
		TTL:                 1 * time.Millisecond,
		MaxEntries:          100,
	}
	cache := NewInMemoryStepCache(config)

	for i := 0; i < 5; i++ {
		key := CacheKey{StepID: "step", Handler: "h", Input: string(rune('a' + i))}
		cache.Put(key, &CacheEntry{Output: []byte("out")})
	}

	time.Sleep(5 * time.Millisecond)
	evicted := cache.EvictExpired()
	if evicted != 5 {
		t.Fatalf("expected 5 evictions, got %d", evicted)
	}
}
