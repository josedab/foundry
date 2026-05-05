---
sidebar_position: 3
---

# Why Foundry

Foundry is purpose-built for AI agent workflows. This page explains how it compares to existing orchestration tools and when you should choose it.

## The Problem with Existing Tools

AI agent workflows break the assumptions of traditional orchestrators:

| Assumption | Traditional Workflows | AI Agent Workflows |
|---|---|---|
| Step count | Known at compile time | Dynamic (agent decides next step) |
| Determinism | Steps produce same output for same input | LLM outputs are stochastic |
| Latency profile | All steps have similar latency | Model calls: 500ms–30s; tool calls: 5ms–5s |
| State size | Small payloads | Model outputs can be megabytes |
| Cost | Not a scheduling concern | Varies 100× across model tiers |
| Collaboration | Isolated execution units | Agents share context and delegate |

Foundry's **declarative capability graph** model addresses all of these issues natively, rather than requiring workarounds on top of an imperative framework.

## Foundry vs Temporal

Temporal is the industry standard for durable workflow execution. Foundry takes a fundamentally different approach optimized for AI workloads.

| Dimension | Foundry | Temporal |
|---|---|---|
| **Programming Model** | Declarative YAML capability graphs | Imperative code-as-workflow |
| **Agent Primitives** | Native `inference`, `agent_loop`, `human_approval`, `ensemble` | Custom activity wrappers required |
| **Scheduling** | Latency-aware typed pools (inference/IO/CPU/human) | Uniform FIFO task queue with long-poll |
| **Step Dispatch Latency** | ~3ms (push-based) | ~110ms (poll + record + poll) |
| **Cost Management** | Per-workflow USD budgets with auto-suspend | No cost awareness |
| **State Model** | Checkpoint-based, O(1) recovery | Event-sourced history, O(n) replay |
| **Deployment** | Single binary, embedded SQLite | Multi-service cluster (server + DB + workers) |
| **License** | Apache 2.0 | Temporal Server: MIT; Cloud: proprietary |
| **Language** | Go (same as Temporal — easy migration) | Go server, multi-language SDKs |

### When to choose Temporal

- You have existing Temporal workflows in production and migration cost is high
- You need battle-tested production deployments at massive scale (millions of workflows/day)
- Your workflows are imperative business logic (payments, onboarding) without AI steps
- You need the mature ecosystem of Temporal integrations

### When to choose Foundry

- You're building AI agent pipelines with LLM calls, tool use, and human-in-the-loop
- You need per-workflow cost tracking and budget enforcement
- You want a single-binary deployment without managing a cluster
- You're starting a new project and want AI-native primitives from day one
- You need sub-10ms step dispatch latency for real-time applications

## Foundry vs Airflow

Apache Airflow is designed for batch data pipeline orchestration (ETL/ELT). It's a different tool for a different job.

| Dimension | Foundry | Airflow |
|---|---|---|
| **Primary Use Case** | AI agent workflows, real-time | Batch data pipelines, scheduled |
| **Execution Model** | Push-based, sub-second dispatch | Pull-based, minute-level scheduling |
| **Step Dispatch** | ~3ms | 10s–60s (scheduler heartbeat) |
| **DAG Definition** | YAML (declarative) | Python (imperative) |
| **Cost Tracking** | Built-in per-workflow budgets | None |
| **AI Primitives** | Native inference, agent loops, ensembles | Custom operators required |
| **State** | Checkpoints with O(1) recovery | Task instance metadata in PostgreSQL |
| **Deployment** | Single binary | Web server + scheduler + worker + DB + Redis |

### When to choose Airflow

- You're running batch ETL/ELT data pipelines on a schedule
- You need the massive ecosystem of Airflow providers (500+ integrations)
- Your team is already proficient with Airflow's Python DAG model
- You need calendar-based scheduling with complex dependencies (sensors, triggers)

## Foundry vs Prefect

Prefect positions itself as a modern, Python-native workflow orchestrator.

| Dimension | Foundry | Prefect |
|---|---|---|
| **Language** | Go (server) + Go/Python/TS SDKs | Python-native |
| **DAG Definition** | YAML or SDK builders | Python decorators (`@flow`, `@task`) |
| **AI Primitives** | Native step types for inference, agents, ensembles | Generic tasks (no AI-specific features) |
| **Cost Tracking** | Per-workflow budgets | None |
| **Scheduling** | Latency-aware typed pools | Concurrent task runner |
| **Self-Host** | Single binary, Apache 2.0 | Prefect server (Python, open source) |
| **Managed Cloud** | Foundry Cloud (planned) | Prefect Cloud |

### When to choose Prefect

- Your team is Python-native and wants decorators-based workflow definition
- You need Prefect Cloud's managed infrastructure and UI
- Your workloads are general Python tasks, not specifically AI/LLM pipelines

## Foundry vs LangGraph / LangChain

LangGraph is a library for building stateful agent graphs. It operates at a different level of abstraction.

| Dimension | Foundry | LangGraph |
|---|---|---|
| **Scope** | Infrastructure (orchestration engine + server) | Library (agent graph framework) |
| **Durability** | Persistent state with checkpoint recovery | In-memory by default; checkpointing optional |
| **Deployment** | Standalone server with REST API | Embedded in your application |
| **Cost Tracking** | Per-workflow budgets with auto-suspend | None (callbacks for manual tracking) |
| **Multi-Tenancy** | Built-in namespace isolation | Application-level |
| **Scheduling** | Latency-aware worker pools | Sequential or async within process |
| **Observability** | Prometheus + OpenTelemetry + dashboard | LangSmith integration |

### When to choose LangGraph

- You want a lightweight library embedded in your Python application
- You're building a single agent with complex state transitions
- You're already in the LangChain ecosystem

### When to choose Foundry

- You need durable, persistent workflow execution across services
- You're running multiple workflows for multiple tenants
- You need cost budgets, human-in-the-loop gates, and observability out of the box
- You want a language-agnostic server with Go/Python/TypeScript SDKs

## Foundry vs Hatchet

Hatchet is an open-source task queue and workflow engine.

| Dimension | Foundry | Hatchet |
|---|---|---|
| **Focus** | AI-native workflow orchestration | General-purpose task queue + workflows |
| **AI Primitives** | Native inference, agent loops, ensembles, memory | Generic steps |
| **Cost Tracking** | Per-workflow budgets | None |
| **DAG Definition** | Declarative YAML + SDK builders | Code-first (Go/Python/TypeScript) |
| **Worker Model** | Latency-aware typed pools | Uniform worker pools |
| **License** | Apache 2.0 | MIT |

## Migration Path

Foundry includes built-in migration tools for Temporal and Airflow workflows:

```bash
# Convert a Temporal workflow to Foundry YAML
foundry migrate convert --from temporal --input workflow.go --output workflow.yaml

# Convert an Airflow DAG to Foundry YAML
foundry migrate convert --from airflow --input dag.py --output workflow.yaml

# Validate the converted workflow
foundry migrate validate --input workflow.yaml
```

→ [Migration Guide](/docs/guides/migration) for detailed instructions.

## Summary

| Need | Best Tool |
|------|-----------|
| AI agent pipelines with cost control | **Foundry** |
| Battle-tested imperative workflows at massive scale | Temporal |
| Batch ETL/ELT data pipelines | Airflow |
| Python-native general workflows | Prefect |
| Embedded agent library in Python | LangGraph |
| General-purpose task queue | Hatchet |

Foundry doesn't try to replace every orchestrator. It's purpose-built for the new class of AI-native applications that existing tools weren't designed to handle.
