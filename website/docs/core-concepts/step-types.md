---
sidebar_position: 2
---

# Step Types

Foundry workflows are built from typed steps. Each step type maps to a specific scheduler pool, enabling latency-aware execution.

## Available Step Types

| Type | Description | Scheduler Pool |
|------|-------------|----------------|
| `inference` | LLM/model inference | inference |
| `io` | External I/O (APIs, databases) | io |
| `cpu` | Local computation / conditional logic | cpu |
| `human_approval` | Wait for human approval | human_approval |
| `agent_loop` | Autonomous agent with iterative tool-use loop | inference |
| `workflow` | Sub-workflow invocation (nested DAG) | io |
| `eval` | Evaluation / scoring of outputs | cpu |
| `memory` | Read/write execution memory or context | io |
| `ensemble` | Run multiple models and aggregate results | inference |

## inference

Sends a prompt to an LLM and returns the model's response. Supports model fallback and cost tracking.

```yaml
- id: classify
  name: Classify Ticket
  type: inference
  handler: openai.chat
  config:
    model: gpt-4o-mini
    system_prompt: "Classify this ticket: {input.text}"
    temperature: 0.3
```

**Key config fields:** `model`, `system_prompt`, `temperature`, `max_tokens`

**Available handlers:** `openai.chat`, `anthropic.chat`, `google.chat`, `ollama.chat`, `llm.chat`

## io

Calls external services — APIs, databases, search indices, or any network-bound operation.

```yaml
- id: search
  name: Knowledge Base Search
  type: io
  handler: knowledge_base.search
  config:
    query: "{classify.category}"
```

## cpu

Runs local computation: expression evaluation, data transformation, conditional branching.

```yaml
- id: check_threshold
  name: Check Confidence
  type: cpu
  handler: rules.evaluate
  config:
    expression: "classify.confidence < 0.7"
```

## human_approval

Pauses execution until a human approves or rejects. Supports timeout and conditional activation.

```yaml
- id: review
  name: Manager Review
  type: human_approval
  handler: approval.slack
  timeout: 1h
  config:
    prompt: "Review escalated ticket: {input.text}"
```

## agent_loop

Runs an autonomous agent that iterates through tool calls until a goal is met or limits are reached.

```yaml
- id: researcher
  name: Research Agent
  type: agent_loop
  handler: openai.chat
  config:
    model: gpt-4o
    tools: [web_search, calculator]
    max_iterations: 10
    system_prompt: "Research the topic and provide a summary."
```

**Key config fields:** `model`, `tools`, `max_iterations`, `system_prompt`

## workflow

Invokes another workflow as a sub-workflow, enabling DAG composition.

```yaml
- id: enrich
  name: Enrich Data
  type: workflow
  handler: workflow.invoke
  config:
    workflow_id: "data-enrichment-v2"
```

## eval

Evaluates or scores outputs against criteria. Useful for quality gates and automated testing.

```yaml
- id: quality_check
  name: Quality Check
  type: eval
  handler: eval.rubric
  config:
    criteria: [accuracy, completeness, tone]
    rubric: "Score the response on a 1-5 scale for each criterion."
```

## memory

Reads from or writes to execution memory — shared context accessible across steps.

```yaml
- id: save_context
  name: Save Context
  type: memory
  handler: memory.write
  config:
    operation: write
    key: "user_context"
```

## ensemble

Runs the same prompt across multiple models and aggregates results using a configurable strategy.

```yaml
- id: multi_model
  name: Multi-Model Summary
  type: ensemble
  handler: ensemble.aggregate
  config:
    models: [gpt-4o, claude-3-sonnet, gemini-pro]
    strategy: best_of  # best_of, majority_vote, merge
```

## Custom Handlers

Register custom handlers to extend any step type. See the [Custom Step Handlers](/docs/guides/custom-step-handlers) guide.
