# Foundry TypeScript/JavaScript SDK

Official TypeScript/JavaScript SDK for the [Foundry](https://github.com/foundry-ai/foundry) AI workflow orchestrator.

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

## License

Apache-2.0
