# ADR-0006: Multi-Tenant Isolation

## Status

Accepted

## Context

Foundry supports multi-tenant deployments where different teams, organizations, or customers share a single Foundry instance. Tenants must be isolated to prevent data leakage, cost cross-contamination, and resource interference.

Options considered:

1. **No isolation** — Single-tenant only; deploy separate instances per tenant
2. **Database-level isolation** — Separate database per tenant
3. **Namespace-based isolation** — Logical isolation via namespace prefixing with a shared database
4. **Row-level security** — Shared tables with tenant ID filtering

## Decision

Implement **namespace-based logical isolation** using the `X-Tenant-ID` HTTP header and `internal/namespace/` package. The approach combines:

- **Request-level scoping:** The `WithTenantID()` SDK option sets the `X-Tenant-ID` header. Server middleware extracts this and scopes all queries to the tenant's namespace.
- **Memory isolation:** The RAG pipeline's `NamespaceConfig` supports three isolation modes:
  - `strict` — complete isolation; no cross-tenant data access
  - `shared` — all namespaces visible (for shared knowledge bases)
  - `inherited` — child namespaces can read parent namespace data
- **Secret isolation:** When namespace isolation is enabled, `{secret.*}` references are resolved within the tenant's secret scope.

## Consequences

**Positive:**
- Single shared instance reduces operational overhead compared to per-tenant deployments
- Namespace prefixing works with both SQLite (dev) and PostgreSQL (prod) backends
- The isolation mode is configurable per deployment — strict for SaaS, shared for internal teams
- The SDK makes tenant scoping transparent via `WithTenantID()`
- No schema changes required when adding new tenants

**Negative:**
- Logical isolation is less robust than physical isolation — bugs in namespace filtering could leak data
- Shared database means tenant workloads compete for the same connection pool
- No per-tenant resource quotas (worker pools are shared across tenants)

**Mitigations:**
- Namespace filtering is enforced at the store layer, providing a single enforcement point
- PostgreSQL connection pooling and Foundry's built-in throttling limit resource contention
- Future work can add per-tenant worker pool quotas without changing the isolation model
