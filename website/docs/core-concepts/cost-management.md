---
sidebar_position: 8
---

# Cost Management

Foundry provides built-in cost tracking and budget enforcement for every workflow execution. This is one of Foundry's key differentiators — no other orchestrator tracks, attributes, or enforces cost limits at the workflow level.

## Why Cost Management Matters

A single GPT-4o call costs roughly $0.005 for a typical prompt. A 20-iteration agent loop costs ~$0.10. Multiply by 10,000 users and you're at **$1,000/day** — with no visibility into which workflows are driving the spend.

Foundry solves this with:
- **Per-workflow budgets** that auto-suspend when exceeded
- **Per-step cost attribution** so you know exactly where money goes
- **Real-time enforcement** checked after every step completion
- **Model routing** that falls back to cheaper models when budgets are tight

## Setting a Cost Budget

Add `cost_budget` to your workflow definition to set a maximum USD spend per execution:

```yaml
name: customer-support-agent
version: "1.0"
cost_budget: 0.50  # max $0.50 per execution

steps:
  - id: classify
    type: inference
    handler: openai.chat
    config:
      model: gpt-4o-mini  # cheaper model for classification
      system_prompt: "Classify: {input.text}"

  - id: respond
    type: inference
    handler: openai.chat
    dependencies: [classify]
    config:
      model: gpt-4o  # more capable model for response generation
      system_prompt: "Generate a response for: {input.text}"
```

When the total cost across all steps exceeds `$0.50`, the execution is **suspended** — not terminated. You can increase the budget and resume.

## How Cost Tracking Works

```mermaid
flowchart TD
    A["Step dispatched"] --> B["Handler executes<br/>(LLM API call)"]
    B --> C["Handler returns<br/>(output, costUSD, error)"]
    C --> D["Cost tracker records<br/>per-step cost"]
    D --> E{"Running total > budget?"}
    E -->|No| F["Continue to next step"]
    E -->|Yes| G["Suspend execution"]
    G --> H["Operator alerted"]
    H --> I{"Increase budget?"}
    I -->|Yes| J["Resume execution"]
    I -->|No| K["Cancel execution"]
```

Every step handler returns three values: `output`, `costUSD`, and `error`. The cost tracker:

1. Records the cost for each individual step
2. Maintains a running total for the execution
3. Checks the total against `cost_budget` after each step completes
4. Suspends the execution if the budget is exceeded

## Per-Step Cost Models

You can set cost estimates and hard caps on individual steps:

```yaml
steps:
  - id: analyze
    type: inference
    handler: openai.chat
    config:
      model: gpt-4o
      system_prompt: "Analyze this code for security issues."
    cost_model:
      estimated_cost_usd: 0.08    # for planning and display
      max_cost_usd: 0.50          # hard cap — step cancelled if exceeded
      cost_per_token: 0.000005    # per-token pricing for calculations
      model: gpt-4o               # model identifier for cost lookup
```

| Field | Type | Description |
|-------|------|-------------|
| `estimated_cost_usd` | `number` | Estimated cost for planning and UI display |
| `max_cost_usd` | `number` | Hard cap — step is cancelled if this limit is exceeded |
| `cost_per_token` | `number` | Per-token price for calculating actual cost from token usage |
| `model` | `string` | Model identifier for automatic cost lookup |

## Cost-Aware Model Fallback

When a workflow has a tight budget, Foundry's model routing can automatically fall back to cheaper models:

```go
wf := sdk.NewWorkflow("summarizer", "1.0").
    WithCostBudget(0.10, "suspend").
    AddStep(
        sdk.NewModelCall("summarize").
            Model("gpt-4o").           // primary: ~$0.005/call
            Fallback("gpt-4o-mini").   // fallback: ~$0.0002/call
            Prompt("Summarize: {input.text}"),
    )
```

The scheduler triggers fallback when:
- The remaining budget is insufficient for the primary model's estimated cost
- The primary model's API returns an error (rate limit, timeout)
- The primary provider is not configured

## Querying Cost Data

### Per-Execution Cost Breakdown

```bash
curl http://localhost:8080/api/v1/executions/<EXEC_ID>/cost-breakdown
```

Returns per-step cost attribution:

```json
{
  "execution_id": "abc-123",
  "total_cost_usd": 0.0312,
  "budget_usd": 0.50,
  "budget_remaining_usd": 0.4688,
  "steps": [
    {
      "step_id": "classify",
      "handler": "openai.chat",
      "model": "gpt-4o-mini",
      "input_tokens": 150,
      "output_tokens": 25,
      "cost_usd": 0.0002
    },
    {
      "step_id": "respond",
      "handler": "openai.chat",
      "model": "gpt-4o",
      "input_tokens": 800,
      "output_tokens": 400,
      "cost_usd": 0.0310
    }
  ]
}
```

### Prometheus Metrics

The `foundry_execution_cost_usd` histogram tracks cost distribution across executions:

```promql
# Average cost per execution over the last hour
rate(foundry_execution_cost_usd_sum[1h]) / rate(foundry_execution_cost_usd_count[1h])

# 95th percentile execution cost
histogram_quantile(0.95, rate(foundry_execution_cost_usd_bucket[1h]))
```

## Budget Strategies

### Conservative: Suspend on Budget

The default behavior suspends the execution when the budget is exceeded. An operator can review, increase the budget, and resume:

```bash
# Resume a suspended execution (after increasing budget in workflow definition)
curl -X POST http://localhost:8080/api/v1/executions/<EXEC_ID>/resume
```

### Aggressive: Use Cheap Models Under Pressure

Combine tight budgets with model fallback to keep executions running:

```yaml
name: cost-conscious-agent
version: "1.0"
cost_budget: 0.10

steps:
  - id: draft
    type: inference
    handler: llm.chat
    config:
      model: gpt-4o-mini   # start cheap
      system_prompt: "Draft a response: {input.text}"

  - id: refine
    type: inference
    handler: llm.chat
    dependencies: [draft]
    config:
      model: gpt-4o-mini   # stay cheap for refinement too
      system_prompt: "Improve this draft: {draft.output.text}"
```

### No Budget: Unlimited Spend

Omit `cost_budget` entirely. Costs are still tracked and queryable, but no enforcement occurs:

```yaml
name: unlimited-workflow
version: "1.0"
# no cost_budget set — tracking only, no enforcement

steps:
  - id: analyze
    type: inference
    handler: openai.chat
    config:
      model: gpt-4o
      system_prompt: "Deep analysis: {input.text}"
```

## Memory Management

The cost tracker uses **TTL-based eviction** to prevent memory leaks:
- Entries are evicted after **1 hour of inactivity**
- This handles abandoned or very long-running executions gracefully
- Completed executions persist their final cost in the store for historical queries

## See Also

- [LLM Providers](/docs/core-concepts/llm-providers) — Provider configuration and model routing
- [Workflow Schema](/docs/core-concepts/workflow-schema) — `cost_budget` and `cost_model` field reference
- [Architecture](/docs/core-concepts/architecture) — Cost enforcement in the execution lifecycle
- [Observability](/docs/guides/observability) — Prometheus metrics for cost monitoring
