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

| Type | Description | Key Fields | Scheduler Pool |
|------|-------------|------------|----------------|
| `inference` | LLM/model inference | `handler`, `config` (model, system_prompt, temperature) | inference |
| `io` | External I/O (APIs, databases) | `handler`, `config` | io |
| `cpu` | Local computation / conditional logic | `handler`, `config` (expression) | cpu |
| `human_approval` | Wait for human approval | `handler`, `config` (prompt), `timeout` | human_approval |
| `agent_loop` | Autonomous agent with iterative tool-use loop | `handler`, `config` (model, tools, max_iterations) | inference |
| `workflow` | Sub-workflow invocation (nested DAG) | `handler`, `config` (workflow_id) | io |
| `eval` | Evaluation / scoring of outputs | `handler`, `config` (criteria, rubric) | cpu |
| `memory` | Read/write execution memory or context | `handler`, `config` (operation, key) | io |
| `ensemble` | Run multiple models and aggregate results | `handler`, `config` (models, strategy) | inference |

## Template Variables

Step configs support template variables using `{...}` syntax, resolved at execution time.

| Pattern | Description | Example |
|---------|-------------|---------|
| `{input.<field>}` | References a field from the execution input | `{input.text}`, `{input.user.name}` |
| `{<step_id>.output.<field>}` | References an output field from a completed upstream step | `{classify.output.category}` |
| `{secret.<NAME>}` | Resolves a secret value (see [Secrets](#secrets) below) | `{secret.OPENAI_KEY}` |

- If a single variable occupies the entire string value, the resolved value retains its original type.
- Within a larger string, variables are interpolated as strings.
- Unresolvable `{input.*}` and `{step_id.output.*}` references are kept as-is. Unresolvable `{secret.*}` references return an error.
- Nested field access is supported: `{input.user.address.city}`.

## Secrets

Foundry provides two secrets backends for injecting sensitive values into step configs.

**Environment Variable Secrets (default):** Set secrets as `FOUNDRY_SECRET_<NAME>` env vars and reference them with `{secret.NAME}`.

```bash
export FOUNDRY_SECRET_OPENAI_KEY=sk-abc123
```

**HashiCorp Vault:** When `VAULT_ADDR` and `VAULT_TOKEN` are set, Foundry uses Vault as the secrets backend. Set `VAULT_SECRET_PATH` to configure the KV v2 path (default: `secret/data/foundry`). The `{secret.NAME}` syntax works identically regardless of the backend.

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

> **Tip:** `ToYAML()` silently returns an empty string on marshaling errors. Use `ToYAMLErr()` for error-aware serialization in production code. Use `WithDescription(desc)` on the workflow builder to set a human-readable description.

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
| `FOUNDRY_GRPC_PORT` | `9090` | gRPC API port (see [gRPC API](#grpc-api)) |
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
| `FOUNDRY_SECRET_*` | _(unset)_ | Secret values accessible via `{secret.NAME}` in step configs |
| `VAULT_ADDR` | _(unset)_ | HashiCorp Vault address; enables Vault secrets backend |
| `VAULT_TOKEN` | _(unset)_ | Vault authentication token |
| `VAULT_SECRET_PATH` | `secret/data/foundry` | Vault KV v2 secret path |

> **Deep dive:** See [ARCHITECTURE.md](https://github.com/foundry-ai/foundry/blob/main/ARCHITECTURE.md) for execution lifecycle, state machines, and sequence diagrams.
