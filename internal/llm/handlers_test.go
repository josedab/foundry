package llm

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"testing"

	"github.com/foundry-ai/foundry/internal/model"
)

// testProvider implements LLMProvider for handler testing.
type testProvider struct {
	name    Provider
	models  []string
	callErr error
}

func (p *testProvider) Name() Provider { return p.name }
func (p *testProvider) Models() []string { return p.models }
func (p *testProvider) Call(_ context.Context, req *Request) (*Response, error) {
	if p.callErr != nil {
		return nil, p.callErr
	}
	return &Response{
		Content:  "test response for " + req.Model,
		Model:    req.Model,
		Provider: string(p.name),
		CostUSD:  0.01,
	}, nil
}
func (p *testProvider) CallStream(ctx context.Context, req *Request, onChunk func(StreamChunk)) (*Response, error) {
	return p.Call(ctx, req)
}

func setupHandlerTestRegistry() *Registry {
	logger := slog.Default()
	reg := NewRegistry(logger)
	reg.Register(&testProvider{
		name:   "openai",
		models: []string{"gpt-4o", "gpt-4o-mini"},
	})
	reg.Register(&testProvider{
		name:   "anthropic",
		models: []string{"claude-sonnet-4-20250514"},
	})
	reg.Register(&testProvider{
		name:   "google",
		models: []string{"gemini-2.0-flash"},
	})
	reg.Register(&testProvider{
		name:   "ollama",
		models: []string{"llama3"},
	})
	return reg
}

func TestRegisterAllHandlers(t *testing.T) {
	reg := setupHandlerTestRegistry()

	registered := make(map[string]bool)
	registerFn := func(name string, handler func(context.Context, model.Step, []byte) ([]byte, float64, error)) {
		registered[name] = true
	}

	RegisterAllHandlers(reg, registerFn)

	expectedHandlers := []string{"openai.chat", "anthropic.chat", "google.chat", "ollama.chat", "llm.chat"}
	for _, name := range expectedHandlers {
		if !registered[name] {
			t.Errorf("expected handler %s to be registered", name)
		}
	}
	if len(registered) != 5 {
		t.Errorf("expected 5 handlers, got %d", len(registered))
	}
}

func TestNewStepHandler_Valid(t *testing.T) {
	reg := setupHandlerTestRegistry()
	handler := NewStepHandler(reg, "openai.chat")
	if handler == nil {
		t.Fatal("expected non-nil handler")
	}

	step := model.Step{
		ID:      "step1",
		Handler: "openai.chat",
		Config: map[string]interface{}{
			"model":  "gpt-4o",
			"prompt": "Hello",
		},
	}

	output, cost, err := handler(context.Background(), step, nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cost != 0.01 {
		t.Errorf("expected cost 0.01, got %f", cost)
	}
	if len(output) == 0 {
		t.Error("expected non-empty output")
	}

	var resp Response
	if err := json.Unmarshal(output, &resp); err != nil {
		t.Fatalf("output is not valid JSON: %v", err)
	}
}

func TestNewStepHandler_ErrorWrapping(t *testing.T) {
	reg := NewRegistry(slog.Default())
	reg.Register(&testProvider{
		name:    "failing",
		models:  []string{"fail-model"},
		callErr: fmt.Errorf("provider error"),
	})

	handler := NewStepHandler(reg, "failing.chat")
	step := model.Step{
		Config: map[string]interface{}{
			"model":  "fail-model",
			"prompt": "test",
		},
	}

	_, _, err := handler(context.Background(), step, nil)
	if err == nil {
		t.Fatal("expected error")
	}
	// Check error wrapping format
	if err.Error() == "" {
		t.Error("expected non-empty error message")
	}
}

func TestNewStepHandler_MissingModel(t *testing.T) {
	reg := setupHandlerTestRegistry()
	handler := NewStepHandler(reg, "openai.chat")

	step := model.Step{
		Config: map[string]interface{}{
			"prompt": "Hello",
			// no "model" key
		},
	}

	_, _, err := handler(context.Background(), step, nil)
	if err == nil {
		t.Error("expected error for missing model")
	}
}

func TestNewStepHandler_WithInput(t *testing.T) {
	reg := setupHandlerTestRegistry()
	handler := NewStepHandler(reg, "openai.chat")

	step := model.Step{
		Config: map[string]interface{}{
			"model": "gpt-4o",
		},
	}

	input := []byte(`{"content": "input message"}`)
	output, _, err := handler(context.Background(), step, input)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(output) == 0 {
		t.Error("expected non-empty output")
	}
}

func TestNewStepHandler_WithSystemPrompt(t *testing.T) {
	reg := setupHandlerTestRegistry()
	handler := NewStepHandler(reg, "openai.chat")

	step := model.Step{
		Config: map[string]interface{}{
			"model":         "gpt-4o",
			"prompt":        "Hello",
			"system_prompt": "You are helpful",
		},
	}

	output, _, err := handler(context.Background(), step, nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(output) == 0 {
		t.Error("expected non-empty output")
	}
}

func TestRegisterDefaults_WithAllKeys(t *testing.T) {
	reg := NewRegistry(slog.Default())
	cfg := map[string]string{
		"OPENAI_API_KEY":    "test-openai",
		"OPENAI_BASE_URL":   "",
		"ANTHROPIC_API_KEY": "test-anthropic",
		"ANTHROPIC_BASE_URL": "",
		"GOOGLE_API_KEY":    "test-google",
		"GOOGLE_BASE_URL":   "",
		"OLLAMA_BASE_URL":  "http://localhost:11434",
	}
	RegisterDefaults(reg, cfg)

	// Should have 4 providers registered
	reg.mu.RLock()
	providerCount := len(reg.providers)
	reg.mu.RUnlock()

	if providerCount != 4 {
		t.Errorf("expected 4 providers, got %d", providerCount)
	}
}

func TestRegisterDefaults_NoKeys(t *testing.T) {
	reg := NewRegistry(slog.Default())
	cfg := map[string]string{
		"OPENAI_API_KEY":    "",
		"ANTHROPIC_API_KEY": "",
		"GOOGLE_API_KEY":    "",
		"OLLAMA_BASE_URL":  "",
	}
	RegisterDefaults(reg, cfg)

	reg.mu.RLock()
	providerCount := len(reg.providers)
	reg.mu.RUnlock()

	if providerCount != 0 {
		t.Errorf("expected 0 providers with no keys, got %d", providerCount)
	}
}

func TestNewStepHandler_CustomMaxTokensAndTemp(t *testing.T) {
	reg := setupHandlerTestRegistry()
	handler := NewStepHandler(reg, "openai.chat")

	step := model.Step{
		Config: map[string]interface{}{
			"model":       "gpt-4o",
			"prompt":      "Hello",
			"max_tokens":  float64(512),
			"temperature": float64(0.5),
		},
	}

	_, _, err := handler(context.Background(), step, nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestNewStepHandler_RawInputFallback(t *testing.T) {
	reg := setupHandlerTestRegistry()
	handler := NewStepHandler(reg, "openai.chat")

	step := model.Step{
		Config: map[string]interface{}{
			"model": "gpt-4o",
		},
	}

	// Non-JSON input
	input := []byte("plain text input")
	output, _, err := handler(context.Background(), step, input)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(output) == 0 {
		t.Error("expected non-empty output")
	}
}
