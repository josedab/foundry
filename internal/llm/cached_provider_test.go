package llm

import (
	"context"
	"fmt"
	"testing"
)

func TestCachedProvider_CacheHit(t *testing.T) {
	cache := newTestCache()
	mock := &cachedMockProvider{
		name:   "test",
		models: []string{"model-a"},
		callResp: &Response{Content: "hello", Model: "model-a", CostUSD: 0.01},
	}

	cp := NewCachedProvider(mock, cache)

	req := &Request{Model: "model-a", Messages: []Message{{Role: "user", Content: "hi"}}}

	// First call — cache miss, hits provider
	resp, err := cp.Call(context.Background(), req)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if resp.Content != "hello" {
		t.Fatalf("got %q, want %q", resp.Content, "hello")
	}
	if mock.callCount != 1 {
		t.Fatalf("expected 1 provider call, got %d", mock.callCount)
	}

	// Second call — should be a cache hit
	resp2, err := cp.Call(context.Background(), req)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if resp2.Content != "hello" {
		t.Fatalf("got %q, want %q", resp2.Content, "hello")
	}
	if mock.callCount != 1 {
		t.Fatalf("expected still 1 provider call (cache hit), got %d", mock.callCount)
	}
}

func TestCachedProvider_StreamCacheHit(t *testing.T) {
	cache := newTestCache()
	mock := &cachedMockProvider{
		name:   "test",
		models: []string{"model-a"},
		callResp: &Response{Content: "streamed", Model: "model-a"},
	}

	cp := NewCachedProvider(mock, cache)
	req := &Request{Model: "model-a", Messages: []Message{{Role: "user", Content: "stream me"}}}

	// Store in cache
	cache.Store(req, &Response{Content: "cached-stream", Model: "model-a"})

	var chunks []string
	resp, err := cp.CallStream(context.Background(), req, func(chunk StreamChunk) {
		chunks = append(chunks, chunk.Content)
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if resp.Content != "cached-stream" {
		t.Fatalf("got %q, want cached-stream", resp.Content)
	}
	if len(chunks) != 1 || chunks[0] != "cached-stream" {
		t.Fatalf("expected single chunk with cached content, got %v", chunks)
	}
}

func TestCachedProvider_Name(t *testing.T) {
	cp := NewCachedProvider(&cachedMockProvider{name: "openai"}, newTestCache())
	if cp.Name() != "openai" {
		t.Fatalf("got %q, want openai", cp.Name())
	}
}

func TestCachedProvider_Models(t *testing.T) {
	cp := NewCachedProvider(&cachedMockProvider{models: []string{"a", "b"}}, newTestCache())
	if len(cp.Models()) != 2 {
		t.Fatalf("expected 2 models, got %d", len(cp.Models()))
	}
}

func TestCachedProvider_ProviderError(t *testing.T) {
	cache := newTestCache()
	mock := &cachedMockProvider{
		name:    "test",
		callErr: fmt.Errorf("provider down"),
	}

	cp := NewCachedProvider(mock, cache)
	req := &Request{Model: "model-a", Messages: []Message{{Role: "user", Content: "fail"}}}

	_, err := cp.Call(context.Background(), req)
	if err == nil {
		t.Fatal("expected error from provider")
	}
}

// cachedMockProvider implements LLMProvider for testing.
type cachedMockProvider struct {
	name      string
	models    []string
	callResp  *Response
	callErr   error
	callCount int
}

func (m *cachedMockProvider) Name() Provider    { return Provider(m.name) }
func (m *cachedMockProvider) Models() []string  { return m.models }
func (m *cachedMockProvider) Call(_ context.Context, _ *Request) (*Response, error) {
	m.callCount++
	return m.callResp, m.callErr
}
func (m *cachedMockProvider) CallStream(_ context.Context, _ *Request, _ func(StreamChunk)) (*Response, error) {
	m.callCount++
	return m.callResp, m.callErr
}
