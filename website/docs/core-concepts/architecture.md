---
sidebar_position: 6
---

# Architecture

Foundry is a declarative workflow orchestrator with latency-aware scheduling, per-workflow cost budgets, and native AI primitives. This page explains how it works under the hood.

## System Overview

```mermaid
graph TB
    Client["HTTP Client / SDK"] --> API["REST API (Chi Router)"]
    API --> Parser["YAML Parser"]
    API --> Scheduler["Scheduler"]
    API --> Executor["Executor"]

    Parser --> DAG["DAG Engine<br/>(cycle detection)"]
    Scheduler --> InfPool["Inference Pool"]
    Scheduler --> IOPool["I/O Pool"]
    Scheduler --> CPUPool["CPU Pool"]
    Scheduler --> HumanPool["Human Approval Pool"]
    Scheduler --> DefaultPool["Default Pool"]

    Executor --> Cost["Cost Tracker"]
    Executor --> InfPool
    Executor --> IOPool
    Executor --> CPUPool
    Executor --> HumanPool

    InfPool --> Store["State Store<br/>(SQLite / PostgreSQL)"]
    IOPool --> Store
    CPUPool --> Store
    HumanPool --> Store

    API --> Metrics["Prometheus /metrics"]
    API --> OTEL["OpenTelemetry Traces"]
    API --> Dashboard["Web Dashboard"]

    style API fill:#e8590c,color:#fff
    style Scheduler fill:#0f3460,color:#fff
    style Store fill:#16213e,color:#fff
```

## Internal Package Map

Foundry's `internal/` directory contains 60+ packages organized into logical groups:

| Group | Packages | Purpose |
|-------|----------|---------|
| **Core Engine** | `engine`, `dag`, `worker`, `model`, `parser`, `template` | Scheduler, executor, DAG analysis, step types, YAML parsing |
| **API Layer** | `api`, `grpcapi`, `handlers`, `streaming` | REST/gRPC endpoints, built-in step handlers, SSE streaming |
| **Storage** | `store`, `migrate`, `checkpoint`, `replay` | Persistence (SQLite/Postgres), migrations, checkpoint/replay |
| **LLM Integration** | `llm`, `routing`, `ratelimit`, `prompt`, `ensemble` | Multi-provider LLM, model routing, rate limiting, prompt tools |
| **AI Features** | `guardrails`, `memory`, `multimodal`, `eval`, `nlworkflow`, `agentloop` | Guardrails, context memory, multimodal, evaluation, NL interface, agents |
| **Orchestration** | `schedule`, `approval`, `cost`, `choreography`, `composition` | Cron scheduling, human approval, cost budgets, sagas, templates |
| **Infrastructure** | `config`, `telemetry`, `observability`, `events`, `secrets` | Configuration, OpenTelemetry, Prometheus, pub/sub, secrets |
| **Security** | `identity`, `namespace`, `audit`, `compliance`, `idempotency` | SSO/RBAC, multi-tenancy, audit logs, PII detection, exactly-once |
| **Distribution** | `distributed`, `federation`, `region`, `capacity`, `k8s`, `edge` | Clustering, multi-region, Kubernetes operator, edge runtime |
| **Ecosystem** | `plugin`, `marketplace`, `importbridge`, `gitops`, `webhooks` | WASM plugins, template hub, workflow import, GitOps, webhooks |

## Execution Lifecycle

### Workflow Creation

1. Client sends a YAML definition via `POST /api/v1/workflows`
2. The parser validates YAML syntax, step types, dependencies, timeouts, and retry policies
3. The DAG engine verifies the graph has no cycles and all dependency references are valid
4. The workflow is assigned a UUID and persisted to the store

### Execution Flow

```mermaid
sequenceDiagram
    participant C as Client
    participant A as REST API
    participant P as Parser
    participant S as Store
    participant Sc as Scheduler
    participant E as Executor
    participant W as Worker Pool

    C->>A: POST /api/v1/workflows
    A->>P: Parse YAML + validate DAG
    P->>S: CreateWorkflow()
    A-->>C: 201 Created (workflow ID)

    C->>A: POST /workflows/{id}/run
    A->>S: GetWorkflow() + CreateExecution()
    A-->>C: 201 Created (execution ID)

    loop Every 100ms (Tick Loop)
        Sc->>S: List step executions
        Sc->>Sc: Find ready steps
        Sc->>E: Dispatch by latency class
        E->>W: Execute handler
        W-->>E: Output + cost
        E->>S: Update step state
    end

    C->>A: GET /executions/{id}
    A->>S: GetExecution()
    A-->>C: 200 OK (status + steps)
```

## Execution State Machine

Every execution transitions through a well-defined set of states:

```mermaid
stateDiagram-v2
    [*] --> pending
    pending --> running : RunWorkflow()
    running --> completed : All steps done
    running --> failed : Step failed after retries
    running --> suspended : Budget exceeded
    running --> cancelled : Manual cancel
    suspended --> running : ResumeExecution()
    suspended --> cancelled : Cancel while suspended
```

**Transitions explained:**

| From | To | Trigger |
|------|----|---------|
| `pending` | `running` | `POST /workflows/{id}/run` starts execution |
| `running` | `completed` | All steps reach terminal state successfully |
| `running` | `failed` | A step fails after exhausting retries |
| `running` | `suspended` | Cost budget exceeded or manual suspension |
| `running` | `cancelled` | `POST /executions/{id}/cancel` |
| `suspended` | `running` | `POST /executions/{id}/resume` (budget increased or manual) |

## Step State Machine

Each step within an execution has its own lifecycle:

```mermaid
stateDiagram-v2
    [*] --> pending
    pending --> ready : Dependencies met
    ready --> running : Dispatched to worker
    running --> completed : Handler returns success
    running --> failed : Handler returns error
    failed --> ready : Retry (if attempts remain)
    running --> suspended : Budget exceeded
    running --> skipped : Condition not met
    running --> cancelled : Execution cancelled
```

Steps can also be `skipped` when their conditional expression (`When`) evaluates to false, or `cancelled` when the parent execution is cancelled.

## Scheduler Tick Loop

The scheduler is the heart of Foundry's execution engine. It operates in a tick-based loop running every **100 milliseconds**:

```mermaid
flowchart TD
    A[Tick starts] --> B[List step executions]
    B --> C{All steps terminal?}
    C -->|Yes| D[Transition execution to completed/failed]
    C -->|No| E{Cost budget exceeded?}
    E -->|Yes| F[Suspend execution]
    E -->|No| G[Find ready steps]
    G --> H[Group by latency class]
    H --> I[Dispatch to worker pools]
    I --> J[Throttle: max 50 steps/tick]
    J --> K[Wait 100ms]
    K --> A
```

**Key behaviors:**

- **Ready step detection**: A step is "ready" when all its dependencies have completed successfully
- **Latency-class grouping**: Steps are routed to the appropriate worker pool based on their `type` field
- **Dispatch throttling**: At most 50 steps are dispatched per tick (≈500 dispatches/second)
- **Self-healing**: If a concurrent modification conflict occurs, the tick is abandoned and the next tick retries with fresh state

## Worker Pool Dispatch

Workers are organized into latency-class pools, each sized for its workload profile:

| Pool | Default Size | Step Types | Characteristics |
|------|-------------|------------|-----------------|
| `inference` | 2 | `inference`, `agent_loop`, `ensemble` | High latency, I/O-bound (LLM API calls) |
| `io` | 4 | `io`, `workflow`, `memory` | Medium latency, network-bound |
| `cpu` | 2 | `cpu`, `eval` | Low latency, compute-bound |
| `human_approval` | 1 | `human_approval` | Unbounded latency, human-dependent |
| `default` | 2 | Unrecognized types | Fallback for custom step types |

Pool sizes are configurable via environment variables:

```bash
export FOUNDRY_INFERENCE_WORKERS=4
export FOUNDRY_IO_WORKERS=8
export FOUNDRY_CPU_WORKERS=4
export FOUNDRY_HUMAN_APPROVAL_WORKERS=2
```

## Concurrency Model

Foundry uses **optimistic locking** to handle concurrent access:

1. Every record includes an `UpdatedAt` timestamp
2. On update, the store checks that `UpdatedAt` still matches the in-memory value
3. If another goroutine modified the record, the store returns `ErrConcurrentModification`
4. The scheduler's tick loop naturally retries on the next tick (100ms later)

This means:
- **No distributed locks** — the tick loop acts as a natural retry mechanism
- **No lost updates** — conflicting writes are detected and safely retried
- **Atomicity** — `BeginTx()` provides transaction support for multi-record operations

## Cost Budget Enforcement

Each workflow can declare a `cost_budget` in USD. The enforcement flow:

```mermaid
flowchart LR
    A[Step starts] --> B{Budget remaining?}
    B -->|Yes| C[Execute handler]
    C --> D[Handler returns cost]
    D --> E[Cost tracker records]
    E --> F{Total > budget?}
    F -->|No| G[Continue]
    F -->|Yes| H[Suspend execution]
    H --> I[Operator reviews]
    I --> J[Increase budget + resume]
```

The cost tracker uses TTL-based eviction (1-hour inactivity) to prevent memory leaks from long-running or abandoned executions.

→ [Cost Management deep dive](/docs/core-concepts/cost-management)

## Storage Layer

Foundry supports two storage backends via a unified `Store` interface:

| Backend | Use Case | Configuration |
|---------|----------|---------------|
| **SQLite** | Development, testing, single-node | `FOUNDRY_DEV_MODE=true` (default) |
| **PostgreSQL** | Production, multi-node, durability | `FOUNDRY_DATABASE_URL=postgres://...` |

Migrations are embedded in the binary (`internal/store/migrations.go`) and auto-applied on startup. All SQL is compatible with both backends.

## See Also

- [Workflows](/docs/core-concepts/workflows) — Defining workflows with YAML
- [Cost Management](/docs/core-concepts/cost-management) — Budget enforcement details
- [LLM Providers](/docs/core-concepts/llm-providers) — Multi-provider configuration
- [Observability](/docs/guides/observability) — Metrics, tracing, and logging
