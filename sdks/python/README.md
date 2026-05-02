# Foundry Python SDK

Python SDK and CLI for the [Foundry](https://github.com/foundry-ai/foundry) workflow orchestrator.

## Installation

```bash
pip install foundry-sdk
```

## Quick Start

```python
from foundry_sdk import FoundryClient, WorkflowBuilder

# Create client
client = FoundryClient("http://localhost:8080")

# Build a workflow
wf_yaml = (WorkflowBuilder("my-pipeline", version="1.0")
    .cost_budget(5.0)
    .add_step("classify", "Classify Input",
              step_type="inference",
              handler="openai.chat",
              config={"model": "gpt-4o", "prompt": "Classify: {input}"})
    .build_yaml())

# Deploy and run
workflow = client.create_workflow(wf_yaml)
execution = client.run_workflow(workflow.id, {"text": "Hello world"})
result = client.wait_for_completion(execution.id)
print(f"Status: {result.status}, Cost: ${result.total_cost:.4f}")
```

## CLI Usage

```bash
# Deploy a workflow
foundry deploy workflow.yaml

# Run a workflow
foundry run <workflow-id> --input '{"text": "hello"}' --wait

# Check status
foundry status <execution-id>

# View logs
foundry logs <execution-id>

# List workflows
foundry list --workflows

# Health check
foundry health
```

## Async Support

```python
import asyncio
from foundry_sdk.client import AsyncFoundryClient

async def main():
    async with AsyncFoundryClient("http://localhost:8080") as client:
        wf = await client.create_workflow(yaml_def)
        exec = await client.run_workflow(wf.id)
        result = await client.wait_for_completion(exec.id)

asyncio.run(main())
```
