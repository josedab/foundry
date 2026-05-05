package memory

import (
	"context"
	"log/slog"
	"math"
	"sort"
	"strings"
	"sync"

	"github.com/google/uuid"
)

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
