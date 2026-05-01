![CI](https://github.com/foundry-ai/foundry/actions/workflows/ci.yml/badge.svg)
[![codecov](https://codecov.io/gh/foundry-ai/foundry/branch/main/graph/badge.svg)](https://codecov.io/gh/foundry-ai/foundry)

# Foundry

**AI-native open-source workflow orchestration engine** — a Temporal challenger built for the agentic era.

Foundry introduces **declarative capability graphs** — a fundamentally different programming model that enables latency-aware scheduling, cost-budget enforcement, and first-class agent primitives (model calls, tool invocations, human-in-the-loop gates).

## Why Foundry?

| | Foundry | Temporal |
|---|---|---|
| **Programming Model** | Declarative capability graphs | Imperative code-as-workflow |
| **Agent Primitives** | Native `model_call`, `tool_call`, HITL gates | Requires custom activity wrappers |
| **Scheduling** | Latency-aware (inference/IO/CPU pools) | Uniform task queue (FIFO) |
| **Cost Management** | Per-workflow budgets with auto model routing | No cost awareness |
| **Deployment** | Single binary (Go), Apache 2.0 | Multi-service cluster |
| **State Model** | Checkpoint-based (O(1) recovery) | Event-sourced (O(n) replay) |

## Quick Start

### Install & Run (Dev Mode)

```bash
# Build from source
make build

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
cost_budget:
  max_usd: 0.50
  on_exceed: terminate
timeout: 30s

steps:
  - id: classify
    type: model_call
    model: gpt-4o-mini
    prompt_template: "Classify this ticket: {input.text}"
    outputs: [category, confidence]

  - id: retrieve
    type: tool_call
    tool: knowledge_base_search
    inputs:
      query: "{classify.category}"
    depends_on: [classify]

  - id: check_escalation
    type: condition
    expression: "classify.confidence < 0.7"
    depends_on: [classify]

  - id: generate_response
    type: model_call
    model: gpt-4o
    model_fallback: gpt-4o-mini
    prompt_template: |
      Context: {retrieve.results}
      Ticket: {input.text}
      Generate a helpful response.
    depends_on: [retrieve]
    condition: "check_escalation.result == false"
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

## REST API

| Method | Path | Description |
|--------|------|-------------|
| `POST` | `/api/v1/workflows` | Create workflow definition |
| `GET` | `/api/v1/workflows` | List workflows |
| `GET` | `/api/v1/workflows/{id}` | Get workflow |
| `POST` | `/api/v1/workflows/{id}/run` | Start execution |
| `GET` | `/api/v1/executions` | List executions |
| `GET` | `/api/v1/executions/{id}` | Get execution with steps |
| `POST` | `/api/v1/executions/{id}/cancel` | Cancel execution |
| `POST` | `/api/v1/executions/{id}/suspend` | Suspend execution |
| `POST` | `/api/v1/executions/{id}/resume` | Resume execution |
| `GET` | `/api/v1/health` | Health check |
| `GET` | `/api/v1/stats` | Worker pool stats |
| `GET` | `/metrics` | Prometheus metrics |

### Example: Create & Run

```bash
# Create workflow
curl -s -X POST http://localhost:8080/api/v1/workflows \
  -H "Content-Type: application/json" \
  -d '{"definition": "name: hello\nversion: \"1.0\"\nsteps:\n  - id: greet\n    type: model_call\n    model: gpt-4o\n    prompt_template: \"Say hello\""}'

# Run workflow (use the returned ID)
curl -s -X POST http://localhost:8080/api/v1/workflows/<ID>/run \
  -H "Content-Type: application/json" \
  -d '{"input": {"name": "world"}}'

# Check status
curl -s http://localhost:8080/api/v1/executions/<EXEC_ID>
```

## Step Types

| Type | Description | Key Fields |
|------|-------------|------------|
| `model_call` | LLM/model inference | `model`, `prompt_template`, `model_fallback`, `outputs` |
| `tool_call` | External tool invocation | `tool`, `inputs`, `resource_class` |
| `human_in_the_loop` | Wait for human input | `prompt`, `timeout`, `default_action` |
| `condition` | Conditional branching | `expression` |
| `agent_loop` | Iterative agent loop | `max_iterations`, `exit_condition`, `steps` |

## Configuration

All configuration is via environment variables:

| Variable | Default | Description |
|----------|---------|-------------|
| `FOUNDRY_DEV_MODE` | `true` | Use SQLite (dev) vs PostgreSQL (prod) |
| `FOUNDRY_HTTP_PORT` | `8080` | REST API port |
| `FOUNDRY_DATABASE_URL` | `foundry.db` | SQLite path or PostgreSQL URL |
| `FOUNDRY_LOG_LEVEL` | `info` | Log level (debug/info/warn/error) |
| `FOUNDRY_SHUTDOWN_TIMEOUT` | `30s` | Graceful shutdown timeout |
| `FOUNDRY_INFERENCE_WORKERS` | `2` | Inference worker pool size |
| `FOUNDRY_IO_WORKERS` | `4` | IO worker pool size |
| `FOUNDRY_CPU_WORKERS` | `2` | CPU worker pool size |

## Observability

- **Prometheus metrics** at `/metrics` — workflow counts, step durations, cost tracking, worker pool stats
- **Structured JSON logging** via `log/slog` — all logs include trace context
- **Health check** at `/api/v1/health` and `/healthz`
- **OpenTelemetry** — configured via `FOUNDRY_OTLP_ENDPOINT`

## Project Structure

```
foundry/
├── cmd/foundry/          # Server entrypoint
├── internal/
│   ├── api/              # REST API handlers
│   ├── config/           # Configuration loading
│   ├── cost/             # Cost tracking & budget enforcement
│   ├── dag/              # DAG engine (cycle detection, dependency resolution)
│   ├── engine/           # Scheduler & executor
│   ├── model/            # Domain types (workflow, execution, step)
│   ├── observability/    # Prometheus metrics
│   ├── parser/           # YAML workflow parser & validator
│   ├── store/            # SQLite & PostgreSQL backends
│   ├── telemetry/        # OpenTelemetry setup
│   └── worker/           # Worker pool management
├── pkg/sdk/              # Go SDK (client + workflow builder)
├── Dockerfile
├── docker-compose.yml
├── Makefile
└── go.mod
```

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
