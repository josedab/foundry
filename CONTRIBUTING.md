# Contributing to Foundry

Thank you for your interest in contributing to Foundry! This guide will help you get started.

## Development Setup

### Prerequisites

- Go 1.24+
- Make
- (Optional) Docker & Docker Compose for running PostgreSQL

### Getting Started

```bash
# Clone the repository
git clone https://github.com/foundry-ai/foundry.git
cd foundry

# Copy environment config
cp .env.example .env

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

## Reporting Issues

- Use GitHub Issues for bug reports and feature requests.
- Include steps to reproduce for bugs.
- Check existing issues before opening a duplicate.

## License

By contributing, you agree that your contributions will be licensed under the [Apache License 2.0](LICENSE).
