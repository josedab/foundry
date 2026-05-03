package memory

import (
	"context"
	"log/slog"
	"testing"
	"time"
)

func TestChunkDocument_Fixed(t *testing.T) {
	content := "This is a test document that should be chunked into multiple pieces for testing purposes."
	chunks := ChunkDocument(content, "doc1", ChunkConfig{Strategy: ChunkFixed, MaxTokens: 5, Overlap: 1})
	if len(chunks) == 0 {
		t.Fatal("expected chunks")
	}
	for _, c := range chunks {
		if c.DocumentID != "doc1" {
			t.Errorf("expected doc1, got %s", c.DocumentID)
		}
	}
}

func TestChunkDocument_Sentence(t *testing.T) {
	content := "First sentence. Second sentence! Third sentence?"
	chunks := ChunkDocument(content, "doc1", ChunkConfig{Strategy: ChunkSentence, MaxTokens: 512})
	if len(chunks) != 3 {
		t.Errorf("expected 3 chunks, got %d", len(chunks))
	}
}

func TestChunkDocument_Paragraph(t *testing.T) {
	content := "First paragraph.\n\nSecond paragraph.\n\nThird paragraph."
	chunks := ChunkDocument(content, "doc1", ChunkConfig{Strategy: ChunkParagraph, MaxTokens: 512})
	if len(chunks) != 3 {
		t.Errorf("expected 3 chunks, got %d", len(chunks))
	}
}

func TestChunkDocument_Empty(t *testing.T) {
	chunks := ChunkDocument("", "doc1", DefaultChunkConfig())
	if len(chunks) != 0 {
		t.Errorf("expected 0 chunks for empty content, got %d", len(chunks))
	}
}

func TestLocalEmbeddingProvider(t *testing.T) {
	ep := NewLocalEmbeddingProvider(128)
	if ep.Name() != "local" {
		t.Errorf("expected local, got %s", ep.Name())
	}
	if ep.Dimensions() != 128 {
		t.Errorf("expected 128, got %d", ep.Dimensions())
	}
	embeddings, err := ep.Embed(context.Background(), []string{"hello world", "goodbye"})
	if err != nil {
		t.Fatal(err)
	}
	if len(embeddings) != 2 {
		t.Errorf("expected 2 embeddings, got %d", len(embeddings))
	}
}

func TestRAGPipeline_IngestAndRetrieve(t *testing.T) {
	mgr := NewMemoryManager(slog.Default())
	local := NewLocalProvider(slog.Default())
	mgr.RegisterProvider(local)

	embedder := NewLocalEmbeddingProvider(128)
	pipeline := NewRAGPipeline(mgr, embedder, slog.Default())
	ctx := context.Background()

	docID, err := pipeline.Ingest(ctx, "local", "Paris is the capital of France. It is known for the Eiffel Tower.", "geo", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	if docID == "" {
		t.Fatal("expected doc ID")
	}

	results, err := pipeline.Retrieve(ctx, "local", "capital of France", "geo", 5, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(results) == 0 {
		t.Fatal("expected results")
	}
}

func TestRAGPipeline_IngestEmpty(t *testing.T) {
	mgr := NewMemoryManager(slog.Default())
	embedder := NewLocalEmbeddingProvider(128)
	pipeline := NewRAGPipeline(mgr, embedder, slog.Default())
	_, err := pipeline.Ingest(context.Background(), "local", "", "ns", nil, 0)
	if err == nil {
		t.Error("expected error for empty content")
	}
}

func TestRAGPipeline_RetrieveEmpty(t *testing.T) {
	mgr := NewMemoryManager(slog.Default())
	embedder := NewLocalEmbeddingProvider(128)
	pipeline := NewRAGPipeline(mgr, embedder, slog.Default())
	_, err := pipeline.Retrieve(context.Background(), "local", "", "ns", 5, 0)
	if err == nil {
		t.Error("expected error for empty query")
	}
}

func TestRAGPipeline_DeleteDocument(t *testing.T) {
	mgr := NewMemoryManager(slog.Default())
	local := NewLocalProvider(slog.Default())
	mgr.RegisterProvider(local)

	embedder := NewLocalEmbeddingProvider(128)
	pipeline := NewRAGPipeline(mgr, embedder, slog.Default())
	ctx := context.Background()

	docID, err := pipeline.Ingest(ctx, "local", "test content for deletion", "ns", nil, 0)
	if err != nil {
		t.Fatal(err)
	}

	err = pipeline.DeleteDocument(ctx, "local", docID)
	if err != nil {
		t.Fatal(err)
	}
}

func TestRAGPipeline_CleanupExpired(t *testing.T) {
	mgr := NewMemoryManager(slog.Default())
	local := NewLocalProvider(slog.Default())
	mgr.RegisterProvider(local)

	embedder := NewLocalEmbeddingProvider(128)
	pipeline := NewRAGPipeline(mgr, embedder, slog.Default())
	pipeline.SetTTLConfig(TTLConfig{DefaultTTL: 1 * time.Millisecond, MaxTTL: 1 * time.Hour})
	ctx := context.Background()

	_, err := pipeline.Ingest(ctx, "local", "expiring content", "ns", nil, 1*time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}

	time.Sleep(10 * time.Millisecond)
	count := pipeline.CleanupExpired(ctx, "local")
	if count != 1 {
		t.Errorf("expected 1 expired doc, got %d", count)
	}
}

func TestRAGPipeline_NamespacePrefix(t *testing.T) {
	mgr := NewMemoryManager(slog.Default())
	local := NewLocalProvider(slog.Default())
	mgr.RegisterProvider(local)

	embedder := NewLocalEmbeddingProvider(128)
	pipeline := NewRAGPipeline(mgr, embedder, slog.Default())
	pipeline.SetNamespaceConfig(NamespaceConfig{Prefix: "tenant1", IsolationMode: "strict"})
	ctx := context.Background()

	_, err := pipeline.Ingest(ctx, "local", "namespaced content", "docs", nil, 0)
	if err != nil {
		t.Fatal(err)
	}

	results, err := pipeline.Retrieve(ctx, "local", "namespaced", "docs", 5, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(results) == 0 {
		t.Fatal("expected results in namespaced query")
	}
}

func TestCrossExecutionMemory(t *testing.T) {
	mem := NewCrossExecutionMemory(slog.Default())
	mem.Set("ns1", "key1", []byte(`"value1"`))

	val, ok := mem.Get("ns1", "key1")
	if !ok {
		t.Fatal("expected key to exist")
	}
	if string(val) != `"value1"` {
		t.Errorf("expected value1, got %s", string(val))
	}

	keys := mem.ListKeys("ns1")
	if len(keys) != 1 {
		t.Errorf("expected 1 key, got %d", len(keys))
	}

	mem.Delete("ns1", "key1")
	_, ok = mem.Get("ns1", "key1")
	if ok {
		t.Error("expected key to be deleted")
	}
}

func TestCrossExecutionMemory_NonexistentNamespace(t *testing.T) {
	mem := NewCrossExecutionMemory(slog.Default())
	_, ok := mem.Get("nonexistent", "key")
	if ok {
		t.Error("expected key not found")
	}
	keys := mem.ListKeys("nonexistent")
	if len(keys) != 0 {
		t.Errorf("expected 0 keys, got %d", len(keys))
	}
}

func TestVectorStoreAdapters(t *testing.T) {
	ctx := context.Background()
	adapters := []VectorStoreAdapter{
		NewPineconeAdapter(PineconeConfig{}, slog.Default()),
		NewWeaviateAdapter(WeaviateConfig{}, slog.Default()),
		NewQdrantAdapter(QdrantConfig{}, slog.Default()),
		NewChromaAdapter(ChromaConfig{}, slog.Default()),
	}
	expectedNames := []string{"pinecone", "weaviate", "qdrant", "chroma"}

	for i, adapter := range adapters {
		t.Run(expectedNames[i], func(t *testing.T) {
			if adapter.Name() != expectedNames[i] {
				t.Errorf("expected %s, got %s", expectedNames[i], adapter.Name())
			}
			err := adapter.Store(ctx, &Document{ID: "1", Content: "test"})
			if err != nil {
				t.Fatal(err)
			}
			err = adapter.Upsert(ctx, []*Document{{ID: "2", Content: "test2"}})
			if err != nil {
				t.Fatal(err)
			}
			count, err := adapter.Count(ctx, "")
			if err != nil {
				t.Fatal(err)
			}
			if count < 2 {
				t.Errorf("expected at least 2, got %d", count)
			}
			results, err := adapter.Query(ctx, "test", QueryOptions{TopK: 5})
			if err != nil {
				t.Fatal(err)
			}
			if len(results) == 0 {
				t.Error("expected results")
			}
		})
	}
}

func TestParseRAGConfig(t *testing.T) {
	cfg, err := ParseRAGConfig(map[string]interface{}{
		"operation": "ingest",
		"provider":  "pinecone",
		"namespace": "test",
		"top_k":     float64(10),
	})
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Provider != "pinecone" {
		t.Errorf("expected pinecone, got %s", cfg.Provider)
	}
	if cfg.Operation != "ingest" {
		t.Errorf("expected ingest, got %s", cfg.Operation)
	}
}

func TestParseRAGConfig_InvalidOperation(t *testing.T) {
	_, err := ParseRAGConfig(map[string]interface{}{
		"operation": "invalid",
	})
	if err == nil {
		t.Error("expected error for invalid operation")
	}
}

func TestOllamaEmbeddingProvider_Defaults(t *testing.T) {
	ep := NewOllamaEmbeddingProvider("", "", 0)
	if ep.Name() != "ollama" {
		t.Errorf("expected ollama, got %s", ep.Name())
	}
	if ep.Dimensions() != 768 {
		t.Errorf("expected 768, got %d", ep.Dimensions())
	}
}
