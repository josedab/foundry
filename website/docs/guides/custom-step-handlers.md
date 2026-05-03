---
sidebar_position: 1
---

# Custom Step Handlers

Foundry's `Executor.RegisterHandler` method is the primary extension point for adding domain-specific step logic. All step execution flows through registered handlers.

## StepHandler Signature

```go
type StepHandler func(ctx context.Context, step model.Step, input []byte) (output []byte, costUSD float64, err error)
```

| Parameter | Description |
|-----------|-------------|
| `ctx` | Request context; carries deadlines from step `timeout` and cancellation signals |
| `step` | The step definition including `Handler`, `Config`, `Type`, and `Dependencies` |
| `input` | Raw JSON input bytes from the previous step's output or the execution input |
| **Return: `output`** | Raw JSON bytes to store as step output; available to downstream steps |
| **Return: `costUSD`** | Actual USD cost incurred (e.g., LLM API cost); recorded by the cost tracker and checked against `cost_budget` |
| **Return: `err`** | Non-nil triggers retry logic (if a `RetryPolicy` is configured) or marks the step as failed |

## Registering Handlers

Register handlers on the executor before the tick loop starts:

```go
executor := engine.NewExecutor(db, tracker, logger)
executor.RegisterHandler("openai.chat", openaiChatHandler)
executor.RegisterHandler("knowledge_base.search", kbSearchHandler)
```

## Adding a New Step Type

1. **Define the type** in `internal/model/workflow.go`:
   ```go
   StepTypeMyNew StepType = "my_new"
   ```

2. **Register in parser** (`internal/parser/yaml.go`): Add the new type to `parseStepType()`

3. **Map to a latency class** in `internal/engine/scheduler.go`: Add a case to `LatencyClass()`

4. **Configure worker pool** in `cmd/foundry/main.go`: Add pool size configuration

5. **Register a handler** via `executor.RegisterHandler("my_handler", handlerFunc)`
