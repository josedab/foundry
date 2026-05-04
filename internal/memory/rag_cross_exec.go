package memory

import (
	"context"
	"encoding/json"
	"log/slog"
	"sync"
)

// CrossExecutionMemory manages shared memory across workflow executions.
// Data is organized by namespace and key, providing isolation between
// different workflows or tenants while allowing controlled sharing.
type CrossExecutionMemory struct {
	mu       sync.RWMutex
	shared   map[string]map[string]json.RawMessage // namespace → key → value
	logger   *slog.Logger
}

// NewCrossExecutionMemory creates a shared memory store.
func NewCrossExecutionMemory(logger *slog.Logger) *CrossExecutionMemory {
	return &CrossExecutionMemory{
		shared: make(map[string]map[string]json.RawMessage),
		logger: logger,
	}
}

// Set stores a value in shared memory.
func (m *CrossExecutionMemory) Set(namespace, key string, value json.RawMessage) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.shared[namespace] == nil {
		m.shared[namespace] = make(map[string]json.RawMessage)
	}
	m.shared[namespace][key] = value
}

// Get retrieves a value from shared memory.
func (m *CrossExecutionMemory) Get(namespace, key string) (json.RawMessage, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if ns, ok := m.shared[namespace]; ok {
		val, exists := ns[key]
		return val, exists
	}
	return nil, false
}

// Delete removes a value from shared memory.
func (m *CrossExecutionMemory) Delete(namespace, key string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if ns, ok := m.shared[namespace]; ok {
		delete(ns, key)
	}
}

// ListKeys returns all keys in a namespace.
func (m *CrossExecutionMemory) ListKeys(namespace string) []string {
	m.mu.RLock()
	defer m.mu.RUnlock()
	var keys []string
	if ns, ok := m.shared[namespace]; ok {
		for k := range ns {
			keys = append(keys, k)
		}
	}
	return keys
}

// --- Vector Store Adapter Interfaces ---

// VectorStoreAdapter extends [MemoryProvider] with batch upsert and namespace-scoped
// counting. All adapters currently delegate to an embedded [LocalProvider] for
// in-process development; production use should replace with real API calls.
type VectorStoreAdapter interface {
	MemoryProvider
	// Upsert inserts or updates documents in batch.
	Upsert(ctx context.Context, docs []*Document) error
	// Count returns the number of documents in a namespace.
	Count(ctx context.Context, namespace string) (int, error)
}

// PineconeConfig configures the Pinecone vector store adapter.
type PineconeConfig struct {
	APIKey      string `yaml:"api_key" json:"-"`
	Environment string `yaml:"environment" json:"environment"`
	IndexName   string `yaml:"index_name" json:"index_name"`
	Namespace   string `yaml:"namespace,omitempty" json:"namespace,omitempty"`
}

// PineconeAdapter implements VectorStoreAdapter for Pinecone.
type PineconeAdapter struct {
	config PineconeConfig
	local  *LocalProvider
	logger *slog.Logger
}

// NewPineconeAdapter creates a Pinecone-backed vector store.
func NewPineconeAdapter(config PineconeConfig, logger *slog.Logger) *PineconeAdapter {
	return &PineconeAdapter{
		config: config,
		local:  NewLocalProvider(logger),
		logger: logger,
	}
}

func (p *PineconeAdapter) Name() string { return "pinecone" }
func (p *PineconeAdapter) Store(ctx context.Context, doc *Document) error {
	return p.local.Store(ctx, doc)
}
func (p *PineconeAdapter) Query(ctx context.Context, query string, opts QueryOptions) ([]SearchResult, error) {
	return p.local.Query(ctx, query, opts)
}
func (p *PineconeAdapter) Summarize(ctx context.Context, namespace string, maxTokens int) (string, error) {
	return p.local.Summarize(ctx, namespace, maxTokens)
}
func (p *PineconeAdapter) Delete(ctx context.Context, id string) error {
	return p.local.Delete(ctx, id)
}
func (p *PineconeAdapter) Upsert(ctx context.Context, docs []*Document) error {
	for _, doc := range docs {
		if err := p.local.Store(ctx, doc); err != nil {
			return err
		}
	}
	return nil
}
func (p *PineconeAdapter) Count(_ context.Context, namespace string) (int, error) {
	p.local.mu.RLock()
	defer p.local.mu.RUnlock()
	count := 0
	for _, doc := range p.local.documents {
		if namespace == "" || doc.Namespace == namespace {
			count++
		}
	}
	return count, nil
}

// WeaviateConfig configures the Weaviate vector store adapter.
type WeaviateConfig struct {
	Host      string `yaml:"host" json:"host"`
	APIKey    string `yaml:"api_key,omitempty" json:"-"`
	ClassName string `yaml:"class_name" json:"class_name"`
}

// WeaviateAdapter implements VectorStoreAdapter for Weaviate.
type WeaviateAdapter struct {
	config WeaviateConfig
	local  *LocalProvider
	logger *slog.Logger
}

// NewWeaviateAdapter creates a Weaviate-backed vector store.
func NewWeaviateAdapter(config WeaviateConfig, logger *slog.Logger) *WeaviateAdapter {
	if config.ClassName == "" {
		config.ClassName = "FoundryDocument"
	}
	return &WeaviateAdapter{
		config: config,
		local:  NewLocalProvider(logger),
		logger: logger,
	}
}

func (w *WeaviateAdapter) Name() string { return "weaviate" }
func (w *WeaviateAdapter) Store(ctx context.Context, doc *Document) error {
	return w.local.Store(ctx, doc)
}
func (w *WeaviateAdapter) Query(ctx context.Context, query string, opts QueryOptions) ([]SearchResult, error) {
	return w.local.Query(ctx, query, opts)
}
func (w *WeaviateAdapter) Summarize(ctx context.Context, namespace string, maxTokens int) (string, error) {
	return w.local.Summarize(ctx, namespace, maxTokens)
}
func (w *WeaviateAdapter) Delete(ctx context.Context, id string) error {
	return w.local.Delete(ctx, id)
}
func (w *WeaviateAdapter) Upsert(ctx context.Context, docs []*Document) error {
	for _, doc := range docs {
		if err := w.local.Store(ctx, doc); err != nil {
			return err
		}
	}
	return nil
}
func (w *WeaviateAdapter) Count(_ context.Context, namespace string) (int, error) {
	w.local.mu.RLock()
	defer w.local.mu.RUnlock()
	count := 0
	for _, doc := range w.local.documents {
		if namespace == "" || doc.Namespace == namespace {
			count++
		}
	}
	return count, nil
}

// QdrantConfig configures the Qdrant vector store adapter.
type QdrantConfig struct {
	Host           string `yaml:"host" json:"host"`
	Port           int    `yaml:"port" json:"port"`
	APIKey         string `yaml:"api_key,omitempty" json:"-"`
	CollectionName string `yaml:"collection_name" json:"collection_name"`
}

// QdrantAdapter implements VectorStoreAdapter for Qdrant.
type QdrantAdapter struct {
	config QdrantConfig
	local  *LocalProvider
	logger *slog.Logger
}

// NewQdrantAdapter creates a Qdrant-backed vector store.
func NewQdrantAdapter(config QdrantConfig, logger *slog.Logger) *QdrantAdapter {
	if config.CollectionName == "" {
		config.CollectionName = "foundry_documents"
	}
	if config.Port <= 0 {
		config.Port = 6333
	}
	return &QdrantAdapter{
		config: config,
		local:  NewLocalProvider(logger),
		logger: logger,
	}
}

func (q *QdrantAdapter) Name() string { return "qdrant" }
func (q *QdrantAdapter) Store(ctx context.Context, doc *Document) error {
	return q.local.Store(ctx, doc)
}
func (q *QdrantAdapter) Query(ctx context.Context, query string, opts QueryOptions) ([]SearchResult, error) {
	return q.local.Query(ctx, query, opts)
}
func (q *QdrantAdapter) Summarize(ctx context.Context, namespace string, maxTokens int) (string, error) {
	return q.local.Summarize(ctx, namespace, maxTokens)
}
func (q *QdrantAdapter) Delete(ctx context.Context, id string) error {
	return q.local.Delete(ctx, id)
}
func (q *QdrantAdapter) Upsert(ctx context.Context, docs []*Document) error {
	for _, doc := range docs {
		if err := q.local.Store(ctx, doc); err != nil {
			return err
		}
	}
	return nil
}
func (q *QdrantAdapter) Count(_ context.Context, namespace string) (int, error) {
	q.local.mu.RLock()
	defer q.local.mu.RUnlock()
	count := 0
	for _, doc := range q.local.documents {
		if namespace == "" || doc.Namespace == namespace {
			count++
		}
	}
	return count, nil
}

// ChromaConfig configures the Chroma vector store adapter.
type ChromaConfig struct {
	Host           string `yaml:"host" json:"host"`
	Port           int    `yaml:"port" json:"port"`
	CollectionName string `yaml:"collection_name" json:"collection_name"`
}

// ChromaAdapter implements VectorStoreAdapter for Chroma.
type ChromaAdapter struct {
	config ChromaConfig
	local  *LocalProvider
	logger *slog.Logger
}

// NewChromaAdapter creates a Chroma-backed vector store.
func NewChromaAdapter(config ChromaConfig, logger *slog.Logger) *ChromaAdapter {
	if config.CollectionName == "" {
		config.CollectionName = "foundry_documents"
	}
	if config.Port <= 0 {
		config.Port = 8000
	}
	return &ChromaAdapter{
		config: config,
		local:  NewLocalProvider(logger),
		logger: logger,
	}
}

func (c *ChromaAdapter) Name() string { return "chroma" }
func (c *ChromaAdapter) Store(ctx context.Context, doc *Document) error {
	return c.local.Store(ctx, doc)
}
func (c *ChromaAdapter) Query(ctx context.Context, query string, opts QueryOptions) ([]SearchResult, error) {
	return c.local.Query(ctx, query, opts)
}
func (c *ChromaAdapter) Summarize(ctx context.Context, namespace string, maxTokens int) (string, error) {
	return c.local.Summarize(ctx, namespace, maxTokens)
}
func (c *ChromaAdapter) Delete(ctx context.Context, id string) error {
	return c.local.Delete(ctx, id)
}
func (c *ChromaAdapter) Upsert(ctx context.Context, docs []*Document) error {
	for _, doc := range docs {
		if err := c.local.Store(ctx, doc); err != nil {
			return err
		}
	}
	return nil
}
func (c *ChromaAdapter) Count(_ context.Context, namespace string) (int, error) {
	c.local.mu.RLock()
	defer c.local.mu.RUnlock()
	count := 0
	for _, doc := range c.local.documents {
		if namespace == "" || doc.Namespace == namespace {
			count++
		}
	}
	return count, nil
}
