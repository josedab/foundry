# Python SDK Example

Minimal end-to-end example using the Foundry Python SDK.

## Prerequisites

- Python 3.9+
- A running Foundry server (`make run`)

## Setup

```bash
# Install the Python SDK (from repo root)
pip install -e sdks/python

# Start the Foundry server
make run
```

## Run

```bash
python examples/python/main.py
```

The script will:
1. Build a workflow using the builder API
2. Deploy it to the running server
3. Start an execution with sample input
4. Poll for completion and print the result
