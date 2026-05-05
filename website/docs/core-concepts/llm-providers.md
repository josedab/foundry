---
sidebar_position: 7
---

# LLM Providers

Foundry includes a multi-provider LLM system that connects `inference` steps to real LLM APIs. The system supports model routing, fallback chains, streaming, and per-token cost tracking.

## Supported Providers

| Provider | Handler Name | Environment Variables | Example Models |
|----------|-------------|----------------------|----------------|
| **OpenAI** | `openai.chat` | `OPENAI_API_KEY`, `OPENAI_BASE_URL` | `gpt-4o`, `gpt-4o-mini`, `gpt-4-turbo` |
| **Anthropic** | `anthropic.chat` | `ANTHROPIC_API_KEY`, `ANTHROPIC_BASE_URL` | `claude-sonnet-4-20250514`, `claude-3-5-haiku-20241022` |
| **Google AI** | `google.chat` | `GOOGLE_API_KEY`, `GOOGLE_BASE_URL` | `gemini-pro`, `gemini-flash` |
| **Ollama** | `ollama.chat` | `OLLAMA_BASE_URL` | Any locally hosted model |
| **Auto-Route** | `llm.chat` | _(uses all configured providers)_ | Routes based on model name |

## Quick Setup

Set the API key for each provider you want to use. Providers without a key are silently skipped:

```bash
# Required: at least one provider
export OPENAI_API_KEY="sk-..."

# Optional: additional providers for fallback and routing
export ANTHROPIC_API_KEY="sk-ant-..."
export GOOGLE_API_KEY="AIza..."

# Optional: local models via Ollama
export OLLAMA_BASE_URL="http://localhost:11434"
```

Then reference the provider in your workflow:

```yaml
steps:
  - id: classify
    type: inference
    handler: openai.chat
    config:
      model: gpt-4o-mini
      system_prompt: "Classify this ticket: {input.text}"
      temperature: 0.3
```

## Model Routing

The generic `llm.chat` handler auto-routes to the correct provider based on the model name:

```yaml
steps:
  - id: summarize
    type: inference
    handler: llm.chat  # auto-routes based on model name
    config:
      model: gpt-4o    # → routes to OpenAI
      system_prompt: "Summarize: {input.text}"
```

You can also use explicit provider prefixes for disambiguation:

```yaml
config:
  model: openai/gpt-4o           # explicit OpenAI
  model: anthropic/claude-sonnet-4-20250514  # explicit Anthropic
  model: google/gemini-pro        # explicit Google
  model: ollama/llama3            # explicit Ollama
```

The `Registry` resolves models in this order:
1. Check for explicit provider prefix (`openai/gpt-4o`)
2. Try each registered provider to find one that supports the model name
3. If no match, return an error

## Fallback Chains

Foundry supports automatic fallback when a model is unavailable or the request fails. Built-in fallback chains:

| Primary Model | Fallback Chain |
|---|---|
| `gpt-4o` | → `openai/gpt-4o-mini` → `anthropic/claude-3-5-haiku-20241022` |
| `claude-sonnet-4-20250514` | → `anthropic/claude-3-5-haiku-20241022` → `openai/gpt-4o` |

### SDK Fallback Configuration

Use the Go SDK to set custom fallback models:

```go
wf := sdk.NewWorkflow("summarizer", "1.0").
    WithCostBudget(0.10, "suspend").
    AddStep(
        sdk.NewModelCall("summarize").
            Model("gpt-4o").
            Fallback("gpt-4o-mini").  // falls back if gpt-4o fails or is over budget
            Prompt("Summarize: {input.text}"),
    )
```

The scheduler uses fallback models when:
- The primary model's API returns an error (rate limit, timeout, server error)
- The remaining cost budget is insufficient for the primary model
- The primary provider is not configured (no API key set)

## Configuration Reference

### OpenAI

```bash
# Required
export OPENAI_API_KEY="sk-..."

# Optional: custom base URL (for proxies or compatible APIs like Azure OpenAI)
export OPENAI_BASE_URL="https://my-proxy.example.com/v1"
```

Works with any OpenAI-compatible API (Azure OpenAI, vLLM, LiteLLM, etc.) by setting `OPENAI_BASE_URL`.

### Anthropic

```bash
# Required
export ANTHROPIC_API_KEY="sk-ant-..."

# Optional: custom base URL
export ANTHROPIC_BASE_URL="https://my-proxy.example.com"
```

### Google AI

```bash
# Required
export GOOGLE_API_KEY="AIza..."

# Optional: custom base URL
export GOOGLE_BASE_URL="https://my-proxy.example.com"
```

### Ollama (Local Models)

```bash
# Required: Ollama must be running
export OLLAMA_BASE_URL="http://localhost:11434"
```

No API key required. Ollama provides free local inference with open-weight models (Llama 3, Mistral, CodeGemma, etc.).

```yaml
steps:
  - id: local_inference
    type: inference
    handler: ollama.chat
    config:
      model: llama3
      system_prompt: "Summarize this document."
```

## Step Configuration Fields

When using an `inference` step, the `config` block supports these fields:

| Field | Type | Default | Description |
|-------|------|---------|-------------|
| `model` | `string` | — | Model identifier (required) |
| `system_prompt` | `string` | — | System prompt with template variable support |
| `temperature` | `number` | `1.0` | Sampling temperature (0.0 = deterministic, 2.0 = creative) |
| `max_tokens` | `integer` | Provider default | Maximum tokens in the response |

## Custom LLM Providers

To add a provider not included in Foundry, implement the `LLMProvider` interface:

```go
type LLMProvider interface {
    Name() Provider
    Call(ctx context.Context, req *Request) (*Response, error)
    CallStream(ctx context.Context, req *Request, onChunk func(StreamChunk)) (*Response, error)
    Models() []string
}
```

Register it during server initialization:

```go
registry := llm.NewRegistry(logger)
registry.Register(myCustomProvider)
```

The `Response` struct includes `InputTokens`, `OutputTokens`, and `CostUSD` fields, enabling automatic cost tracking against the workflow's `cost_budget`.

## Cost Tracking

Every LLM call automatically tracks:
- **Input tokens** — tokens sent to the model
- **Output tokens** — tokens generated by the model
- **Cost in USD** — calculated from the model's pricing

This data flows into the [cost tracker](/docs/core-concepts/cost-management) and is checked against the workflow's `cost_budget` after each step completes.

## Streaming

Foundry supports real-time token-by-token streaming via Server-Sent Events (SSE):

```bash
# Stream LLM output tokens as they're generated
curl -N http://localhost:8080/api/v1/executions/<EXEC_ID>/stream
```

Streaming works with all providers that support it (OpenAI, Anthropic, Google). The `CallStream` method on each provider handles the streaming protocol.

## See Also

- [Step Types](/docs/core-concepts/step-types) — All available step types including `inference`
- [Cost Management](/docs/core-concepts/cost-management) — Budget enforcement and cost tracking
- [Deployment](/docs/guides/deployment) — Full environment variable reference
