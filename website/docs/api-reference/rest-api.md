---
sidebar_position: 1
---

# REST API

Foundry exposes a RESTful API for managing workflows and executions.

## Endpoints

| Method | Path | Description |
|--------|------|-------------|
| `POST` | `/api/v1/workflows` | Create workflow definition |
| `GET` | `/api/v1/workflows` | List workflows (`?limit=<n>&offset=<n>`) |
| `GET` | `/api/v1/workflows/{id}` | Get workflow |
| `DELETE` | `/api/v1/workflows/{id}` | Delete workflow |
| `POST` | `/api/v1/workflows/{id}/run` | Start execution |
| `GET` | `/api/v1/executions` | List executions (`?workflow_id=<id>&limit=<n>&offset=<n>`) |
| `GET` | `/api/v1/executions/{id}` | Get execution with steps |
| `POST` | `/api/v1/executions/{id}/cancel` | Cancel execution |
| `POST` | `/api/v1/executions/{id}/suspend` | Suspend execution |
| `POST` | `/api/v1/executions/{id}/resume` | Resume execution |
| `POST` | `/api/v1/executions/{id}/rerun` | Re-run a completed or failed execution |
| `GET` | `/api/v1/executions/{id}/events` | Stream execution events (SSE) |
| `GET` | `/api/v1/executions/{id}/timeline` | Get execution timeline |
| `GET` | `/api/v1/executions/{id}/cost-breakdown` | Get per-step cost breakdown |
| `POST` | `/api/v1/workflows/{id}/optimize` | Optimize workflow definition |
| `POST` | `/api/v1/executions/{id}/replay` | Replay execution from checkpoint |
| `GET` | `/api/v1/executions/{id}/stream` | Stream LLM output tokens (SSE) |
| `GET` | `/api/v1/schedules` | List schedules |
| `GET` | `/api/v1/schedules/{id}` | Get schedule |
| `POST` | `/api/v1/studio/sessions` | Create a Workflow Studio session |
| `POST` | `/api/v1/studio/preview-yaml` | Preview YAML from Studio graph |
| `GET` | `/api/v1/studio/palette` | Get available step types for Studio |
| `GET` | `/api/v1/alerts` | List active alerts |
| `GET` | `/api/v1/alerts/rules` | List alerting rules |
| `GET` | `/api/v1/health` | Health check |
| `GET` | `/api/v1/stats` | Worker pool stats |
| `GET` | `/metrics` | Prometheus metrics |
| `GET` | `/api/docs` | OpenAPI specification |
| `GET` | `/dashboard` | Embedded web dashboard |

## Authentication

When `FOUNDRY_API_KEY` is set, all requests must include the header:

```
Authorization: Bearer <your-api-key>
```

## Error Responses

All error responses return JSON:

```json
{
  "error": "description of the error",
  "code": "Bad Request",
  "request_id": "optional-request-id"
}
```

| Status Code | Meaning | Example Cause |
|-------------|---------|---------------|
| `400` | Bad Request | Invalid JSON body, malformed UUID, invalid YAML |
| `401` | Unauthorized | Missing or invalid Bearer token |
| `404` | Not Found | Workflow or execution ID does not exist |
| `413` | Payload Too Large | Request body exceeds the 1 MB limit |
| `415` | Unsupported Media Type | Content-Type is not `application/json` |
| `500` | Internal Server Error | Database or internal failure |
| `503` | Service Unavailable | Health check failed or request throttled |

## Request Limits

| Constraint | Value | Details |
|------------|-------|---------|
| **Request body size** | 1 MB | Returns HTTP `413` if exceeded |
| **Request timeout** | 30 seconds | Server-side context deadline |
| **Mutation concurrency** | 100 | `POST`/`DELETE` throttle; excess gets `503` |
| **Read concurrency** | 200 | `GET` throttle; excess gets `503` |

## Example: Create & Run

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

## Go SDK

The Go SDK covers all REST endpoints:

| REST Endpoint | SDK Method |
|---------------|-----------|
| `POST /api/v1/workflows` | `DeployWorkflow()` |
| `GET /api/v1/workflows` | `ListWorkflows()` |
| `GET /api/v1/workflows/{id}` | `GetWorkflow()` |
| `DELETE /api/v1/workflows/{id}` | `DeleteWorkflow()` |
| `POST /api/v1/workflows/{id}/run` | `StartExecution()` |
| `GET /api/v1/executions` | `ListExecutions()` |
| `GET /api/v1/executions/{id}` | `GetExecution()` |
| `POST /api/v1/executions/{id}/cancel` | `CancelExecution()` |
| `POST /api/v1/executions/{id}/suspend` | `SuspendExecution()` |
| `POST /api/v1/executions/{id}/resume` | `ResumeExecution()` |
| `GET /api/v1/executions/{id}/events` | `WaitForCompletion()` (SSE-based) |
| `GET /api/v1/health` | `Health()` |
| `GET /api/v1/stats` | `Stats()` |
| `POST /api/v1/executions/{id}/rerun` | _No SDK method yet_ |
| `GET /api/v1/executions/{id}/timeline` | _No SDK method yet_ |
| `GET /api/v1/executions/{id}/cost-breakdown` | _No SDK method yet_ |
| `GET /api/v1/schedules` | _No SDK method yet_ |
| `GET /api/v1/schedules/{id}` | _No SDK method yet_ |

See [`examples/sdk/main.go`](https://github.com/foundry-ai/foundry/blob/main/examples/sdk/main.go) for a complete example.
