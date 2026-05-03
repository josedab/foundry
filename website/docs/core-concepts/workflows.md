---
sidebar_position: 1
---

# Workflows

Foundry uses **declarative capability graphs** — YAML-based workflow definitions with latency-aware scheduling and cost-budget enforcement.

## Defining Workflows (YAML)

```yaml
name: customer-support-agent
version: "1.0"
cost_budget: 0.50

steps:
  - id: classify
    name: Classify Ticket
    type: inference
    handler: openai.chat
    config:
      model: gpt-4o-mini
      system_prompt: "Classify this ticket: {input.text}"

  - id: retrieve
    name: Knowledge Base Search
    type: io
    handler: knowledge_base.search
    config:
      query: "{classify.category}"
    dependencies:
      - classify

  - id: check_escalation
    name: Check Escalation
    type: cpu
    handler: rules.evaluate
    config:
      expression: "classify.confidence < 0.7"
    dependencies:
      - classify

  - id: generate_response
    name: Generate Response
    type: inference
    handler: openai.chat
    dependencies:
      - retrieve
    config:
      model: gpt-4o
      system_prompt: |
        Context: {retrieve.results}
        Ticket: {input.text}
        Generate a helpful response.
```

## Step Types

| Type | Description | Key Fields |
|------|-------------|------------|
| `inference` | LLM/model inference | `handler`, `config` (model, system_prompt, temperature) |
| `io` | External I/O (APIs, databases) | `handler`, `config` |
| `cpu` | Local computation / conditional logic | `handler`, `config` (expression) |
| `human_approval` | Wait for human approval | `handler`, `config` (prompt), `timeout` |

## Go SDK (Programmatic)

Build workflows programmatically with the Go SDK:

```go
package main

import (
    "context"
    "fmt"
    sdk "github.com/foundry-ai/foundry/pkg/sdk"
)

func main() {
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
        ).
        AddStep(
            sdk.NewCondition("check_escalation").
                Expression("classify.confidence < 0.7").
                DependsOn("classify"),
        ).
        AddStep(
            sdk.NewHumanGate("manager_review").
                Prompt("Review escalated ticket: {input.text}").
                Timeout("1h").
                When("check_escalation.result == true").
                DependsOn("check_escalation"),
        )

    client := sdk.NewClient("http://localhost:8080")
    ctx := context.Background()

    deployed, _ := client.DeployWorkflow(ctx, wf.ToYAML())
    exec, _ := client.StartExecution(ctx, deployed.ID, map[string]interface{}{
        "text": "I can't access my account",
    })
    fmt.Printf("Execution %s started\n", exec.ID)
}
```

## Architecture

Steps in a workflow form a **Directed Acyclic Graph (DAG)**. Foundry automatically:

- **Detects cycles** at parse time, rejecting invalid workflows
- **Resolves dependencies** to determine execution order
- **Schedules steps** to the appropriate worker pool based on latency class
- **Tracks costs** per-execution with configurable budget limits

## Configuration

All configuration is via environment variables:

| Variable | Default | Description |
|----------|---------|-------------|
| `FOUNDRY_DEV_MODE` | `false` | Use SQLite (dev) vs PostgreSQL (prod) |
| `FOUNDRY_HTTP_PORT` | `8080` | REST API port |
| `FOUNDRY_GRPC_PORT` | `9090` | gRPC API port _(reserved)_ |
| `FOUNDRY_DATABASE_URL` | `foundry.db` | SQLite path or PostgreSQL URL |
| `FOUNDRY_LOG_LEVEL` | `info` | Log level (debug/info/warn/error) |
| `FOUNDRY_SHUTDOWN_TIMEOUT` | `30s` | Graceful shutdown timeout |
| `FOUNDRY_INFERENCE_WORKERS` | `2` | Inference worker pool size |
| `FOUNDRY_IO_WORKERS` | `4` | IO worker pool size |
| `FOUNDRY_CPU_WORKERS` | `2` | CPU worker pool size |
| `FOUNDRY_HUMAN_APPROVAL_WORKERS` | `1` | Human approval pool size |
| `FOUNDRY_API_KEY` | _(unset)_ | API key for Bearer auth |
| `FOUNDRY_CORS_ORIGINS` | _(unset)_ | Allowed CORS origins |
| `FOUNDRY_OTLP_ENDPOINT` | _(unset)_ | OpenTelemetry endpoint |

> **Deep dive:** See [ARCHITECTURE.md](https://github.com/foundry-ai/foundry/blob/main/ARCHITECTURE.md) for execution lifecycle, state machines, and sequence diagrams.
