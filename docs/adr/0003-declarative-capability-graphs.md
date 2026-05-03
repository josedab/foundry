# ADR-0003: Declarative Capability Graphs

## Status

Accepted

## Context

Workflow orchestrators like Temporal use an imperative "code-as-workflow" model where the workflow definition is interleaved with execution logic. This works well for general-purpose orchestration but creates friction for AI/ML pipelines where:

- Steps have distinct latency profiles (LLM inference vs. I/O vs. CPU)
- Cost tracking and budget enforcement are first-class concerns
- Human-in-the-loop gates are common
- The execution DAG is often known ahead of time

Options considered:

1. **Imperative (Temporal-style)** — workflows defined in Go code with SDK replay semantics
2. **Declarative YAML** — workflows defined as static graphs with typed steps
3. **Hybrid** — declarative definitions with a programmatic SDK for building them

## Decision

Adopt a **declarative capability graph** model where workflows are defined as YAML step graphs with typed steps (`inference`, `io`, `cpu`, `human_approval`).

A Go SDK (`pkg/sdk/`) provides a programmatic builder that produces the same YAML representation, giving developers the option of type-safe construction without sacrificing the declarative model.

## Consequences

**Positive:**
- Step type annotations enable **latency-aware scheduling**: inference steps go to GPU-backed pools, I/O steps to network-optimized pools
- The DAG is statically analyzable — cycle detection, dependency validation, and cost estimation happen at deploy time, not at runtime
- Per-workflow `cost_budget` is enforceable because the system knows every step's type and can predict/track costs
- YAML definitions are portable, versionable, and reviewable in pull requests
- The Go SDK's `WorkflowBuilder` provides compile-time safety while emitting the same YAML format

**Negative:**
- Less flexible than imperative workflows for dynamic branching or loops
- Condition steps (`cpu` type with expressions) are limited compared to full programming language constructs
- Two authoring surfaces (YAML + SDK) to document and maintain

**Mitigations:**
- Condition steps with `When()` expressions cover common branching patterns
- The SDK's `ToYAML()` ensures programmatic and declarative workflows are interchangeable
- Future work can add loop/sub-workflow primitives as new step types without breaking the model
