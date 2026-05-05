# ADR-0009: Versioning and Canary Deployment Strategy

## Status

Accepted

## Context

Production workflow systems need safe deployment of workflow changes. A bug in a new workflow version can cause data loss or incorrect results. The system must support gradual rollout, quick rollback, and version comparison without downtime.

Options considered:

1. **Overwrite-in-place** — update the workflow definition directly, rollback via Git history
2. **Immutable versions with blue-green** — deploy new version alongside old, switch traffic atomically
3. **Immutable versions with canary routing** — gradual traffic shifting with automatic promotion or rollback

## Decision

Use **immutable workflow versions with canary routing** (`internal/versioning/`).

Key design choices:

- **Versions are immutable** — once stored, a version's definition cannot be modified. Changes create a new version.
- **Canary routing** splits traffic between the current stable version and a canary version based on a configurable percentage.
- **Canary policies** define automatic promotion criteria (e.g., error rate < 1%, p99 latency < 500ms) and rollback triggers.
- **Progressive rollout** advances through stages (e.g., 5% → 25% → 50% → 100%) with health checks between stages.
- **Rollback** is instant — it updates the routing table to point back to the previous stable version.
- **Version metrics** track per-version error rates, latency, and cost to inform promotion decisions.

## Consequences

- Zero-downtime deployments for workflow changes.
- Rollback is O(1) — a routing table update, not a redeployment.
- The immutable version history provides a complete audit trail of workflow changes.
- Storage grows linearly with the number of versions; a garbage collection policy for old versions may be needed at scale.
- Canary routing adds a routing lookup per execution start (~0.5ms overhead).
