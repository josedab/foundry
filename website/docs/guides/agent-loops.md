---
sidebar_position: 5
---

# Agent Loops

Foundry provides first-class support for autonomous AI agents through the `agent_loop` step type. This guide explains how to build agents that iteratively reason, call tools, and converge on solutions.

## What Is an Agent Loop?

An agent loop is an autonomous execution cycle where an LLM:
1. Receives a goal and context
2. Decides which tool to call (or whether to finish)
3. Executes the tool and observes the result
4. Repeats until the goal is met or limits are reached

Unlike traditional workflows with fixed step counts, agent loops have **dynamic iteration counts** determined by the model at runtime.

## Basic Agent Loop

```yaml
name: research-agent
version: "1.0"
cost_budget: 2.00

steps:
  - id: researcher
    name: Research Agent
    type: agent_loop
    handler: openai.chat
    config:
      model: gpt-4o
      tools: [web_search, calculator, note_taker]
      max_iterations: 15
      system_prompt: |
        You are a research assistant. Use the available tools to gather
        information and synthesize a comprehensive answer.
        
        Goal: {input.question}
    timeout: 5m
```

**Key config fields:**

| Field | Type | Description |
|-------|------|-------------|
| `model` | `string` | LLM model for reasoning (required) |
| `tools` | `list[string]` | Available tools the agent can call |
| `max_iterations` | `integer` | Safety limit on loop iterations |
| `system_prompt` | `string` | System prompt with goal and instructions |

## How It Works

```mermaid
flowchart TD
    A["Agent receives goal"] --> B["LLM reasons about next action"]
    B --> C{"Tool call needed?"}
    C -->|Yes| D["Execute tool"]
    D --> E["Observe result"]
    E --> F{"Max iterations?"}
    F -->|No| B
    F -->|Yes| G["Return best result"]
    C -->|No| H["Return final answer"]
```

The agent loop runs on the **inference worker pool** since its primary operation is LLM reasoning. Each iteration includes:
1. An LLM call (the agent "thinks")
2. Zero or more tool calls (the agent "acts")
3. Result observation (the agent "observes")

Cost tracking happens per-iteration, so the workflow's `cost_budget` protects against runaway loops.

## Agent with Dependencies

Agents can depend on upstream steps for context:

```yaml
name: support-agent
version: "1.0"
cost_budget: 1.00

steps:
  - id: fetch_history
    name: Fetch Customer History
    type: io
    handler: database.query
    config:
      query: "SELECT * FROM tickets WHERE customer_id = {input.customer_id}"

  - id: agent
    name: Support Agent
    type: agent_loop
    handler: openai.chat
    dependencies: [fetch_history]
    config:
      model: gpt-4o
      tools: [knowledge_search, create_ticket, send_email]
      max_iterations: 10
      system_prompt: |
        You are a customer support agent.
        
        Customer history: {fetch_history.output.results}
        Current issue: {input.issue}
        
        Resolve the customer's issue using available tools.
    timeout: 3m
```

## Multi-Agent Orchestration

Chain multiple agents for complex tasks:

```yaml
name: content-pipeline
version: "1.0"
cost_budget: 5.00

steps:
  - id: researcher
    name: Research Agent
    type: agent_loop
    handler: openai.chat
    config:
      model: gpt-4o
      tools: [web_search, academic_search]
      max_iterations: 10
      system_prompt: "Research the topic thoroughly: {input.topic}"
    timeout: 3m

  - id: writer
    name: Writing Agent
    type: agent_loop
    handler: openai.chat
    dependencies: [researcher]
    config:
      model: gpt-4o
      tools: [outline_generator, grammar_check]
      max_iterations: 8
      system_prompt: |
        Write a comprehensive article based on this research:
        {researcher.output.findings}
    timeout: 3m

  - id: editor
    name: Editing Agent
    type: agent_loop
    handler: anthropic.chat
    dependencies: [writer]
    config:
      model: claude-sonnet-4-20250514
      tools: [fact_checker, style_guide]
      max_iterations: 5
      system_prompt: |
        Edit this article for accuracy, clarity, and style:
        {writer.output.article}
    timeout: 2m
```

This pipeline creates a **research → write → edit** chain where each agent specializes in one task.

## Agent Loop with Human Oversight

Add a human gate after an agent loop for critical workflows:

```yaml
name: deployment-agent
version: "1.0"
cost_budget: 3.00

steps:
  - id: planner
    name: Deployment Planner
    type: agent_loop
    handler: openai.chat
    config:
      model: gpt-4o
      tools: [check_service_health, list_dependencies, read_config]
      max_iterations: 10
      system_prompt: |
        Create a deployment plan for: {input.service}
        Check all dependencies and service health before proceeding.
    timeout: 3m

  - id: approval
    name: SRE Approval
    type: human_approval
    handler: approval.slack_gate
    dependencies: [planner]
    config:
      channel: "#deployments"
      prompt: "Review deployment plan for {input.service}"
    timeout: 1h

  - id: executor
    name: Deployment Executor
    type: agent_loop
    handler: openai.chat
    dependencies: [approval]
    config:
      model: gpt-4o
      tools: [deploy_service, run_smoke_tests, rollback]
      max_iterations: 15
      system_prompt: |
        Execute the approved deployment plan:
        {planner.output.plan}
        
        Run smoke tests after deployment. Rollback if tests fail.
    timeout: 10m
```

## Cost Control for Agent Loops

Agent loops are the most cost-sensitive workflow pattern. Use these strategies:

### 1. Set Tight Budgets

```yaml
cost_budget: 0.50  # limits total spend across all iterations
```

### 2. Use Cheap Models for Reasoning

```yaml
config:
  model: gpt-4o-mini  # 20x cheaper than gpt-4o for simple tool-use loops
```

### 3. Limit Iterations

```yaml
config:
  max_iterations: 10  # hard stop — agent returns best result so far
```

### 4. Use Model Fallback (SDK)

```go
sdk.NewModelCall("agent").
    Model("gpt-4o").
    Fallback("gpt-4o-mini")  // falls back when budget is tight
```

## Monitoring Agent Loops

Track agent loop behavior through the API:

```bash
# Get execution details including per-iteration costs
curl http://localhost:8080/api/v1/executions/<EXEC_ID>

# Stream agent output in real-time
curl -N http://localhost:8080/api/v1/executions/<EXEC_ID>/stream

# Get cost breakdown per step (shows total agent loop cost)
curl http://localhost:8080/api/v1/executions/<EXEC_ID>/cost-breakdown
```

## Comparison: Foundry vs Temporal Agent Loops

```python
# Temporal: Awkward agent loop with arbitrary limits
@workflow.defn
class AgentWorkflow:
    @workflow.run
    async def run(self, prompt: str) -> str:
        context = [prompt]
        for i in range(MAX_ITERATIONS):  # arbitrary safety valve
            response = await workflow.execute_activity(
                call_model, ModelInput(messages=context),
                start_to_close_timeout=timedelta(seconds=60),
            )
            if response.tool_calls:
                for tool_call in response.tool_calls:
                    result = await workflow.execute_activity(
                        execute_tool, ToolInput(name=tool_call.name),
                        start_to_close_timeout=timedelta(seconds=30),
                    )
                    context.append(result)
            else:
                return response.content
```

```yaml
# Foundry: Native agent loop with cost protection
steps:
  - id: agent
    type: agent_loop
    handler: openai.chat
    config:
      model: gpt-4o
      tools: [web_search, calculator]
      max_iterations: 15
      system_prompt: "{input.prompt}"
```

Foundry's `agent_loop` provides:
- **Native cost tracking** per iteration (Temporal has none)
- **Budget enforcement** that auto-suspends when exceeded
- **Declarative tool configuration** (no activity wrappers)
- **Streaming** of intermediate agent reasoning

## See Also

- [Step Types](/docs/core-concepts/step-types) — All step types including `agent_loop`
- [Cost Management](/docs/core-concepts/cost-management) — Budget strategies for agents
- [Examples](/docs/guides/examples) — Complete workflow examples
