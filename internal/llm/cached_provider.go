package llm

import "context"

// CachedProvider wraps an LLMProvider with semantic caching.
type CachedProvider struct {
	provider LLMProvider
	cache    *SemanticCache
}

// NewCachedProvider creates a cache-wrapped LLM provider.
func NewCachedProvider(provider LLMProvider, cache *SemanticCache) *CachedProvider {
	return &CachedProvider{
		provider: provider,
		cache:    cache,
	}
}

// Name delegates to the wrapped provider.
func (cp *CachedProvider) Name() Provider {
	return cp.provider.Name()
}

// Call checks the cache first, falls back to the provider, and stores the result.
func (cp *CachedProvider) Call(ctx context.Context, req *Request) (*Response, error) {
	if resp, ok := cp.cache.Lookup(ctx, req); ok {
		return resp, nil
	}

	resp, err := cp.provider.Call(ctx, req)
	if err != nil {
		return nil, err
	}

	cp.cache.Store(req, resp)
	return resp, nil
}

// CallStream checks the cache for a hit; on miss it delegates to the provider
// without caching the streaming result.
func (cp *CachedProvider) CallStream(ctx context.Context, req *Request, onChunk func(StreamChunk)) (*Response, error) {
	if resp, ok := cp.cache.Lookup(ctx, req); ok {
		// Deliver cached content as a single chunk.
		if onChunk != nil {
			onChunk(StreamChunk{Content: resp.Content, FinishReason: "stop"})
		}
		return resp, nil
	}

	return cp.provider.CallStream(ctx, req, onChunk)
}

// Models delegates to the wrapped provider.
func (cp *CachedProvider) Models() []string {
	return cp.provider.Models()
}
