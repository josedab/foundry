# Changelog

All notable changes to this project will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

> **Note:** Versions 0.3.0–0.5.0 below represent development milestones with target dates.
> No tagged releases have been published yet. See [GitHub Releases](https://github.com/foundry-ai/foundry/releases) for official releases.

### Added
- Natural language workflow builder (`internal/nlworkflow/`)
- WASM-based plugin architecture (`internal/plugin/`)
- Kubernetes operator with CRD support (`internal/k8s/`)
- Multi-region execution with data residency routing (`internal/region/`)

## [0.5.0] - 2026-04-15

### Added
- Inbound webhook endpoints with HMAC verification (`internal/webhooks/`)
- GitOps deployment engine for auto-deploying workflow changes (`internal/gitops/`)
- Prompt engineering workspace with linting and preview (`internal/prompt/`)
- Event topics with pub/sub messaging (`internal/events/topics`)
- Optimizer route and cost savings analysis (`internal/optimizer/`)

### Changed
- Event system now supports topic-based publish/subscribe

## [0.4.0] - 2026-03-01

### Added
- Workflow template engine with parameterized templates (`internal/composition/`)
- Step library with reusable built-in step definitions
- Template inheritance via `extends` directive
- Multimodal inference support for image, audio, and video (`internal/multimodal/`)
- Migration tools for Temporal and Airflow workflows (`internal/migrate/`)
- Import bridge for external workflow formats (`internal/importbridge/`)
- Execution DAG visualization endpoint
- Step inspection endpoint for debugging

### Fixed
- Template parameter validation now rejects unknown parameter types

## [0.3.0] - 2026-01-15

### Added
- Cloud control plane with multi-tenant gateway and usage billing (`internal/cloud/`)
- Enterprise identity with SSO (OIDC/SAML), RBAC, and API key rotation (`internal/identity/`)
- Compliance module with PII detection and regulatory audit trails (`internal/compliance/`)
- Adaptive capacity management with auto-scaling (`internal/capacity/`)
- Per-provider rate limiting and circuit breaking (`internal/ratelimit/`)
- Chaos testing framework for fault injection (`internal/chaos/`)
- Idempotency layer for exactly-once execution (`internal/idempotency/`)
- Workflow versioning with canary routing and rollback (`internal/versioning/`)

### Changed
- Worker pool sizes are now auto-tuned based on capacity metrics

## [0.2.0] - 2025-11-01

### Added
- Execution tick loop for end-to-end workflow execution
- DAG cycle detection integrated into YAML parser
- TTL-based eviction for cost tracker to prevent memory leaks
- Default worker pool for unknown step types
- `ListRunningExecutions` store method for the tick loop
- `CODE_OF_CONDUCT.md` and `SECURITY.md` community files
- `gosec` security linter in `.golangci.yml`
- Built-in LLM provider system with OpenAI, Anthropic, Google, and Ollama support (`internal/llm/`)
- Model routing with automatic fallback chains across providers
- Embedded web dashboard for monitoring workflows and executions (`internal/dashboard/`)
- Cron-like workflow scheduling (`internal/schedule/`)
- Input/output guardrails for step validation (`internal/guardrails/`)
- Human-in-the-loop approval flows (`internal/approval/`)
- Execution checkpoint and replay support (`internal/checkpoint/`)
- Event system with pub/sub for workflow lifecycle events (`internal/events/`)
- Audit logging for workflow and execution operations (`internal/audit/`)
- Secrets management for secure credential handling (`internal/secrets/`)
- Multi-tenant namespace isolation (`internal/namespace/`)
- Python SDK with CLI (`sdks/python/`)
- TypeScript/JavaScript SDK (`sdks/typescript/`)
- Real-time LLM token streaming via SSE (`internal/streaming/`)
- Execution replay and time-travel debugging (`internal/replay/`)
- Agent loop orchestration (`internal/agentloop/`)
- Choreography with saga pattern support (`internal/choreography/`)
- Evaluation framework for LLM output quality (`internal/eval/`)
- Federated workflow execution (`internal/federation/`)
- Edge device execution runtime (`internal/edge/`)
- Workflow testing framework with mock handlers (`internal/testing/`)

### Fixed
- Health endpoint now performs actual database ping instead of returning hardcoded status
- HTTP server errors no longer call `os.Exit(1)`, allowing deferred cleanup to run
- Applied consistent `MaxBytesReader` body size check to both workflow creation and execution endpoints

### Changed
- `RunWorkflow` handler now calls `ScheduleExecution` to initialize step executions
- Cost tracker entries are automatically evicted after 1 hour of inactivity

## [0.1.0] - Initial Release

### Added
- YAML-based workflow definition and parsing
- DAG-based step dependency resolution
- Latency-class-aware worker pool scheduling (inference, IO, CPU, human_approval)
- Per-execution cost tracking and budget enforcement
- REST API with authentication, rate limiting, and CORS
- SQLite (dev) and PostgreSQL (production) storage backends
- OpenTelemetry integration for distributed tracing
- Prometheus metrics endpoint
- Graceful shutdown with configurable timeout
- Optimistic locking for concurrent execution updates
- Step retry policies with exponential backoff
