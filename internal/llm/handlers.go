package llm

import (
	"context"
	"encoding/json"
	"fmt"
	"os"

	"github.com/foundry-ai/foundry/internal/model"
)

// NewStepHandler creates a step handler function for a given handler name.
func NewStepHandler(registry *Registry, handlerName string) func(ctx context.Context, step model.Step, input []byte) ([]byte, float64, error) {
	handler := registry.MakeHandler(handlerName)

	return func(ctx context.Context, step model.Step, input []byte) ([]byte, float64, error) {
		resp, err := handler(ctx, step.Config, input)
		if err != nil {
			return nil, 0, fmt.Errorf("LLM handler %s: %w", handlerName, err)
		}

		output, err := json.Marshal(resp)
		if err != nil {
			return nil, 0, fmt.Errorf("marshaling LLM response: %w", err)
		}

		return output, resp.CostUSD, nil
	}
}

// RegisterAllHandlers registers all LLM step handlers on the executor.
func RegisterAllHandlers(registry *Registry, registerFn func(string, func(context.Context, model.Step, []byte) ([]byte, float64, error))) {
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

	for _, name := range handlers {
		registerFn(name, NewStepHandler(registry, name))
	}
}
