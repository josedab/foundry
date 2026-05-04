# TypeScript SDK Example

Minimal end-to-end example using the Foundry TypeScript SDK.

## Prerequisites

- Node.js 18+
- A running Foundry server (`make run`)

## Setup

```bash
# Install the TypeScript SDK dependencies (from repo root)
cd sdks/typescript && npm install && cd ../..

# Start the Foundry server
make run
```

## Run

```bash
cd examples/typescript
npx tsx main.ts
```

The script will:
1. Build a workflow using the builder API
2. Deploy it to the running server
3. Start an execution with sample input
4. Poll for completion and print the result
