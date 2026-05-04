---
sidebar_position: 1
---

# SDKs Overview

Foundry provides official SDKs for Go, Python, and TypeScript/JavaScript. All SDKs cover the core workflow lifecycle: create, deploy, run, monitor, and manage executions.

## Available SDKs

| Language | Package | Install |
|----------|---------|---------|
| **Go** | `github.com/foundry-ai/foundry/pkg/sdk` | `go get github.com/foundry-ai/foundry/pkg/sdk` |
| **Python** | `foundry-sdk` | `pip install foundry-sdk` |
| **TypeScript** | `@foundry-ai/sdk` | `npm install @foundry-ai/sdk` |

## Feature Comparison

| Feature | Go | Python | TypeScript |
|---------|:--:|:------:|:----------:|
| Create/list/delete workflows | ✅ | ✅ | ✅ |
| Run workflows | ✅ | ✅ | ✅ |
| Get/list executions | ✅ | ✅ | ✅ |
| Cancel/suspend/resume | ✅ | ✅ | ✅ |
| Wait for completion | ✅ | ✅ | ✅ |
| Health check | ✅ | ✅ | ✅ |
| Workflow builder | ✅ | ✅ | ✅ |
| API key auth | ✅ | ✅ | ✅ |
| Custom HTTP client | ✅ | — | — |
| Multi-tenant (X-Tenant-ID) | ✅ | — | — |
| Async support | — | ✅ | ✅ (native) |
| CLI | — | ✅ | — |
| Model fallback builder | ✅ | — | — |
| Retry on transient errors | — | ✅ | ✅ |

## Authentication

All SDKs support Bearer token authentication. Set `FOUNDRY_API_KEY` on the server, then pass the key to the client:

```go
// Go
client := sdk.NewClient("http://localhost:8080", sdk.WithAPIKey("your-key"))
```

```python
# Python
client = FoundryClient("http://localhost:8080", api_key="your-key")
```

```typescript
// TypeScript
const client = new FoundryClient("http://localhost:8080", { apiKey: "your-key" });
```

## Next Steps

- [Go SDK](/docs/sdks/go-sdk) — Full reference for the Go SDK
- [Python SDK](/docs/api-reference/python-sdk) — Full reference for the Python SDK
- [TypeScript SDK](/docs/api-reference/typescript-sdk) — Full reference for the TypeScript SDK
- [REST API](/docs/api-reference/rest-api) — Underlying REST API reference
