package llm

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

func testLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError}))
}

// mockProvider implements LLMProvider for testing.
type mockProvider struct {
	name      Provider
	models    []string
	callFunc  func(ctx context.Context, req *Request) (*Response, error)
	callCount int
}

func (m *mockProvider) Name() Provider   { return m.name }
func (m *mockProvider) Models() []string { return m.models }
func (m *mockProvider) Call(ctx context.Context, req *Request) (*Response, error) {
	m.callCount++
	if m.callFunc != nil {
		return m.callFunc(ctx, req)
	}
	return &Response{Content: "mock response", Provider: string(m.name), Model: req.Model}, nil
}
func (m *mockProvider) CallStream(ctx context.Context, req *Request, onChunk func(StreamChunk)) (*Response, error) {
	return m.Call(ctx, req)
}

func TestRegistry_RegisterAndResolve(t *testing.T) {
	reg := NewRegistry(testLogger())
	provider := &mockProvider{name: ProviderOpenAI, models: []string{"gpt-4o", "gpt-4o-mini"}}
	reg.Register(provider)

	p, model, err := reg.resolveProvider("openai/gpt-4o")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if p.Name() != ProviderOpenAI {
		t.Errorf("expected openai, got %s", p.Name())
	}
	if model != "gpt-4o" {
		t.Errorf("expected gpt-4o, got %s", model)
	}
}

func TestRegistry_ResolveByModelName(t *testing.T) {
	reg := NewRegistry(testLogger())
	provider := &mockProvider{name: ProviderOpenAI, models: []string{"gpt-4o"}}
	reg.Register(provider)

	p, model, err := reg.resolveProvider("gpt-4o")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if p.Name() != ProviderOpenAI {
		t.Errorf("expected openai, got %s", p.Name())
	}
	if model != "gpt-4o" {
		t.Errorf("expected gpt-4o, got %s", model)
	}
}

func TestRegistry_ResolveUnknownModel(t *testing.T) {
	reg := NewRegistry(testLogger())
	_, _, err := reg.resolveProvider("unknown-model")
	if err == nil {
		t.Fatal("expected error for unknown model")
	}
}

func TestRegistry_CallWithFallback(t *testing.T) {
	reg := NewRegistry(testLogger())

	primary := &mockProvider{
		name:   ProviderOpenAI,
		models: []string{"gpt-4o"},
		callFunc: func(ctx context.Context, req *Request) (*Response, error) {
			return nil, fmt.Errorf("primary failed")
		},
	}
	fallback := &mockProvider{
		name:   ProviderAnthropic,
		models: []string{"claude-3-5-haiku-20241022"},
		callFunc: func(ctx context.Context, req *Request) (*Response, error) {
			return &Response{Content: "fallback response", Provider: "anthropic"}, nil
		},
	}

	reg.Register(primary)
	reg.Register(fallback)
	reg.SetFallback("openai/gpt-4o", FallbackConfig{
		Models: []string{"anthropic/claude-3-5-haiku-20241022"},
	})

	resp, err := reg.Call(context.Background(), &Request{Model: "openai/gpt-4o", Messages: []Message{{Role: "user", Content: "test"}}})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if resp.Content != "fallback response" {
		t.Errorf("expected fallback response, got %s", resp.Content)
	}
}

func TestRegistry_AllProvidersFail(t *testing.T) {
	reg := NewRegistry(testLogger())
	provider := &mockProvider{
		name:   ProviderOpenAI,
		models: []string{"gpt-4o"},
		callFunc: func(ctx context.Context, req *Request) (*Response, error) {
			return nil, fmt.Errorf("call failed")
		},
	}
	reg.Register(provider)

	_, err := reg.Call(context.Background(), &Request{Model: "openai/gpt-4o", Messages: []Message{{Role: "user", Content: "test"}}})
	if err == nil {
		t.Fatal("expected error when all providers fail")
	}
	if !strings.Contains(err.Error(), "all models failed") {
		t.Errorf("expected aggregated error, got: %v", err)
	}
}

func TestModelPricing_CalculateCost(t *testing.T) {
	tests := []struct {
		name         string
		pricing      ModelPricing
		inputTokens  int
		outputTokens int
		expected     float64
	}{
		{"gpt-4o", ModelPricing{InputPer1K: 0.0025, OutputPer1K: 0.01}, 1000, 1000, 0.0125},
		{"gpt-4o-mini", ModelPricing{InputPer1K: 0.00015, OutputPer1K: 0.0006}, 2000, 500, 0.0006},
		{"zero tokens", ModelPricing{InputPer1K: 0.01, OutputPer1K: 0.03}, 0, 0, 0},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cost := tt.pricing.CalculateCost(tt.inputTokens, tt.outputTokens)
			if cost != tt.expected {
				t.Errorf("expected cost %f, got %f", tt.expected, cost)
			}
		})
	}
}

func TestMakeHandler_ValidConfig(t *testing.T) {
	reg := NewRegistry(testLogger())
	provider := &mockProvider{
		name:   ProviderOpenAI,
		models: []string{"gpt-4o"},
		callFunc: func(ctx context.Context, req *Request) (*Response, error) {
			return &Response{Content: "handler response", Provider: "openai", Model: req.Model}, nil
		},
	}
	reg.Register(provider)

	handler := reg.MakeHandler("openai.chat")
	config := map[string]interface{}{
		"model":         "gpt-4o",
		"prompt":        "Hello",
		"system_prompt": "You are helpful",
		"max_tokens":    float64(512),
		"temperature":   0.5,
	}
	resp, err := handler(context.Background(), config, nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if resp.Content != "handler response" {
		t.Errorf("unexpected response: %s", resp.Content)
	}
}

func TestMakeHandler_MissingModel(t *testing.T) {
	reg := NewRegistry(testLogger())
	handler := reg.MakeHandler("openai.chat")

	_, err := handler(context.Background(), map[string]interface{}{}, nil)
	if err == nil {
		t.Fatal("expected error for missing model")
	}
}

func TestMakeHandler_WithInputContent(t *testing.T) {
	reg := NewRegistry(testLogger())
	provider := &mockProvider{
		name:   ProviderOpenAI,
		models: []string{"gpt-4o"},
		callFunc: func(ctx context.Context, req *Request) (*Response, error) {
			for _, m := range req.Messages {
				if m.Role == "user" && m.Content == "hello from input" {
					return &Response{Content: "got input"}, nil
				}
			}
			return &Response{Content: "no input found"}, nil
		},
	}
	reg.Register(provider)

	handler := reg.MakeHandler("openai.chat")
	config := map[string]interface{}{"model": "gpt-4o"}
	input, _ := json.Marshal(map[string]string{"content": "hello from input"})

	resp, err := handler(context.Background(), config, input)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if resp.Content != "got input" {
		t.Errorf("expected 'got input', got %s", resp.Content)
	}
}

func TestMakeHandler_RawInputAsMessage(t *testing.T) {
	reg := NewRegistry(testLogger())
	provider := &mockProvider{
		name:   ProviderOpenAI,
		models: []string{"gpt-4o"},
	}
	reg.Register(provider)

	handler := reg.MakeHandler("openai.chat")
	config := map[string]interface{}{"model": "gpt-4o"}

	_, err := handler(context.Background(), config, []byte("raw text input"))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestMakeHandler_NoMessages(t *testing.T) {
	reg := NewRegistry(testLogger())
	provider := &mockProvider{name: ProviderOpenAI, models: []string{"gpt-4o"}}
	reg.Register(provider)

	handler := reg.MakeHandler("openai.chat")
	config := map[string]interface{}{"model": "gpt-4o"}

	_, err := handler(context.Background(), config, nil)
	if err == nil {
		t.Fatal("expected error for no messages")
	}
}

func TestOpenAIProvider_Call(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer test-key" {
			w.WriteHeader(http.StatusUnauthorized)
			w.Write([]byte(`{"error":"unauthorized"}`))
			return
		}
		json.NewEncoder(w).Encode(openAIResponse{
			Choices: []struct {
				Message      struct{ Content string `json:"content"` } `json:"message"`
				FinishReason string                                    `json:"finish_reason"`
			}{
				{Message: struct{ Content string `json:"content"` }{Content: "Hello!"}, FinishReason: "stop"},
			},
			Usage: struct {
				PromptTokens     int `json:"prompt_tokens"`
				CompletionTokens int `json:"completion_tokens"`
			}{PromptTokens: 10, CompletionTokens: 5},
			Model: "gpt-4o",
		})
	}))
	defer server.Close()

	provider := NewOpenAIProvider("test-key", server.URL)
	resp, err := provider.Call(context.Background(), &Request{
		Model:    "gpt-4o",
		Messages: []Message{{Role: "user", Content: "Hi"}},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if resp.Content != "Hello!" {
		t.Errorf("expected 'Hello!', got %s", resp.Content)
	}
	if resp.InputTokens != 10 {
		t.Errorf("expected 10 input tokens, got %d", resp.InputTokens)
	}
	if resp.OutputTokens != 5 {
		t.Errorf("expected 5 output tokens, got %d", resp.OutputTokens)
	}
}

func TestOpenAIProvider_HTTPError(t *testing.T) {
	tests := []struct {
		name       string
		statusCode int
	}{
		{"401 Unauthorized", http.StatusUnauthorized},
		{"429 Rate Limit", http.StatusTooManyRequests},
		{"500 Server Error", http.StatusInternalServerError},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tt.statusCode)
				w.Write([]byte(`{"error":"failed"}`))
			}))
			defer server.Close()

			provider := NewOpenAIProvider("key", server.URL)
			_, err := provider.Call(context.Background(), &Request{
				Model:    "gpt-4o",
				Messages: []Message{{Role: "user", Content: "test"}},
			})
			if err == nil {
				t.Fatal("expected error for HTTP error status")
			}
			if !strings.Contains(err.Error(), fmt.Sprintf("status %d", tt.statusCode)) {
				t.Errorf("expected status code in error, got: %v", err)
			}
		})
	}
}

func TestAnthropicProvider_Call(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("x-api-key") != "test-key" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		json.NewEncoder(w).Encode(anthropicResponse{
			Content: []struct {
				Text string `json:"text"`
			}{{Text: "Claude response"}},
			Usage: struct {
				InputTokens  int `json:"input_tokens"`
				OutputTokens int `json:"output_tokens"`
			}{InputTokens: 15, OutputTokens: 8},
			Model: "claude-3-5-haiku-20241022",
		})
	}))
	defer server.Close()

	provider := NewAnthropicProvider("test-key", server.URL)
	resp, err := provider.Call(context.Background(), &Request{
		Model:    "claude-3-5-haiku-20241022",
		Messages: []Message{{Role: "system", Content: "Be helpful"}, {Role: "user", Content: "Hi"}},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if resp.Content != "Claude response" {
		t.Errorf("expected 'Claude response', got %s", resp.Content)
	}
}

func TestGoogleProvider_Call(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(googleResponse{
			Candidates: []struct {
				Content struct {
					Parts []struct {
						Text string `json:"text"`
					} `json:"parts"`
				} `json:"content"`
			}{
				{Content: struct {
					Parts []struct {
						Text string `json:"text"`
					} `json:"parts"`
				}{Parts: []struct {
					Text string `json:"text"`
				}{{Text: "Gemini response"}}}},
			},
			UsageMetadata: struct {
				PromptTokenCount     int `json:"promptTokenCount"`
				CandidatesTokenCount int `json:"candidatesTokenCount"`
			}{PromptTokenCount: 20, CandidatesTokenCount: 10},
		})
	}))
	defer server.Close()

	provider := NewGoogleProvider("test-key", server.URL)
	resp, err := provider.Call(context.Background(), &Request{
		Model:    "gemini-2.0-flash",
		Messages: []Message{{Role: "user", Content: "Hi"}},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if resp.Content != "Gemini response" {
		t.Errorf("expected 'Gemini response', got %s", resp.Content)
	}
}

func TestOllamaProvider_Call(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(ollamaResponse{
			Message: struct {
				Content string `json:"content"`
			}{Content: "Ollama response"},
			Model:           "llama3",
			PromptEvalCount: 30,
			EvalCount:       15,
		})
	}))
	defer server.Close()

	provider := NewOllamaProvider(server.URL)
	resp, err := provider.Call(context.Background(), &Request{
		Model:    "llama3",
		Messages: []Message{{Role: "user", Content: "Hi"}},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if resp.Content != "Ollama response" {
		t.Errorf("expected 'Ollama response', got %s", resp.Content)
	}
	if resp.CostUSD != 0 {
		t.Errorf("expected 0 cost for Ollama, got %f", resp.CostUSD)
	}
}

func TestRegisterDefaults(t *testing.T) {
	reg := NewRegistry(testLogger())
	cfg := map[string]string{
		"OPENAI_API_KEY":    "sk-test",
		"ANTHROPIC_API_KEY": "ak-test",
	}
	RegisterDefaults(reg, cfg)

	// Should have registered OpenAI and Anthropic
	reg.mu.RLock()
	defer reg.mu.RUnlock()
	if _, ok := reg.providers[ProviderOpenAI]; !ok {
		t.Error("expected OpenAI to be registered")
	}
	if _, ok := reg.providers[ProviderAnthropic]; !ok {
		t.Error("expected Anthropic to be registered")
	}
	// Should have set up default fallbacks
	if _, ok := reg.fallbacks["gpt-4o"]; !ok {
		t.Error("expected gpt-4o fallback to be set")
	}
}

func TestProviderModels(t *testing.T) {
	openai := NewOpenAIProvider("key", "")
	if len(openai.Models()) == 0 {
		t.Error("expected OpenAI models")
	}

	anthropic := NewAnthropicProvider("key", "")
	if len(anthropic.Models()) == 0 {
		t.Error("expected Anthropic models")
	}

	google := NewGoogleProvider("key", "")
	if len(google.Models()) == 0 {
		t.Error("expected Google models")
	}

	ollama := NewOllamaProvider("")
	if len(ollama.Models()) == 0 {
		t.Error("expected Ollama models")
	}
}

func TestProviderNames(t *testing.T) {
	if NewOpenAIProvider("", "").Name() != ProviderOpenAI {
		t.Error("wrong provider name")
	}
	if NewAnthropicProvider("", "").Name() != ProviderAnthropic {
		t.Error("wrong provider name")
	}
	if NewGoogleProvider("", "").Name() != ProviderGoogle {
		t.Error("wrong provider name")
	}
	if NewOllamaProvider("").Name() != ProviderOllama {
		t.Error("wrong provider name")
	}
}

func TestOpenAIPricing(t *testing.T) {
	pricing := openAIPricing["gpt-4o"]
	cost := pricing.CalculateCost(1000, 1000)
	expected := (1000.0/1000.0)*0.0025 + (1000.0/1000.0)*0.01
	if cost != expected {
		t.Errorf("expected cost %f, got %f", expected, cost)
	}
}

func TestAnthropicPricing(t *testing.T) {
	pricing := anthropicPricing["claude-3-5-haiku-20241022"]
	cost := pricing.CalculateCost(1000, 500)
	expected := (1000.0/1000.0)*0.0008 + (500.0/1000.0)*0.004
	if cost != expected {
		t.Errorf("expected cost %f, got %f", expected, cost)
	}
}

func TestGooglePricing(t *testing.T) {
	pricing := googlePricing["gemini-2.0-flash"]
	cost := pricing.CalculateCost(2000, 1000)
	if cost < 0.0005 || cost > 0.0007 {
		t.Errorf("expected cost ~0.0006, got %f", cost)
	}
}
