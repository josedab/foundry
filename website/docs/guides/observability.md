---
sidebar_position: 2
---

# Observability

Foundry provides built-in observability through Prometheus metrics, structured logging, health checks, and OpenTelemetry tracing.

## Prometheus Metrics

Metrics are exposed at `/metrics` in Prometheus exposition format.

### Available Metrics

| Metric | Type | Description |
|--------|------|-------------|
| `foundry_workflows_total` | counter | Total workflows created |
| `foundry_executions_total` | counter | Total executions started |
| `foundry_step_duration_seconds` | histogram | Step execution duration by type |
| `foundry_execution_cost_usd` | histogram | Execution cost in USD |
| `foundry_worker_pool_active` | gauge | Active workers per pool |
| `foundry_worker_pool_queued` | gauge | Queued tasks per pool |

### Prometheus Configuration

```yaml
# prometheus.yml
scrape_configs:
  - job_name: foundry
    static_configs:
      - targets: ['localhost:8080']
    metrics_path: /metrics
    scrape_interval: 15s
```

### Grafana Dashboard

Import the Foundry metrics into Grafana to visualize workflow throughput, step latencies, cost trends, and worker pool utilization.

## Structured Logging

Foundry uses Go's `log/slog` for structured JSON logging. All log entries include trace context when OpenTelemetry is configured.

```bash
# Set log level
export FOUNDRY_LOG_LEVEL=debug  # debug, info, warn, error
```

Example log output:
```json
{
  "time": "2025-01-15T10:31:00Z",
  "level": "INFO",
  "msg": "step completed",
  "execution_id": "abc-123",
  "step_id": "classify",
  "duration_ms": 1250,
  "cost_usd": 0.002
}
```

## Health Checks

| Endpoint | Description |
|----------|-------------|
| `GET /api/v1/health` | Detailed health check (database connectivity, worker pools) |
| `GET /healthz` | Simple heartbeat (returns 200 OK) |
| `GET /api/v1/stats` | Worker pool statistics |

### Health Check Response

```json
{
  "status": "ok",
  "service": "foundry",
  "db": "connected"
}
```

## OpenTelemetry

Foundry exports distributed traces via OTLP gRPC when `FOUNDRY_OTLP_ENDPOINT` is set.

```bash
# Enable OpenTelemetry
export FOUNDRY_OTLP_ENDPOINT=localhost:4317
```

Traces include spans for:
- HTTP request handling
- Workflow execution lifecycle
- Individual step execution
- LLM API calls

### Jaeger Integration

```bash
# Start Jaeger
docker run -d --name jaeger \
  -p 16686:16686 \
  -p 4317:4317 \
  jaegertracing/all-in-one:latest

# Point Foundry to Jaeger
export FOUNDRY_OTLP_ENDPOINT=localhost:4317
```

View traces at `http://localhost:16686`.

## Alerting

Foundry provides built-in alerting endpoints for monitoring workflow health:

| Endpoint | Description |
|----------|-------------|
| `GET /api/v1/alerts` | List active alerts |
| `GET /api/v1/alerts/rules` | List configured alerting rules |

Combine with Prometheus Alertmanager for production alerting workflows.
