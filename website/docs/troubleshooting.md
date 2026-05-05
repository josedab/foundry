---
sidebar_position: 98
---

# Troubleshooting

Common issues and solutions when working with Foundry.

## Installation & Build

### CGO not enabled — SQLite build fails

Foundry uses SQLite via `mattn/go-sqlite3`, which requires CGO for local development builds.

**Symptoms:**
```
cgo: C compiler not found
undefined: sqlite3
```

**Fix:**
```bash
# Check CGO status
go env CGO_ENABLED

# Enable CGO
export CGO_ENABLED=1
```

On macOS, install Xcode Command Line Tools:
```bash
xcode-select --install
```

On Linux, install GCC:
```bash
sudo apt-get install build-essential  # Debian/Ubuntu
sudo yum install gcc                   # RHEL/CentOS
```

:::info Release builds don't need CGO
Release builds (`.goreleaser.yml`) and Docker builds use `modernc.org/sqlite`, a pure-Go SQLite implementation. Only local development with `make build` requires CGO.
:::

### `goimports` not found

`make fmt` auto-installs `goimports` if missing. If it still fails:

```bash
go install golang.org/x/tools/cmd/goimports@latest
```

Ensure `$(go env GOPATH)/bin` is in your `PATH`:
```bash
export PATH="$PATH:$(go env GOPATH)/bin"
```

### Go version mismatch

Foundry requires Go 1.25+. Check your version:

```bash
go version
```

If you need to upgrade, visit [go.dev/dl](https://go.dev/dl/) or use your package manager.

## Server Startup

### Port 8080 already in use

**Symptoms:**
```
listen tcp :8080: bind: address already in use
```

**Fix:**
```bash
# Find what's using port 8080
lsof -i :8080

# Option 1: Kill the process
kill <PID>

# Option 2: Use a different port
FOUNDRY_HTTP_PORT=9090 make run
```

### Database connection failed (PostgreSQL)

**Symptoms:**
```
failed to connect to database: dial tcp: connection refused
```

**Fix:**

1. Verify PostgreSQL is running:
   ```bash
   docker compose ps   # if using Docker
   pg_isready -U foundry -h localhost -p 5432
   ```

2. Check your connection string:
   ```bash
   echo $FOUNDRY_DATABASE_URL
   # Expected: postgres://foundry:foundry@localhost:5432/foundry?sslmode=disable
   ```

3. Start PostgreSQL if needed:
   ```bash
   docker compose up -d postgres
   ```

### Server starts but no LLM handlers registered

If inference steps always return the default handler response, you likely don't have any LLM API keys configured.

**Fix:** Set at least one provider's API key:
```bash
export OPENAI_API_KEY="sk-..."
# or
export ANTHROPIC_API_KEY="sk-ant-..."
```

See [LLM Providers](/docs/core-concepts/llm-providers) for full configuration.

## Workflow Execution

### Workflow creation fails with "invalid YAML"

**Common causes:**
- YAML indentation errors (use spaces, not tabs)
- Missing required fields (`name`, `version`, `steps`)
- Invalid step type (must be `inference`, `io`, `cpu`, `human_approval`, `agent_loop`, `workflow`, `eval`, `memory`, or `ensemble`)
- Circular dependencies in the DAG

**Debug:**
```bash
# Validate YAML syntax
python3 -c "import yaml; yaml.safe_load(open('workflow.yaml'))"

# Check the API error message
curl -s -X POST http://localhost:8080/api/v1/workflows \
  -H "Content-Type: application/json" \
  -d "$(jq -n --arg def "$(cat workflow.yaml)" '{definition: $def}')" | jq .
```

### Execution stuck in "running" state

**Possible causes:**
1. A `human_approval` step is waiting for approval
2. A step handler is hanging (check timeouts)
3. Worker pool is saturated

**Debug:**
```bash
# Check execution details and step states
curl -s http://localhost:8080/api/v1/executions/<EXEC_ID> | jq '.steps[] | {id, status}'

# Check worker pool stats
curl -s http://localhost:8080/api/v1/stats | jq .
```

### Execution suspended (cost budget exceeded)

The execution hit the `cost_budget` limit. You have two options:

```bash
# Option 1: Resume (the budget resets for remaining steps)
curl -X POST http://localhost:8080/api/v1/executions/<EXEC_ID>/resume

# Option 2: Cancel
curl -X POST http://localhost:8080/api/v1/executions/<EXEC_ID>/cancel
```

To prevent this, increase the `cost_budget` in your workflow definition or use cheaper models.

### Template variable not resolved

If you see `{input.field}` or `{step_id.output.field}` in step output instead of actual values:

1. **Check the input payload**: Verify you're passing the expected fields when starting the execution
2. **Check dependency order**: The referenced step must be in the `dependencies` list
3. **Check field names**: Output field names are case-sensitive

```bash
# Verify your input
curl -X POST http://localhost:8080/api/v1/workflows/<ID>/run \
  -H "Content-Type: application/json" \
  -d '{"input": {"text": "my input text"}}'  # must match {input.text}
```

## Docker

### Docker not running — integration tests fail

`make test-integration` and `make docker-dev` require a running Docker daemon.

```bash
# Check Docker status
docker info

# macOS: Open Docker Desktop
# Linux:
sudo systemctl start docker
```

### Docker build fails with memory errors

Large Go builds in Docker can exhaust memory. Increase Docker's memory limit in Docker Desktop settings (recommended: 4GB+).

## Authentication

### 401 Unauthorized on all requests

If `FOUNDRY_API_KEY` is set on the server, all requests must include the Bearer token:

```bash
curl -H "Authorization: Bearer your-api-key" \
  http://localhost:8080/api/v1/workflows
```

If you're in development and don't need auth, unset the variable:
```bash
unset FOUNDRY_API_KEY
```

## Performance

### Step dispatch seems slow

Check worker pool sizes. The defaults are conservative:

```bash
# Increase worker pools for higher throughput
export FOUNDRY_INFERENCE_WORKERS=8
export FOUNDRY_IO_WORKERS=16
export FOUNDRY_CPU_WORKERS=4
```

### High memory usage

Possible causes:
- Many concurrent executions with large payloads
- Cost tracker entries not being evicted (check for executions stuck in non-terminal states)

```bash
# Check active executions
curl -s http://localhost:8080/api/v1/executions?limit=100 | jq '[.[] | select(.status == "running")] | length'

# Clean up: cancel stuck executions
curl -X POST http://localhost:8080/api/v1/executions/<EXEC_ID>/cancel
```

## Development

### Build artifacts cluttering the repo

```bash
make clean
```

This removes `bin/`, `foundry`, `sdk`, `coverage.out`, `coverage.html`, `coverage_analysis.out`, and `foundry.db`.

### Check your development environment

```bash
make doctor
```

This verifies Go version, CGO status, golangci-lint, goimports, air, Docker, and Docker Compose.

## Getting Help

- **GitHub Issues**: [github.com/foundry-ai/foundry/issues](https://github.com/foundry-ai/foundry/issues) — Bug reports and feature requests
- **GitHub Discussions**: [github.com/foundry-ai/foundry/discussions](https://github.com/foundry-ai/foundry/discussions) — Questions and community support
- **Contributing**: See [Contributing Guide](/docs/community/contributing) for development setup
