---
sidebar_position: 99
---

# Changelog

All notable changes to this project will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

### Added
- Execution tick loop for end-to-end workflow execution
- DAG cycle detection integrated into YAML parser
- TTL-based eviction for cost tracker to prevent memory leaks
- Default worker pool for unknown step types
- `ListRunningExecutions` store method for the tick loop
- `CODE_OF_CONDUCT.md` and `SECURITY.md` community files
- `gosec` security linter in `.golangci.yml`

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
