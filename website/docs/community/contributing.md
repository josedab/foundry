---
sidebar_position: 1
---

# Contributing

Thank you for your interest in contributing to Foundry! This guide will help you get started.

## Development Setup

### Prerequisites

- Go 1.25+
- Make
- (Optional) Docker & Docker Compose for running PostgreSQL

### Getting Started

```bash
# Clone the repository
git clone https://github.com/foundry-ai/foundry.git
cd foundry

# Copy environment config
cp .env.example .env

# Install git pre-commit hooks
make install-hooks

# Build
make build

# Run tests
make test

# Run the server (dev mode with SQLite)
make run
```

## Making Changes

1. **Fork** the repository and create a feature branch from `main`.
2. **Write tests** for any new functionality.
3. **Run the full test suite** before submitting:
   ```bash
   make test
   make lint
   ```
4. **Format your code**:
   ```bash
   make fmt
   ```

## Pull Request Process

1. Update documentation if your change affects public APIs or configuration.
2. Ensure all CI checks pass (build, test, lint).
3. Keep PRs focused — one feature or fix per PR.
4. Write a clear PR description explaining *what* and *why*.

## Code Style

- Follow standard Go conventions (`gofmt`, `goimports`).
- Use `log/slog` for structured logging.
- Handle errors explicitly — do not discard with `_ =`.
- Add comments only where the logic is non-obvious.

## Makefile Targets

Run `make help` for a quick reference. Key targets:

| Target | Description |
|--------|-------------|
| `make build` | Build the foundry binary into `bin/` |
| `make test` | Run all tests with race detection |
| `make test-coverage` | Run tests with coverage report |
| `make lint` | Run `golangci-lint` |
| `make fmt` | Format code with `gofmt` and `goimports` |
| `make check` | Run `fmt`, `lint`, and `test` in sequence |
| `make dev` | Run with hot-reload via `air` |
| `make install-hooks` | Install git pre-commit hook |
| `make docker-build` | Build the Docker image |
| `make docker-up` | Start all services via Docker Compose |

## Database Migrations

Database migrations are defined as raw SQL in `internal/store/migrations.go`. They are automatically applied on server startup via `store.Migrate()`.

**How to add a new migration:**

1. Append your DDL statements to the `MigrationsSQL` constant in `internal/store/migrations.go`.
2. Use `IF NOT EXISTS` for all `CREATE TABLE` and `CREATE INDEX` statements — migrations must be idempotent.
3. Design migrations to be additive (add columns/tables, don't drop or rename).
4. All SQL must be compatible with **both PostgreSQL and SQLite**.

## Reporting Issues

- Use GitHub Issues for bug reports and feature requests.
- Include steps to reproduce for bugs.
- Check existing issues before opening a duplicate.

## License

By contributing, you agree that your contributions will be licensed under the [Apache License 2.0](https://github.com/foundry-ai/foundry/blob/main/LICENSE).
