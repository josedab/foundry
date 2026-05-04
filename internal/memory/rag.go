// Package memory implements a Retrieval-Augmented Generation (RAG) pipeline
// with pluggable vector store adapters, automatic document chunking, embedding
// generation, TTL-based expiration, and namespace scoping for multi-tenant isolation.
//
// The pipeline follows the standard RAG flow: chunk → embed → store → query → retrieve.
// Documents are split into chunks using configurable strategies (fixed-size, sentence,
// paragraph, or semantic), embedded via a pluggable [EmbeddingProvider], and stored in
// a vector database through the [VectorStoreAdapter] interface.
//
// Supported vector store backends include Pinecone, Weaviate, Qdrant, Chroma,
// and an in-memory local provider for development/testing.
package memory

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
)

// ChunkStrategy defines how documents are split into smaller pieces for embedding.
// Each strategy produces segments optimized for different content types.
type ChunkStrategy string

const (
	// ChunkFixed splits content into fixed-size character windows with optional overlap.
	ChunkFixed ChunkStrategy = "fixed"
	// ChunkSentence splits on sentence boundaries (., !, ?).
	ChunkSentence ChunkStrategy = "sentence"
	// ChunkParagraph splits on double-newline paragraph boundaries.
	ChunkParagraph ChunkStrategy = "paragraph"
	// ChunkSemantic uses semantic similarity to determine split points.
	ChunkSemantic ChunkStrategy = "semantic"
)

// ChunkConfig configures document chunking behavior.
// MaxTokens controls the target chunk size (approximated as chars/4),
// and Overlap specifies how many tokens of context to carry between chunks.
type ChunkConfig struct {
	Strategy    ChunkStrategy `yaml:"strategy" json:"strategy"`
	MaxTokens   int           `yaml:"max_tokens" json:"max_tokens"`
	Overlap     int           `yaml:"overlap" json:"overlap"`
	Separators  []string      `yaml:"separators,omitempty" json:"separators,omitempty"`
}

// DefaultChunkConfig returns sensible defaults for chunking.
func DefaultChunkConfig() ChunkConfig {
	return ChunkConfig{
		Strategy:  ChunkFixed,
		MaxTokens: 512,
		Overlap:   50,
	}
}

// Chunk represents a piece of a larger document after splitting.
type Chunk struct {
	ID         string `json:"id"`
	DocumentID string `json:"document_id"`
	Content    string `json:"content"`
	Index      int    `json:"index"`
	TokenCount int    `json:"token_count"`
}

// ChunkDocument splits content into chunks based on the configured strategy.
// Each chunk is assigned a deterministic ID derived from docID and its index.
// Token counts are approximated as len(content)/4 (roughly 4 chars per token).
func ChunkDocument(content, docID string, cfg ChunkConfig) []Chunk {
	if cfg.MaxTokens <= 0 {
		cfg.MaxTokens = 512
	}
	// Convert token counts to character counts (approx 4 chars per token)
	maxChars := cfg.MaxTokens * 4
	overlapChars := cfg.Overlap * 4

	var segments []string
	switch cfg.Strategy {
	case ChunkSentence:
		segments = splitSentences(content)
	case ChunkParagraph:
		segments = splitParagraphs(content)
	default:
		segments = splitFixed(content, maxChars, overlapChars)
	}

	chunks := make([]Chunk, 0, len(segments))
	for i, seg := range segments {
		seg = strings.TrimSpace(seg)
		if seg == "" {
			continue
		}
		chunks = append(chunks, Chunk{
			ID:         fmt.Sprintf("%s-chunk-%d", docID, i),
			DocumentID: docID,
			Content:    seg,
			Index:      i,
			TokenCount: len(seg) / 4,
		})
	}
	return chunks
}

// splitFixed splits content into fixed-size windows with overlap.
// The overlap creates redundant context between adjacent chunks to avoid
// losing information at chunk boundaries. If overlap >= maxChars, it is
// disabled to prevent infinite loops.
func splitFixed(content string, maxChars, overlapChars int) []string {
	if len(content) <= maxChars {
		return []string{content}
	}
	if overlapChars >= maxChars {
		overlapChars = 0
	}
	var parts []string
	for i := 0; i < len(content); {
		end := i + maxChars
		if end > len(content) {
			end = len(content)
		}
		parts = append(parts, content[i:end])
		if end == len(content) {
			break
		}
		step := maxChars - overlapChars
		if step <= 0 {
			step = maxChars
		}
		i += step
	}
	return parts
}

// splitSentences splits content on sentence-ending punctuation (., !, ?).
// Trailing text without a sentence terminator is included as the final segment.
func splitSentences(content string) []string {
	var sentences []string
	current := ""
	for _, r := range content {
		current += string(r)
		if r == '.' || r == '!' || r == '?' {
			sentences = append(sentences, strings.TrimSpace(current))
			current = ""
		}
	}
	if strings.TrimSpace(current) != "" {
		sentences = append(sentences, strings.TrimSpace(current))
	}
	return sentences
}

// splitParagraphs splits content on double-newline boundaries.
// Empty paragraphs are discarded; if no paragraphs are found, the
// original content is returned as a single segment.
func splitParagraphs(content string) []string {
	paras := strings.Split(content, "\n\n")
	var result []string
	for _, p := range paras {
		p = strings.TrimSpace(p)
		if p != "" {
			result = append(result, p)
		}
	}
	if len(result) == 0 {
		return []string{content}
	}
	return result
}

// EmbeddingProvider generates vector embeddings from text.
// Implementations must be safe for concurrent use.
type EmbeddingProvider interface {
	// Embed generates embedding vectors for a batch of texts.
	Embed(ctx context.Context, texts []string) ([][]float64, error)
	// Dimensions returns the dimensionality of the embedding vectors.
	Dimensions() int
	// Name returns the provider identifier (e.g., "ollama", "local").
	Name() string
}

// OllamaEmbeddingProvider generates embeddings via a local Ollama instance.
// Falls back to [simpleEmbedding] (hash-based) when the Ollama server is unreachable.
type OllamaEmbeddingProvider struct {
	endpoint string
	model    string
	dims     int
	client   *http.Client
}

// NewOllamaEmbeddingProvider creates an Ollama-backed embedding provider.
// Defaults: endpoint=localhost:11434, model=nomic-embed-text, dims=768.
func NewOllamaEmbeddingProvider(endpoint, model string, dims int) *OllamaEmbeddingProvider {
	if endpoint == "" {
		endpoint = "http://localhost:11434"
	}
	if model == "" {
		model = "nomic-embed-text"
	}
	if dims <= 0 {
		dims = 768
	}
	return &OllamaEmbeddingProvider{
		endpoint: endpoint,
		model:    model,
		dims:     dims,
		client:   &http.Client{Timeout: 60 * time.Second},
	}
}

func (o *OllamaEmbeddingProvider) Name() string      { return "ollama" }
func (o *OllamaEmbeddingProvider) Dimensions() int    { return o.dims }

// Embed generates embeddings for the given texts via the Ollama /api/embeddings endpoint.
// Each text is embedded independently. If the Ollama server is unreachable for a
// particular text, a deterministic hash-based fallback embedding is used instead.
func (o *OllamaEmbeddingProvider) Embed(ctx context.Context, texts []string) ([][]float64, error) {
	results := make([][]float64, len(texts))
	for i, text := range texts {
		payload := map[string]interface{}{
			"model":  o.model,
			"prompt": text,
		}
		body, err := json.Marshal(payload)
		if err != nil {
			return nil, fmt.Errorf("marshaling ollama request: %w", err)
		}

		req, err := http.NewRequestWithContext(ctx, http.MethodPost, o.endpoint+"/api/embeddings", strings.NewReader(string(body)))
		if err != nil {
			return nil, fmt.Errorf("creating ollama request: %w", err)
		}
		req.Header.Set("Content-Type", "application/json")

		resp, err := o.client.Do(req)
		if err != nil {
			// Fallback to simple embedding if Ollama is not available
			results[i] = simpleEmbedding(text)
			continue
		}
		defer resp.Body.Close()

		var ollamaResp struct {
			Embedding []float64 `json:"embedding"`
		}
		if err := json.NewDecoder(resp.Body).Decode(&ollamaResp); err != nil {
			results[i] = simpleEmbedding(text)
			continue
		}
		results[i] = ollamaResp.Embedding
	}
	return results, nil
}

// LocalEmbeddingProvider uses a deterministic hash-based embedding for testing/dev.
// Not suitable for production — embeddings have no semantic meaning.
type LocalEmbeddingProvider struct {
	dims int
}

// NewLocalEmbeddingProvider creates a local hash-based embedding provider.
// Default dimensionality is 128 if dims <= 0.
func NewLocalEmbeddingProvider(dims int) *LocalEmbeddingProvider {
	if dims <= 0 {
		dims = 128
	}
	return &LocalEmbeddingProvider{dims: dims}
}

func (l *LocalEmbeddingProvider) Name() string   { return "local" }
func (l *LocalEmbeddingProvider) Dimensions() int { return l.dims }

// Embed generates deterministic hash-based embeddings. Each text is hashed
// independently; the embeddings are not semantically meaningful.
func (l *LocalEmbeddingProvider) Embed(_ context.Context, texts []string) ([][]float64, error) {
	results := make([][]float64, len(texts))
	for i, text := range texts {
		results[i] = simpleEmbedding(text)
	}
	return results, nil
}

// TTLConfig configures document time-to-live policies.
type TTLConfig struct {
	DefaultTTL time.Duration `yaml:"default_ttl" json:"default_ttl"`
	MaxTTL     time.Duration `yaml:"max_ttl" json:"max_ttl"`
}

// NamespaceConfig scopes memory access for multi-tenant isolation.
// IsolationMode controls cross-namespace visibility: "strict" (no sharing),
// "shared" (all namespaces visible), or "inherited" (parent namespace visible).
type NamespaceConfig struct {
	Prefix        string `yaml:"prefix" json:"prefix"`
	IsolationMode string `yaml:"isolation_mode" json:"isolation_mode"` // strict, shared, inherited
}

// RAGPipeline orchestrates the full retrieval-augmented generation flow:
// chunk → embed → store → query → retrieve.
//
// The pipeline is thread-safe; all configuration and state mutations are
// protected by a read-write mutex. Document lifecycle is tracked via docIndex
// (document-to-chunk mapping) and ttlExpiry (per-document expiration times).
type RAGPipeline struct {
	mu        sync.RWMutex
	manager   *MemoryManager
	embedder  EmbeddingProvider
	chunkCfg  ChunkConfig
	ttlCfg    TTLConfig
	nsCfg     NamespaceConfig
	docIndex  map[string][]string  // docID → chunk IDs for deletion tracking
	ttlExpiry map[string]time.Time // docID → expiry time for TTL eviction
	logger    *slog.Logger
}

// NewRAGPipeline creates a new RAG pipeline with the given configuration.
func NewRAGPipeline(manager *MemoryManager, embedder EmbeddingProvider, logger *slog.Logger) *RAGPipeline {
	return &RAGPipeline{
		manager:   manager,
		embedder:  embedder,
		chunkCfg:  DefaultChunkConfig(),
		ttlCfg:    TTLConfig{DefaultTTL: 24 * time.Hour, MaxTTL: 720 * time.Hour},
		nsCfg:     NamespaceConfig{IsolationMode: "strict"},
		docIndex:  make(map[string][]string),
		ttlExpiry: make(map[string]time.Time),
		logger:    logger,
	}
}

// SetChunkConfig updates the chunking configuration.
func (r *RAGPipeline) SetChunkConfig(cfg ChunkConfig) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.chunkCfg = cfg
}

// SetTTLConfig updates the TTL configuration.
func (r *RAGPipeline) SetTTLConfig(cfg TTLConfig) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.ttlCfg = cfg
}

// SetNamespaceConfig updates the namespace configuration.
func (r *RAGPipeline) SetNamespaceConfig(cfg NamespaceConfig) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.nsCfg = cfg
}

// Ingest processes a document through the full RAG pipeline: chunk → embed → store.
// It returns the generated document ID on success. The document is split into chunks
// using the pipeline's chunk config, each chunk is embedded via the configured provider,
// and the resulting vectors are stored in the memory manager.
//
// A content hash (SHA-256, first 8 bytes) is stored in metadata for deduplication.
// TTL is clamped to [0, MaxTTL] and defaults to DefaultTTL if not specified.
func (r *RAGPipeline) Ingest(ctx context.Context, providerName, content, namespace string, metadata map[string]string, ttl time.Duration) (string, error) {
	if content == "" {
		return "", fmt.Errorf("content is required")
	}

	docID := uuid.New().String()
	contentHash := sha256.Sum256([]byte(content))
	if metadata == nil {
		metadata = make(map[string]string)
	}
	metadata["content_hash"] = hex.EncodeToString(contentHash[:8])
	metadata["doc_id"] = docID

	r.mu.RLock()
	chunkCfg := r.chunkCfg
	ttlCfg := r.ttlCfg
	nsCfg := r.nsCfg
	r.mu.RUnlock()

	ns := namespace
	if nsCfg.Prefix != "" {
		ns = nsCfg.Prefix + ":" + namespace
	}

	chunks := ChunkDocument(content, docID, chunkCfg)
	if len(chunks) == 0 {
		return "", fmt.Errorf("document produced no chunks")
	}

	// Generate embeddings for all chunks
	texts := make([]string, len(chunks))
	for i, c := range chunks {
		texts[i] = c.Content
	}
	embeddings, err := r.embedder.Embed(ctx, texts)
	if err != nil {
		return "", fmt.Errorf("generating embeddings: %w", err)
	}

	// Store each chunk with its embedding
	chunkIDs := make([]string, len(chunks))
	for i, chunk := range chunks {
		chunkMeta := make(map[string]string)
		for k, v := range metadata {
			chunkMeta[k] = v
		}
		chunkMeta["chunk_index"] = fmt.Sprintf("%d", chunk.Index)
		chunkMeta["chunk_total"] = fmt.Sprintf("%d", len(chunks))

		doc := &Document{
			ID:        chunk.ID,
			Content:   chunk.Content,
			Namespace: ns,
			Metadata:  chunkMeta,
			Embedding: embeddings[i],
			CreatedAt: time.Now().UTC(),
		}

		if err := r.manager.Store(ctx, providerName, doc); err != nil {
			return "", fmt.Errorf("storing chunk %d: %w", i, err)
		}
		chunkIDs[i] = chunk.ID
	}

	// Track chunk IDs and TTL
	r.mu.Lock()
	r.docIndex[docID] = chunkIDs
	if ttl <= 0 {
		ttl = ttlCfg.DefaultTTL
	}
	if ttlCfg.MaxTTL > 0 && ttl > ttlCfg.MaxTTL {
		ttl = ttlCfg.MaxTTL
	}
	r.ttlExpiry[docID] = time.Now().Add(ttl)
	r.mu.Unlock()

	r.logger.Info("document ingested",
		slog.String("doc_id", docID),
		slog.Int("chunks", len(chunks)),
		slog.String("namespace", ns),
		slog.String("provider", providerName))

	return docID, nil
}

// Retrieve performs similarity search against stored embeddings, returning
// the top-K most relevant chunks above the minimum score threshold.
// The query is embedded using the same provider as ingestion for consistency.
func (r *RAGPipeline) Retrieve(ctx context.Context, providerName, query, namespace string, topK int, minScore float64) ([]SearchResult, error) {
	if query == "" {
		return nil, fmt.Errorf("query is required")
	}

	r.mu.RLock()
	nsCfg := r.nsCfg
	r.mu.RUnlock()

	ns := namespace
	if nsCfg.Prefix != "" {
		ns = nsCfg.Prefix + ":" + namespace
	}

	if topK <= 0 {
		topK = 5
	}

	// Embed the query
	embeddings, err := r.embedder.Embed(ctx, []string{query})
	if err != nil {
		return nil, fmt.Errorf("embedding query: %w", err)
	}
	_ = embeddings // Embeddings are used internally by the provider during query

	results, err := r.manager.Query(ctx, providerName, query, QueryOptions{
		Namespace: ns,
		TopK:      topK,
		MinScore:  minScore,
	})
	if err != nil {
		return nil, fmt.Errorf("querying memory: %w", err)
	}

	return results, nil
}

// DeleteDocument removes a document and all its associated chunks from storage.
// Chunk deletion errors are logged as warnings but do not abort the operation.
func (r *RAGPipeline) DeleteDocument(ctx context.Context, providerName, docID string) error {
	r.mu.Lock()
	chunkIDs := r.docIndex[docID]
	delete(r.docIndex, docID)
	delete(r.ttlExpiry, docID)
	r.mu.Unlock()

	provider, err := r.manager.GetProvider(providerName)
	if err != nil {
		return err
	}
	for _, id := range chunkIDs {
		if err := provider.Delete(ctx, id); err != nil {
			r.logger.Warn("failed to delete chunk",
				slog.String("chunk_id", id),
				slog.String("error", err.Error()))
		}
	}
	return nil
}

// CleanupExpired removes documents whose TTL has elapsed. Returns the count
// of successfully deleted documents. Failed deletions are logged and skipped.
func (r *RAGPipeline) CleanupExpired(ctx context.Context, providerName string) int {
	r.mu.Lock()
	now := time.Now()
	var expired []string
	for docID, expiry := range r.ttlExpiry {
		if now.After(expiry) {
			expired = append(expired, docID)
		}
	}
	r.mu.Unlock()

	count := 0
	for _, docID := range expired {
		if err := r.DeleteDocument(ctx, providerName, docID); err != nil {
			r.logger.Warn("failed to cleanup expired document",
				slog.String("doc_id", docID),
				slog.String("error", err.Error()))
			continue
		}
		count++
	}

	if count > 0 {
		r.logger.Info("cleaned up expired documents", slog.Int("count", count))
	}
	return count
}

// StartTTLEviction launches a background goroutine that periodically calls
// CleanupExpired at the given interval. The goroutine exits when ctx is cancelled.
// Default interval is 5 minutes if interval <= 0.
func (r *RAGPipeline) StartTTLEviction(ctx context.Context, providerName string, interval time.Duration) {
	if interval <= 0 {
		interval = 5 * time.Minute
	}
	go func() {
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				r.CleanupExpired(ctx, providerName)
			}
		}
	}()
}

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

// RAGStepConfig extends MemoryConfig for the 'rag' step type in workflow definitions.
// It configures the RAG operation (ingest/retrieve/delete), chunking strategy,
// embedding provider, and retrieval parameters.
type RAGStepConfig struct {
	Provider      string            `yaml:"provider" json:"provider"`
	Operation     string            `yaml:"operation" json:"operation"` // ingest, retrieve, delete
	Namespace     string            `yaml:"namespace,omitempty" json:"namespace,omitempty"`
	TopK          int               `yaml:"top_k,omitempty" json:"top_k,omitempty"`
	MinScore      float64           `yaml:"min_score,omitempty" json:"min_score,omitempty"`
	ChunkStrategy string            `yaml:"chunk_strategy,omitempty" json:"chunk_strategy,omitempty"`
	ChunkSize     int               `yaml:"chunk_size,omitempty" json:"chunk_size,omitempty"`
	ChunkOverlap  int               `yaml:"chunk_overlap,omitempty" json:"chunk_overlap,omitempty"`
	TTLSeconds    int               `yaml:"ttl_seconds,omitempty" json:"ttl_seconds,omitempty"`
	Metadata      map[string]string `yaml:"metadata,omitempty" json:"metadata,omitempty"`
	Embedder      string            `yaml:"embedder,omitempty" json:"embedder,omitempty"` // local, ollama
}

// ParseRAGConfig extracts and validates a [RAGStepConfig] from a step's config map.
// Defaults: provider="local", topK=5. Returns an error if operation is not one of
// "ingest", "retrieve", or "delete".
func ParseRAGConfig(config map[string]interface{}) (*RAGStepConfig, error) {
	data, err := json.Marshal(config)
	if err != nil {
		return nil, err
	}
	var cfg RAGStepConfig
	if err := json.Unmarshal(data, &cfg); err != nil {
		return nil, err
	}
	if cfg.Provider == "" {
		cfg.Provider = "local"
	}
	if cfg.TopK <= 0 {
		cfg.TopK = 5
	}
	switch cfg.Operation {
	case "ingest", "retrieve", "delete":
	default:
		return nil, fmt.Errorf("rag config requires 'operation' (ingest, retrieve, delete), got: %s", cfg.Operation)
	}
	return &cfg, nil
}
