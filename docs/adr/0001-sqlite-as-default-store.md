# ADR-0001: SQLite as Default Storage Backend

## Status

Accepted

## Context

Foundry needs a persistence layer for workflows, executions, and step state. The target developer experience is a single-binary, zero-dependency install that works out of the box for local development and small-scale production deployments.

Options considered:

1. **SQLite only** — embedded, zero-config, single-file database
2. **PostgreSQL only** — full-featured RDBMS, requires external setup
3. **SQLite default + PostgreSQL for production** — best of both worlds

## Decision

Use **SQLite as the default storage backend** (`FOUNDRY_DEV_MODE=true`), with PostgreSQL as a production option.

The `Store` interface in `internal/store/` abstracts persistence so both backends implement the same contract. Migrations are written in database-agnostic SQL (no `SERIAL`, no `VARCHAR`, `IF NOT EXISTS` everywhere).

## Consequences

**Positive:**
- `go install && foundry` starts immediately with no external dependencies
- Single-file database simplifies backup, inspection, and testing
- PostgreSQL path available for teams that need horizontal scaling or replication

**Negative:**
- Migrations must be compatible with both dialects, limiting use of database-specific features
- SQLite has limited concurrency (single-writer); not suitable for high-throughput production without switching to PostgreSQL
- Two code paths to maintain and test

**Mitigations:**
- Integration tests (`make test-integration`) run against PostgreSQL to catch dialect differences
- Optimistic locking handles SQLite's concurrency limitations gracefully
