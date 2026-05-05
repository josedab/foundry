// Package engine provides the workflow scheduler and executor with latency-aware step dispatch.
package engine

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"sync"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
)

// StepCache provides semantic deduplication for LLM inference results.
type StepCache interface {
	// Get looks up a cached result for the given key. Returns the cached entry
	// and true if a match above the similarity threshold exists.
	Get(key CacheKey) (*CacheEntry, bool)
	// Put stores a result in the cache.
	Put(key CacheKey, entry *CacheEntry)
	// Invalidate removes an entry by its exact key hash.
	Invalidate(keyHash string)
	// Stats returns cache statistics.
	Stats() CacheStats
}

// CacheKey represents the input that identifies a cacheable step execution.
type CacheKey struct {
	StepID  string `json:"step_id"`
	Handler string `json:"handler"`
	Model   string `json:"model,omitempty"`
	Input   string `json:"input"`
}

// Hash returns a SHA-256 hash of the cache key for exact matching.
func (k CacheKey) Hash() string {
	data, _ := json.Marshal(k)
	h := sha256.Sum256(data)
	return hex.EncodeToString(h[:])
}

// Tokens returns a normalized token list for semantic similarity.
func (k CacheKey) Tokens() []string {
	combined := k.StepID + " " + k.Handler + " " + k.Model + " " + k.Input
	return tokenize(combined)
}

// CacheEntry holds a cached step execution result.
type CacheEntry struct {
	KeyHash   string    `json:"key_hash"`
	Output    []byte    `json:"output"`
	CostUSD   float64   `json:"cost_usd"`
	Model     string    `json:"model,omitempty"`
	CreatedAt time.Time `json:"created_at"`
	ExpiresAt time.Time `json:"expires_at"`
	HitCount  int64     `json:"hit_count"`
	Tokens    []string  `json:"-"` // for similarity matching
}

// CacheConfig configures step caching behavior.
type CacheConfig struct {
	Enabled             bool          `yaml:"enabled" json:"enabled"`
	SimilarityThreshold float64       `yaml:"similarity_threshold" json:"similarity_threshold"`
	TTL                 time.Duration `yaml:"ttl" json:"ttl"`
	MaxEntries          int           `yaml:"max_entries" json:"max_entries"`
	PerModelLimits      map[string]int `yaml:"per_model_limits,omitempty" json:"per_model_limits,omitempty"`
}

// DefaultCacheConfig returns sensible cache defaults.
func DefaultCacheConfig() CacheConfig {
	return CacheConfig{
		Enabled:             false,
		SimilarityThreshold: 0.95,
		TTL:                 1 * time.Hour,
		MaxEntries:          10000,
	}
}

// CacheStats tracks cache performance.
type CacheStats struct {
	Hits       int64   `json:"hits"`
	Misses     int64   `json:"misses"`
	Entries    int     `json:"entries"`
	Evictions  int64   `json:"evictions"`
	HitRate    float64 `json:"hit_rate"`
	CostSaved  float64 `json:"cost_saved_usd"`
}

// Prometheus metrics for cache monitoring.
var (
	cacheHitsTotal = promauto.NewCounter(prometheus.CounterOpts{
		Name: "foundry_step_cache_hits_total",
		Help: "Total number of step cache hits",
	})
	cacheMissesTotal = promauto.NewCounter(prometheus.CounterOpts{
		Name: "foundry_step_cache_misses_total",
		Help: "Total number of step cache misses",
	})
	cacheEvictionsTotal = promauto.NewCounter(prometheus.CounterOpts{
		Name: "foundry_step_cache_evictions_total",
		Help: "Total number of step cache evictions",
	})
	cacheCostSavedUSD = promauto.NewCounter(prometheus.CounterOpts{
		Name: "foundry_step_cache_cost_saved_usd",
		Help: "Total cost saved by cache hits in USD",
	})
	cacheEntriesGauge = promauto.NewGauge(prometheus.GaugeOpts{
		Name: "foundry_step_cache_entries",
		Help: "Current number of entries in the step cache",
	})
)

// InMemoryStepCache implements StepCache with in-memory storage and semantic matching.
type InMemoryStepCache struct {
	mu        sync.RWMutex
	entries   map[string]*CacheEntry // keyHash -> entry
	config    CacheConfig
	stats     CacheStats
	modelCounts map[string]int
}

// NewInMemoryStepCache creates a new in-memory step cache.
func NewInMemoryStepCache(config CacheConfig) *InMemoryStepCache {
	return &InMemoryStepCache{
		entries:     make(map[string]*CacheEntry),
		config:      config,
		modelCounts: make(map[string]int),
	}
}

// Get looks up a cached result. It first tries exact match, then semantic similarity.
func (c *InMemoryStepCache) Get(key CacheKey) (*CacheEntry, bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()

	hash := key.Hash()
	now := time.Now()

	// Exact match
	if entry, ok := c.entries[hash]; ok {
		if entry.ExpiresAt.After(now) {
			entry.HitCount++
			c.recordHit(entry.CostUSD)
			return entry, true
		}
	}

	// Semantic similarity match
	queryTokens := key.Tokens()
	var bestEntry *CacheEntry
	bestScore := 0.0

	for _, entry := range c.entries {
		if entry.ExpiresAt.Before(now) {
			continue
		}
		score := cosineSimilarity(queryTokens, entry.Tokens)
		if score > bestScore && score >= c.config.SimilarityThreshold {
			bestScore = score
			bestEntry = entry
		}
	}

	if bestEntry != nil {
		bestEntry.HitCount++
		c.recordHit(bestEntry.CostUSD)
		return bestEntry, true
	}

	c.recordMiss()
	return nil, false
}

// Put stores a result in the cache, evicting old entries if necessary.
func (c *InMemoryStepCache) Put(key CacheKey, entry *CacheEntry) {
	c.mu.Lock()
	defer c.mu.Unlock()

	hash := key.Hash()
	entry.KeyHash = hash
	entry.CreatedAt = time.Now()
	entry.ExpiresAt = time.Now().Add(c.config.TTL)
	entry.Tokens = key.Tokens()

	// Check per-model limits
	if entry.Model != "" && c.config.PerModelLimits != nil {
		if limit, ok := c.config.PerModelLimits[entry.Model]; ok {
			if c.modelCounts[entry.Model] >= limit {
				c.evictOldestForModel(entry.Model)
			}
		}
	}

	// Evict if at capacity
	if len(c.entries) >= c.config.MaxEntries {
		c.evictOldest()
	}

	if _, exists := c.entries[hash]; !exists {
		if entry.Model != "" {
			c.modelCounts[entry.Model]++
		}
	}
	c.entries[hash] = entry
	c.stats.Entries = len(c.entries)
	cacheEntriesGauge.Set(float64(len(c.entries)))
}

// Invalidate removes an entry by its key hash.
func (c *InMemoryStepCache) Invalidate(keyHash string) {
	c.mu.Lock()
	defer c.mu.Unlock()

	if entry, ok := c.entries[keyHash]; ok {
		if entry.Model != "" {
			c.modelCounts[entry.Model]--
		}
		delete(c.entries, keyHash)
		c.stats.Entries = len(c.entries)
		cacheEntriesGauge.Set(float64(len(c.entries)))
	}
}

// Stats returns current cache statistics.
func (c *InMemoryStepCache) Stats() CacheStats {
	c.mu.RLock()
	defer c.mu.RUnlock()

	stats := c.stats
	stats.Entries = len(c.entries)
	total := stats.Hits + stats.Misses
	if total > 0 {
		stats.HitRate = float64(stats.Hits) / float64(total)
	}
	return stats
}

func (c *InMemoryStepCache) recordHit(costSaved float64) {
	c.stats.Hits++
	c.stats.CostSaved += costSaved
	cacheHitsTotal.Inc()
	cacheCostSavedUSD.Add(costSaved)
}

func (c *InMemoryStepCache) recordMiss() {
	c.stats.Misses++
	cacheMissesTotal.Inc()
}

func (c *InMemoryStepCache) evictOldest() {
	var oldestHash string
	var oldestTime time.Time

	for hash, entry := range c.entries {
		if oldestHash == "" || entry.CreatedAt.Before(oldestTime) {
			oldestHash = hash
			oldestTime = entry.CreatedAt
		}
	}
	if oldestHash != "" {
		if entry, ok := c.entries[oldestHash]; ok && entry.Model != "" {
			c.modelCounts[entry.Model]--
		}
		delete(c.entries, oldestHash)
		c.stats.Evictions++
		cacheEvictionsTotal.Inc()
	}
}

func (c *InMemoryStepCache) evictOldestForModel(model string) {
	var oldestHash string
	var oldestTime time.Time

	for hash, entry := range c.entries {
		if entry.Model != model {
			continue
		}
		if oldestHash == "" || entry.CreatedAt.Before(oldestTime) {
			oldestHash = hash
			oldestTime = entry.CreatedAt
		}
	}
	if oldestHash != "" {
		delete(c.entries, oldestHash)
		c.modelCounts[model]--
		c.stats.Evictions++
		cacheEvictionsTotal.Inc()
	}
}

// tokenize splits text into normalized tokens for similarity comparison.
func tokenize(text string) []string {
	text = strings.ToLower(text)
	words := strings.Fields(text)
	tokens := make([]string, 0, len(words))
	for _, w := range words {
		w = strings.Trim(w, ".,;:!?\"'()[]{}") 
		if len(w) > 1 {
			tokens = append(tokens, w)
		}
	}
	return tokens
}

// cosineSimilarity computes cosine similarity between two token lists using TF vectors.
func cosineSimilarity(a, b []string) float64 {
	if len(a) == 0 || len(b) == 0 {
		return 0
	}

	freqA := make(map[string]float64)
	freqB := make(map[string]float64)

	for _, t := range a {
		freqA[t]++
	}
	for _, t := range b {
		freqB[t]++
	}

	var dotProduct, normA, normB float64
	for t, fa := range freqA {
		if fb, ok := freqB[t]; ok {
			dotProduct += fa * fb
		}
		normA += fa * fa
	}
	for _, fb := range freqB {
		normB += fb * fb
	}

	if normA == 0 || normB == 0 {
		return 0
	}
	return dotProduct / (math.Sqrt(normA) * math.Sqrt(normB))
}

// BuildCacheKey constructs a CacheKey from step execution context.
func BuildCacheKey(stepID, handler string, config map[string]interface{}, input []byte) CacheKey {
	model, _ := config["model"].(string)
	return CacheKey{
		StepID:  stepID,
		Handler: handler,
		Model:   model,
		Input:   string(input),
	}
}

// NoOpStepCache is a cache that never matches, used when caching is disabled.
type NoOpStepCache struct{}

func (n *NoOpStepCache) Get(_ CacheKey) (*CacheEntry, bool) { return nil, false }
func (n *NoOpStepCache) Put(_ CacheKey, _ *CacheEntry)       {}
func (n *NoOpStepCache) Invalidate(_ string)                  {}
func (n *NoOpStepCache) Stats() CacheStats                    { return CacheStats{} }

// EvictExpired removes expired entries from the cache.
func (c *InMemoryStepCache) EvictExpired() int {
	c.mu.Lock()
	defer c.mu.Unlock()

	now := time.Now()
	evicted := 0
	for hash, entry := range c.entries {
		if entry.ExpiresAt.Before(now) {
			if entry.Model != "" {
				c.modelCounts[entry.Model]--
			}
			delete(c.entries, hash)
			evicted++
			c.stats.Evictions++
		}
	}
	if evicted > 0 {
		cacheEvictionsTotal.Add(float64(evicted))
		c.stats.Entries = len(c.entries)
		cacheEntriesGauge.Set(float64(len(c.entries)))
	}
	return evicted
}

// SetSimilarityThreshold updates the similarity threshold at runtime.
func (c *InMemoryStepCache) SetSimilarityThreshold(threshold float64) error {
	if threshold < 0 || threshold > 1 {
		return fmt.Errorf("threshold must be between 0 and 1, got %f", threshold)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.config.SimilarityThreshold = threshold
	return nil
}
