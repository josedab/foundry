package memory

import (
	"context"
	"log/slog"
)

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
