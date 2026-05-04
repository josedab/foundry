---
slug: introducing-foundry
title: "Introducing Foundry: AI-Native Workflow Orchestration"
authors:
  - name: Foundry Team
tags: [announcement, architecture]
---

We're excited to introduce **Foundry** — an open-source, AI-native workflow orchestration engine built for the agentic era.

<!-- truncate -->

## Why We Built Foundry

Existing workflow engines like Temporal and Airflow were designed for traditional distributed systems. They work well for deterministic, imperative workflows — but AI workloads have fundamentally different requirements:

- **Latency profiles vary wildly.** An LLM inference call takes seconds; a CPU computation takes milliseconds. Treating them the same wastes resources.
- **Costs are real and unpredictable.** A single GPT-4 call can cost more than an hour of compute. Workflows need cost budgets, not just timeouts.
- **Human-in-the-loop is the norm.** AI outputs often require review before action. Approval gates should be first-class primitives, not bolted-on activities.

Foundry addresses these with **declarative capability graphs** — a programming model that separates _what_ a workflow does from _how_ it's executed.

## The Declarative Capability Graph

Instead of writing imperative code that interleaves workflow logic with execution mechanics, Foundry workflows are declared as typed step graphs:

```yaml
name: customer-support-agent
version: "1.0"
cost_budget: 0.50

steps:
  - id: classify
    type: inference
    handler: openai.chat
    config:
      model: gpt-4o-mini
      system_prompt: "Classify this ticket: {input.text}"

  - id: retrieve
    type: io
    handler: knowledge_base.search
    dependencies: [classify]

  - id: review
    type: human_approval
    handler: approval.slack
    timeout: 1h
    dependencies: [classify]
```

Each step has a **type** (`inference`, `io`, `cpu`, `human_approval`) that tells the scheduler exactly how to handle it. Inference steps go to GPU-backed pools. I/O steps go to network-optimized pools. The DAG is statically analyzable — cycle detection, dependency validation, and cost estimation happen at deploy time.

## Key Design Decisions

### Single Binary, Zero Dependencies

Foundry ships as a single Go binary with embedded SQLite for development. No Kafka, no Redis, no Zookeeper. For production, plug in PostgreSQL.

```bash
go install github.com/foundry-ai/foundry/cmd/foundry@latest
./foundry  # REST API at :8080, ready in under a second
```

### Real-Time Cost Tracking

Every step handler reports its actual USD cost. The engine tracks running totals per-execution and enforces budgets:

- **Terminate** — kill the execution if budget exceeded
- **Suspend** — pause for human review
- **Warn** — log and continue

### Checkpoint-Based State (Not Event Sourcing)

Traditional workflow engines use event sourcing — replaying the entire history to rebuild state. This is O(n) in execution length. Foundry uses checkpoint-based state recovery: the latest checkpoint contains the full execution state. Recovery is O(1).

## What's Next

Foundry is under active development. We're working on:

- **Workflow Studio** — a visual editor for building workflows
- **Multi-agent orchestration** — hierarchical agent topologies with delegation and consensus
- **Federated execution** — running workflow steps across multiple Foundry instances

We'd love your feedback. Check out the [GitHub repository](https://github.com/foundry-ai/foundry), try the [Getting Started guide](/docs/getting-started), and join the conversation.
