---
sidebar_position: 1
slug: /
title: Introduction
---

# Foundry

![CI](https://github.com/foundry-ai/foundry/actions/workflows/ci.yml/badge.svg)
[![codecov](https://codecov.io/gh/foundry-ai/foundry/branch/main/graph/badge.svg)](https://codecov.io/gh/foundry-ai/foundry)
[![Go Report Card](https://goreportcard.com/badge/github.com/foundry-ai/foundry)](https://goreportcard.com/report/github.com/foundry-ai/foundry)
[![License](https://img.shields.io/github/license/foundry-ai/foundry)](https://github.com/foundry-ai/foundry/blob/main/LICENSE)

**AI-native open-source workflow orchestration engine** — a Temporal challenger built for the agentic era.

Foundry introduces **declarative capability graphs**, a fundamentally different programming model that enables latency-aware scheduling, cost-budget enforcement, and first-class agent primitives (model calls, tool invocations, human-in-the-loop gates).

## Why Foundry?

| | Foundry | Temporal |
|---|---|---|
| **Programming Model** | Declarative capability graphs | Imperative code-as-workflow |
| **Agent Primitives** | Native `inference`, `io`, `human_approval` steps | Requires custom activity wrappers |
| **Scheduling** | Latency-aware (inference/IO/CPU pools) | Uniform task queue (FIFO) |
| **Cost Management** | Per-workflow budgets with auto model routing | No cost awareness |
| **Deployment** | Single binary (Go), Apache 2.0 | Multi-service cluster |
| **State Model** | Checkpoint-based O(1) recovery | Event-sourced O(n) replay |

→ [Deep dive: Why Foundry over alternatives](/docs/why-foundry)

## Quick Install

```bash
# Install directly (no clone required)
go install github.com/foundry-ai/foundry/cmd/foundry@latest

# Start with embedded SQLite (zero dependencies)
foundry
# REST API at http://localhost:8080
# Prometheus metrics at http://localhost:8080/metrics
```

Or use Docker:

```bash
docker compose up -d
```

## Your First Workflow in 60 Seconds

```yaml
name: hello-agent
version: "1.0"
cost_budget: 0.50

steps:
  - id: classify
    type: inference
    handler: openai.chat
    config:
      model: gpt-4o-mini
      system_prompt: "Classify this ticket: {input.text}"

  - id: respond
    type: inference
    handler: openai.chat
    dependencies: [classify]
    config:
      model: gpt-4o
      system_prompt: "Generate a helpful response for category: {classify.category}"
```

```bash
# Deploy it
curl -X POST http://localhost:8080/api/v1/workflows \
  -H "Content-Type: application/json" \
  -d '{"definition": "'"$(cat workflow.yaml)"'"}'

# Run it
curl -X POST http://localhost:8080/api/v1/workflows/<ID>/run \
  -H "Content-Type: application/json" \
  -d '{"input": {"text": "I cannot access my account"}}'
```

## Key Features

- 🧠 **AI-Native Primitives** — First-class inference, agent loops, tool calls, human-in-the-loop, and ensemble steps
- ⚡ **Latency-Aware Scheduling** — Typed worker pools (inference, I/O, CPU, human approval) each sized for their workload
- 💰 **Cost Budget Enforcement** — Per-workflow USD budgets with auto-suspend when exceeded
- 🔧 **Single Binary** — One Go binary with embedded SQLite for dev, PostgreSQL for production
- 🔁 **Checkpoint Recovery** — O(1) state recovery, no event-sourced replay overhead
- 🌐 **Multi-Provider LLM** — OpenAI, Anthropic, Google, Ollama with automatic fallback chains
- 📊 **Built-in Observability** — Prometheus metrics, OpenTelemetry tracing, structured logging
- 🐍 **Multi-Language SDKs** — Go, Python, and TypeScript SDKs with workflow builders

## Explore the Docs

| Section | What You'll Learn |
|---------|-------------------|
| [Getting Started](/docs/getting-started) | Install, run, and deploy your first workflow in under 5 minutes |
| [Core Concepts](/docs/core-concepts/workflows) | Workflows, step types, DAG execution, cost budgets |
| [Architecture](/docs/core-concepts/architecture) | Execution lifecycle, state machines, scheduler internals |
| [Guides](/docs/guides/examples) | Real-world examples, agent loops, migration, deployment |
| [API Reference](/docs/api-reference/rest-api) | REST API, Go/Python/TypeScript SDKs |
| [Why Foundry](/docs/why-foundry) | Deep comparison with Temporal, Airflow, and alternatives |
