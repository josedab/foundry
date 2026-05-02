// Package memory provides a RAG (Retrieval-Augmented Generation) integration
// with pluggable vector store backends for context memory in workflow steps.
package memory

import (
	"context"
	"fmt"
	"log/slog"
	"math"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
)

// MemoryProvider defines the interface for vector memory backends.
type MemoryProvider interface {
	// Store adds a document chunk to the vector store.
	Store(ctx context.Context, doc *Document) error
	// Query searches for similar documents by embedding similarity.
	Query(ctx context.Context, query string, opts QueryOptions) ([]SearchResult, error)
	// Summarize generates a summary of the stored context for a namespace.
	Summarize(ctx context.Context, namespace string, maxTokens int) (string, error)
	// Delete removes a document by ID.
	Delete(ctx context.Context, id string) error
	// Name returns the provider name.
	Name() string
}

// Document represents a chunk of text with metadata and optional embedding.
type Document struct {
	ID        string            `json:"id"`
	Content   string            `json:"content"`
	Namespace string            `json:"namespace"`
	Metadata  map[string]string `json:"metadata,omitempty"`
	Embedding []float64         `json:"embedding,omitempty"`
	CreatedAt time.Time         `json:"created_at"`
}

// QueryOptions configures a similarity search.
type QueryOptions struct {
	Namespace    string            `json:"namespace,omitempty"`
	TopK         int               `json:"top_k,omitempty"`
	MinScore     float64           `json:"min_score,omitempty"`
	MetadataFilter map[string]string `json:"metadata_filter,omitempty"`
}

// SearchResult holds a document with its similarity score.
type SearchResult struct {
	Document *Document `json:"document"`
	Score    float64   `json:"score"`
}

// MemoryConfig configures a memory step.
type MemoryConfig struct {
	Provider    string            `yaml:"provider" json:"provider"`
	Operation   string            `yaml:"operation" json:"operation"` // store, query, summarize
	Namespace   string            `yaml:"namespace,omitempty" json:"namespace,omitempty"`
	TopK        int               `yaml:"top_k,omitempty" json:"top_k,omitempty"`
	MinScore    float64           `yaml:"min_score,omitempty" json:"min_score,omitempty"`
	MaxTokens   int               `yaml:"max_tokens,omitempty" json:"max_tokens,omitempty"`
	Metadata    map[string]string `yaml:"metadata,omitempty" json:"metadata,omitempty"`
	AutoSummarize bool            `yaml:"auto_summarize,omitempty" json:"auto_summarize,omitempty"`
	WindowSize    int             `yaml:"window_size,omitempty" json:"window_size,omitempty"`
}

// MemoryManager manages multiple memory providers and context windows.
type MemoryManager struct {
	mu        sync.RWMutex
	providers map[string]MemoryProvider
	logger    *slog.Logger
}

// NewMemoryManager creates a new memory manager.
func NewMemoryManager(logger *slog.Logger) *MemoryManager {
	return &MemoryManager{
		providers: make(map[string]MemoryProvider),
		logger:    logger,
	}
}

// RegisterProvider adds a memory provider.
func (m *MemoryManager) RegisterProvider(p MemoryProvider) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.providers[p.Name()] = p
	m.logger.Info("registered memory provider", slog.String("provider", p.Name()))
}

// GetProvider returns a provider by name.
func (m *MemoryManager) GetProvider(name string) (MemoryProvider, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	p, ok := m.providers[name]
	if !ok {
		return nil, fmt.Errorf("memory provider %q not found", name)
	}
	return p, nil
}

// Store adds content to a provider.
func (m *MemoryManager) Store(ctx context.Context, providerName string, doc *Document) error {
	p, err := m.GetProvider(providerName)
	if err != nil {
		return err
	}
	if doc.ID == "" {
		doc.ID = uuid.New().String()
	}
	if doc.CreatedAt.IsZero() {
		doc.CreatedAt = time.Now().UTC()
	}
	return p.Store(ctx, doc)
}

// Query searches across a provider.
func (m *MemoryManager) Query(ctx context.Context, providerName, query string, opts QueryOptions) ([]SearchResult, error) {
	p, err := m.GetProvider(providerName)
	if err != nil {
		return nil, err
	}
	if opts.TopK <= 0 {
		opts.TopK = 5
	}
	return p.Query(ctx, query, opts)
}

// Summarize generates a context summary.
func (m *MemoryManager) Summarize(ctx context.Context, providerName, namespace string, maxTokens int) (string, error) {
	p, err := m.GetProvider(providerName)
	if err != nil {
		return "", err
	}
	if maxTokens <= 0 {
		maxTokens = 500
	}
	return p.Summarize(ctx, namespace, maxTokens)
}

// ParseConfig extracts MemoryConfig from a step's config map.
func ParseConfig(config map[string]interface{}) (*MemoryConfig, error) {
	mc := &MemoryConfig{
		TopK:      5,
		MaxTokens: 500,
	}

	mc.Provider, _ = config["provider"].(string)
	if mc.Provider == "" {
		mc.Provider = "local"
	}

	mc.Operation, _ = config["operation"].(string)
	if mc.Operation == "" {
		return nil, fmt.Errorf("memory config requires 'operation' (store, query, summarize)")
	}

	mc.Namespace, _ = config["namespace"].(string)

	if topK, ok := config["top_k"].(float64); ok {
		mc.TopK = int(topK)
	}
	if minScore, ok := config["min_score"].(float64); ok {
		mc.MinScore = minScore
	}
	if maxTokens, ok := config["max_tokens"].(float64); ok {
		mc.MaxTokens = int(maxTokens)
	}
	if autoSummarize, ok := config["auto_summarize"].(bool); ok {
		mc.AutoSummarize = autoSummarize
	}
	if windowSize, ok := config["window_size"].(float64); ok {
		mc.WindowSize = int(windowSize)
	}

	if metadata, ok := config["metadata"].(map[string]interface{}); ok {
		mc.Metadata = make(map[string]string)
		for k, v := range metadata {
			if s, ok := v.(string); ok {
				mc.Metadata[k] = s
			}
		}
	}

	switch mc.Operation {
	case "store", "query", "summarize":
	default:
		return nil, fmt.Errorf("unknown memory operation: %s", mc.Operation)
	}

	return mc, nil
}

// Validate checks the memory config for correctness.
func (c *MemoryConfig) Validate() error {
	if c.Provider == "" {
		return fmt.Errorf("provider is required")
	}
	switch c.Operation {
	case "store", "query", "summarize":
	default:
		return fmt.Errorf("unknown operation: %s (must be store, query, or summarize)", c.Operation)
	}
	if c.TopK < 0 {
		return fmt.Errorf("top_k must be non-negative")
	}
	if c.MinScore < 0 || c.MinScore > 1 {
		return fmt.Errorf("min_score must be between 0 and 1")
	}
	return nil
}

// --- Local In-Memory Provider (default, useful for dev/testing) ---

// LocalProvider implements MemoryProvider with in-memory storage.
type LocalProvider struct {
	mu        sync.RWMutex
	documents map[string]*Document // id → document
	logger    *slog.Logger
}

// NewLocalProvider creates an in-memory vector store.
func NewLocalProvider(logger *slog.Logger) *LocalProvider {
	return &LocalProvider{
		documents: make(map[string]*Document),
		logger:    logger,
	}
}

func (p *LocalProvider) Name() string { return "local" }

func (p *LocalProvider) Store(_ context.Context, doc *Document) error {
	p.mu.Lock()
	defer p.mu.Unlock()

	if doc.ID == "" {
		doc.ID = uuid.New().String()
	}
	if doc.Embedding == nil {
		doc.Embedding = simpleEmbedding(doc.Content)
	}
	p.documents[doc.ID] = doc
	return nil
}

func (p *LocalProvider) Query(_ context.Context, query string, opts QueryOptions) ([]SearchResult, error) {
	p.mu.RLock()
	defer p.mu.RUnlock()

	queryEmb := simpleEmbedding(query)
	var results []SearchResult

	for _, doc := range p.documents {
		if opts.Namespace != "" && doc.Namespace != opts.Namespace {
			continue
		}

		if len(opts.MetadataFilter) > 0 {
			match := true
			for k, v := range opts.MetadataFilter {
				if doc.Metadata[k] != v {
					match = false
					break
				}
			}
			if !match {
				continue
			}
		}

		score := cosineSimilarity(queryEmb, doc.Embedding)
		if score >= opts.MinScore {
			results = append(results, SearchResult{Document: doc, Score: score})
		}
	}

	sort.Slice(results, func(i, j int) bool {
		return results[i].Score > results[j].Score
	})

	topK := opts.TopK
	if topK <= 0 {
		topK = 5
	}
	if len(results) > topK {
		results = results[:topK]
	}

	return results, nil
}

func (p *LocalProvider) Summarize(_ context.Context, namespace string, maxTokens int) (string, error) {
	p.mu.RLock()
	defer p.mu.RUnlock()

	var contents []string
	for _, doc := range p.documents {
		if namespace != "" && doc.Namespace != namespace {
			continue
		}
		contents = append(contents, doc.Content)
	}

	if len(contents) == 0 {
		return "", nil
	}

	summary := strings.Join(contents, "\n---\n")

	// Rough token estimation (4 chars ≈ 1 token)
	maxChars := maxTokens * 4
	if len(summary) > maxChars {
		summary = summary[:maxChars] + "..."
	}

	return summary, nil
}

func (p *LocalProvider) Delete(_ context.Context, id string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	delete(p.documents, id)
	return nil
}

// simpleEmbedding creates a basic bag-of-words embedding for testing.
func simpleEmbedding(text string) []float64 {
	words := strings.Fields(strings.ToLower(text))
	vocab := make(map[string]int)
	for _, w := range words {
		vocab[w]++
	}

	// Use a fixed-size hash-based embedding
	const dims = 128
	emb := make([]float64, dims)
	for word, count := range vocab {
		h := 0
		for _, c := range word {
			h = h*31 + int(c)
		}
		idx := abs(h) % dims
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

	return emb
}

func cosineSimilarity(a, b []float64) float64 {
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

func abs(x int) int {
	if x < 0 {
		return -x
	}
	return x
}

// --- PgVector Provider (placeholder for production use) ---

// PgVectorConfig configures the pgvector backend.
type PgVectorConfig struct {
	DatabaseURL    string `yaml:"database_url" json:"database_url"`
	TableName      string `yaml:"table_name" json:"table_name"`
	EmbeddingDims  int    `yaml:"embedding_dims" json:"embedding_dims"`
	DistanceMetric string `yaml:"distance_metric" json:"distance_metric"` // cosine, l2, inner_product
}

// PgVectorProvider implements MemoryProvider using PostgreSQL with pgvector.
type PgVectorProvider struct {
	config PgVectorConfig
	logger *slog.Logger
	// In production, this would hold a *pgxpool.Pool
	// For now, delegates to LocalProvider as a proof-of-concept
	local *LocalProvider
}

// NewPgVectorProvider creates a pgvector-backed memory provider.
func NewPgVectorProvider(config PgVectorConfig, logger *slog.Logger) *PgVectorProvider {
	if config.TableName == "" {
		config.TableName = "foundry_vectors"
	}
	if config.EmbeddingDims <= 0 {
		config.EmbeddingDims = 1536
	}
	if config.DistanceMetric == "" {
		config.DistanceMetric = "cosine"
	}
	return &PgVectorProvider{
		config: config,
		logger: logger,
		local:  NewLocalProvider(logger),
	}
}

func (p *PgVectorProvider) Name() string { return "pgvector" }

func (p *PgVectorProvider) Store(ctx context.Context, doc *Document) error {
	// Production: INSERT INTO table (id, content, namespace, embedding, metadata) VALUES (...)
	return p.local.Store(ctx, doc)
}

func (p *PgVectorProvider) Query(ctx context.Context, query string, opts QueryOptions) ([]SearchResult, error) {
	// Production: SELECT * FROM table ORDER BY embedding <=> $1 LIMIT $2
	return p.local.Query(ctx, query, opts)
}

func (p *PgVectorProvider) Summarize(ctx context.Context, namespace string, maxTokens int) (string, error) {
	return p.local.Summarize(ctx, namespace, maxTokens)
}

func (p *PgVectorProvider) Delete(ctx context.Context, id string) error {
	return p.local.Delete(ctx, id)
}

// ContextWindow manages automatic context window sizing and summarization.
type ContextWindow struct {
	mu          sync.Mutex
	messages    []WindowMessage
	maxMessages int
	maxTokens   int
}

// WindowMessage is a message in the context window.
type WindowMessage struct {
	Role    string    `json:"role"`
	Content string    `json:"content"`
	Tokens  int       `json:"tokens"`
	AddedAt time.Time `json:"added_at"`
}

// NewContextWindow creates a new sliding context window.
func NewContextWindow(maxMessages, maxTokens int) *ContextWindow {
	if maxMessages <= 0 {
		maxMessages = 100
	}
	if maxTokens <= 0 {
		maxTokens = 4096
	}
	return &ContextWindow{
		maxMessages: maxMessages,
		maxTokens:   maxTokens,
	}
}

// Add adds a message to the context window, evicting old ones if needed.
func (cw *ContextWindow) Add(role, content string) {
	cw.mu.Lock()
	defer cw.mu.Unlock()

	tokens := len(content) / 4 // rough estimate
	msg := WindowMessage{
		Role:    role,
		Content: content,
		Tokens:  tokens,
		AddedAt: time.Now().UTC(),
	}

	cw.messages = append(cw.messages, msg)

	// Evict oldest messages if over limits
	for len(cw.messages) > cw.maxMessages {
		cw.messages = cw.messages[1:]
	}

	totalTokens := 0
	for _, m := range cw.messages {
		totalTokens += m.Tokens
	}
	for totalTokens > cw.maxTokens && len(cw.messages) > 1 {
		totalTokens -= cw.messages[0].Tokens
		cw.messages = cw.messages[1:]
	}
}

// Messages returns all current messages.
func (cw *ContextWindow) Messages() []WindowMessage {
	cw.mu.Lock()
	defer cw.mu.Unlock()
	result := make([]WindowMessage, len(cw.messages))
	copy(result, cw.messages)
	return result
}

// TokenCount returns the total token count.
func (cw *ContextWindow) TokenCount() int {
	cw.mu.Lock()
	defer cw.mu.Unlock()
	total := 0
	for _, m := range cw.messages {
		total += m.Tokens
	}
	return total
}
