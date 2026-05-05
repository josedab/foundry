# Protocol Integrations: A2A and MCP

Foundry supports two agent communication protocols that enable workflows to interact with external AI agents and tool providers.

## Agent-to-Agent (A2A) Protocol

[A2A](https://github.com/google/A2A) is Google's open protocol for inter-agent communication using JSON-RPC 2.0.

### What It Enables

- **Agent discovery** via `/.well-known/agent.json` agent cards
- **Task lifecycle management** — send, get, and cancel tasks across agents
- **Streaming subscriptions** for real-time task updates
- **Push notifications** for asynchronous task completion

### Configuration

Enable A2A in your Foundry server by setting the environment variable:

```bash
export FOUNDRY_A2A_ENABLED=true
```

Once enabled, Foundry exposes an agent card at `/.well-known/agent.json` describing its capabilities and supported task types.

### Connecting to External Agents

Use A2A in a workflow step to delegate tasks to external agents:

```yaml
steps:
  - id: external_analysis
    name: Delegate to External Agent
    type: io
    handler: a2a.send_task
    config:
      agent_url: "https://external-agent.example.com"
      task_type: "code-analysis"
      message: "Analyze this code for security issues"
    timeout: 120s
```

### JSON-RPC Methods

| Method | Direction | Description |
|--------|-----------|-------------|
| `tasks/send` | Client → Agent | Send a new task |
| `tasks/get` | Client → Agent | Get task status and result |
| `tasks/cancel` | Client → Agent | Cancel a running task |
| `tasks/sendSubscribe` | Client → Agent | Send task with streaming updates |
| `tasks/pushNotification/set` | Agent → Client | Register push notification endpoint |
| `tasks/pushNotification/get` | Agent → Client | Get notification configuration |
| `tasks/resubscribe` | Client → Agent | Resubscribe to task updates |

---

## Model Context Protocol (MCP)

[MCP](https://modelcontextprotocol.io/) is Anthropic's protocol for connecting AI models to external tools and data sources via JSON-RPC 2.0.

### What It Enables

- **Tool discovery** — list and call tools exposed by MCP servers
- **Resource access** — read structured data from external sources
- **Prompt templates** — use predefined prompts from MCP servers

### Configuration

Connect Foundry to an MCP server:

```bash
export FOUNDRY_MCP_SERVER_URL=http://localhost:3001
```

### Using MCP Tools in Workflows

Reference MCP tools as step handlers:

```yaml
steps:
  - id: search_docs
    name: Search Documentation
    type: io
    handler: mcp.tool_call
    config:
      tool: "search_documentation"
      arguments:
        query: "{{user_query}}"
    timeout: 30s
```

### Discovering Available Tools

List tools from a connected MCP server:

```bash
curl http://localhost:8080/api/v1/mcp/tools
```

### JSON-RPC Methods

| Method | Description |
|--------|-------------|
| `initialize` | Initialize connection with capability negotiation |
| `tools/list` | List available tools |
| `tools/call` | Invoke a tool with arguments |
| `resources/list` | List available resources |
| `resources/read` | Read a resource |
| `prompts/list` | List available prompt templates |
| `prompts/get` | Get a specific prompt template |
| `ping` | Health check |

---

## Architecture

Both protocols are implemented in the `internal/protocols/` package:

```
internal/protocols/
├── a2a/          # A2A client and server
│   ├── a2a.go
│   └── a2a_test.go
└── mcp/          # MCP client
    ├── mcp.go
    └── mcp_test.go
```

Protocol handlers are initialized during server startup in `cmd/foundry/main.go` and registered with the execution engine, allowing workflow steps to use them as handlers.

## See Also

- [Workflow Schema Reference](../core-concepts/workflow-schema.md) — YAML field documentation
- [Custom Step Handlers](custom-step-handlers.md) — building your own handlers
- [Deployment Guide](deployment.md) — server configuration
