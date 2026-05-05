---
sidebar_position: 1
---

# Contributing

:::info Source of Truth
This page summarizes the contributing guide. The full, up-to-date version is maintained at [`CONTRIBUTING.md`](https://github.com/foundry-ai/foundry/blob/main/CONTRIBUTING.md) in the repository root.
:::

## Quick Start

```bash
git clone https://github.com/foundry-ai/foundry.git
cd foundry
make setup   # copies .env, installs hooks, builds
make run     # starts server with SQLite
```

### Prerequisites

- Go 1.25.0+
- Make
- (Optional) Docker & Docker Compose for PostgreSQL

## Making Changes

1. Fork the repo and create a feature branch from `main`.
2. Write tests for new functionality.
3. Run `make test && make lint` before submitting.
4. Format code with `make fmt`.

## Pull Request Process

1. Update docs if your change affects public APIs or configuration.
2. Ensure all CI checks pass.
3. Keep PRs focused — one feature or fix per PR.

## Code Style

- Follow standard Go conventions (`gofmt`, `goimports`).
- Use `log/slog` for structured logging.
- Handle errors explicitly.

For the full guide including Makefile targets, database migrations, and release process, see [`CONTRIBUTING.md`](https://github.com/foundry-ai/foundry/blob/main/CONTRIBUTING.md).
