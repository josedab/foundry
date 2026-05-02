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
