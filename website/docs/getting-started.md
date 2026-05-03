---
sidebar_position: 2
---

# Getting Started

Get Foundry up and running in under 5 minutes.

## Prerequisites

- Go 1.25+
- Make
- (Optional) Docker & Docker Compose for running PostgreSQL

## Install & Run (Dev Mode)

```bash
# Install directly (no clone required)
go install github.com/foundry-ai/foundry/cmd/foundry@latest

# Or build from source
git clone https://github.com/foundry-ai/foundry.git
cd foundry
make build

# Check version
./bin/foundry --version

# Start with embedded SQLite (zero dependencies)
./bin/foundry
# REST API at http://localhost:8080
# Prometheus metrics at http://localhost:8080/metrics
```

## Production (PostgreSQL)

```bash
docker compose up -d
```

## Create & Run a Workflow

```bash
# Create workflow
curl -s -X POST http://localhost:8080/api/v1/workflows \
  -H "Content-Type: application/json" \
  -d '{"definition": "name: hello\nversion: \"1.0\"\nsteps:\n  - id: greet\n    type: inference\n    handler: openai.chat\n    config:\n      model: gpt-4o\n      system_prompt: \"Say hello\""}'

# Run workflow (use the returned ID)
curl -s -X POST http://localhost:8080/api/v1/workflows/<ID>/run \
  -H "Content-Type: application/json" \
  -d '{"input": {"name": "world"}}'

# Check status
curl -s http://localhost:8080/api/v1/executions/<EXEC_ID>
```

## Configuration

All configuration is via environment variables:

| Variable | Default | Description |
|----------|---------|-------------|
| `FOUNDRY_DEV_MODE` | `false` | Use SQLite (dev) vs PostgreSQL (prod) |
| `FOUNDRY_HTTP_PORT` | `8080` | REST API port |
| `FOUNDRY_DATABASE_URL` | `foundry.db` | SQLite path or PostgreSQL URL |
| `FOUNDRY_LOG_LEVEL` | `info` | Log level (debug/info/warn/error) |
| `FOUNDRY_API_KEY` | _(unset)_ | API key for Bearer token authentication |

See the full [configuration reference](/docs/core-concepts/workflows#configuration) for all environment variables.

## Next Steps

- [Core Concepts: Workflows](/docs/core-concepts/workflows) — learn how to define workflows
- [REST API Reference](/docs/api-reference/rest-api) — explore the full API
- [Contributing](/docs/community/contributing) — help build Foundry
