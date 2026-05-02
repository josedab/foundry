package memory

import (
	"context"
	"log/slog"
	"testing"
)

func TestLocalProviderStoreAndQuery(t *testing.T) {
	p := NewLocalProvider(slog.Default())
	ctx := context.Background()

	docs := []*Document{
		{ID: "1", Content: "Paris is the capital of France", Namespace: "geo"},
		{ID: "2", Content: "Berlin is the capital of Germany", Namespace: "geo"},
		{ID: "3", Content: "Go is a programming language", Namespace: "tech"},
	}

	for _, doc := range docs {
		if err := p.Store(ctx, doc); err != nil {
			t.Fatal(err)
		}
	}

	// Query for France-related content
	results, err := p.Query(ctx, "capital of France", QueryOptions{
		TopK:      2,
		Namespace: "geo",
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(results) == 0 {
		t.Fatal("expected at least one result")
	}
	if results[0].Document.ID != "1" {
		t.Errorf("expected Paris doc first, got %s", results[0].Document.ID)
	}

	// Query with namespace filter
	results, err = p.Query(ctx, "programming", QueryOptions{
		Namespace: "tech",
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(results) != 1 {
		t.Errorf("expected 1 tech result, got %d", len(results))
	}
}

func TestLocalProviderDelete(t *testing.T) {
	p := NewLocalProvider(slog.Default())
	ctx := context.Background()

	doc := &Document{ID: "1", Content: "test"}
	_ = p.Store(ctx, doc)
	_ = p.Delete(ctx, "1")

	results, _ := p.Query(ctx, "test", QueryOptions{})
	if len(results) != 0 {
		t.Error("expected no results after delete")
	}
}

func TestLocalProviderSummarize(t *testing.T) {
	p := NewLocalProvider(slog.Default())
	ctx := context.Background()

	_ = p.Store(ctx, &Document{ID: "1", Content: "Hello world", Namespace: "ns1"})
	_ = p.Store(ctx, &Document{ID: "2", Content: "Goodbye world", Namespace: "ns1"})

	summary, err := p.Summarize(ctx, "ns1", 1000)
	if err != nil {
		t.Fatal(err)
	}
	if summary == "" {
		t.Error("expected non-empty summary")
	}
}

func TestMemoryManager(t *testing.T) {
	mgr := NewMemoryManager(slog.Default())
	local := NewLocalProvider(slog.Default())
	mgr.RegisterProvider(local)

	ctx := context.Background()

	err := mgr.Store(ctx, "local", &Document{
		Content:   "test document",
		Namespace: "test",
	})
	if err != nil {
		t.Fatal(err)
	}

	results, err := mgr.Query(ctx, "local", "test", QueryOptions{Namespace: "test"})
	if err != nil {
		t.Fatal(err)
	}
	if len(results) == 0 {
		t.Error("expected results")
	}

	_, err = mgr.GetProvider("nonexistent")
	if err == nil {
		t.Error("expected error for nonexistent provider")
	}
}

func TestParseConfig(t *testing.T) {
	config := map[string]interface{}{
		"provider":  "local",
		"operation": "query",
		"namespace": "test",
		"top_k":     float64(10),
		"min_score": 0.5,
	}

	mc, err := ParseConfig(config)
	if err != nil {
		t.Fatal(err)
	}
	if mc.Provider != "local" {
		t.Errorf("expected local, got %s", mc.Provider)
	}
	if mc.Operation != "query" {
		t.Errorf("expected query, got %s", mc.Operation)
	}
	if mc.TopK != 10 {
		t.Errorf("expected 10, got %d", mc.TopK)
	}
}

func TestParseConfigErrors(t *testing.T) {
	_, err := ParseConfig(map[string]interface{}{})
	if err == nil {
		t.Error("expected error for missing operation")
	}

	_, err = ParseConfig(map[string]interface{}{
		"operation": "invalid",
	})
	if err == nil {
		t.Error("expected error for invalid operation")
	}
}

func TestContextWindow(t *testing.T) {
	cw := NewContextWindow(5, 1000)

	for i := 0; i < 10; i++ {
		cw.Add("user", "message content here")
	}

	msgs := cw.Messages()
	if len(msgs) != 5 {
		t.Errorf("expected 5 messages after eviction, got %d", len(msgs))
	}
}

func TestContextWindowTokenLimit(t *testing.T) {
	cw := NewContextWindow(100, 100) // 100 tokens max

	// Each message is ~6 tokens (24 chars / 4)
	for i := 0; i < 50; i++ {
		cw.Add("user", "this is a test message!!")
	}

	tokens := cw.TokenCount()
	if tokens > 100 {
		t.Errorf("token count %d exceeds limit 100", tokens)
	}
}

func TestValidate(t *testing.T) {
	tests := []struct {
		name    string
		config  MemoryConfig
		wantErr bool
	}{
		{name: "valid", config: MemoryConfig{Provider: "local", Operation: "query"}, wantErr: false},
		{name: "no provider", config: MemoryConfig{Operation: "query"}, wantErr: true},
		{name: "bad operation", config: MemoryConfig{Provider: "local", Operation: "drop"}, wantErr: true},
		{name: "bad min_score", config: MemoryConfig{Provider: "local", Operation: "query", MinScore: 2.0}, wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.config.Validate()
			if (err != nil) != tt.wantErr {
				t.Errorf("Validate() error = %v, wantErr %v", err, tt.wantErr)
			}
		})
	}
}

func TestMemoryManager_Summarize(t *testing.T) {
	mgr := NewMemoryManager(slog.Default())
	local := NewLocalProvider(slog.Default())
	mgr.RegisterProvider(local)
	ctx := context.Background()

	_ = mgr.Store(ctx, "local", &Document{Content: "hello world", Namespace: "ns1"})
	_ = mgr.Store(ctx, "local", &Document{Content: "goodbye world", Namespace: "ns1"})

	summary, err := mgr.Summarize(ctx, "local", "ns1", 1000)
	if err != nil {
		t.Fatal(err)
	}
	if summary == "" {
		t.Error("expected non-empty summary")
	}
}

func TestMemoryManager_Summarize_DefaultMaxTokens(t *testing.T) {
	mgr := NewMemoryManager(slog.Default())
	local := NewLocalProvider(slog.Default())
	mgr.RegisterProvider(local)
	ctx := context.Background()

	_ = mgr.Store(ctx, "local", &Document{Content: "test", Namespace: "ns1"})

	summary, err := mgr.Summarize(ctx, "local", "ns1", 0) // 0 should default to 500
	if err != nil {
		t.Fatal(err)
	}
	if summary == "" {
		t.Error("expected non-empty summary")
	}
}

func TestMemoryManager_Summarize_ProviderNotFound(t *testing.T) {
	mgr := NewMemoryManager(slog.Default())
	_, err := mgr.Summarize(context.Background(), "nonexistent", "ns1", 100)
	if err == nil {
		t.Error("expected error for missing provider")
	}
}

func TestPgVectorProvider(t *testing.T) {
	config := PgVectorConfig{}
	p := NewPgVectorProvider(config, slog.Default())

	if p.Name() != "pgvector" {
		t.Errorf("expected pgvector, got %s", p.Name())
	}

	// Defaults
	if p.config.TableName != "foundry_vectors" {
		t.Errorf("expected foundry_vectors, got %s", p.config.TableName)
	}
	if p.config.EmbeddingDims != 1536 {
		t.Errorf("expected 1536, got %d", p.config.EmbeddingDims)
	}
	if p.config.DistanceMetric != "cosine" {
		t.Errorf("expected cosine, got %s", p.config.DistanceMetric)
	}

	ctx := context.Background()

	// Store
	err := p.Store(ctx, &Document{ID: "1", Content: "test doc", Namespace: "ns1"})
	if err != nil {
		t.Fatal(err)
	}

	// Query
	results, err := p.Query(ctx, "test", QueryOptions{TopK: 5})
	if err != nil {
		t.Fatal(err)
	}
	if len(results) == 0 {
		t.Error("expected results")
	}

	// Summarize
	summary, err := p.Summarize(ctx, "ns1", 100)
	if err != nil {
		t.Fatal(err)
	}
	if summary == "" {
		t.Error("expected non-empty summary")
	}

	// Delete
	err = p.Delete(ctx, "1")
	if err != nil {
		t.Fatal(err)
	}
}

func TestPgVectorProvider_CustomConfig(t *testing.T) {
	config := PgVectorConfig{
		TableName:      "custom_table",
		EmbeddingDims:  768,
		DistanceMetric: "l2",
	}
	p := NewPgVectorProvider(config, slog.Default())

	if p.config.TableName != "custom_table" {
		t.Errorf("expected custom_table, got %s", p.config.TableName)
	}
	if p.config.EmbeddingDims != 768 {
		t.Errorf("expected 768, got %d", p.config.EmbeddingDims)
	}
}

func TestNewContextWindow_Defaults(t *testing.T) {
	cw := NewContextWindow(0, 0) // should default
	if cw.maxMessages != 100 {
		t.Errorf("expected 100, got %d", cw.maxMessages)
	}
	if cw.maxTokens != 4096 {
		t.Errorf("expected 4096, got %d", cw.maxTokens)
	}
}

func TestNewContextWindow_NegativeValues(t *testing.T) {
	cw := NewContextWindow(-5, -100)
	if cw.maxMessages != 100 {
		t.Errorf("expected 100, got %d", cw.maxMessages)
	}
	if cw.maxTokens != 4096 {
		t.Errorf("expected 4096, got %d", cw.maxTokens)
	}
}

func TestLocalProvider_Query_MinScore(t *testing.T) {
	p := NewLocalProvider(slog.Default())
	ctx := context.Background()

	_ = p.Store(ctx, &Document{ID: "1", Content: "hello world"})
	_ = p.Store(ctx, &Document{ID: "2", Content: "completely different topic about quantum physics"})

	results, err := p.Query(ctx, "hello world", QueryOptions{MinScore: 0.9})
	if err != nil {
		t.Fatal(err)
	}
	// Only the highly similar document should pass
	for _, r := range results {
		if r.Score < 0.9 {
			t.Errorf("expected score >= 0.9, got %f", r.Score)
		}
	}
}

func TestLocalProvider_Query_MetadataFilter(t *testing.T) {
	p := NewLocalProvider(slog.Default())
	ctx := context.Background()

	_ = p.Store(ctx, &Document{
		ID: "1", Content: "hello",
		Metadata: map[string]string{"source": "a"},
	})
	_ = p.Store(ctx, &Document{
		ID: "2", Content: "hello",
		Metadata: map[string]string{"source": "b"},
	})

	results, err := p.Query(ctx, "hello", QueryOptions{
		MetadataFilter: map[string]string{"source": "a"},
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range results {
		if r.Document.Metadata["source"] != "a" {
			t.Errorf("expected source=a, got %s", r.Document.Metadata["source"])
		}
	}
}

func TestCosineSimilarity_DifferentLengths(t *testing.T) {
	result := cosineSimilarity([]float64{1, 2}, []float64{1, 2, 3})
	if result != 0 {
		t.Errorf("expected 0 for different lengths, got %f", result)
	}
}

func TestCosineSimilarity_ZeroVectors(t *testing.T) {
	result := cosineSimilarity([]float64{0, 0, 0}, []float64{0, 0, 0})
	if result != 0 {
		t.Errorf("expected 0 for zero vectors, got %f", result)
	}
}

func TestCosineSimilarity_Identical(t *testing.T) {
	result := cosineSimilarity([]float64{1, 0, 0}, []float64{1, 0, 0})
	if result != 1.0 {
		t.Errorf("expected 1.0, got %f", result)
	}
}

func TestParseConfig_Defaults(t *testing.T) {
	config := map[string]interface{}{
		"operation": "store",
	}
	mc, err := ParseConfig(config)
	if err != nil {
		t.Fatal(err)
	}
	if mc.Provider != "local" {
		t.Errorf("expected default provider local, got %s", mc.Provider)
	}
	if mc.TopK != 5 {
		t.Errorf("expected default top_k 5, got %d", mc.TopK)
	}
	if mc.MaxTokens != 500 {
		t.Errorf("expected default max_tokens 500, got %d", mc.MaxTokens)
	}
}

func TestParseConfig_AllFields(t *testing.T) {
	config := map[string]interface{}{
		"provider":       "pgvector",
		"operation":      "query",
		"namespace":      "test-ns",
		"top_k":          float64(20),
		"min_score":      0.8,
		"max_tokens":     float64(1000),
		"auto_summarize": true,
		"window_size":    float64(50),
		"metadata": map[string]interface{}{
			"source": "test",
		},
	}
	mc, err := ParseConfig(config)
	if err != nil {
		t.Fatal(err)
	}
	if mc.Provider != "pgvector" {
		t.Errorf("expected pgvector, got %s", mc.Provider)
	}
	if mc.TopK != 20 {
		t.Errorf("expected 20, got %d", mc.TopK)
	}
	if !mc.AutoSummarize {
		t.Error("expected auto_summarize true")
	}
	if mc.WindowSize != 50 {
		t.Errorf("expected 50, got %d", mc.WindowSize)
	}
	if mc.Metadata["source"] != "test" {
		t.Errorf("expected source=test, got %s", mc.Metadata["source"])
	}
}

func TestLocalProvider_Summarize_EmptyNamespace(t *testing.T) {
	p := NewLocalProvider(slog.Default())
	summary, err := p.Summarize(context.Background(), "empty", 100)
	if err != nil {
		t.Fatal(err)
	}
	if summary != "" {
		t.Errorf("expected empty summary for empty namespace, got %s", summary)
	}
}

func TestLocalProvider_Summarize_Truncation(t *testing.T) {
	p := NewLocalProvider(slog.Default())
	ctx := context.Background()

	// Store a long document
	longContent := ""
	for i := 0; i < 100; i++ {
		longContent += "This is a very long piece of content. "
	}
	_ = p.Store(ctx, &Document{ID: "1", Content: longContent, Namespace: "ns1"})

	summary, err := p.Summarize(ctx, "ns1", 10) // only 10 tokens = 40 chars
	if err != nil {
		t.Fatal(err)
	}
	if len(summary) > 44 { // 40 chars + "..."
		t.Errorf("expected truncated summary, got length %d", len(summary))
	}
}

func TestMemoryManager_Query_DefaultTopK(t *testing.T) {
	mgr := NewMemoryManager(slog.Default())
	local := NewLocalProvider(slog.Default())
	mgr.RegisterProvider(local)
	ctx := context.Background()

	_ = mgr.Store(ctx, "local", &Document{Content: "test"})

	results, err := mgr.Query(ctx, "local", "test", QueryOptions{}) // TopK defaults to 5
	if err != nil {
		t.Fatal(err)
	}
	_ = results // just verify no error
}

func TestMemoryManager_Store_AutoID(t *testing.T) {
	mgr := NewMemoryManager(slog.Default())
	local := NewLocalProvider(slog.Default())
	mgr.RegisterProvider(local)
	ctx := context.Background()

	doc := &Document{Content: "test"}
	err := mgr.Store(ctx, "local", doc)
	if err != nil {
		t.Fatal(err)
	}
	if doc.ID == "" {
		t.Error("expected auto-generated ID")
	}
}

func TestValidate_NegativeTopK(t *testing.T) {
	mc := MemoryConfig{Provider: "local", Operation: "query", TopK: -1}
	err := mc.Validate()
	if err == nil {
		t.Error("expected error for negative top_k")
	}
}
