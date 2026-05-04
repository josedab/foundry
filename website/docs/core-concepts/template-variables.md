---
sidebar_position: 3
---

# Template Variables

Foundry step configs support template variables using `{...}` syntax. Variables are resolved at execution time by the template resolver.

## Variable Patterns

| Pattern | Description | Example |
|---------|-------------|---------|
| `{input.<field>}` | References a field from the execution input payload | `{input.text}`, `{input.user.name}` |
| `{<step_id>.output.<field>}` | References an output field from a completed upstream step | `{classify.output.category}` |
| `{secret.<NAME>}` | Resolves a secret value | `{secret.OPENAI_KEY}` |

## Resolution Rules

1. **Type preservation:** If a single variable occupies the entire string value, the resolved value retains its original type (object, array, number, etc.).
2. **String interpolation:** When a variable appears within a larger string, it is interpolated as a string via `fmt.Sprintf("%v", val)`.
3. **Missing references:** Unresolvable `{input.*}` and `{step_id.output.*}` references are kept as-is (no error). Unresolvable `{secret.*}` references return an error.
4. **Nested access:** Nested field access is supported: `{input.user.address.city}`.

## Examples

### Input References

```yaml
steps:
  - id: greet
    type: inference
    handler: openai.chat
    config:
      model: gpt-4o
      system_prompt: "Say hello to {input.name} from {input.company}"
```

When run with `{"name": "Alice", "company": "Acme"}`, the prompt resolves to:
`"Say hello to Alice from Acme"`

### Step Output References

```yaml
steps:
  - id: classify
    type: inference
    handler: openai.chat
    config:
      model: gpt-4o-mini
      system_prompt: "Classify: {input.text}"

  - id: respond
    type: inference
    handler: openai.chat
    dependencies: [classify]
    config:
      model: gpt-4o
      system_prompt: "Category is {classify.output.category}. Generate a response."
```

### YAML Shorthand

In YAML workflow definitions, step output references can use the shorthand `{step_id.field}` (e.g., `{classify.category}`). This is expanded by the YAML parser before execution.

### Secret References

```yaml
steps:
  - id: query_db
    type: io
    handler: database.query
    config:
      connection_string: "postgres://user:{secret.DB_PASSWORD}@host/db"
```

See [Secrets Management](/docs/core-concepts/secrets) for backend configuration.
