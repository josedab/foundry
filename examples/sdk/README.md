# Foundry Go SDK Example

This example demonstrates using the Foundry Go SDK to programmatically build, deploy, and run a workflow.

## Prerequisites

- **Go 1.25+**
- A running Foundry server (default: `http://localhost:8080`)

## Setup

Start the Foundry server:

```bash
# From the repository root
make run
```

## Usage

In a separate terminal, run the example:

```bash
go run ./examples/sdk/
```

## What It Does

1. **Builds a workflow** using the builder API — a customer support agent with classification, knowledge base lookup, conditional escalation, and a human approval gate.
2. **Prints the generated YAML** to stdout.
3. **Connects** to the local Foundry server and checks health.
4. **Deploys** the workflow.
5. **Starts an execution** with sample input.
6. **Polls for completion** and prints the result status and cost.

## Builder API Overview

```go
wf := sdk.NewWorkflow("my-workflow", "1.0").
    WithDescription("Description").
    WithCostBudget(0.50, "suspend").
    WithTimeout("30s").
    AddStep(
        sdk.NewModelCall("classify").
            Model("gpt-4o-mini").
            Prompt("Classify: {input.text}"),
    ).
    AddStep(
        sdk.NewToolCall("lookup").
            Tool("knowledge_base_search").
            DependsOn("classify"),
    ).
    AddStep(
        sdk.NewHumanGate("review").
            Prompt("Please review").
            DependsOn("lookup"),
    )
```

## Configuration

The SDK client connects to `http://localhost:8080` by default. To use a different server or enable authentication:

```go
client := sdk.NewClient("https://your-server:8080",
    sdk.WithAPIKey("your-api-key"),
    sdk.WithTimeout(60 * time.Second),
)
```

## See Also

- [Python SDK](../../sdks/python/README.md)
- [TypeScript SDK](../../sdks/typescript/README.md)
- [SDK Documentation](../../website/docs/sdks/)
