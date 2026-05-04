package llm

import (
	"context"
	"crypto/sha256"
	"fmt"
	"log/slog"
	"math"
	"strings"
	"sync"
	"time"
)

// CacheConfig holds configuration for the semantic cache.
type CacheConfig struct {
	SimilarityThreshold float64       `json:"similarity_threshold"`
	DefaultTTL          time.Duration `json:"default_ttl"`
	MaxEntries          int           `json:"max_entries"`
	Enabled             bool          `json:"enabled"`
}

// DefaultCacheConfig returns sensible defaults for the semantic cache.
func DefaultCacheConfig() CacheConfig {
	return CacheConfig{
		SimilarityThreshold: 0.92,
		DefaultTTL:          1 * time.Hour,
		MaxEntries:          10000,
		Enabled:             true,
	}
}

// CacheEntry represents a cached LLM response with its embedding.
type CacheEntry struct {
	Key       string    `json:"key"`
	Embedding []float64 `json:"-"`
	Request   *Request  `json:"request"`
	Response  *Response `json:"response"`
	CreatedAt time.Time `json:"created_at"`
	ExpiresAt time.Time `json:"expires_at"`
	HitCount  int       `json:"hit_count"`
}

// CacheStats provides hit/miss metrics for the semantic cache.
type CacheStats struct {
	Hits          int64   `json:"hits"`
	Misses        int64   `json:"misses"`
	HitRate       float64 `json:"hit_rate"`
	Entries       int     `json:"entries"`
	EvictedCount  int64   `json:"evicted_count"`
	AvgSimilarity float64 `json:"avg_similarity"`
}

// SemanticCache provides embedding-based semantic caching for LLM responses.
type SemanticCache struct {
	mu          sync.RWMutex
	config      CacheConfig
	entries     map[string]*CacheEntry
	embeddingFn func(text string) ([]float64, error)
	logger      *slog.Logger

	// stats
	hits            int64
	misses          int64
	evictedCount    int64
	totalSimilarity float64
	similarityCount int64
}

// NewSemanticCache creates a new semantic cache with the given configuration.
func NewSemanticCache(config CacheConfig, embeddingFn func(text string) ([]float64, error), logger *slog.Logger) *SemanticCache {
	if embeddingFn == nil {
		embeddingFn = defaultEmbedding
	}
	if logger == nil {
		logger = slog.Default()
	}
	return &SemanticCache{
		config:      config,
		entries:     make(map[string]*CacheEntry),
		embeddingFn: embeddingFn,
		logger:      logger,
	}
}

// Config returns the current cache configuration.
func (sc *SemanticCache) Config() CacheConfig {
	sc.mu.RLock()
	defer sc.mu.RUnlock()
	return sc.config
}

// UpdateConfig updates mutable cache configuration fields.
func (sc *SemanticCache) UpdateConfig(threshold *float64, ttlSeconds *int, enabled *bool) {
	sc.mu.Lock()
	defer sc.mu.Unlock()
	if threshold != nil {
		sc.config.SimilarityThreshold = *threshold
	}
	if ttlSeconds != nil {
		sc.config.DefaultTTL = time.Duration(*ttlSeconds) * time.Second
	}
	if enabled != nil {
		sc.config.Enabled = *enabled
	}
}

// Lookup finds a semantically similar cached response for the given request.
func (sc *SemanticCache) Lookup(ctx context.Context, req *Request) (*Response, bool) {
	sc.mu.RLock()
	enabled := sc.config.Enabled
	threshold := sc.config.SimilarityThreshold
	sc.mu.RUnlock()

	if !enabled {
		return nil, false
	}

	text := requestToText(req)
	embedding, err := sc.embeddingFn(text)
	if err != nil {
		sc.logger.Warn("semantic cache embedding failed", slog.String("error", err.Error()))
		sc.mu.Lock()
		sc.misses++
		sc.mu.Unlock()
		return nil, false
	}

	sc.mu.RLock()
	now := time.Now()
	var bestEntry *CacheEntry
	var bestSimilarity float64

	for _, entry := range sc.entries {
		if entry.ExpiresAt.Before(now) {
			continue
		}
		// Only match same model
		if entry.Request.Model != req.Model {
			continue
		}
		sim := cacheCosine(embedding, entry.Embedding)
		if sim > bestSimilarity && sim >= threshold {
			bestSimilarity = sim
			bestEntry = entry
		}
	}
	sc.mu.RUnlock()

	if bestEntry != nil {
		sc.mu.Lock()
		sc.hits++
		bestEntry.HitCount++
		sc.totalSimilarity += bestSimilarity
		sc.similarityCount++
		sc.mu.Unlock()
		sc.logger.Debug("semantic cache hit",
			slog.String("key", bestEntry.Key),
			slog.Float64("similarity", bestSimilarity))
		return bestEntry.Response, true
	}

	sc.mu.Lock()
	sc.misses++
	sc.mu.Unlock()
	return nil, false
}

// Store caches a response for the given request.
func (sc *SemanticCache) Store(req *Request, resp *Response) {
	sc.mu.RLock()
	enabled := sc.config.Enabled
	sc.mu.RUnlock()

	if !enabled {
		return
	}

	text := requestToText(req)
	embedding, err := sc.embeddingFn(text)
	if err != nil {
		sc.logger.Warn("semantic cache embedding failed on store", slog.String("error", err.Error()))
		return
	}

	key := requestKey(req)
	now := time.Now()

	sc.mu.Lock()
	defer sc.mu.Unlock()

	// Evict if at capacity
	if len(sc.entries) >= sc.config.MaxEntries {
		sc.evictOldest()
	}

	sc.entries[key] = &CacheEntry{
		Key:       key,
		Embedding: embedding,
		Request:   req,
		Response:  resp,
		CreatedAt: now,
		ExpiresAt: now.Add(sc.config.DefaultTTL),
		HitCount:  0,
	}
}

// Invalidate removes a specific entry by key.
func (sc *SemanticCache) Invalidate(key string) {
	sc.mu.Lock()
	defer sc.mu.Unlock()
	delete(sc.entries, key)
}

// InvalidateByModel removes all entries for a given model.
func (sc *SemanticCache) InvalidateByModel(model string) {
	sc.mu.Lock()
	defer sc.mu.Unlock()
	for key, entry := range sc.entries {
		if entry.Request.Model == model {
			delete(sc.entries, key)
		}
	}
}

// GetStats returns current cache statistics.
func (sc *SemanticCache) GetStats() *CacheStats {
	sc.mu.RLock()
	defer sc.mu.RUnlock()

	total := sc.hits + sc.misses
	var hitRate float64
	if total > 0 {
		hitRate = float64(sc.hits) / float64(total)
	}
	var avgSim float64
	if sc.similarityCount > 0 {
		avgSim = sc.totalSimilarity / float64(sc.similarityCount)
	}

	return &CacheStats{
		Hits:          sc.hits,
		Misses:        sc.misses,
		HitRate:       hitRate,
		Entries:       len(sc.entries),
		EvictedCount:  sc.evictedCount,
		AvgSimilarity: avgSim,
	}
}

// Evict removes expired entries from the cache.
func (sc *SemanticCache) Evict() {
	sc.mu.Lock()
	defer sc.mu.Unlock()

	now := time.Now()
	for key, entry := range sc.entries {
		if entry.ExpiresAt.Before(now) {
			delete(sc.entries, key)
			sc.evictedCount++
		}
	}
}

// Clear removes all entries from the cache.
func (sc *SemanticCache) Clear() {
	sc.mu.Lock()
	defer sc.mu.Unlock()
	sc.entries = make(map[string]*CacheEntry)
}

// evictOldest removes the oldest entry (by CreatedAt). Caller must hold mu.
func (sc *SemanticCache) evictOldest() {
	var oldestKey string
	var oldestTime time.Time
	first := true
	for key, entry := range sc.entries {
		if first || entry.CreatedAt.Before(oldestTime) {
			oldestKey = key
			oldestTime = entry.CreatedAt
			first = false
		}
	}
	if oldestKey != "" {
		delete(sc.entries, oldestKey)
		sc.evictedCount++
	}
}

// requestToText concatenates all message contents for embedding.
func requestToText(req *Request) string {
	var parts []string
	for _, msg := range req.Messages {
		if msg.Content != "" {
			parts = append(parts, msg.Content)
		}
	}
	return strings.Join(parts, " ")
}

// requestKey creates a deterministic hash key from model + messages.
func requestKey(req *Request) string {
	h := sha256.New()
	h.Write([]byte(req.Model))
	for _, msg := range req.Messages {
		h.Write([]byte(msg.Role))
		h.Write([]byte(msg.Content))
	}
	return fmt.Sprintf("%x", h.Sum(nil))
}

// defaultEmbedding creates a basic bag-of-words embedding (same pattern as memory package).
func defaultEmbedding(text string) ([]float64, error) {
	words := strings.Fields(strings.ToLower(text))
	vocab := make(map[string]int)
	for _, w := range words {
		vocab[w]++
	}

	const dims = 128
	emb := make([]float64, dims)
	for word, count := range vocab {
		h := 0
		for _, c := range word {
			h = h*31 + int(c)
		}
		idx := cacheAbs(h) % dims
		emb[idx] += float64(count)
	}

	// Normalize
	var norm float64
	for _, v := range emb {
		norm += v * v
	}
	norm = math.Sqrt(norm)
	if norm > 0 {
		for i := range emb {
			emb[i] /= norm
		}
	}

	return emb, nil
}

// cacheCosine computes cosine similarity between two vectors.
func cacheCosine(a, b []float64) float64 {
	if len(a) != len(b) {
		return 0
	}
	var dot, normA, normB float64
	for i := range a {
		dot += a[i] * b[i]
		normA += a[i] * a[i]
		normB += b[i] * b[i]
	}
	if normA == 0 || normB == 0 {
		return 0
	}
	return dot / (math.Sqrt(normA) * math.Sqrt(normB))
}

func cacheAbs(x int) int {
	if x < 0 {
		return -x
	}
	return x
}
