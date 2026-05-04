# ADR-0005: Cost Tracking Design

## Status

Accepted

## Context

AI workflow orchestration incurs real monetary costs from LLM API calls. Unlike traditional workflow engines where compute costs are relatively uniform, Foundry workflows can have wildly different cost profiles — a single GPT-4 call may cost 100x more than a GPT-4o-mini call. Users need visibility into costs and the ability to enforce budgets.

Options considered:

1. **No cost tracking** — Leave cost management to the user
2. **Post-hoc cost reporting** — Track costs for reporting but don't enforce budgets
3. **Real-time cost tracking with budget enforcement** — Track costs per-step and enforce per-workflow budgets at runtime

## Decision

Implement **real-time per-step cost tracking with per-workflow budget enforcement**. Every step handler returns a `costUSD float64` value alongside its output. The cost tracker aggregates these at the execution level and compares against the workflow's `cost_budget` field.

Key design choices:

- **Per-step granularity:** Each step reports its actual API cost, enabling precise per-step cost breakdowns via `GET /executions/{id}/cost-breakdown`
- **Budget actions:** When a budget is exceeded, the workflow's `cost_budget_action` determines behavior: `terminate` (fail the execution), `suspend` (pause for human review), or `warn` (log and continue)
- **Model fallback:** The SDK's `Fallback()` builder method allows specifying a cheaper model that the scheduler can substitute when budget pressure is high
- **Prometheus metrics:** Cost data is exported as `foundry_execution_cost_usd` histogram for aggregate monitoring

## Consequences

**Positive:**
- Users get real-time visibility into per-execution and per-step costs
- Budget enforcement prevents runaway costs from misconfigured workflows or unexpected API pricing
- Model fallback enables graceful degradation under budget pressure
- Cost metrics integrate with existing Prometheus/Grafana infrastructure
- The `cost-breakdown` endpoint enables cost attribution and optimization

**Negative:**
- Cost reporting depends on accurate values from step handlers — custom handlers must implement cost reporting correctly
- Budget checks add a small overhead to each step completion (mutex acquisition + comparison)
- Model fallback may produce lower-quality results without explicit user awareness

**Mitigations:**
- Built-in LLM handlers calculate costs from token usage and model pricing
- Budget check overhead is negligible compared to LLM API call latency
- Fallback models are explicitly declared in the workflow definition, making the trade-off visible
