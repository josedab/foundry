# Foundry

**AI-native workflow orchestration engine** — a Temporal replacement built for the agentic era.

## Overview

Foundry lets you define workflows as **declarative capability graphs** in YAML. Each step has a type (`inference`, `io`, `cpu`, `human_approval`), dependencies, cost models, timeouts, and retry policies. The scheduler routes steps to latency-class worker pools and enforces cost budgets.

## Quick Start

### Dev Mode (single binary + SQLite)

```bash
make dev
# REST API at http://localhost:8080
# gRPC at localhost:9090
```

### Production (PostgreSQL)

```bash
docker compose up -d
```

## Architecture

```
┌──────────────┐  YAML  ┌────────┐  schedule  ┌───────────┐
│  REST / gRPC │───────▶│ Parser │──────────▶│ Scheduler │
└──────────────┘        └────────┘           └─────┬─────┘
                                                   │
                    ┌──────────────────────────────┼──────────────┐
                    │              Worker Pools     │              │
                    ▼              ▼                ▼              ▼
              ┌──────────┐  ┌──────────┐  ┌──────────┐  ┌──────────────┐
              │Inference │  │   IO     │  │   CPU    │  │Human Approval│
              │  Pool    │  │  Pool    │  │  Pool    │  │    Pool      │
              └──────────┘  └──────────┘  └──────────┘  └──────────────┘
```

## API

### Create Workflow

```bash
curl -X POST http://localhost:8080/api/v1/workflows \
  -H "Content-Type: application/json" \
  -d '{"definition": "'"$(cat examples/code-review.yaml)"'"}'
```

### Run Workflow

```bash
curl -X POST http://localhost:8080/api/v1/workflows/{id}/run \
  -H "Content-Type: application/json" \
  -d '{"input": {"repo": "org/repo", "pr_number": 42}}'
```

### Get Execution

```bash
curl http://localhost:8080/api/v1/executions/{id}
```

### Cancel / Suspend / Resume

```bash
curl -X POST http://localhost:8080/api/v1/executions/{id}/cancel
curl -X POST http://localhost:8080/api/v1/executions/{id}/suspend
curl -X POST http://localhost:8080/api/v1/executions/{id}/resume
```

### Health Check

```bash
curl http://localhost:8080/api/v1/health
```

## Example Workflow

See [`examples/code-review.yaml`](examples/code-review.yaml) for a complete AI-powered code review pipeline with human-in-the-loop approval.

## Configuration

| Flag | Env Var | Default | Description |
|------|---------|---------|-------------|
| `--dev` | `FOUNDRY_DEV_MODE` | `false` | SQLite mode |
| `--http-port` | `FOUNDRY_HTTP_PORT` | `8080` | REST port |
| `--grpc-port` | `FOUNDRY_GRPC_PORT` | `9090` | gRPC port |
| `--database-url` | `FOUNDRY_DATABASE_URL` | — | PostgreSQL URL |
| `--log-level` | `FOUNDRY_LOG_LEVEL` | `info` | Log level |

## License

Apache 2.0
