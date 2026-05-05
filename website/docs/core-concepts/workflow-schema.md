# Workflow YAML Schema Reference

This page documents every field available in a Foundry workflow YAML definition.

## Top-Level Fields

| Field | Type | Required | Default | Description |
|-------|------|----------|---------|-------------|
| `name` | `string` | **Yes** | — | Unique name identifying the workflow. |
| `version` | `string` | **Yes** | — | Semantic version of the workflow (e.g., `"1.0"`). |
| `description` | `string` | No | `""` | Human-readable description of the workflow's purpose. |
| `cost_budget` | `number` | No | unlimited | Maximum total cost in USD for a single execution. When exceeded, the execution is suspended or cancelled depending on the budget policy. |
| `steps` | `list[Step]` | **Yes** | — | Ordered list of steps that make up the workflow DAG. |

### Example

```yaml
name: my-workflow
version: "1.0"
description: Example workflow with cost controls
cost_budget: 5.00

steps:
  - id: step1
    name: First Step
    type: inference
    handler: openai.chat
    config:
      model: gpt-4o-mini
```

---

## Step Fields

Each entry in the `steps` list supports the following fields:

| Field | Type | Required | Default | Description |
|-------|------|----------|---------|-------------|
| `id` | `string` | **Yes** | — | Unique identifier for the step within the workflow. Used in `dependencies` references. |
| `name` | `string` | **Yes** | — | Human-readable display name for the step. |
| `type` | `string` | **Yes** | — | Step type that determines which worker pool handles execution. See [Step Types](#step-types). |
| `handler` | `string` | **Yes** | — | Handler identifier in `provider.action` format (e.g., `openai.chat`, `github.fetch_diff`). |
| `dependencies` | `list[string]` | No | `[]` | List of step `id` values that must complete before this step runs. Defines the DAG edges. |
| `config` | `map` | No | `{}` | Handler-specific configuration. Supports [template variables](template-variables.md) using `{{variable}}` syntax. |
| `timeout` | `duration` | No | `30s` | Maximum time the step may run before being cancelled. Accepts Go duration strings: `30s`, `5m`, `2h`, `24h`. |
| `retry_policy` | `RetryPolicy` | No | no retries | Retry configuration for transient failures. See [Retry Policy](#retry-policy). |
| `cost_model` | `CostModel` | No | — | Cost estimation and enforcement for this step. See [Cost Model](#cost-model). |

### Step Types

| Type | Worker Pool | Description |
|------|-------------|-------------|
| `inference` | Inference pool | LLM model calls (OpenAI, Anthropic, Google, Ollama). |
| `io` | IO pool | External I/O operations (HTTP calls, database queries, file operations). |
| `cpu` | CPU pool | Deterministic compute tasks (data transformation, condition evaluation). |
| `human_approval` | Human approval pool | Human-in-the-loop gates requiring manual approval before proceeding. |

### Handler Format

Handlers follow the `provider.action` convention:

```
openai.chat          # OpenAI chat completion
anthropic.chat       # Anthropic Claude
google.chat          # Google Gemini
ollama.chat          # Local Ollama models
github.fetch_diff    # Fetch a GitHub PR diff
github.post_comments # Post review comments
email.send           # Send an email
approval.slack_gate  # Slack-based approval
approval.email_gate  # Email-based approval
foundry.merge_json   # Merge JSON outputs from multiple steps
foundry.evaluate_condition  # Evaluate a boolean expression
foundry.quality_score       # Automated quality scoring
knowledge_base.search       # Search a knowledge base index
web.search                  # Web search
cms.publish                 # Publish content to a CMS
```

---

## Retry Policy

Controls automatic retry behavior on transient step failures.

| Field | Type | Required | Default | Description |
|-------|------|----------|---------|-------------|
| `max_attempts` | `integer` | No | `1` | Maximum number of retry attempts (including the initial attempt). |
| `initial_interval` | `duration` | No | `1s` | Wait time before the first retry. |
| `max_interval` | `duration` | No | `30s` | Maximum wait time between retries (caps the backoff). |
| `backoff_factor` | `number` | No | `2.0` | Multiplier applied to the interval after each retry. |

### Example

```yaml
retry_policy:
  max_attempts: 3
  initial_interval: 1s
  max_interval: 10s
  backoff_factor: 2.0
```

With these settings, retries occur at approximately 1s, 2s, and 4s (capped at 10s).

---

## Cost Model

Defines cost estimation and per-step budget limits. Used by the cost tracker to enforce the workflow-level `cost_budget`.

| Field | Type | Required | Default | Description |
|-------|------|----------|---------|-------------|
| `estimated_cost_usd` | `number` | No | `0` | Estimated cost for planning and display purposes. |
| `max_cost_usd` | `number` | No | unlimited | Hard cap on cost for this individual step. The step is cancelled if the limit is exceeded. |
| `cost_per_token` | `number` | No | `0` | Cost per token for token-based billing models. Used to calculate actual cost from token usage. |
| `model` | `string` | No | — | Model identifier for cost lookup (e.g., `gpt-4o`, `gpt-4o-mini`). |

### Example

```yaml
cost_model:
  estimated_cost_usd: 0.08
  max_cost_usd: 0.50
  cost_per_token: 0.000005
  model: gpt-4o
```

---

## Timeout Format

Timeouts use Go duration strings:

| Format | Example | Description |
|--------|---------|-------------|
| Seconds | `30s` | 30 seconds |
| Minutes | `5m` | 5 minutes |
| Hours | `2h` | 2 hours |
| Combined | `1h30m` | 1 hour and 30 minutes |

---

## Template Variables

Step `config` values support template variables using `{{variable}}` syntax. Variables are resolved from:

1. **Workflow inputs** — values passed when starting an execution (e.g., `{{topic}}`, `{{pr_number}}`).
2. **Step outputs** — outputs from completed dependency steps referenced as `step_id.field` (e.g., `{{classify_ticket.category}}`).

```yaml
config:
  repo: "{{repo}}"
  query: "{{classify.category}}"
  expression: "classify_ticket.urgency == 'high'"
```

See [Template Variables](template-variables.md) for full details.

---

## Complete Example

```yaml
name: code-review
version: "1.0"
description: AI-powered code review pipeline with human-in-the-loop approval
cost_budget: 5.00

steps:
  - id: fetch_diff
    name: Fetch PR Diff
    type: io
    handler: github.fetch_diff
    config:
      repo: "{{repo}}"
      pr_number: "{{pr_number}}"
    timeout: 30s
    retry_policy:
      max_attempts: 3
      initial_interval: 1s
      max_interval: 10s
      backoff_factor: 2.0

  - id: analyze
    name: Security Analysis
    type: inference
    handler: openai.chat
    dependencies:
      - fetch_diff
    config:
      model: gpt-4o
      system_prompt: "Analyze the code diff for vulnerabilities."
      temperature: 0.1
    cost_model:
      estimated_cost_usd: 0.08
      max_cost_usd: 0.50
      cost_per_token: 0.000005
      model: gpt-4o
    timeout: 120s

  - id: human_review
    name: Human Review Gate
    type: human_approval
    handler: approval.slack_gate
    dependencies:
      - analyze
    config:
      channel: "#code-review"
    timeout: 24h
```
