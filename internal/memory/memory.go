// Package memory provides a RAG (Retrieval-Augmented Generation) integration
// with pluggable vector store backends for context memory in workflow steps.
//
// Domain logic is organized across files:
//   - memory.go: Core types (MemoryProvider, Document, QueryOptions), MemoryManager, and config
//   - local_provider.go: LocalProvider (in-memory vector store for dev/testing)
//   - pgvector_provider.go: PgVectorProvider (PostgreSQL with pgvector)
//   - context_window.go: ContextWindow for sliding window management
package memory

import (
	"context"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/foundry-ai/foundry/internal/configutil"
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

	mc.Provider = configutil.String(config, "provider", "local")

	mc.Operation = configutil.String(config, "operation", "")
	if mc.Operation == "" {
		return nil, fmt.Errorf("memory config requires 'operation' (store, query, summarize)")
	}

	mc.Namespace = configutil.String(config, "namespace", "")

	mc.TopK = configutil.Int(config, "top_k", mc.TopK)
	mc.MinScore = configutil.Float(config, "min_score", mc.MinScore)
	mc.MaxTokens = configutil.Int(config, "max_tokens", mc.MaxTokens)
	mc.AutoSummarize = configutil.Bool(config, "auto_summarize", false)
	mc.WindowSize = configutil.Int(config, "window_size", mc.WindowSize)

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
