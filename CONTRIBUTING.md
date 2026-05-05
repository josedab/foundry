# Contributing to Foundry

Thank you for your interest in contributing to Foundry! This guide will help you get started.

## Development Setup

### Prerequisites

- Go 1.25.0
- Make
- (Optional) Docker & Docker Compose for running PostgreSQL

### Getting Started

```bash
# Clone the repository
git clone https://github.com/foundry-ai/foundry.git
cd foundry

# One-command setup (copies .env, installs hooks, builds)
make setup

# Run the server (dev mode with SQLite)
make run
```

Or step-by-step:

```bash
# Copy environment config and load it into your shell
cp .env.example .env
source .env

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

### CI Jobs

The following CI jobs run on every pull request:

| Job | Status | Description |
|-----|--------|-------------|
| **build** | Required | Compiles the Go binary to verify no build errors |
| **test** | Required | Runs the full test suite with `-race` detection |
| **lint** | Required | Runs `golangci-lint` to enforce code quality |
| vulncheck | Advisory | Scans dependencies for known vulnerabilities |
| security | Advisory | Static analysis for security issues |

**Required** jobs must pass before a PR can be merged. **Advisory** jobs provide useful feedback but do not block merging.

## Code Style

- Follow standard Go conventions (`gofmt`, `goimports`).
- Use `log/slog` for structured logging.
- Handle errors explicitly — do not discard with `_ =`.
- Add comments only where the logic is non-obvious.

## Makefile Targets

Run `make help` for a quick reference. The full list:

| Target | Description |
|--------|-------------|
| `make build` | Build the foundry binary into `bin/` |
| `make setup` | One-command project bootstrap (env + hooks + build) |
| `make test` | Run all tests with race detection (`-race` flag enabled) |
| `make test-verbose` | Run all tests with verbose output (includes race detection) |
| `make test-one` | Run a single test (`make test-one RUN=TestName PKG=./path`) |
| `make test-pkg` | Run all tests in a single package (`make test-pkg PKG=./internal/api`) |
| `make test-coverage` | Run tests with coverage report (HTML output) |
| `make coverage-summary` | Run tests with coverage and print summary to terminal |
| `make test-integration` | Run integration tests against PostgreSQL (starts via Docker) |
| `make test-watch` | Watch `.go` files and re-run tests on change (requires `watchexec`) |
| `make bench` | Run all benchmarks with memory stats |
| `make lint` | Run `golangci-lint` |
| `make lint-fix` | Auto-fix lint issues where possible |
| `make fmt` | Format code with `gofmt` and `goimports` (auto-installs `goimports` if missing) |
| `make check` | Run `fmt`, `lint`, and `test` in sequence |
| `make run` | Build and run the Foundry server (auto-loads `.env` if present) |
| `make dev` | Run with hot-reload via `air` (auto-loads `.env` if present) |
| `make docker-dev` | Start PostgreSQL via Docker and run Foundry with hot-reload (no local Go needed) |
| `make clean` | Remove build artifacts, coverage files, and dev database |
| `make seed` | Seed example workflows into a running server |
| `make doctor` | Check development environment prerequisites |
| `make install-hooks` | Install git pre-commit hook (runs fmt + lint) |
| `make verify-deps` | Verify and tidy Go module dependencies |
| `make release` | Create a release with `goreleaser` |
| `make api-check` | Check public SDK API for backwards-incompatible changes |
| `make docker-build` | Build the Docker image |
| `make docker-up` | Start all services via Docker Compose |
| `make docker-down` | Stop all services and remove volumes |
| `make docker-logs` | Tail Docker Compose logs |
| `make docker-restart` | Restart all Docker Compose services |
| `make help` | Show all available targets with descriptions |

> **Tip:** Run `make clean` to remove generated files (`foundry`, `sdk`, `coverage.out`, `coverage.html`, `coverage_analysis.out`) from the repo root. These are `.gitignore`-d but can clutter your workspace.

## Database Migrations

Database migrations are defined as raw SQL in `internal/store/migrations.go` (the `MigrationsSQL` constant). They are automatically applied on server startup via `store.Migrate()`.

**How to add a new migration:**

1. Append your DDL statements to the `MigrationsSQL` constant in `internal/store/migrations.go`.
2. Use `IF NOT EXISTS` for all `CREATE TABLE` and `CREATE INDEX` statements — migrations are re-applied on every startup and must be idempotent.
3. Rollback is **not** supported; design migrations to be additive (add columns/tables, don't drop or rename).
4. All SQL must be compatible with **both PostgreSQL and SQLite**. Avoid database-specific syntax (e.g., use `TEXT` instead of `VARCHAR`, avoid `SERIAL` — use the store's ID generation instead).

## Release Process

Foundry uses [GoReleaser](https://goreleaser.com) to build and publish releases.

### Versioning

The project follows [Semantic Versioning](https://semver.org/) (`MAJOR.MINOR.PATCH`). The current version is set in the `Makefile` via the `VERSION` variable and injected at build time via `-ldflags`.

### Creating a Release

1. Ensure all tests and lints pass:
   ```bash
   make check
   ```
2. Tag the release commit:
   ```bash
   git tag -a v0.2.0 -m "Release v0.2.0"
   git push origin v0.2.0
   ```
3. Run GoReleaser (requires the `goreleaser` CLI):
   ```bash
   make release
   ```
   This builds cross-platform binaries, generates checksums, and creates a GitHub release with the tag's changelog.

> **CI note:** In CI, GoReleaser is triggered automatically by pushing a semver tag (`v*`).

## Troubleshooting

### CGO not enabled — SQLite build fails

Foundry uses SQLite via `mattn/go-sqlite3`, which requires CGO. If you see errors like `cgo: C compiler not found` or `undefined: sqlite3`:

```bash
# Check CGO status
go env CGO_ENABLED

# Enable CGO (add to your shell profile for persistence)
export CGO_ENABLED=1
```

On macOS, install Xcode Command Line Tools (`xcode-select --install`). On Linux, install `gcc` (`apt-get install build-essential` or equivalent).

> **Note on CGO in different build environments:** Local development requires `CGO_ENABLED=1` because the project uses `mattn/go-sqlite3` (a CGO-based SQLite driver). However, release builds (`.goreleaser.yml`) and Docker builds (`Dockerfile`) set `CGO_ENABLED=0` and use `modernc.org/sqlite`, a pure-Go SQLite implementation that produces fully static binaries without a C compiler. This means `make build` locally needs CGO, but `make release` and `docker build` do not.

### Port 8080 already in use

If `make run` or `make dev` fails with `bind: address already in use`:

```bash
# Find the process using port 8080
lsof -i :8080

# Kill it, or use a different port
FOUNDRY_PORT=9090 make run
```

### `goimports` not found

`make fmt` auto-installs `goimports` if missing. If it still fails, install manually:

```bash
go install golang.org/x/tools/cmd/goimports@latest
```

Ensure `$(go env GOPATH)/bin` is in your `PATH`.

### Docker not running — integration tests fail

`make test-integration` and `make docker-dev` require a running Docker daemon:

```bash
# Check Docker status
docker info

# On macOS, open Docker Desktop; on Linux:
sudo systemctl start docker
```

### Build artifacts cluttering the repo root

Generated files like `foundry`, `sdk`, `coverage.out` are `.gitignore`-d but can clutter `ls` output:

```bash
make clean
```

## Reporting Issues

- Use GitHub Issues for bug reports and feature requests.
- Include steps to reproduce for bugs.
- Check existing issues before opening a duplicate.

## License

By contributing, you agree that your contributions will be licensed under the [Apache License 2.0](LICENSE).
