![CI](https://github.com/foundry-ai/foundry/actions/workflows/ci.yml/badge.svg)
[![codecov](https://codecov.io/gh/foundry-ai/foundry/branch/main/graph/badge.svg)](https://codecov.io/gh/foundry-ai/foundry)
[![Go Report Card](https://goreportcard.com/badge/github.com/foundry-ai/foundry)](https://goreportcard.com/report/github.com/foundry-ai/foundry)
[![License](https://img.shields.io/github/license/foundry-ai/foundry)](LICENSE)

# Foundry

**AI-native open-source workflow orchestration engine** — a Temporal challenger built for the agentic era.

Foundry introduces **declarative capability graphs** — a fundamentally different programming model that enables latency-aware scheduling, cost-budget enforcement, and first-class agent primitives (model calls, tool invocations, human-in-the-loop gates).

## Why Foundry?

| | Foundry | Temporal |
|---|---|---|
| **Programming Model** | Declarative capability graphs | Imperative code-as-workflow |
| **Agent Primitives** | Native `inference`, `io`, `human_approval` steps | Requires custom activity wrappers |
| **Scheduling** | Latency-aware (inference/IO/CPU pools) | Uniform task queue (FIFO) |
| **Cost Management** | Per-workflow budgets with auto model routing | No cost awareness |
| **Deployment** | Single binary (Go), Apache 2.0 | Multi-service cluster |
| **State Model** | Checkpoint-based (O(1) recovery) | Event-sourced (O(n) replay) |

## Quick Start

### Prerequisites

- **Go 1.25+** (see `go.mod`)

### Install & Run (Dev Mode)

```bash
# Install directly (no clone required)
go install github.com/foundry-ai/foundry/cmd/foundry@latest

# Or build from source (one-command bootstrap)
make setup   # copies .env, installs git hooks, and builds
# or manually:
make build

# Check version
./bin/foundry --version

# Start with embedded SQLite (zero dependencies)
./bin/foundry
# REST API at http://localhost:8080
# Prometheus metrics at http://localhost:8080/metrics
```

### Production (PostgreSQL)

```bash
docker compose up -d
```

## Architecture

```
┌─────────────────────────────────────────────────────────────┐
│                      REST API (Chi)                         │
│  /api/v1/workflows  /api/v1/executions  /metrics  /health   │
└──────────┬──────────────────────┬───────────────────────────┘
           │                      │
     ┌─────▼─────┐         ┌─────▼──────┐    ┌──────────────┐
     │  Parser   │         │  Scheduler │    │ Cost Tracker  │
     │  (YAML)   │         │  (latency- │    │ (per-workflow │
     │           │         │   aware)   │    │  budgets)    │
     └─────┬─────┘         └─────┬──────┘    └──────────────┘
           │                     │
     ┌─────▼─────┐         ┌─────▼──────┐
     │   DAG     │         │  Executor  │
     │  Engine   │         │  (retry,   │
     │  (cycle   │         │   state    │
     │   detect) │         │   machine) │
     └───────────┘         └─────┬──────┘
                                 │
              ┌──────────────────┼──────────────┐
              ▼                  ▼              ▼
        ┌──────────┐      ┌──────────┐   ┌──────────────┐
        │Inference │      │   IO     │   │Human Approval│
        │  Pool    │      │  Pool    │   │    Pool      │
        └──────────┘      └──────────┘   └──────────────┘
                                 │
                          ┌──────▼──────┐
                          │ State Store │
                          │ SQLite/PG   │
                          └─────────────┘
```

## Defining Workflows

### YAML (Declarative)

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

### Go SDK (Programmatic)

```go
package main

import (
    "context"
    "fmt"
    sdk "github.com/foundry-ai/foundry/pkg/sdk"
)

func main() {
    // Build workflow programmatically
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

    // Deploy and run
    client := sdk.NewClient("http://localhost:8080")
    ctx := context.Background()

    deployed, _ := client.DeployWorkflow(ctx, wf.ToYAML())
    exec, _ := client.StartExecution(ctx, deployed.ID, map[string]interface{}{
        "text": "I can't access my account",
    })
    fmt.Printf("Execution %s started\n", exec.ID)
}
```

> See [`examples/sdk/main.go`](examples/sdk/main.go) for a complete runnable example with error handling.

> **Tip:** `ToYAML()` silently returns an empty string on marshaling errors. Use `ToYAMLErr()` for error-aware serialization in production code. Use `WithDescription(desc)` on the workflow builder to set a human-readable description.

### Example Workflows

The [`examples/`](examples/) directory contains ready-to-use YAML workflow definitions:

| File | Description |
|------|-------------|
| [`simple-inference.yaml`](examples/simple-inference.yaml) | Minimal single-step LLM inference — good starting point |
| [`code-review.yaml`](examples/code-review.yaml) | AI-powered code review pipeline with parallel security & quality analysis and human approval gate |
| [`customer-support.yaml`](examples/customer-support.yaml) | Support ticket classification, knowledge base lookup, draft response, and escalation |
| [`human-approval.yaml`](examples/human-approval.yaml) | Content generation with mandatory human editorial review before publishing |

Deploy any example with:

```bash
curl -X POST http://localhost:8080/api/v1/workflows -d @examples/simple-inference.yaml
```

### Client Options

```go
// Use a custom HTTP client (e.g., for timeouts, proxies, or TLS configuration)
client := sdk.NewClient("http://localhost:8080",
    sdk.WithAPIKey("my-secret-key"),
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
| `WithAPIKey(key)` | Sets the `Authorization: Bearer <key>` header for authentication |
| `WithHTTPClient(client)` | Uses a custom `*http.Client` (e.g., for timeouts, proxies, or TLS) |
| `WithTenantID(id)` | Sets the `X-Tenant-ID` header on every request for multi-tenant isolation |

### Model Fallback

Use `Fallback()` to specify a cheaper or faster model that the scheduler can
fall back to when the primary model is unavailable or budget-constrained:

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

### SDK API Coverage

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
| `GET /metrics` | — | ❌ (use Prometheus client directly) |

## SDKs

Foundry provides official SDKs for multiple languages:

| Language | Package | Path | Install |
|----------|---------|------|---------|
| **Go** | `github.com/foundry-ai/foundry/pkg/sdk` | [`pkg/sdk/`](pkg/sdk/) | `go get github.com/foundry-ai/foundry/pkg/sdk` |
| **Python** | `foundry-sdk` | [`sdks/python/`](sdks/python/) | `pip install foundry-sdk` |
| **TypeScript** | `@foundry-ai/sdk` | [`sdks/typescript/`](sdks/typescript/) | `npm install @foundry-ai/sdk` |

See each SDK's README for detailed usage and examples.

## REST API

| Method | Path | Description |
|--------|------|-------------|
| `POST` | `/api/v1/workflows` | Create workflow definition |
| `GET` | `/api/v1/workflows` | List workflows |
| | | Query: `?limit=<n>&offset=<n>` pagination (max 100) |
| `GET` | `/api/v1/workflows/{id}` | Get workflow |
| `DELETE` | `/api/v1/workflows/{id}` | Delete workflow |
| `POST` | `/api/v1/workflows/{id}/run` | Start execution |
| `GET` | `/api/v1/executions` | List executions |
| | | Query: `?workflow_id=<id>` filter by workflow |
| | | Query: `?limit=<n>&offset=<n>` pagination (max 100) |
| `GET` | `/api/v1/executions/{id}` | Get execution with steps |
| `POST` | `/api/v1/executions/{id}/cancel` | Cancel execution |
| `POST` | `/api/v1/executions/{id}/suspend` | Suspend execution |
| `POST` | `/api/v1/executions/{id}/resume` | Resume execution |
| `GET` | `/api/v1/health` | Health check |
| `GET` | `/api/v1/stats` | Worker pool stats |
| `POST` | `/api/v1/executions/{id}/rerun` | Re-run a completed/failed execution |
| `GET` | `/api/v1/executions/{id}/events` | SSE stream of real-time execution events |
| `GET` | `/api/v1/executions/{id}/timeline` | Execution timeline (time-travel debugging) |
| `GET` | `/api/v1/executions/{id}/cost-breakdown` | Per-step cost breakdown |
| `POST` | `/api/v1/workflows/{id}/optimize` | Optimize workflow definition |
| `POST` | `/api/v1/executions/{id}/replay` | Replay execution from checkpoint |
| `GET` | `/api/v1/executions/{id}/stream` | Stream LLM output tokens (SSE) |
| `GET` | `/api/v1/schedules` | List schedules |
| `GET` | `/api/v1/schedules/{id}` | Get schedule by ID |
| `POST` | `/api/v1/studio/sessions` | Create a Workflow Studio session |
| `POST` | `/api/v1/studio/preview-yaml` | Preview YAML from Studio graph |
| `GET` | `/api/v1/studio/palette` | Get available step types for Studio |
| `GET` | `/api/v1/alerts` | List active alerts |
| `GET` | `/api/v1/alerts/rules` | List alerting rules |
| `GET` | `/api/v1/cloud/usage` | Cloud usage metrics |
| `GET` | `/api/v1/cloud/plans` | Available cloud plans |
| `POST` | `/api/v1/eval/benchmark` | Run evaluation benchmark |
| `GET` | `/api/v1/eval/datasets` | List evaluation datasets |
| `GET` | `/api/v1/eval/history/{workflowId}` | Evaluation history for a workflow |
| `POST` | `/api/v1/events/topics` | Create an event topic |
| `GET` | `/api/v1/events/topics` | List event topics |
| `POST` | `/api/v1/events/topics/{name}/publish` | Publish event to a topic |
| `POST` | `/api/v1/executions/{id}/checkpoint` | Create execution checkpoint |
| `GET` | `/api/v1/executions/{id}/dag` | Get execution DAG |
| `GET` | `/api/v1/executions/{id}/inspect/{stepId}` | Inspect a step in an execution |
| `POST` | `/api/v1/gitops/repos` | Add a GitOps repository |
| `GET` | `/api/v1/gitops/repos` | List GitOps repositories |
| `POST` | `/api/v1/migrate/temporal` | Migrate from Temporal |
| `POST` | `/api/v1/migrate/import` | Import from external format |
| `GET` | `/api/v1/migrate/formats` | List supported import formats |
| `POST` | `/api/v1/multimodal/detect` | Detect input modality |
| `GET` | `/api/v1/multimodal/providers` | List multimodal providers |
| `POST` | `/api/v1/optimizer/route` | Route through optimizer |
| `GET` | `/api/v1/optimizer/savings` | Get optimizer cost savings |
| `POST` | `/api/v1/prompts/lint` | Lint a prompt template |
| `POST` | `/api/v1/prompts/preview` | Preview rendered prompt |
| `GET` | `/api/v1/prompts/templates` | List prompt templates |
| `GET` | `/api/v1/templates/library` | List step library entries |
| `POST` | `/api/v1/templates/resolve` | Resolve template with parameters |
| `POST` | `/api/v1/webhooks/inbound` | Create inbound webhook endpoint |
| `GET` | `/api/v1/webhooks/inbound` | List inbound webhook endpoints |
| `POST` | `/api/v1/triggers` | Create a trigger |
| `DELETE` | `/api/v1/triggers/{id}` | Remove a trigger |
| `POST` | `/api/v1/triggers/{id}/test` | Test a trigger |
| `POST` | `/api/v1/triggers/dlq/{eventId}/retry` | Retry a dead-letter queue entry |
| `GET` | `/api/v1/triggers` | List triggers |
| `GET` | `/api/v1/triggers/{id}/events` | Get events for a trigger |
| `GET` | `/api/v1/triggers/dlq` | Get dead-letter queue entries |
| `GET` | `/api/v1/triggers/stats` | Get trigger statistics |
| `POST` | `/api/v1/optimizer/{workflowId}/analyze` | Analyze workflow for optimizations |
| `POST` | `/api/v1/optimizer/{workflowId}/apply` | Apply optimizer recommendations |
| `POST` | `/api/v1/optimizer/{workflowId}/auto-apply` | Auto-apply optimizer recommendations |
| `POST` | `/api/v1/optimizer/feedback` | Record optimizer feedback |
| `GET` | `/api/v1/optimizer/effectiveness` | Get optimizer effectiveness metrics |
| `GET` | `/api/v1/optimizer/profiles/{stepId}` | Get optimizer profiles for a step |
| `GET` | `/api/v1/optimizer/decisions` | Get optimizer decision log |
| `GET` | `/api/v1/optimizer/{workflowId}/dry-run` | Dry-run optimizer analysis |
| `POST` | `/api/v1/versions` | Store a new workflow version |
| `POST` | `/api/v1/versions/{name}/canary` | Set canary version |
| `DELETE` | `/api/v1/versions/{name}/canary` | Remove canary version |
| `POST` | `/api/v1/versions/{name}/canary/policy` | Set canary promotion policy |
| `POST` | `/api/v1/versions/{name}/rollout` | Start a version rollout |
| `POST` | `/api/v1/versions/{name}/rollout/advance` | Advance rollout to next stage |
| `POST` | `/api/v1/versions/{name}/rollback` | Rollback to a previous version |
| `POST` | `/api/v1/versions/{name}/route` | Set version routing rules |
| `GET` | `/api/v1/versions/{name}` | List versions for a workflow |
| `GET` | `/api/v1/versions/{name}/latest` | Get latest version |
| `GET` | `/api/v1/versions/{name}/{version}` | Get a specific version |
| `GET` | `/api/v1/versions/{name}/canary` | Get canary configuration |
| `GET` | `/api/v1/versions/{name}/metrics` | Get version metrics |
| `GET` | `/api/v1/versions/rollback-history` | Get rollback history |
| `POST` | `/api/v1/analytics/budgets` | Set an analytics budget |
| `GET` | `/api/v1/analytics/summary` | Get analytics summary |
| `GET` | `/api/v1/analytics/cost-trends` | Get cost trend analytics |
| `GET` | `/api/v1/analytics/model-usage` | Get model usage analytics |
| `GET` | `/api/v1/analytics/latency` | Get latency analytics |
| `GET` | `/api/v1/analytics/anomalies` | Get anomaly detection results |
| `GET` | `/api/v1/analytics/patterns` | Get usage pattern analytics |
| `GET` | `/api/v1/analytics/forecast` | Get usage forecast |
| `GET` | `/api/v1/analytics/alerts` | Get analytics alerts |
| `POST` | `/api/v1/marketplace/publish` | Publish template to marketplace |
| `POST` | `/api/v1/marketplace/templates/{id}/install` | Install a marketplace template |
| `DELETE` | `/api/v1/marketplace/templates/{id}` | Delete a marketplace template |
| `POST` | `/api/v1/marketplace/templates/{id}/review` | Add a template review |
| `POST` | `/api/v1/marketplace/templates/{id}/fork` | Fork a marketplace template |
| `GET` | `/api/v1/marketplace/search` | Search the marketplace |
| `GET` | `/api/v1/marketplace/templates/{id}` | Get a marketplace template |
| `GET` | `/api/v1/marketplace/templates/{id}/reviews` | Get template reviews |
| `GET` | `/api/v1/marketplace/templates/{id}/stats` | Get template statistics |
| `GET` | `/api/v1/marketplace/trending` | Get trending templates |
| `GET` | `/api/v1/marketplace/categories` | List marketplace categories |
| `GET` | `/api/v1/marketplace/builtin` | List built-in templates |
| `POST` | `/api/v1/debugger/{executionId}/breakpoints` | Set a breakpoint |
| `DELETE` | `/api/v1/debugger/{executionId}/breakpoints/{stepId}` | Remove a breakpoint |
| `POST` | `/api/v1/debugger/{executionId}/checkpoints` | Create a debugger checkpoint |
| `POST` | `/api/v1/debugger/checkpoints/{checkpointId}/replay` | Replay from checkpoint |
| `POST` | `/api/v1/debugger/sessions` | Create a debugger session |
| `POST` | `/api/v1/debugger/sessions/{sessionId}/join` | Join a debugger session |
| `POST` | `/api/v1/debugger/sessions/{sessionId}/annotate` | Add a session annotation |
| `GET` | `/api/v1/debugger/{executionId}/breakpoints` | List breakpoints |
| `GET` | `/api/v1/debugger/{executionId}/dag` | Get debugger DAG view |
| `GET` | `/api/v1/debugger/{executionId}/timeline` | Get debugger timeline |
| `GET` | `/api/v1/debugger/{executionId}/inspect/{stepId}` | Inspect step in debugger |
| `GET` | `/api/v1/debugger/{executionId}/scrubber` | Get scrubber data |
| `GET` | `/api/v1/debugger/{executionId}/states` | Get execution state snapshots |
| `GET` | `/api/v1/debugger/{executionId}/diff` | Get state diff between steps |
| `GET` | `/api/v1/debugger/{executionId}/checkpoints` | List debugger checkpoints |
| `GET` | `/api/v1/debugger/sessions/{sessionId}` | Get a debugger session |
| `GET` | `/api/v1/debugger/{executionId}/cost-breakdown` | Get debugger cost breakdown |
| `POST` | `/api/v1/testing/run` | Run workflow tests |
| `POST` | `/api/v1/testing/lint` | Lint workflow tests |
| `POST` | `/api/v1/testing/suite` | Run a test suite |
| `GET` | `/api/v1/testing/report` | Get test report |
| `POST` | `/api/v1/cache/invalidate` | Invalidate cache entries |
| `POST` | `/api/v1/cache/clear` | Clear all cache entries |
| `PUT` | `/api/v1/cache/config` | Update cache configuration |
| `GET` | `/api/v1/cache/config` | Get cache configuration |
| `GET` | `/api/v1/cache/stats` | Get cache statistics |
| `POST` | `/api/v1/playground/workspaces` | Create a playground workspace |
| `DELETE` | `/api/v1/playground/workspaces/{id}` | Delete a playground workspace |
| `POST` | `/api/v1/playground/workspaces/{id}/sessions` | Create a playground session |
| `POST` | `/api/v1/playground/workspaces/{wsId}/sessions/{sessId}/edit` | Apply an edit in session |
| `POST` | `/api/v1/playground/workspaces/{wsId}/sessions/{sessId}/undo` | Undo last edit |
| `POST` | `/api/v1/playground/workspaces/{wsId}/sessions/{sessId}/redo` | Redo last undo |
| `POST` | `/api/v1/playground/preview` | Preview a workflow |
| `POST` | `/api/v1/playground/live-test` | Run a live test |
| `POST` | `/api/v1/playground/compare` | Compare workflow versions |
| `POST` | `/api/v1/playground/lint` | Lint a workflow |
| `POST` | `/api/v1/playground/sessions/{sessId}/collab` | Create collaboration session |
| `POST` | `/api/v1/playground/sessions/{sessId}/collab/join` | Join collaboration session |
| `POST` | `/api/v1/playground/sessions/{sessId}/collab/comment` | Add a collaboration comment |
| `POST` | `/api/v1/playground/sessions/{sessId}/collab/comments/{commentId}/resolve` | Resolve a comment |
| `POST` | `/api/v1/playground/templates` | Register a playground template |
| `POST` | `/api/v1/playground/experiments` | Create a playground experiment |
| `GET` | `/api/v1/playground/workspaces` | List playground workspaces |
| `GET` | `/api/v1/playground/workspaces/{id}` | Get a playground workspace |
| `GET` | `/api/v1/playground/workspaces/{wsId}/sessions/{sessId}` | Get a playground session |
| `GET` | `/api/v1/playground/sessions/{sessId}/collab/members` | List collaboration members |
| `GET` | `/api/v1/playground/sessions/{sessId}/collab/comments` | List collaboration comments |
| `GET` | `/api/v1/playground/templates` | List playground templates |
| `GET` | `/api/v1/playground/experiments/{id}` | Get a playground experiment |
| `POST` | `/api/v1/sandbox/create` | Create a sandbox environment |
| `POST` | `/api/v1/sandbox/{id}/run` | Run workflow in sandbox |
| `GET` | `/api/v1/sandbox/{id}` | Get a sandbox environment |
| `GET` | `/api/v1/sandbox/share/{token}` | Get shared sandbox by token |
| `GET` | `/api/v1/sandbox/{id}/share-url` | Get sandbox share URL |
| `GET` | `/api/v1/sandbox/recent` | List recent sandboxes |
| `GET` | `/api/v1/sandbox/examples` | List sandbox examples |
| `POST` | `/webhooks/*` | Handle inbound webhook (no auth) |
| `GET` | `/api/docs` | OpenAPI specification |
| `GET` | `/dashboard` | Embedded web dashboard |
| `GET` | `/metrics` | Prometheus metrics |

### SSE Event Streaming

The `/api/v1/executions/{id}/events` endpoint streams real-time execution events using [Server-Sent Events (SSE)](https://developer.mozilla.org/en-US/docs/Web/API/Server-sent_events).

**Connection:**

```bash
curl -N http://localhost:8080/api/v1/executions/<EXEC_ID>/events
```

**Wire format:**

```
event: step.started
data: {"id":"...","type":"step.started","execution_id":"...","step_id":"classify","timestamp":"2025-01-15T10:31:01Z"}

event: step.completed
data: {"id":"...","type":"step.completed","execution_id":"...","step_id":"classify","cost_usd":0.002,"timestamp":"2025-01-15T10:31:02Z"}

event: execution.completed
data: {"id":"...","type":"execution.completed","execution_id":"...","timestamp":"2025-01-15T10:31:05Z"}
```

**Event types:**

| Event | Description |
|-------|-------------|
| `step.started` | A step began executing |
| `step.completed` | A step finished successfully |
| `step.failed` | A step failed (after retries) |
| `step.suspended` | A step was suspended (e.g., budget exceeded) |
| `execution.started` | Execution began |
| `execution.completed` | All steps completed successfully |
| `execution.failed` | Execution failed |
| `execution.suspended` | Execution suspended |
| `execution.cancelled` | Execution was cancelled |
| `cost.update` | Running cost total updated |

**Data fields:**

| Field | Type | Description |
|-------|------|-------------|
| `id` | string | Unique event ID |
| `type` | string | Event type (see table above) |
| `execution_id` | string | Execution UUID |
| `step_id` | string | Step ID (omitted for execution-level events) |
| `data` | object | Optional payload with event-specific details |
| `cost_usd` | number | Cost incurred (present on cost-related events) |
| `timestamp` | string | ISO 8601 timestamp |

> **Note:** SSE connections are limited to 30 minutes. The stream closes automatically when the execution reaches a terminal state.

### Error Responses

All error responses return JSON with the following format:

```json
{
  "error": "description of the error",
  "code": "Bad Request",
  "request_id": "optional-request-id"
}
```

| Status Code | Meaning | Example Cause |
|-------------|---------|---------------|
| `400` | Bad Request | Invalid JSON body, malformed UUID, invalid YAML workflow definition |
| `401` | Unauthorized | Missing or invalid `Authorization: Bearer <key>` when `FOUNDRY_API_KEY` is set |
| `404` | Not Found | Workflow or execution ID does not exist |
| `413` | Payload Too Large | Request body exceeds the 1 MB limit |
| `415` | Unsupported Media Type | Request `Content-Type` is not `application/json` |
| `500` | Internal Server Error | Database or internal failure |
| `503` | Service Unavailable | Health check failed (database unreachable), or request throttled |

### Request Limits

| Constraint | Value | Details |
|------------|-------|---------|
| **Request body size** | 1 MB | Enforced via `http.MaxBytesReader`; returns HTTP `413` if exceeded |
| **Request timeout** | 30 seconds | Server-side context deadline on every request |
| **Mutation concurrency** | 100 | `POST`/`DELETE` endpoints are throttled to 100 concurrent requests; excess requests receive HTTP `503` |
| **Read concurrency** | 200 | `GET` endpoints are throttled to 200 concurrent requests; excess requests receive HTTP `503` |
| **Server ReadTimeout** | 15 seconds | Maximum time to read the full request (including body) |
| **Server ReadHeaderTimeout** | 5 seconds | Maximum time to read request headers |
| **Server WriteTimeout** | 15 seconds | Maximum time to write the response |
| **Server IdleTimeout** | 60 seconds | Maximum time to wait for the next request on a keep-alive connection |

> **Reverse proxy note:** If Foundry sits behind nginx, Caddy, or a load balancer, set the proxy's upstream timeout higher than the 30-second request timeout to avoid premature gateway timeouts.

### Example: Create & Run

```bash
# Create workflow
curl -s -X POST http://localhost:8080/api/v1/workflows \
  -H "Content-Type: application/json" \
  -d '{"definition": "name: hello\nversion: \"1.0\"\nsteps:\n  - id: greet\n    type: inference\n    handler: openai.chat\n    config:\n      model: gpt-4o\n      system_prompt: \"Say hello\""}'

# Run workflow (use the returned ID)
curl -s -X POST http://localhost:8080/api/v1/workflows/<ID>/run \
  -H "Content-Type: application/json" \
  -d '{"input": {"name": "world"}}'

# Check status
curl -s http://localhost:8080/api/v1/executions/<EXEC_ID>
```

<details>
<summary>Sample Responses</summary>

**Create Workflow** (`POST /api/v1/workflows` → `201 Created`):

```json
{
  "id": "a1b2c3d4-e5f6-7890-abcd-ef1234567890",
  "name": "hello",
  "version": "1.0",
  "steps": [
    {
      "id": "greet",
      "type": "inference",
      "handler": "openai.chat",
      "config": {"model": "gpt-4o", "system_prompt": "Say hello"}
    }
  ],
  "cost_budget": 0,
  "created_at": "2025-01-15T10:30:00Z",
  "updated_at": "2025-01-15T10:30:00Z"
}
```

**Get Execution** (`GET /api/v1/executions/{id}` → `200 OK`):

```json
{
  "id": "f9e8d7c6-b5a4-3210-fedc-ba0987654321",
  "workflow_id": "a1b2c3d4-e5f6-7890-abcd-ef1234567890",
  "status": "completed",
  "total_cost": 0.003,
  "cost_budget": 0.50,
  "input": {"name": "world"},
  "created_at": "2025-01-15T10:31:00Z",
  "updated_at": "2025-01-15T10:31:05Z"
}
```

</details>

## gRPC API

Foundry exposes a gRPC server on `FOUNDRY_GRPC_PORT` (default `9090`) that mirrors the REST API with additional streaming support.

| RPC Method | Description |
|------------|-------------|
| `CreateWorkflow` | Create a workflow from YAML definition |
| `GetWorkflow` | Retrieve a workflow by ID |
| `RunWorkflow` | Start a workflow execution |
| `GetExecution` | Retrieve an execution by ID |
| `CancelExecution` | Cancel a running execution |
| `StreamExecution` | Server-streaming execution events (30-minute timeout) |
| `Health` | Service health check |

**Authentication:** When `FOUNDRY_API_KEY` is set, gRPC requests require a `Bearer <key>` token in the `authorization` metadata field. Both unary and streaming RPCs are authenticated.

**Interceptors:** The gRPC server includes logging, panic recovery, authentication, and metrics interceptors for unary calls, plus logging and authentication interceptors for streaming calls.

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

Step configs support template variables using `{...}` syntax. Variables are resolved at execution time by the template resolver.

| Pattern | Description | Example |
|---------|-------------|---------|
| `{input.<field>}` | References a field from the execution input payload | `{input.text}`, `{input.user.name}` |
| `{<step_id>.output.<field>}` | References an output field from a completed upstream step | `{classify.output.category}` |
| `{secret.<NAME>}` | Resolves a secret value (see [Secrets](#secrets) below) | `{secret.OPENAI_KEY}` |

**Resolution rules:**

- If a single variable occupies the entire string value, the resolved value retains its original type (object, array, number, etc.).
- When a variable appears within a larger string, it is interpolated as a string via `fmt.Sprintf("%v", val)`.
- Unresolvable `{input.*}` and `{step_id.output.*}` references are kept as-is (no error). Unresolvable `{secret.*}` references return an error.
- Nested field access is supported: `{input.user.address.city}`.

**Shorthand:** In YAML workflow definitions, step output references can use the shorthand `{step_id.field}` (e.g., `{classify.category}`). This is resolved by the YAML parser before execution.

## Secrets

Foundry provides two secrets backends to securely inject API keys, credentials, and other sensitive values into workflow step configs.

### Environment Variable Secrets (default)

Set secrets as environment variables with the `FOUNDRY_SECRET_` prefix:

```bash
export FOUNDRY_SECRET_OPENAI_KEY=sk-abc123
export FOUNDRY_SECRET_DB_PASSWORD=my-db-pass
```

Reference them in step configs with `{secret.NAME}` (case-insensitive lookup, uppercased for env var):

```yaml
steps:
  - id: query_db
    type: io
    handler: database.query
    config:
      connection_string: "postgres://user:{secret.DB_PASSWORD}@host/db"
```

### HashiCorp Vault Secrets

When `VAULT_ADDR` and `VAULT_TOKEN` are set, Foundry automatically uses Vault as the secrets backend instead of environment variables.

| Variable | Default | Description |
|----------|---------|-------------|
| `VAULT_ADDR` | _(unset)_ | HashiCorp Vault server address (e.g., `https://vault.example.com:8200`) |
| `VAULT_TOKEN` | _(unset)_ | Vault authentication token |
| `VAULT_SECRET_PATH` | `secret/data/foundry` | Vault KV v2 secret path |

The `{secret.NAME}` syntax works identically regardless of the backend — switching from env vars to Vault requires no workflow changes.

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
| `FOUNDRY_HUMAN_APPROVAL_WORKERS` | `1` | Human approval worker pool size |
| `FOUNDRY_API_KEY` | _(unset)_ | API key for Bearer token authentication |
| `FOUNDRY_CORS_ORIGINS` | _(unset)_ | Comma-separated allowed CORS origins |
| `FOUNDRY_OTLP_ENDPOINT` | _(unset)_ | OpenTelemetry collector endpoint |
| `OPENAI_API_KEY` | _(unset)_ | OpenAI API key (enables `openai.chat` handler) |
| `OPENAI_BASE_URL` | _(unset)_ | Custom OpenAI-compatible API base URL |
| `ANTHROPIC_API_KEY` | _(unset)_ | Anthropic API key (enables `anthropic.chat` handler) |
| `ANTHROPIC_BASE_URL` | _(unset)_ | Custom Anthropic API base URL |
| `GOOGLE_API_KEY` | _(unset)_ | Google AI API key (enables `google.chat` handler) |
| `GOOGLE_BASE_URL` | _(unset)_ | Custom Google AI API base URL |
| `OLLAMA_BASE_URL` | _(unset)_ | Ollama API base URL (e.g., `http://localhost:11434`) |
| `FOUNDRY_SECRET_*` | _(unset)_ | Secret values accessible via `{secret.NAME}` in step configs |
| `VAULT_ADDR` | _(unset)_ | HashiCorp Vault address; enables Vault secrets backend |
| `VAULT_TOKEN` | _(unset)_ | Vault authentication token |
| `VAULT_SECRET_PATH` | `secret/data/foundry` | Vault KV v2 secret path |
| `OTEL_EXPORTER_OTLP_INSECURE` | _(unset)_ | Set to `true` for insecure OTLP gRPC connections |
| `FOUNDRY_TEST_POSTGRES_URL` | _(unset)_ | PostgreSQL URL for integration tests |

> **Note:** At least one LLM provider API key is required for inference steps. See `.env.example` for a full template.

## Observability

- **Prometheus metrics** at `/metrics` — workflow counts, step durations, cost tracking, worker pool stats
- **Structured JSON logging** via `log/slog` — all logs include trace context
- **Health check** at `/api/v1/health` (detailed) and `/healthz` (heartbeat)
- **OpenTelemetry** — configured via `FOUNDRY_OTLP_ENDPOINT`; exports traces via OTLP gRPC when set, disabled when unset (default)

## Project Structure

```
foundry/
├── cmd/foundry/          # Server entrypoint
├── internal/
│   ├── agentloop/        # Multi-agent orchestration
│   ├── api/              # REST API handlers & middleware
│   ├── approval/         # Human-in-the-loop approval flows
│   ├── audit/            # Audit logging
│   ├── capacity/         # Adaptive capacity management & auto-scaling
│   ├── chaos/            # Fault injection for resilience testing
│   ├── checkpoint/       # Execution checkpoint & replay
│   ├── choreography/     # Event-driven workflow communication (saga pattern)
│   ├── cli/              # Command-line interface
│   ├── cloud/            # Foundry Cloud SaaS control plane
│   ├── collaboration/    # Real-time multi-user collaboration
│   ├── compliance/       # PII detection & regulatory audit trails
│   ├── composition/      # Reusable, parameterized workflow templates
│   ├── config/           # Configuration loading
│   ├── configutil/       # Type-safe config map helpers
│   ├── cost/             # Cost tracking & budget enforcement
│   ├── dag/              # DAG engine (cycle detection, dependency resolution)
│   ├── dashboard/        # Embedded web dashboard (SPA)
│   ├── distributed/      # Distributed execution support
│   ├── edge/             # Edge device execution runtime
│   ├── engine/           # Scheduler & executor
│   ├── ensemble/         # Ensemble model orchestration
│   ├── eval/             # LLM output evaluation framework
│   ├── events/           # Event system (pub/sub)
│   ├── federation/       # Federated workflow execution
│   ├── gitops/           # GitOps deployment engine
│   ├── grpcapi/          # gRPC server & streaming
│   ├── guardrails/       # Input/output guardrails
│   ├── handlers/         # Built-in step handlers (HTTP, data, notifications)
│   ├── idempotency/      # Exactly-once execution semantics
│   ├── identity/         # SSO, RBAC, API key management
│   ├── importbridge/     # External workflow format converter
│   ├── k8s/              # Kubernetes operator & CRDs
│   ├── llm/              # Built-in LLM providers (OpenAI, Anthropic, Google, Ollama)
│   ├── marketplace/      # Workflow marketplace
│   ├── memory/           # Execution memory / context management
│   ├── migrate/          # Workflow migration from Temporal/Airflow
│   ├── model/            # Domain types (workflow, execution, step)
│   ├── multimodal/       # Image, audio, video inference support
│   ├── namespace/        # Multi-tenant namespace isolation
│   ├── nlworkflow/       # Natural language workflow builder
│   ├── observability/    # Prometheus metrics
│   ├── optimizer/        # AI-powered workflow optimization
│   ├── parser/           # YAML workflow parser & validator
│   ├── plugin/           # WASM-based plugin system
│   ├── protocols/        # Agent protocols (A2A, MCP)
│   ├── prompt/           # Prompt engineering workspace
│   ├── ratelimit/        # Per-provider rate limiting & circuit breaking
│   ├── region/           # Multi-region execution & data residency
│   ├── replay/           # Time-travel debugging & execution replay
│   ├── routing/          # Model routing & load balancing
│   ├── schedule/         # Cron-like workflow scheduling
│   ├── secrets/          # Secrets management
│   ├── store/            # SQLite & PostgreSQL backends
│   ├── streaming/        # Real-time LLM token streaming (SSE)
│   ├── telemetry/        # OpenTelemetry setup
│   ├── template/         # Step config variable resolution
│   ├── testing/          # Workflow testing framework
│   ├── versioning/       # Workflow version management & canary routing
│   ├── webhooks/         # Webhook callbacks with retry & HMAC verification
│   └── worker/           # Worker pool management
├── pkg/sdk/              # Go SDK (client + workflow builder)
├── sdks/
│   ├── python/           # Python SDK & CLI
│   └── typescript/       # TypeScript/JavaScript SDK
├── examples/             # Example workflow YAML files
├── Dockerfile
├── docker-compose.yml
├── Makefile
└── go.mod
```

> **Deep dive:** See [ARCHITECTURE.md](ARCHITECTURE.md) for the execution lifecycle, state machines, and sequence diagrams.

## Documentation

### SDK Compatibility

| SDK | Version | Foundry Server | Status |
|-----|---------|----------------|--------|
| **Go** (`pkg/sdk`) | `0.1.x` | `0.1.x` | ✅ Supported |
| **Python** (`sdks/python`) | `0.1.x` | `0.1.x` | ✅ Supported |
| **TypeScript** (`sdks/typescript`) | `0.1.x` | `0.1.x` | ✅ Supported |

> All SDKs are versioned in lockstep with the server during the `0.x` series. After `1.0`, each SDK will follow its own semver cycle with documented minimum server version requirements.

Full documentation is available in the [`website/docs/`](website/docs/) directory and on the documentation site:

| Section | Topics |
|---------|--------|
| **Getting Started** | [Introduction](website/docs/intro.md) · [Getting Started Guide](website/docs/getting-started.md) |
| **Core Concepts** | [Workflows](website/docs/core-concepts/workflows.md) · [Step Types](website/docs/core-concepts/step-types.md) · [Template Variables](website/docs/core-concepts/template-variables.md) · [Secrets](website/docs/core-concepts/secrets.md) |
| **Guides** | [Deployment](website/docs/guides/deployment.md) · [Observability](website/docs/guides/observability.md) · [Custom Step Handlers](website/docs/guides/custom-step-handlers.md) |
| **API Reference** | [REST API](website/docs/api-reference/rest-api.md) · [Python SDK](website/docs/api-reference/python-sdk.md) · [TypeScript SDK](website/docs/api-reference/typescript-sdk.md) |
| **SDKs** | [SDK Overview](website/docs/sdks/index.md) · [Go SDK](website/docs/sdks/go-sdk.md) |
| **Community** | [Contributing](website/docs/community/contributing.md) · [Code of Conduct](website/docs/community/code-of-conduct.md) |
| **Changelog** | [Changelog](website/docs/changelog.md) |

## Development

```bash
# Build
make build

# Run tests
make test

# Run tests with race detection and coverage
make test-coverage

# Lint
make lint

# Clean build artifacts
make clean

# Dev with PostgreSQL via Docker (no local Go needed)
make docker-dev
```

## Troubleshooting

### Port already in use

```bash
# Find and kill the process using port 8080
lsof -i :8080
kill -9 <PID>
# Or start Foundry on a different port
FOUNDRY_HTTP_PORT=8081 ./bin/foundry
```

### Missing `air` for hot reload

If `make dev` fails with "air: command not found":

```bash
go install github.com/air-verse/air@latest
# Ensure $GOPATH/bin (usually ~/go/bin) is in your PATH
export PATH="$PATH:$(go env GOPATH)/bin"
```

### SQLite build errors (CGO)

SQLite requires CGO. If you see `cgo: C compiler not found`:

```bash
# macOS
xcode-select --install

# Ubuntu/Debian
sudo apt-get install build-essential

# Verify CGO is enabled
go env CGO_ENABLED  # should print "1"
```

### golangci-lint not found

```bash
# Install golangci-lint
go install github.com/golangci/golangci-lint/cmd/golangci-lint@latest
# Or use brew on macOS
brew install golangci-lint
```

### Docker Compose fails to start

```bash
# Check container logs
make docker-logs

# Restart all containers
make docker-restart

# Ensure Docker daemon is running
docker info
```

## License

Apache 2.0
