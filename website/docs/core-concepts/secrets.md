---
sidebar_position: 4
---

# Secrets Management

Foundry provides two secrets backends to securely inject API keys, credentials, and other sensitive values into workflow step configs.

## Referencing Secrets

Use `{secret.NAME}` in step configs to inject secret values at runtime:

```yaml
steps:
  - id: query_db
    type: io
    handler: database.query
    config:
      connection_string: "postgres://user:{secret.DB_PASSWORD}@host/db"
```

The `{secret.NAME}` syntax works identically regardless of which backend is active — switching backends requires no workflow changes.

## Environment Variable Secrets (Default)

Set secrets as environment variables with the `FOUNDRY_SECRET_` prefix:

```bash
export FOUNDRY_SECRET_OPENAI_KEY=sk-abc123
export FOUNDRY_SECRET_DB_PASSWORD=my-db-pass
```

Reference them in step configs with `{secret.NAME}` (the lookup is case-insensitive, uppercased for the env var):

```yaml
config:
  api_key: "{secret.OPENAI_KEY}"
```

## HashiCorp Vault

When `VAULT_ADDR` and `VAULT_TOKEN` are set, Foundry automatically uses Vault as the secrets backend instead of environment variables.

| Variable | Default | Description |
|----------|---------|-------------|
| `VAULT_ADDR` | _(unset)_ | Vault server address (e.g., `https://vault.example.com:8200`) |
| `VAULT_TOKEN` | _(unset)_ | Vault authentication token |
| `VAULT_SECRET_PATH` | `secret/data/foundry` | Vault KV v2 secret path |

### Example Vault Setup

```bash
# Store secrets in Vault
vault kv put secret/foundry OPENAI_KEY=sk-abc123 DB_PASSWORD=my-db-pass

# Configure Foundry
export VAULT_ADDR=https://vault.example.com:8200
export VAULT_TOKEN=hvs.your-token
export VAULT_SECRET_PATH=secret/data/foundry
```

## Security Notes

- Secret values are never logged or included in API responses.
- Unresolvable `{secret.*}` references return an error — workflows fail fast rather than running with missing credentials.
- In multi-tenant deployments, secrets are scoped per namespace when namespace isolation is enabled.
