---
sidebar_position: 2
---

# Go SDK

The Go SDK provides a type-safe client and a fluent workflow builder. It lives in [`pkg/sdk/`](https://github.com/foundry-ai/foundry/tree/main/pkg/sdk).

## Installation

```bash
go get github.com/foundry-ai/foundry/pkg/sdk
```

## Quick Start

```go
package main

import (
    "context"
    "fmt"
    sdk "github.com/foundry-ai/foundry/pkg/sdk"
)

func main() {
    client := sdk.NewClient("http://localhost:8080")
    ctx := context.Background()

    // Build a workflow programmatically
    wf := sdk.NewWorkflow("support-agent", "1.0").
        WithCostBudget(0.50, "terminate").
        WithTimeout("30s").
        AddStep(
            sdk.NewModelCall("classify").
                Model("gpt-4o-mini").
                Prompt("Classify: {input.text}").
                Outputs("category", "confidence"),
        ).
        AddStep(
            sdk.NewToolCall("retrieve").
                Tool("knowledge_base_search").
                Input("query", "{classify.category}").
                DependsOn("classify"),
        )

    // Deploy and run
    deployed, err := client.DeployWorkflow(ctx, wf.ToYAML())
    if err != nil {
        panic(err)
    }

    exec, err := client.StartExecution(ctx, deployed.ID, map[string]interface{}{
        "text": "I can't access my account",
    })
    if err != nil {
        panic(err)
    }
    fmt.Printf("Execution %s started\n", exec.ID)
}
```

## Client Options

```go
// API key authentication
client := sdk.NewClient("http://localhost:8080",
    sdk.WithAPIKey("my-secret-key"),
)

// Custom HTTP client (e.g., for timeouts, proxies, or TLS)
client := sdk.NewClient("http://localhost:8080",
    sdk.WithHTTPClient(&http.Client{Timeout: 60 * time.Second}),
)

// Multi-tenant: set X-Tenant-ID header on every request
client := sdk.NewClient("http://localhost:8080",
    sdk.WithAPIKey("my-secret-key"),
    sdk.WithTenantID("tenant-abc-123"),
)
```

| Option | Description |
|--------|-------------|
| `WithAPIKey(key)` | Sets the `Authorization: Bearer <key>` header |
| `WithHTTPClient(client)` | Uses a custom `*http.Client` |
| `WithTenantID(id)` | Sets the `X-Tenant-ID` header for multi-tenant isolation |

## Workflow Builder

The SDK provides a fluent builder for constructing workflow definitions:

| Builder Method | Description |
|----------------|-------------|
| `NewWorkflow(name, version)` | Create a new workflow builder |
| `WithDescription(desc)` | Set human-readable description |
| `WithCostBudget(amount, action)` | Set cost budget and action (terminate/suspend/warn) |
| `WithTimeout(duration)` | Set execution timeout |
| `AddStep(step)` | Add a step to the workflow |
| `ToYAML()` | Serialize to YAML (returns empty string on error) |
| `ToYAMLErr()` | Serialize to YAML with error handling |

### Step Builders

| Builder | Description |
|---------|-------------|
| `NewModelCall(id)` | LLM inference step |
| `NewToolCall(id)` | Tool/IO invocation step |
| `NewCondition(id)` | Conditional branching step |
| `NewHumanGate(id)` | Human approval gate |

### Model Fallback

```go
wf := sdk.NewWorkflow("summarizer", "1.0").
    WithCostBudget(0.10, "suspend").
    AddStep(
        sdk.NewModelCall("summarize").
            Model("gpt-4o").
            Fallback("gpt-4o-mini").
            Prompt("Summarize: {input.text}"),
    )
```

## API Coverage

| REST Endpoint | SDK Method | Status |
|---------------|-----------|--------|
| `POST /api/v1/workflows` | `DeployWorkflow()` | ✅ |
| `GET /api/v1/workflows` | `ListWorkflows()` | ✅ |
| `GET /api/v1/workflows/{id}` | `GetWorkflow()` | ✅ |
| `DELETE /api/v1/workflows/{id}` | `DeleteWorkflow()` | ✅ |
| `POST /api/v1/workflows/{id}/run` | `StartExecution()` | ✅ |
| `GET /api/v1/executions` | `ListExecutions()` | ✅ |
| `GET /api/v1/executions/{id}` | `GetExecution()` | ✅ |
| `POST /api/v1/executions/{id}/cancel` | `CancelExecution()` | ✅ |
| `POST /api/v1/executions/{id}/suspend` | `SuspendExecution()` | ✅ |
| `POST /api/v1/executions/{id}/resume` | `ResumeExecution()` | ✅ |
| `GET /api/v1/health` | `Health()` | ✅ |
| `GET /api/v1/stats` | `Stats()` | ✅ |

## Source

See [`pkg/sdk/`](https://github.com/foundry-ai/foundry/tree/main/pkg/sdk) for the full source code.
