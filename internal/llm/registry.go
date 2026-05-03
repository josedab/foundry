// Package llm provides built-in LLM provider integrations with model routing,
// fallback chains, streaming support, and token-level cost calculation.
package llm

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/foundry-ai/foundry/internal/configutil"
)

// Provider identifies an LLM provider.
type Provider string

const (
	ProviderOpenAI    Provider = "openai"
	ProviderAnthropic Provider = "anthropic"
	ProviderGoogle    Provider = "google"
	ProviderOllama    Provider = "ollama"
)

// StreamChunk represents a single chunk of streaming output.
type StreamChunk struct {
	Content    string `json:"content"`
	FinishReason string `json:"finish_reason,omitempty"`
}

// Response represents the result of an LLM call.
type Response struct {
	Content      string     `json:"content"`
	Model        string     `json:"model"`
	Provider     string     `json:"provider"`
	InputTokens  int        `json:"input_tokens"`
	OutputTokens int        `json:"output_tokens"`
	CostUSD      float64    `json:"cost_usd"`
	Latency      float64    `json:"latency_seconds"`
	ToolCalls    []ToolCall `json:"tool_calls,omitempty"`
}

// Request represents a request to an LLM provider.
type Request struct {
	Model       string                 `json:"model"`
	Messages    []Message              `json:"messages"`
	MaxTokens   int                    `json:"max_tokens,omitempty"`
	Temperature float64                `json:"temperature,omitempty"`
	Stream      bool                   `json:"stream,omitempty"`
	Tools       []Tool                 `json:"tools,omitempty"`
	Config      map[string]interface{} `json:"config,omitempty"`
}

// Message is a chat message.
type Message struct {
	Role       string     `json:"role"`
	Content    string     `json:"content"`
	ToolCalls  []ToolCall `json:"tool_calls,omitempty"`
	ToolCallID string     `json:"tool_call_id,omitempty"`
}

// LLMProvider defines the interface for LLM provider implementations.
type LLMProvider interface {
	// Name returns the provider identifier.
	Name() Provider
	// Call sends a request to the LLM provider and returns a response.
	Call(ctx context.Context, req *Request) (*Response, error)
	// CallStream sends a streaming request and writes chunks to the callback.
	CallStream(ctx context.Context, req *Request, onChunk func(StreamChunk)) (*Response, error)
	// Models returns the list of supported models for this provider.
	Models() []string
}

// ModelPricing holds per-token pricing for a specific model.
type ModelPricing struct {
	InputPer1K  float64
	OutputPer1K float64
}

// CalculateCost computes cost from token counts.
func (p ModelPricing) CalculateCost(inputTokens, outputTokens int) float64 {
	return (float64(inputTokens) / 1000.0 * p.InputPer1K) +
		(float64(outputTokens) / 1000.0 * p.OutputPer1K)
}

// FallbackConfig defines a fallback chain for model routing.
type FallbackConfig struct {
	Models []string `json:"models"`
}

// baseHTTPProvider provides shared HTTP client logic.
type baseHTTPProvider struct {
	client  *http.Client
	apiKey  string
	baseURL string
}

func newHTTPClient() *http.Client {
	return &http.Client{
		Timeout: 120 * time.Second,
		Transport: &http.Transport{
			MaxIdleConns:        100,
			MaxIdleConnsPerHost: 10,
			IdleConnTimeout:     90 * time.Second,
		},
	}
}

// Registry manages LLM provider registrations and model routing.
type Registry struct {
	mu        sync.RWMutex
	providers map[Provider]LLMProvider
	fallbacks map[string]FallbackConfig
	logger    *slog.Logger
}

// NewRegistry creates a new LLM provider registry.
func NewRegistry(logger *slog.Logger) *Registry {
	return &Registry{
		providers: make(map[Provider]LLMProvider),
		fallbacks: make(map[string]FallbackConfig),
		logger:    logger,
	}
}

// Register adds a provider to the registry.
func (r *Registry) Register(p LLMProvider) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.providers[p.Name()] = p
	r.logger.Info("registered LLM provider", slog.String("provider", string(p.Name())))
}

// SetFallback configures a fallback chain for a model.
func (r *Registry) SetFallback(model string, fallback FallbackConfig) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.fallbacks[model] = fallback
}

// resolveProvider determines the provider from a model name (e.g., "openai/gpt-4o" → openai).
func (r *Registry) resolveProvider(model string) (LLMProvider, string, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()

	parts := strings.SplitN(model, "/", 2)
	if len(parts) == 2 {
		provider := Provider(parts[0])
		if p, ok := r.providers[provider]; ok {
			return p, parts[1], nil
		}
	}

	// Try each provider to see if they support the model
	for _, p := range r.providers {
		for _, m := range p.Models() {
			if m == model {
				return p, model, nil
			}
		}
	}

	return nil, "", fmt.Errorf("no provider found for model %q", model)
}

// Call routes a request to the appropriate provider with fallback support.
func (r *Registry) Call(ctx context.Context, req *Request) (*Response, error) {
	models := []string{req.Model}

	r.mu.RLock()
	if fb, ok := r.fallbacks[req.Model]; ok {
		models = append(models, fb.Models...)
	}
	r.mu.RUnlock()

	var lastErr error
	for _, model := range models {
		provider, resolvedModel, err := r.resolveProvider(model)
		if err != nil {
			lastErr = err
			r.logger.Warn("model resolution failed, trying fallback",
				slog.String("model", model), slog.String("error", err.Error()))
			continue
		}

		modelReq := *req
		modelReq.Model = resolvedModel

		resp, err := provider.Call(ctx, &modelReq)
		if err != nil {
			lastErr = err
			r.logger.Warn("provider call failed, trying fallback",
				slog.String("provider", string(provider.Name())),
				slog.String("model", resolvedModel),
				slog.String("error", err.Error()))
			continue
		}
		return resp, nil
	}

	return nil, fmt.Errorf("all models failed, last error: %w", lastErr)
}

// MakeHandler creates a StepHandler function for the given handler name.
// Handler names follow the pattern: "provider.operation" (e.g., "openai.chat").
func (r *Registry) MakeHandler(handlerName string) func(ctx context.Context, config map[string]interface{}, input []byte) (*Response, error) {
	return func(ctx context.Context, config map[string]interface{}, input []byte) (*Response, error) {
		model := configutil.String(config, "model", "")
		if model == "" {
			return nil, fmt.Errorf("model is required in step config")
		}

		// Build messages from input
		var messages []Message
		prompt := configutil.String(config, "prompt", "")
		systemPrompt := configutil.String(config, "system_prompt", "")

		if systemPrompt != "" {
			messages = append(messages, Message{Role: "system", Content: systemPrompt})
		}
		if prompt != "" {
			messages = append(messages, Message{Role: "user", Content: prompt})
		}
		if len(input) > 0 {
			var inputData map[string]interface{}
			if err := json.Unmarshal(input, &inputData); err == nil {
				if content, ok := inputData["content"].(string); ok {
					messages = append(messages, Message{Role: "user", Content: content})
				} else if len(messages) == 0 {
					messages = append(messages, Message{Role: "user", Content: string(input)})
				}
			} else if len(messages) == 0 {
				messages = append(messages, Message{Role: "user", Content: string(input)})
			}
		}

		if len(messages) == 0 {
			return nil, fmt.Errorf("no messages to send")
		}

		maxTokens := configutil.Int(config, "max_tokens", 1024)

		temp := configutil.Float(config, "temperature", 0.7)

		// Resolve provider prefix for model routing
		parts := strings.SplitN(handlerName, ".", 2)
		providerPrefix := ""
		if len(parts) == 2 {
			providerPrefix = parts[0]
		}
		fullModel := model
		if providerPrefix != "" && !strings.Contains(model, "/") {
			fullModel = providerPrefix + "/" + model
		}

		req := &Request{
			Model:       fullModel,
			Messages:    messages,
			MaxTokens:   maxTokens,
			Temperature: temp,
		}

		return r.Call(ctx, req)
	}
}

// RegisterDefaults registers all available LLM providers based on environment configuration.
func RegisterDefaults(registry *Registry, cfg map[string]string) {
	if key, ok := cfg["OPENAI_API_KEY"]; ok && key != "" {
		baseURL := cfg["OPENAI_BASE_URL"]
		registry.Register(NewOpenAIProvider(key, baseURL))
	}
	if key, ok := cfg["ANTHROPIC_API_KEY"]; ok && key != "" {
		baseURL := cfg["ANTHROPIC_BASE_URL"]
		registry.Register(NewAnthropicProvider(key, baseURL))
	}
	if key, ok := cfg["GOOGLE_API_KEY"]; ok && key != "" {
		baseURL := cfg["GOOGLE_BASE_URL"]
		registry.Register(NewGoogleProvider(key, baseURL))
	}

	ollamaURL := cfg["OLLAMA_BASE_URL"]
	if ollamaURL != "" {
		registry.Register(NewOllamaProvider(ollamaURL))
	}

	// Default fallback chains
	registry.SetFallback("gpt-4o", FallbackConfig{
		Models: []string{"openai/gpt-4o-mini", "anthropic/claude-3-5-haiku-20241022"},
	})
	registry.SetFallback("claude-sonnet-4-20250514", FallbackConfig{
		Models: []string{"anthropic/claude-3-5-haiku-20241022", "openai/gpt-4o"},
	})
}
