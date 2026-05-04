// Package llm provides LLM step handlers for built-in providers (OpenAI,
// Anthropic, Google, Ollama) and a generic handler for custom endpoints.
package llm

import (
	"context"
	"encoding/json"
	"fmt"
	"os"

	"github.com/foundry-ai/foundry/internal/model"
)

// NewStepHandler creates a step handler function for a given LLM handler name.
// The returned function conforms to the executor's StepHandler signature and
// delegates to the [Registry] to resolve the appropriate LLM provider.
//
// The handler marshals the LLM response to JSON and extracts the cost (USD)
// from the response metadata for budget tracking.
func NewStepHandler(registry *Registry, handlerName string) func(ctx context.Context, step model.Step, input []byte) ([]byte, float64, error) {
	handler := registry.MakeHandler(handlerName)

	return func(ctx context.Context, step model.Step, input []byte) ([]byte, float64, error) {
		// Delegate to the registry-resolved provider for this handler name.
		// The provider executes the LLM call and returns a Response with
		// token counts and cost metadata.
		resp, err := handler(ctx, step.Config, input)
		if err != nil {
			return nil, 0, fmt.Errorf("LLM handler %s: %w", handlerName, err)
		}

		output, err := json.Marshal(resp)
		if err != nil {
			return nil, 0, fmt.Errorf("marshaling LLM response: %w", err)
		}

		// Return the cost (USD) from the provider response so the cost tracker
		// can accumulate it against the workflow's cost_budget.
		return output, resp.CostUSD, nil
	}
}

// RegisterAllHandlers registers all built-in LLM step handlers on the executor.
// It reads API keys and base URLs from environment variables, initializes the
// provider registry with defaults, and registers handlers for:
//   - openai.chat: OpenAI chat completions (requires OPENAI_API_KEY)
//   - anthropic.chat: Anthropic messages API (requires ANTHROPIC_API_KEY)
//   - google.chat: Google AI chat (requires GOOGLE_API_KEY)
//   - ollama.chat: Ollama local inference (requires OLLAMA_BASE_URL)
//   - llm.chat: Generic handler that routes based on step config
//
// The registerFn callback is typically [engine.Executor.RegisterHandler].
func RegisterAllHandlers(registry *Registry, registerFn func(string, func(context.Context, model.Step, []byte) ([]byte, float64, error))) {
	// Collect API keys and base URLs from environment. Providers whose
	// API key is not set are silently skipped during registration, so
	// only configured providers become available for routing.
	envCfg := map[string]string{
		"OPENAI_API_KEY":    os.Getenv("OPENAI_API_KEY"),
		"OPENAI_BASE_URL":  os.Getenv("OPENAI_BASE_URL"),
		"ANTHROPIC_API_KEY": os.Getenv("ANTHROPIC_API_KEY"),
		"ANTHROPIC_BASE_URL": os.Getenv("ANTHROPIC_BASE_URL"),
		"GOOGLE_API_KEY":    os.Getenv("GOOGLE_API_KEY"),
		"GOOGLE_BASE_URL":  os.Getenv("GOOGLE_BASE_URL"),
		"OLLAMA_BASE_URL":  os.Getenv("OLLAMA_BASE_URL"),
	}
	RegisterDefaults(registry, envCfg)

	handlers := []string{
		"openai.chat",
		"anthropic.chat",
		"google.chat",
		"ollama.chat",
		"llm.chat",
	}

	// Register each named handler on the executor. Each handler wraps
	// NewStepHandler which resolves the provider via the registry and
	// extracts cost metadata for budget tracking.
	for _, name := range handlers {
		registerFn(name, NewStepHandler(registry, name))
	}
}
