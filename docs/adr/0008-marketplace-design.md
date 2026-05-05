# ADR-0008: Marketplace Design

## Status

Accepted

## Context

Foundry users need a way to discover, share, and reuse workflow templates. The marketplace must support community contributions while maintaining quality and security standards. The design must work for both the open-source self-hosted deployment and Foundry Cloud.

Options considered:

1. **Git-based registry** — templates stored in a central Git repository, discovered via search
2. **Package manager model** — npm/pip-style CLI publishing with a central index
3. **Embedded marketplace** — built into the Foundry API with search, reviews, and install endpoints

## Decision

Use an **embedded marketplace** (`internal/marketplace/`) with a REST API for publishing, searching, installing, and reviewing templates.

Key design choices:

- **Templates** are self-contained workflow definitions with a `foundry.yaml` manifest describing metadata, categories, tags, and required capabilities.
- **Categories** are predefined (e.g., data-pipeline, llm-agent, automation) to aid discoverability.
- **Reviews and ratings** are stored per-template to surface community quality signals.
- **Install** copies the template into the user's workflow namespace, allowing local customization without upstream coupling.
- **Fork** creates a linked copy that can track upstream changes.
- **Built-in templates** ship with Foundry and are always available without network access.

## Consequences

- Self-hosted users get a fully functional marketplace without external dependencies.
- The embedded approach means marketplace data is stored in the same database as workflows, simplifying backup and migration.
- Template versioning uses the same `internal/versioning/` system as workflows, providing canary and rollback for installed templates.
- Community moderation must be handled externally (e.g., via GitHub issues) since there is no built-in moderation workflow.
