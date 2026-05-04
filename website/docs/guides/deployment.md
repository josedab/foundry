---
sidebar_position: 3
---

# Deployment

This guide covers deploying Foundry in development and production environments.

## Development (SQLite)

The simplest deployment uses embedded SQLite — zero external dependencies.

```bash
# Build and run
make build
./bin/foundry

# REST API at http://localhost:8080
# Prometheus metrics at http://localhost:8080/metrics
```

SQLite is the default when `FOUNDRY_DEV_MODE=true` or when no `FOUNDRY_DATABASE_URL` is set.

## Production (PostgreSQL)

For production, use PostgreSQL for durability and concurrency:

```bash
# Using Docker Compose (recommended)
docker compose up -d

# Or configure manually
export FOUNDRY_DEV_MODE=false
export FOUNDRY_DATABASE_URL=postgres://user:password@localhost:5432/foundry?sslmode=require
./bin/foundry
```

## Docker

### Single Container

```bash
docker build -t foundry .
docker run -p 8080:8080 \
  -e FOUNDRY_DEV_MODE=true \
  foundry
```

### Docker Compose

The included `docker-compose.yml` runs Foundry with PostgreSQL:

```bash
docker compose up -d
```

## Environment Variables

| Variable | Default | Description |
|----------|---------|-------------|
| `FOUNDRY_DEV_MODE` | `false` | Use SQLite (dev) vs PostgreSQL (prod) |
| `FOUNDRY_HTTP_PORT` | `8080` | REST API port |
| `FOUNDRY_GRPC_PORT` | `9090` | gRPC API port |
| `FOUNDRY_DATABASE_URL` | `foundry.db` | SQLite path or PostgreSQL URL |
| `FOUNDRY_LOG_LEVEL` | `info` | Log level (debug/info/warn/error) |
| `FOUNDRY_SHUTDOWN_TIMEOUT` | `30s` | Graceful shutdown timeout |
| `FOUNDRY_INFERENCE_WORKERS` | `2` | Inference worker pool size |
| `FOUNDRY_IO_WORKERS` | `4` | IO worker pool size |
| `FOUNDRY_CPU_WORKERS` | `2` | CPU worker pool size |
| `FOUNDRY_HUMAN_APPROVAL_WORKERS` | `1` | Human approval pool size |
| `FOUNDRY_API_KEY` | _(unset)_ | API key for Bearer token authentication |
| `FOUNDRY_CORS_ORIGINS` | _(unset)_ | Comma-separated allowed CORS origins |
| `FOUNDRY_OTLP_ENDPOINT` | _(unset)_ | OpenTelemetry collector endpoint |

## LLM Provider Configuration

At least one LLM provider API key is required for inference steps:

| Variable | Description |
|----------|-------------|
| `OPENAI_API_KEY` | OpenAI API key (enables `openai.chat` handler) |
| `OPENAI_BASE_URL` | Custom OpenAI-compatible API base URL |
| `ANTHROPIC_API_KEY` | Anthropic API key (enables `anthropic.chat` handler) |
| `ANTHROPIC_BASE_URL` | Custom Anthropic API base URL |
| `GOOGLE_API_KEY` | Google AI API key (enables `google.chat` handler) |
| `GOOGLE_BASE_URL` | Custom Google AI API base URL |
| `OLLAMA_BASE_URL` | Ollama API base URL (e.g., `http://localhost:11434`) |

## Reverse Proxy

If Foundry sits behind nginx, Caddy, or a load balancer, set the proxy's upstream timeout higher than the 30-second request timeout to avoid premature gateway timeouts.

### Nginx Example

```nginx
upstream foundry {
    server 127.0.0.1:8080;
}

server {
    listen 443 ssl;
    server_name foundry.example.com;

    location / {
        proxy_pass http://foundry;
        proxy_set_header Host $host;
        proxy_set_header X-Real-IP $remote_addr;
        proxy_read_timeout 60s;
    }

    # SSE endpoints need long timeouts
    location /api/v1/executions/ {
        proxy_pass http://foundry;
        proxy_set_header Host $host;
        proxy_set_header X-Real-IP $remote_addr;
        proxy_buffering off;
        proxy_read_timeout 1800s;
    }
}
```

## Security

- Set `FOUNDRY_API_KEY` to require Bearer token authentication on all endpoints.
- Use `FOUNDRY_CORS_ORIGINS` to restrict cross-origin requests.
- Run behind TLS in production (via reverse proxy or cloud load balancer).
- Use Vault for secrets management instead of environment variables in production. See [Secrets Management](/docs/core-concepts/secrets).
