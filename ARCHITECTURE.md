# Architecture

Foundry is a declarative workflow orchestrator designed for AI/ML pipelines. It provides latency-aware scheduling, per-workflow cost budgets, and native support for human-in-the-loop steps.

## Component Overview

```
┌─────────────────────────────────────────────────────┐
│                   HTTP Client / SDK                  │
└────────────────────────┬────────────────────────────┘
                         │
┌────────────────────────▼────────────────────────────┐
│               REST API  (internal/api)               │
│  chi router · handlers · middleware · Prometheus     │
└──────┬──────────┬──────────┬───────────┬────────────┘
       │          │          │           │
┌──────▼───┐ ┌───▼────┐ ┌───▼────┐ ┌────▼─────┐
│  Parser  │ │Scheduler│ │Executor│ │  Cost    │
│(parser/) │ │(engine/)│ │(engine/)│ │ Tracker  │
└──────────┘ └───┬────┘ └───┬────┘ │(cost/)   │
                 │          │      └──────────┘
            ┌────▼──────────▼────┐
            │    Worker Pools     │
            │  inference · io    │
            │  cpu · human_appr. │
            │    (worker/)       │
            └────────┬───────────┘
                     │
            ┌────────▼───────────┐
            │    Store (store/)   │
            │  SQLite · Postgres  │
            └────────────────────┘
```

## Internal Package Map

The `internal/` directory contains 60+ packages organized into logical groups:

| Group | Packages | Purpose |
|-------|----------|---------|
| **Core Engine** | `engine`, `dag`, `worker`, `model`, `parser`, `template` | Scheduler, executor, DAG analysis, step types, YAML parsing |
| **API Layer** | `api`, `grpcapi`, `handlers`, `streaming` | REST/gRPC endpoints, built-in step handlers, SSE streaming |
| **Storage** | `store`, `migrate`, `checkpoint`, `replay` | Persistence (SQLite/Postgres), migrations, checkpoint/replay |
| **LLM Integration** | `llm`, `routing`, `ratelimit`, `prompt`, `ensemble` | Multi-provider LLM, model routing, rate limiting, prompt tools |
| **AI Features** | `guardrails`, `memory`, `multimodal`, `eval`, `nlworkflow`, `agentloop` | Guardrails, context memory, multimodal, evaluation, NL interface, agents |
| **Orchestration** | `schedule`, `approval`, `cost`, `choreography`, `composition` | Cron scheduling, human approval, cost budgets, sagas, templates |
| **Infrastructure** | `config`, `configutil`, `telemetry`, `observability`, `events`, `secrets` | Configuration, OpenTelemetry, Prometheus, pub/sub, secrets |
| **Security & Compliance** | `identity`, `namespace`, `audit`, `compliance`, `idempotency` | SSO/RBAC, multi-tenancy, audit logs, PII detection, exactly-once |
| **Distribution** | `distributed`, `federation`, `region`, `capacity`, `k8s`, `edge` | Clustering, multi-region, Kubernetes operator, edge runtime |
| **Ecosystem** | `plugin`, `marketplace`, `importbridge`, `gitops`, `webhooks` | WASM plugins, template hub, workflow import, GitOps, webhooks |
| **Developer Tools** | `cli`, `dashboard`, `playground`, `testing`, `versioning`, `chaos`, `optimizer` | CLI, web dashboard, sandbox, test framework, versioning, fault injection |
| **Cloud** | `cloud`, `collaboration`, `protocols` | SaaS control plane, collaboration, protocol definitions |
| **Public SDK** | `pkg/sdk/` | Go client library and workflow builder |

## Key Packages

| Package | Path | Responsibility |
|---------|------|----------------|
| **api** | `internal/api/` | HTTP handlers, REST routes, request/response encoding |
| **engine** | `internal/engine/` | Scheduler (step dispatch), Executor (step running), state machine helpers |
| **model** | `internal/model/` | Domain types: `Workflow`, `Execution`, `StepExecution`, state transitions |
| **parser** | `internal/parser/` | YAML workflow definition parsing and validation |
| **store** | `internal/store/` | Persistence abstraction with SQLite and PostgreSQL implementations |
| **cost** | `internal/cost/` | Per-execution cost tracking and budget enforcement |
| **worker** | `internal/worker/` | Latency-class worker pools (inference, IO, CPU, human_approval) |
| **dag** | `internal/dag/` | Directed acyclic graph construction and topological analysis |
| **llm** | `internal/llm/` | Built-in LLM providers (OpenAI, Anthropic, Google, Ollama) with model routing and fallback |
| **dashboard** | `internal/dashboard/` | Embedded web dashboard SPA for monitoring workflows and executions |
| **events** | `internal/events/` | Event system (pub/sub) for workflow lifecycle notifications |
| **schedule** | `internal/schedule/` | Cron-like workflow scheduling |
| **guardrails** | `internal/guardrails/` | Input/output validation guardrails for step execution |
| **approval** | `internal/approval/` | Human-in-the-loop approval flow management |
| **checkpoint** | `internal/checkpoint/` | Execution checkpoint and replay support |
| **secrets** | `internal/secrets/` | Secrets management for secure credential handling |
| **audit** | `internal/audit/` | Audit logging for workflow and execution operations |
| **namespace** | `internal/namespace/` | Multi-tenant namespace isolation |
| **routing** | `internal/routing/` | Model routing and load balancing |
| **memory** | `internal/memory/` | Execution memory and context management |
| **observability** | `internal/observability/` | Prometheus metric definitions |
| **telemetry** | `internal/telemetry/` | OpenTelemetry tracing (OTLP gRPC exporter; disabled when `FOUNDRY_OTLP_ENDPOINT` is unset) |
| **agentloop** | `internal/agentloop/` | Multi-agent orchestration with agent-to-agent communication and delegation |
| **capacity** | `internal/capacity/` | Adaptive capacity management with workload prediction and auto-scaling |
| **chaos** | `internal/chaos/` | Fault injection for testing workflow resilience |
| **choreography** | `internal/choreography/` | Event-driven workflow communication with saga pattern support |
| **cli** | `internal/cli/` | Command-line interface with subcommand registration |
| **cloud** | `internal/cloud/` | Control plane for Foundry Cloud SaaS with multi-tenant gateway and billing |
| **compliance** | `internal/compliance/` | PII detection, data classification, and regulatory audit trails |
| **config** | `internal/config/` | Application configuration from environment variables with defaults and validation |
| **composition** | `internal/composition/` | Reusable, parameterized workflow templates with version constraints |
| **configutil** | `internal/configutil/` | Type-safe helpers for extracting values from config maps |
| **distributed** | `internal/distributed/` | Distributed execution support |
| **edge** | `internal/edge/` | Lightweight execution runtime for edge devices and IoT gateways |
| **ensemble** | `internal/ensemble/` | Ensemble model orchestration |
| **eval** | `internal/eval/` | Evaluation framework for LLM output quality (BLEU, ROUGE, semantic similarity) |
| **federation** | `internal/federation/` | Multi-region and multi-cloud workflow execution with data-residency-aware placement |
| **gitops** | `internal/gitops/` | GitOps deployment engine that watches repos and auto-deploys workflows |
| **grpcapi** | `internal/grpcapi/` | gRPC server mirroring REST API with streaming support |
| **handlers** | `internal/handlers/` | Built-in step handlers for HTTP, data transform, notifications, storage |
| **idempotency** | `internal/idempotency/` | Exactly-once execution semantics via idempotency keys and write-ahead log |
| **identity** | `internal/identity/` | Enterprise identity and access control (SSO, RBAC, API key rotation) |
| **importbridge** | `internal/importbridge/` | Converts workflow definitions from external tools to Foundry format |
| **k8s** | `internal/k8s/` | Kubernetes operator types and controller logic for CRD-based deployments |
| **marketplace** | `internal/marketplace/` | Workflow template hub for community-contributed templates with search and categories |
| **migrate** | `internal/migrate/` | Converters from other workflow systems (Temporal, Airflow) to Foundry YAML |
| **multimodal** | `internal/multimodal/` | Image, audio, and video support for inference steps |
| **nlworkflow** | `internal/nlworkflow/` | Natural language interface for building workflows from plain English |
| **optimizer** | `internal/optimizer/` | AI-powered execution history analysis for workflow optimizations |
| **playground** | `internal/playground/` | Browser-based sandbox for writing, running, and sharing workflows |
| **plugin** | `internal/plugin/` | WASM-based plugin architecture for third-party integrations |
| **prompt** | `internal/prompt/` | Prompt engineering workspace with linting and collaboration |
| **ratelimit** | `internal/ratelimit/` | Per-provider rate limiting and circuit breaking for LLM quotas |
| **region** | `internal/region/` | Multi-region execution with data residency routing |
| **replay** | `internal/replay/` | Execution replay and time-travel debugging with snapshots |
| **streaming** | `internal/streaming/` | Real-time token-by-token LLM output propagation via SSE |
| **template** | `internal/template/` | Variable resolution for step configs and secrets |
| **testing** | `internal/testing/` | Workflow testing framework with mock handlers and assertions |
| **versioning** | `internal/versioning/` | Immutable workflow versions with canary routing and rollback |
| **webhooks** | `internal/webhooks/` | Webhook callbacks on execution events with retry and HMAC verification |
| **sdk** | `pkg/sdk/` | Go client library and workflow builder |

## Built-in LLM Handlers

Foundry includes a multi-provider LLM system (`internal/llm/`) that connects inference steps to real LLM APIs. The system supports model routing, fallback chains, streaming, and per-token cost tracking.

### Supported Providers

| Provider | Handler Name | Environment Variables | Example Models |
|----------|-------------|----------------------|----------------|
| OpenAI | `openai.chat` | `OPENAI_API_KEY`, `OPENAI_BASE_URL` | `gpt-4o`, `gpt-4o-mini` |
| Anthropic | `anthropic.chat` | `ANTHROPIC_API_KEY`, `ANTHROPIC_BASE_URL` | `claude-sonnet-4-20250514`, `claude-3-5-haiku-20241022` |
| Google AI | `google.chat` | `GOOGLE_API_KEY`, `GOOGLE_BASE_URL` | `gemini-pro`, `gemini-flash` |
| Ollama | `ollama.chat` | `OLLAMA_BASE_URL` | Any locally hosted model |

A generic `llm.chat` handler routes to the appropriate provider based on the model name.

### Provider Configuration

Set the API key for each provider you want to use. Providers without a key are skipped during registration:

```bash
export OPENAI_API_KEY="sk-..."
export ANTHROPIC_API_KEY="sk-ant-..."
# Optional: override base URLs for proxies or compatible APIs
export OPENAI_BASE_URL="https://my-proxy.example.com/v1"
```

### Model Routing and Fallback

The `Registry` resolves models by name. Models can use an explicit provider prefix (`openai/gpt-4o`) or be auto-resolved by checking each registered provider. Built-in fallback chains ensure resilience:

- `gpt-4o` → `openai/gpt-4o-mini` → `anthropic/claude-3-5-haiku-20241022`
- `claude-sonnet-4-20250514` → `anthropic/claude-3-5-haiku-20241022` → `openai/gpt-4o`

### Custom LLM Handler

To add a custom LLM provider, implement the `LLMProvider` interface and register it:

```go
type LLMProvider interface {
    Name() Provider
    Call(ctx context.Context, req *Request) (*Response, error)
    CallStream(ctx context.Context, req *Request, onChunk func(StreamChunk)) (*Response, error)
    Models() []string
}

// Register a custom provider
registry := llm.NewRegistry(logger)
registry.Register(myCustomProvider)
```

The `Response` struct includes `InputTokens`, `OutputTokens`, and `CostUSD` fields, enabling automatic cost tracking against the workflow's `cost_budget`.

## Execution Lifecycle

### Workflow Creation

1. Client sends YAML definition via `POST /api/v1/workflows`
2. Parser validates YAML, checks step types, dependencies, timeouts, retry policies
3. Parser verifies the DAG has no cycles and all dependency references are valid
4. Workflow is assigned a UUID and persisted to the store

### Execution State Machine

```
                ┌─────────┐
                │ pending  │
                └────┬─────┘
                     │ RunWorkflow()
                ┌────▼─────┐
         ┌──────│ running  │──────┐
         │      └────┬─────┘      │
         │           │            │
    ┌────▼─────┐ ┌───▼──────┐ ┌──▼────────┐
    │suspended │ │completed │ │  failed   │
    └────┬─────┘ └──────────┘ └───────────┘
         │
         │ ResumeExecution()
    ┌────▼─────┐
    │ running  │  (back to running)
    └──────────┘

    Any non-terminal state ──► cancelled
```

**Transitions:**
- `pending → running`: Execution is started
- `running → completed`: All steps completed successfully
- `running → failed`: One or more steps failed after retries
- `running → suspended`: Cost budget exceeded or manual suspension
- `running → cancelled`: Manual cancellation
- `suspended → running`: Manual resume or budget increase
- `suspended → cancelled`: Cancelled while suspended

### Step State Machine

```
    ┌─────────┐
    │ pending  │
    └────┬─────┘
         │ dependencies met
    ┌────▼─────┐
    │  ready   │
    └────┬─────┘
         │ dispatched to worker
    ┌────▼─────┐
    │ running  │──────────────┐
    └────┬─────┘              │
         │                    │
    ┌────▼─────┐    ┌────────▼──┐
    │completed │    │  failed   │
    └──────────┘    └────┬──────┘
                         │ retry (if attempts remain)
                    ┌────▼─────┐
                    │  ready   │  (back to ready)
                    └──────────┘
```

Additional step states: `suspended` (budget exceeded), `skipped` (condition not met), `cancelled`.

## Scheduler Tick Loop

The scheduler operates in a tick-based loop:

1. **List step executions** for the current execution
2. **Check terminal state**: If all steps are terminal, transition execution to completed/failed
3. **Check cost budget**: If exceeded, suspend the execution
4. **Find ready steps**: Steps whose dependencies are all completed
5. **Group by latency class**: `inference`, `io`, `cpu`, `human_approval`
6. **Dispatch to worker pools**: Each pool has dedicated goroutines sized for its workload profile
7. **Throttle dispatch**: At most `maxDispatchPerTick` (50) steps are dispatched per tick cycle. With a 100 ms tick interval this creates a ceiling of ~500 step dispatches per second, preventing worker pool queue exhaustion under large fan-out workflows

## Cost Budget Enforcement

Each workflow can declare a `cost_budget` (USD). During execution:

1. Before each step runs, the executor checks if the budget is exceeded
2. Each step handler returns its actual cost alongside output
3. The cost tracker records per-step costs and tracks the running total
4. If the budget is exceeded, the step (and execution) is suspended
5. Operators can increase the budget and resume

## Worker Pool Dispatch

Workers are organized into latency-class pools:

| Pool | Default Size | Use Case |
|------|-------------|----------|
| `inference` | 2 | LLM API calls (high latency, IO-bound) — also used by `agent_loop`, `ensemble` |
| `io` | 4 | External API calls, file operations — also used by `workflow`, `memory` |
| `cpu` | 2 | Data transformation, merging, evaluation — also used by `eval` |
| `human_approval` | 1 | Human-in-the-loop gates |
| `default` | 2 | Fallback for unrecognized step types |

Pool sizes are configurable via environment variables (`FOUNDRY_INFERENCE_WORKERS`, etc.). Steps with an unknown `type` are routed to the `default` pool so they still execute rather than being silently dropped.

## Adding a New Step Type

1. **Define the type** in `internal/model/workflow.go`:
   ```go
   StepTypeMyNew StepType = "my_new"
   ```

2. **Register in parser** (`internal/parser/yaml.go`): Add the new type to `parseStepType()`

3. **Map to a latency class** in `internal/engine/scheduler.go`: Add a case to `LatencyClass()`

4. **Configure worker pool** in `cmd/foundry/main.go`: Add pool size configuration

5. **Register a handler** via `executor.RegisterHandler("my_handler", handlerFunc)`

## Custom Handlers

The `Executor.RegisterHandler` method is the primary extension point for adding domain-specific step logic. All step execution flows through registered handlers.

### StepHandler Signature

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

### Wiring Handlers in main.go

Register handlers on the executor before the tick loop starts:

```go
executor := engine.NewExecutor(db, tracker, logger)
executor.RegisterHandler("openai.chat", openaiChatHandler)
executor.RegisterHandler("knowledge_base.search", kbSearchHandler)
```

### Default Handler

When a step references a handler name that has not been registered, the executor falls back to `defaultHandler`. This noop handler logs a warning and returns a JSON response `{"handler": "<name>", "status": "completed"}` with zero cost. It exists so that workflow definitions can be tested end-to-end without requiring real integrations.

## Concurrency Model

Foundry uses **optimistic locking** to detect concurrent modifications to executions and step executions. The `Store` interface enforces this via `UpdatedAt` timestamps.

### How It Works

1. When a record is read (e.g., `GetExecution`), it includes an `UpdatedAt` timestamp
2. When updating (`UpdateExecution`, `UpdateStepExecution`), the store checks that the `UpdatedAt` value in the database still matches the value held in memory
3. If another goroutine updated the record between the read and write, the timestamps differ and the store returns `ErrConcurrentModification`

### When Conflicts Occur

- **Scheduler + API race**: The scheduler tick loop and an API request (e.g., cancel) both try to update the same execution simultaneously
- **Parallel step completion**: Two worker pool goroutines complete steps at the same time and both try to update step execution records

### How the Engine Handles Conflicts

The scheduler tick loop runs every 100 ms and re-reads state from the store on each tick. If an `UpdateExecution` or `UpdateStepExecution` call fails with `ErrConcurrentModification`, the current tick is effectively abandoned and the next tick will re-read the latest state and retry the operation. This makes the system self-healing without explicit retry logic — the tick loop acts as a natural retry mechanism.

### Transaction Support

For operations requiring atomicity across multiple records, the store provides `BeginTx()` which returns a `StoreTx` with `Commit()` and `Rollback()` methods. This is used when creating step executions during `ScheduleExecution` to ensure all-or-nothing initialization.

## Sequence Diagram: Single Workflow Execution

```
Client          REST API        Handlers        Store           Scheduler       Executor        Worker Pool
  │                │               │               │               │               │               │
  │ POST /workflows│               │               │               │               │               │
  │───────────────>│               │               │               │               │               │
  │                │ CreateWorkflow │               │               │               │               │
  │                │──────────────>│               │               │               │               │
  │                │               │ Parse YAML    │               │               │               │
  │                │               │ Validate DAG  │               │               │               │
  │                │               │ CreateWorkflow│               │               │               │
  │                │               │──────────────>│               │               │               │
  │                │  201 Created  │               │               │               │               │
  │<───────────────│               │               │               │               │               │
  │                │               │               │               │               │               │
  │ POST /run      │               │               │               │               │               │
  │───────────────>│               │               │               │               │               │
  │                │ RunWorkflow   │               │               │               │               │
  │                │──────────────>│               │               │               │               │
  │                │               │ GetWorkflow   │               │               │               │
  │                │               │──────────────>│               │               │               │
  │                │               │ NewExecution   │               │               │               │
  │                │               │ CreateExecution│              │               │               │
  │                │               │──────────────>│               │               │               │
  │                │  201 Created  │               │               │               │               │
  │<───────────────│               │               │               │               │               │
  │                │               │               │               │               │               │
  │                │               │               │   Tick()      │               │               │
  │                │               │               │<──────────────│               │               │
  │                │               │               │  ready steps  │               │               │
  │                │               │               │──────────────>│               │               │
  │                │               │               │               │  Dispatch     │               │
  │                │               │               │               │──────────────>│               │
  │                │               │               │               │               │   Execute     │
  │                │               │               │               │               │──────────────>│
  │                │               │               │               │               │   handler()   │
  │                │               │               │               │               │<──────────────│
  │                │               │               │               │  Update step  │               │
  │                │               │               │<──────────────│───────────────│               │
  │                │               │               │               │               │               │
  │ GET /executions/{id}           │               │               │               │               │
  │───────────────>│──────────────>│──────────────>│               │               │               │
  │  200 OK        │               │               │               │               │               │
  │<───────────────│               │               │               │               │               │
```
