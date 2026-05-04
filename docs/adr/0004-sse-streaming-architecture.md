# ADR-0004: SSE Streaming Architecture

## Status

Accepted

## Context

Foundry needs to provide real-time feedback during workflow execution. Clients need to observe step progress, LLM token generation, cost updates, and execution state transitions as they happen rather than polling repeatedly.

Options considered:

1. **Polling** — Clients poll `GET /executions/{id}` at intervals
2. **WebSocket** — Full-duplex connection for bidirectional communication
3. **Server-Sent Events (SSE)** — Server-push over standard HTTP
4. **gRPC streaming** — Server-streaming RPC for native gRPC clients

## Decision

Adopt **Server-Sent Events (SSE)** as the primary real-time streaming mechanism for the REST API, with **gRPC server-streaming** as a secondary option for gRPC clients.

Two SSE endpoints serve different purposes:

- `/api/v1/executions/{id}/events` — Execution lifecycle events (step.started, step.completed, execution.completed, cost.update)
- `/api/v1/executions/{id}/stream` — Token-level LLM output streaming for inference steps

## Consequences

**Positive:**
- SSE works over standard HTTP/1.1 — no upgrade negotiation, works through all proxies and load balancers
- Automatic reconnection is built into the browser `EventSource` API
- Unidirectional (server→client) matches the use case — clients don't need to send data during streaming
- Event types (`event:` field) allow clients to filter by event category without parsing every message
- The 30-minute connection limit prevents resource leaks from abandoned connections
- gRPC streaming provides a type-safe alternative for backend-to-backend integrations

**Negative:**
- SSE is unidirectional — interactive features (e.g., human approval responses) require separate POST endpoints
- Connection limits (30 minutes) mean very long-running workflows may require reconnection
- No built-in backpressure — if a client can't consume events fast enough, the server buffers them in memory

**Mitigations:**
- Human approval and other interactive operations use dedicated REST endpoints
- The event stream closes automatically on terminal execution states, releasing resources promptly
- Server-side buffering is bounded; slow clients receive a subset of events rather than causing memory exhaustion
