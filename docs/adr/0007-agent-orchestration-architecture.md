# ADR-0007: Agent Orchestration Architecture

## Status

Accepted

## Context

Foundry supports multi-agent workflows where autonomous agents can communicate, delegate tasks, and coordinate execution. The system needs an orchestration model that balances agent autonomy with workflow-level control, cost budgets, and observability.

Options considered:

1. **Centralized orchestrator** — a single coordinator dispatches all agent actions
2. **Fully decentralized** — agents communicate peer-to-peer with no central control
3. **Hybrid loop-based** — agents run in autonomous loops with centralized guardrails and budget enforcement

## Decision

Use a **hybrid loop-based architecture** (`internal/agentloop/`) where each agent executes in an autonomous loop with centralized guardrails.

Key design choices:

- **Agent loops** run as step executions within the DAG, inheriting the workflow's cost budget and timeout constraints.
- **Agent-to-agent delegation** is modeled as sub-step spawning, preserving the DAG structure for observability and replay.
- **Guardrails** (`internal/guardrails/`) validate agent inputs and outputs at each loop iteration, preventing runaway behavior.
- **Cost tracking** is per-agent, rolling up to the parent execution's budget. An agent loop that exceeds its budget is suspended, not killed.

## Consequences

- Agents are observable through the same timeline and DAG views as regular steps.
- Replay and checkpoint work at the agent-loop level, enabling time-travel debugging of agent decisions.
- The centralized budget enforcement adds slight latency per loop iteration (~1ms) but prevents cost overruns.
- Complex multi-agent topologies (e.g., agent swarms) require explicit DAG modeling rather than ad-hoc peer communication.
