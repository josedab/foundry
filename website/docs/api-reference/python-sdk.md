---
sidebar_position: 2
---

# Python SDK

Python SDK and CLI for the Foundry workflow orchestrator.

## Installation

```bash
pip install foundry-sdk
```

## Quick Start

```python
from foundry_sdk import FoundryClient, WorkflowBuilder

# Create client
client = FoundryClient("http://localhost:8080")

# Create client with API key authentication
client = FoundryClient("http://localhost:8080", api_key="your-api-key")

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

## Configuration Options

```python
from foundry_sdk import FoundryClient

client = FoundryClient(
    "http://localhost:8080",
    api_key="your-api-key",        # Bearer token for authentication
    timeout=60,                     # Request timeout in seconds (default: 30)
    max_retries=3,                  # Max retry attempts on transient failures
)
```

| Parameter | Type | Default | Description |
|-----------|------|---------|-------------|
| `base_url` | `str` | — | Foundry server URL (required) |
| `api_key` | `str` | `None` | API key for Bearer token auth |
| `timeout` | `int` | `30` | HTTP request timeout in seconds |
| `max_retries` | `int` | `0` | Retry count for transient errors |

## Error Handling

```python
from foundry_sdk import FoundryClient
from foundry_sdk.exceptions import (
    FoundryError,          # Base exception for all SDK errors
    NotFoundError,         # Workflow or execution not found (404)
    AuthenticationError,   # Invalid or missing API key (401)
    ValidationError,       # Invalid request payload (400)
    ServerError,           # Internal server error (500+)
)

client = FoundryClient("http://localhost:8080", api_key="your-key")

try:
    execution = client.run_workflow("workflow-id", {"text": "hello"})
    result = client.wait_for_completion(execution.id, timeout=120)
except NotFoundError:
    print("Workflow not found — check the workflow ID")
except AuthenticationError:
    print("Invalid API key")
except ValidationError as e:
    print(f"Bad request: {e}")
except ServerError:
    print("Server error — retry later")
except FoundryError as e:
    print(f"Unexpected error: {e}")
```

## API Reference

| Method | Description |
|--------|-------------|
| `create_workflow(definition)` | Deploy a workflow from YAML |
| `get_workflow(id)` | Get workflow by ID |
| `list_workflows(limit?, offset?)` | List workflows |
| `delete_workflow(id)` | Delete a workflow |
| `run_workflow(id, input?)` | Start a workflow execution |
| `get_execution(id)` | Get execution status |
| `list_executions(workflow_id?, limit?, offset?)` | List executions |
| `cancel_execution(id)` | Cancel a running execution |
| `suspend_execution(id)` | Suspend an execution |
| `resume_execution(id)` | Resume a suspended execution |
| `wait_for_completion(id, timeout?)` | Poll until terminal state |
| `health()` | Health check |

## Source

See [`sdks/python/`](https://github.com/foundry-ai/foundry/tree/main/sdks/python) for the full source code.
