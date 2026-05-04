---
sidebar_position: 3
---

# TypeScript SDK

Official TypeScript/JavaScript SDK for the Foundry AI workflow orchestrator.

## Installation

```bash
npm install @foundry-ai/sdk
```

## Quick Start

```typescript
import { FoundryClient, WorkflowBuilder } from "@foundry-ai/sdk";

// Create a client
const client = new FoundryClient("http://localhost:8080", {
  apiKey: "your-api-key",
});

// Build a workflow
const workflow = new WorkflowBuilder("my-workflow", "1.0")
  .description("A sample workflow")
  .costBudget(5.0)
  .addStep("classify", "Classify Input", {
    type: "inference",
    handler: "openai.chat",
    config: { model: "gpt-4o", prompt: "Classify this" },
  })
  .addStep("process", "Process Result", {
    type: "cpu",
    handler: "data.transform",
    dependencies: ["classify"],
  });

// Deploy and run
const wf = await client.createWorkflow(workflow.buildYaml());
const exec = await client.runWorkflow(wf.id, { text: "hello" });
const result = await client.waitForCompletion(exec.id);
console.log("Status:", result.status);
```

## Configuration

```typescript
const client = new FoundryClient("http://localhost:8080", {
  apiKey: "your-api-key",      // Bearer token for authentication
  timeout: 60000,              // Request timeout in milliseconds (default: 30000)
  retries: 3,                  // Max retry attempts on transient failures (default: 0)
});
```

| Option | Type | Default | Description |
|--------|------|---------|-------------|
| `apiKey` | `string` | — | API key for Bearer token auth |
| `timeout` | `number` | `30000` | HTTP request timeout in ms |
| `retries` | `number` | `0` | Retry count for transient errors (5xx) |

## API Reference

### `FoundryClient`

| Method | Description |
|--------|-------------|
| `createWorkflow(definition)` | Deploy a workflow from YAML |
| `getWorkflow(id)` | Get workflow by ID |
| `listWorkflows(limit?, offset?)` | List workflows |
| `deleteWorkflow(id)` | Delete a workflow |
| `runWorkflow(id, input?)` | Start a workflow execution |
| `getExecution(id)` | Get execution status |
| `listExecutions(workflowId?, limit?, offset?)` | List executions |
| `cancelExecution(id)` | Cancel a running execution |
| `suspendExecution(id)` | Suspend an execution |
| `resumeExecution(id)` | Resume a suspended execution |
| `waitForCompletion(id, pollMs?, timeoutMs?)` | Poll until terminal state |
| `health()` | Health check |
| `stats()` | Service statistics |

### `WorkflowBuilder`

Fluent builder for constructing workflow definitions programmatically.

| Method | Description |
|--------|-------------|
| `description(desc)` | Set workflow description |
| `costBudget(amount)` | Set cost budget in USD |
| `addStep(id, name, options)` | Add a step to the workflow |
| `buildYaml()` | Serialize to YAML string |

## Error Handling

```typescript
import {
  FoundryClient,
  FoundryError,
  NotFoundError,
  AuthenticationError,
} from "@foundry-ai/sdk";

const client = new FoundryClient("http://localhost:8080", {
  apiKey: "your-key",
});

try {
  const exec = await client.runWorkflow("workflow-id", { text: "hello" });
  const result = await client.waitForCompletion(exec.id);
} catch (err) {
  if (err instanceof NotFoundError) {
    console.error("Workflow not found — check the workflow ID");
  } else if (err instanceof AuthenticationError) {
    console.error("Invalid API key");
  } else if (err instanceof FoundryError) {
    console.error(`Foundry error (${err.statusCode}): ${err.message}`);
  } else {
    throw err;
  }
}
```

## SSE / Streaming

Poll execution status or stream step outputs using `waitForCompletion`:

```typescript
const result = await client.waitForCompletion(exec.id, {
  pollMs: 1000,       // Poll interval in milliseconds (default: 500)
  timeoutMs: 120000,  // Max wait time in milliseconds (default: 300000)
});

console.log("Final status:", result.status);
console.log("Total cost: $" + result.totalCost.toFixed(4));
```

## Source

See [`sdks/typescript/`](https://github.com/foundry-ai/foundry/tree/main/sdks/typescript) for the full source code.
