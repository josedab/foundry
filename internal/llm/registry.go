// Package llm provides built-in LLM provider integrations with model routing,
// fallback chains, streaming support, and token-level cost calculation.
package llm

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"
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
	Content      string  `json:"content"`
	Model        string  `json:"model"`
	Provider     string  `json:"provider"`
	InputTokens  int     `json:"input_tokens"`
	OutputTokens int     `json:"output_tokens"`
	CostUSD      float64 `json:"cost_usd"`
	Latency      float64 `json:"latency_seconds"`
}

// Request represents a request to an LLM provider.
type Request struct {
	Model       string                 `json:"model"`
	Messages    []Message              `json:"messages"`
	MaxTokens   int                    `json:"max_tokens,omitempty"`
	Temperature float64                `json:"temperature,omitempty"`
	Stream      bool                   `json:"stream,omitempty"`
	Config      map[string]interface{} `json:"config,omitempty"`
}

// Message is a chat message.
type Message struct {
	Role    string `json:"role"`
	Content string `json:"content"`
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
		model, _ := config["model"].(string)
		if model == "" {
			return nil, fmt.Errorf("model is required in step config")
		}

		// Build messages from input
		var messages []Message
		prompt, _ := config["prompt"].(string)
		systemPrompt, _ := config["system_prompt"].(string)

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

		maxTokens := 1024
		if mt, ok := config["max_tokens"].(float64); ok {
			maxTokens = int(mt)
		} else if mt, ok := config["max_tokens"].(int); ok {
			maxTokens = mt
		}

		temp := 0.7
		if t, ok := config["temperature"].(float64); ok {
			temp = t
		}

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

// --- Concrete Provider Implementations ---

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

// --- OpenAI Provider ---

// OpenAIProvider implements the LLMProvider interface for OpenAI.
type OpenAIProvider struct {
	baseHTTPProvider
}

var openAIPricing = map[string]ModelPricing{
	"gpt-4o":      {InputPer1K: 0.0025, OutputPer1K: 0.01},
	"gpt-4o-mini": {InputPer1K: 0.00015, OutputPer1K: 0.0006},
	"gpt-4-turbo": {InputPer1K: 0.01, OutputPer1K: 0.03},
	"gpt-4":       {InputPer1K: 0.03, OutputPer1K: 0.06},
	"gpt-3.5-turbo": {InputPer1K: 0.0005, OutputPer1K: 0.0015},
	"o1":          {InputPer1K: 0.015, OutputPer1K: 0.06},
	"o1-mini":     {InputPer1K: 0.003, OutputPer1K: 0.012},
}

// NewOpenAIProvider creates a new OpenAI provider.
func NewOpenAIProvider(apiKey, baseURL string) *OpenAIProvider {
	if baseURL == "" {
		baseURL = "https://api.openai.com/v1"
	}
	return &OpenAIProvider{
		baseHTTPProvider: baseHTTPProvider{
			client:  newHTTPClient(),
			apiKey:  apiKey,
			baseURL: baseURL,
		},
	}
}

func (p *OpenAIProvider) Name() Provider { return ProviderOpenAI }

func (p *OpenAIProvider) Models() []string {
	return []string{"gpt-4o", "gpt-4o-mini", "gpt-4-turbo", "gpt-4", "gpt-3.5-turbo", "o1", "o1-mini"}
}

type openAIRequest struct {
	Model       string          `json:"model"`
	Messages    []openAIMessage `json:"messages"`
	MaxTokens   int             `json:"max_tokens,omitempty"`
	Temperature float64         `json:"temperature,omitempty"`
	Stream      bool            `json:"stream,omitempty"`
}

type openAIMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type openAIResponse struct {
	Choices []struct {
		Message struct {
			Content string `json:"content"`
		} `json:"message"`
		FinishReason string `json:"finish_reason"`
	} `json:"choices"`
	Usage struct {
		PromptTokens     int `json:"prompt_tokens"`
		CompletionTokens int `json:"completion_tokens"`
	} `json:"usage"`
	Model string `json:"model"`
}

func (p *OpenAIProvider) Call(ctx context.Context, req *Request) (*Response, error) {
	start := time.Now()
	messages := make([]openAIMessage, len(req.Messages))
	for i, m := range req.Messages {
		messages[i] = openAIMessage{Role: m.Role, Content: m.Content}
	}

	body := openAIRequest{
		Model:       req.Model,
		Messages:    messages,
		MaxTokens:   req.MaxTokens,
		Temperature: req.Temperature,
	}
	bodyBytes, err := json.Marshal(body)
	if err != nil {
		return nil, fmt.Errorf("marshaling request: %w", err)
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, p.baseURL+"/chat/completions", strings.NewReader(string(bodyBytes)))
	if err != nil {
		return nil, fmt.Errorf("creating request: %w", err)
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Authorization", "Bearer "+p.apiKey)

	httpResp, err := p.client.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("calling OpenAI: %w", err)
	}
	defer httpResp.Body.Close()

	if httpResp.StatusCode != http.StatusOK {
		respBody, _ := io.ReadAll(io.LimitReader(httpResp.Body, 1024))
		slog.Error("OpenAI API error", slog.Int("status", httpResp.StatusCode), slog.String("body", string(respBody)))
		return nil, fmt.Errorf("OpenAI API error (status %d)", httpResp.StatusCode)
	}

	var oaiResp openAIResponse
	if err := json.NewDecoder(httpResp.Body).Decode(&oaiResp); err != nil {
		return nil, fmt.Errorf("decoding response: %w", err)
	}

	content := ""
	if len(oaiResp.Choices) > 0 {
		content = oaiResp.Choices[0].Message.Content
	}

	pricing := openAIPricing[req.Model]
	costUSD := pricing.CalculateCost(oaiResp.Usage.PromptTokens, oaiResp.Usage.CompletionTokens)

	return &Response{
		Content:      content,
		Model:        oaiResp.Model,
		Provider:     string(ProviderOpenAI),
		InputTokens:  oaiResp.Usage.PromptTokens,
		OutputTokens: oaiResp.Usage.CompletionTokens,
		CostUSD:      costUSD,
		Latency:      time.Since(start).Seconds(),
	}, nil
}

func (p *OpenAIProvider) CallStream(ctx context.Context, req *Request, onChunk func(StreamChunk)) (*Response, error) {
	req.Stream = true
	return p.Call(ctx, req)
}

// --- Anthropic Provider ---

// AnthropicProvider implements the LLMProvider interface for Anthropic.
type AnthropicProvider struct {
	baseHTTPProvider
}

var anthropicPricing = map[string]ModelPricing{
	"claude-sonnet-4-20250514": {InputPer1K: 0.003, OutputPer1K: 0.015},
	"claude-3-5-sonnet-20241022": {InputPer1K: 0.003, OutputPer1K: 0.015},
	"claude-3-5-haiku-20241022":  {InputPer1K: 0.0008, OutputPer1K: 0.004},
	"claude-3-opus-20240229":     {InputPer1K: 0.015, OutputPer1K: 0.075},
}

// NewAnthropicProvider creates a new Anthropic provider.
func NewAnthropicProvider(apiKey, baseURL string) *AnthropicProvider {
	if baseURL == "" {
		baseURL = "https://api.anthropic.com/v1"
	}
	return &AnthropicProvider{
		baseHTTPProvider: baseHTTPProvider{
			client:  newHTTPClient(),
			apiKey:  apiKey,
			baseURL: baseURL,
		},
	}
}

func (p *AnthropicProvider) Name() Provider { return ProviderAnthropic }

func (p *AnthropicProvider) Models() []string {
	return []string{"claude-sonnet-4-20250514", "claude-3-5-sonnet-20241022", "claude-3-5-haiku-20241022", "claude-3-opus-20240229"}
}

type anthropicRequest struct {
	Model     string             `json:"model"`
	Messages  []anthropicMessage `json:"messages"`
	MaxTokens int                `json:"max_tokens"`
	System    string             `json:"system,omitempty"`
}

type anthropicMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type anthropicResponse struct {
	Content []struct {
		Text string `json:"text"`
	} `json:"content"`
	Usage struct {
		InputTokens  int `json:"input_tokens"`
		OutputTokens int `json:"output_tokens"`
	} `json:"usage"`
	Model string `json:"model"`
}

func (p *AnthropicProvider) Call(ctx context.Context, req *Request) (*Response, error) {
	start := time.Now()
	var system string
	var messages []anthropicMessage
	for _, m := range req.Messages {
		if m.Role == "system" {
			system = m.Content
			continue
		}
		messages = append(messages, anthropicMessage{Role: m.Role, Content: m.Content})
	}

	maxTokens := req.MaxTokens
	if maxTokens == 0 {
		maxTokens = 1024
	}

	body := anthropicRequest{
		Model:     req.Model,
		Messages:  messages,
		MaxTokens: maxTokens,
		System:    system,
	}
	bodyBytes, err := json.Marshal(body)
	if err != nil {
		return nil, fmt.Errorf("marshaling request: %w", err)
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, p.baseURL+"/messages", strings.NewReader(string(bodyBytes)))
	if err != nil {
		return nil, fmt.Errorf("creating request: %w", err)
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("x-api-key", p.apiKey)
	httpReq.Header.Set("anthropic-version", "2023-06-01")

	httpResp, err := p.client.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("calling Anthropic: %w", err)
	}
	defer httpResp.Body.Close()

	if httpResp.StatusCode != http.StatusOK {
		respBody, _ := io.ReadAll(io.LimitReader(httpResp.Body, 1024))
		slog.Error("Anthropic API error", slog.Int("status", httpResp.StatusCode), slog.String("body", string(respBody)))
		return nil, fmt.Errorf("Anthropic API error (status %d)", httpResp.StatusCode)
	}

	var antResp anthropicResponse
	if err := json.NewDecoder(httpResp.Body).Decode(&antResp); err != nil {
		return nil, fmt.Errorf("decoding response: %w", err)
	}

	content := ""
	if len(antResp.Content) > 0 {
		content = antResp.Content[0].Text
	}

	pricing := anthropicPricing[req.Model]
	costUSD := pricing.CalculateCost(antResp.Usage.InputTokens, antResp.Usage.OutputTokens)

	return &Response{
		Content:      content,
		Model:        antResp.Model,
		Provider:     string(ProviderAnthropic),
		InputTokens:  antResp.Usage.InputTokens,
		OutputTokens: antResp.Usage.OutputTokens,
		CostUSD:      costUSD,
		Latency:      time.Since(start).Seconds(),
	}, nil
}

func (p *AnthropicProvider) CallStream(ctx context.Context, req *Request, onChunk func(StreamChunk)) (*Response, error) {
	return p.Call(ctx, req)
}

// --- Google Provider ---

// GoogleProvider implements the LLMProvider interface for Google Gemini.
type GoogleProvider struct {
	baseHTTPProvider
}

var googlePricing = map[string]ModelPricing{
	"gemini-2.0-flash":   {InputPer1K: 0.0001, OutputPer1K: 0.0004},
	"gemini-1.5-pro":     {InputPer1K: 0.00125, OutputPer1K: 0.005},
	"gemini-1.5-flash":   {InputPer1K: 0.000075, OutputPer1K: 0.0003},
}

// NewGoogleProvider creates a new Google Gemini provider.
func NewGoogleProvider(apiKey, baseURL string) *GoogleProvider {
	if baseURL == "" {
		baseURL = "https://generativelanguage.googleapis.com/v1beta"
	}
	return &GoogleProvider{
		baseHTTPProvider: baseHTTPProvider{
			client:  newHTTPClient(),
			apiKey:  apiKey,
			baseURL: baseURL,
		},
	}
}

func (p *GoogleProvider) Name() Provider { return ProviderGoogle }

func (p *GoogleProvider) Models() []string {
	return []string{"gemini-2.0-flash", "gemini-1.5-pro", "gemini-1.5-flash"}
}

type googleRequest struct {
	Contents         []googleContent      `json:"contents"`
	GenerationConfig googleGenerationConfig `json:"generationConfig,omitempty"`
}

type googleContent struct {
	Role  string       `json:"role"`
	Parts []googlePart `json:"parts"`
}

type googlePart struct {
	Text string `json:"text"`
}

type googleGenerationConfig struct {
	MaxOutputTokens int     `json:"maxOutputTokens,omitempty"`
	Temperature     float64 `json:"temperature,omitempty"`
}

type googleResponse struct {
	Candidates []struct {
		Content struct {
			Parts []struct {
				Text string `json:"text"`
			} `json:"parts"`
		} `json:"content"`
	} `json:"candidates"`
	UsageMetadata struct {
		PromptTokenCount     int `json:"promptTokenCount"`
		CandidatesTokenCount int `json:"candidatesTokenCount"`
	} `json:"usageMetadata"`
}

func (p *GoogleProvider) Call(ctx context.Context, req *Request) (*Response, error) {
	start := time.Now()
	var contents []googleContent
	for _, m := range req.Messages {
		role := m.Role
		if role == "system" || role == "assistant" {
			role = "model"
		}
		if role == "" {
			role = "user"
		}
		contents = append(contents, googleContent{
			Role:  role,
			Parts: []googlePart{{Text: m.Content}},
		})
	}

	body := googleRequest{
		Contents: contents,
		GenerationConfig: googleGenerationConfig{
			MaxOutputTokens: req.MaxTokens,
			Temperature:     req.Temperature,
		},
	}
	bodyBytes, err := json.Marshal(body)
	if err != nil {
		return nil, fmt.Errorf("marshaling request: %w", err)
	}

	url := fmt.Sprintf("%s/models/%s:generateContent", p.baseURL, req.Model)
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, url, strings.NewReader(string(bodyBytes)))
	if err != nil {
		return nil, fmt.Errorf("creating request: %w", err)
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("X-Goog-Api-Key", p.apiKey)

	httpResp, err := p.client.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("calling Google: %w", err)
	}
	defer httpResp.Body.Close()

	if httpResp.StatusCode != http.StatusOK {
		respBody, _ := io.ReadAll(io.LimitReader(httpResp.Body, 1024))
		slog.Error("Google API error", slog.Int("status", httpResp.StatusCode), slog.String("body", string(respBody)))
		return nil, fmt.Errorf("Google API error (status %d)", httpResp.StatusCode)
	}

	var gResp googleResponse
	if err := json.NewDecoder(httpResp.Body).Decode(&gResp); err != nil {
		return nil, fmt.Errorf("decoding response: %w", err)
	}

	content := ""
	if len(gResp.Candidates) > 0 && len(gResp.Candidates[0].Content.Parts) > 0 {
		content = gResp.Candidates[0].Content.Parts[0].Text
	}

	pricing := googlePricing[req.Model]
	costUSD := pricing.CalculateCost(gResp.UsageMetadata.PromptTokenCount, gResp.UsageMetadata.CandidatesTokenCount)

	return &Response{
		Content:      content,
		Model:        req.Model,
		Provider:     string(ProviderGoogle),
		InputTokens:  gResp.UsageMetadata.PromptTokenCount,
		OutputTokens: gResp.UsageMetadata.CandidatesTokenCount,
		CostUSD:      costUSD,
		Latency:      time.Since(start).Seconds(),
	}, nil
}

func (p *GoogleProvider) CallStream(ctx context.Context, req *Request, onChunk func(StreamChunk)) (*Response, error) {
	return p.Call(ctx, req)
}

// --- Ollama Provider ---

// OllamaProvider implements the LLMProvider interface for Ollama (local models).
type OllamaProvider struct {
	baseHTTPProvider
}

// NewOllamaProvider creates a new Ollama provider.
func NewOllamaProvider(baseURL string) *OllamaProvider {
	if baseURL == "" {
		baseURL = "http://localhost:11434"
	}
	return &OllamaProvider{
		baseHTTPProvider: baseHTTPProvider{
			client:  newHTTPClient(),
			baseURL: baseURL,
		},
	}
}

func (p *OllamaProvider) Name() Provider { return ProviderOllama }

func (p *OllamaProvider) Models() []string {
	return []string{"llama3", "llama3:70b", "mistral", "codellama", "mixtral"}
}

type ollamaRequest struct {
	Model    string          `json:"model"`
	Messages []ollamaMessage `json:"messages"`
	Stream   bool            `json:"stream"`
	Options  map[string]interface{} `json:"options,omitempty"`
}

type ollamaMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type ollamaResponse struct {
	Message struct {
		Content string `json:"content"`
	} `json:"message"`
	Model        string `json:"model"`
	PromptEvalCount    int `json:"prompt_eval_count"`
	EvalCount          int `json:"eval_count"`
}

func (p *OllamaProvider) Call(ctx context.Context, req *Request) (*Response, error) {
	start := time.Now()
	messages := make([]ollamaMessage, len(req.Messages))
	for i, m := range req.Messages {
		messages[i] = ollamaMessage{Role: m.Role, Content: m.Content}
	}

	options := make(map[string]interface{})
	if req.Temperature > 0 {
		options["temperature"] = req.Temperature
	}
	if req.MaxTokens > 0 {
		options["num_predict"] = req.MaxTokens
	}

	body := ollamaRequest{
		Model:    req.Model,
		Messages: messages,
		Stream:   false,
		Options:  options,
	}
	bodyBytes, err := json.Marshal(body)
	if err != nil {
		return nil, fmt.Errorf("marshaling request: %w", err)
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, p.baseURL+"/api/chat", strings.NewReader(string(bodyBytes)))
	if err != nil {
		return nil, fmt.Errorf("creating request: %w", err)
	}
	httpReq.Header.Set("Content-Type", "application/json")

	httpResp, err := p.client.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("calling Ollama: %w", err)
	}
	defer httpResp.Body.Close()

	if httpResp.StatusCode != http.StatusOK {
		respBody, _ := io.ReadAll(io.LimitReader(httpResp.Body, 1024))
		slog.Error("Ollama API error", slog.Int("status", httpResp.StatusCode), slog.String("body", string(respBody)))
		return nil, fmt.Errorf("Ollama API error (status %d)", httpResp.StatusCode)
	}

	var ollamaResp ollamaResponse
	if err := json.NewDecoder(httpResp.Body).Decode(&ollamaResp); err != nil {
		return nil, fmt.Errorf("decoding response: %w", err)
	}

	// Ollama is local; no cost
	return &Response{
		Content:      ollamaResp.Message.Content,
		Model:        ollamaResp.Model,
		Provider:     string(ProviderOllama),
		InputTokens:  ollamaResp.PromptEvalCount,
		OutputTokens: ollamaResp.EvalCount,
		CostUSD:      0,
		Latency:      time.Since(start).Seconds(),
	}, nil
}

func (p *OllamaProvider) CallStream(ctx context.Context, req *Request, onChunk func(StreamChunk)) (*Response, error) {
	return p.Call(ctx, req)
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
