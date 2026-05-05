---
sidebar_position: 97
---

# Performance

Foundry is designed for low-latency, high-throughput workflow orchestration. This page documents performance characteristics and how they compare to alternatives.

## Design Goals

| Metric | Target | Rationale |
|--------|--------|-----------|
| **Step dispatch latency** | < 5ms | Real-time AI applications need sub-10ms orchestration overhead |
| **Throughput** | 100K+ workflow starts/sec | Enterprise scale with headroom |
| **Memory per execution** | < 1KB overhead | Support millions of concurrent executions |
| **Recovery time** | O(1) | Checkpoint-based, not event-replay |

## Step Dispatch Latency

Foundry uses a **push-based** dispatch model. The scheduler pushes ready steps directly to worker pools every 100ms tick. This avoids the polling overhead of pull-based systems.

```
Foundry Push-Based Dispatch:

  Scheduler pushes ──(2ms)──→ Worker executes
  Worker completes ──(1ms)──→ Scheduler schedules next

  Per-step overhead: ~3ms
  10-step pipeline: ~30ms orchestration overhead
```

Compare with Temporal's **poll-based** dispatch:

```
Temporal Poll-Based Dispatch:

  Worker polls ────(50ms)───→ Server dispatches task
  Worker executes ─(varies)─→ Worker reports result
  Server records ──(10ms)───→ Server schedules next
  Next worker polls (50ms)──→ ...

  Per-step overhead: ~110ms
  10-step pipeline: ~1.1s orchestration overhead
```

For a 10-step AI pipeline (RAG retrieval, reranking, model call, tool execution, validation), Foundry adds **~30ms** of orchestration overhead versus **~1.1 seconds** for Temporal. This difference matters for real-time applications like chatbots, coding assistants, and interactive analysis.

## Throughput

Foundry's scheduler processes up to **50 step dispatches per tick** at a **100ms tick interval**, yielding a theoretical ceiling of **500 step dispatches per second** per scheduler instance.

For workflow starts, the bottleneck is the store (database writes). With PostgreSQL:

| Operation | Approximate Throughput |
|-----------|----------------------|
| Workflow creation | 10K+/sec |
| Execution start | 10K+/sec |
| Step dispatch | 500/sec per scheduler |
| Step completion | Limited by handler speed |

:::note
These are architectural targets based on the dispatch model design. Actual throughput depends on hardware, database performance, and handler latency. Run `make bench` to measure on your infrastructure.
:::

## State Recovery

Foundry uses **checkpoint-based recovery** with O(1) complexity:

| Approach | Recovery Time | Scaling |
|----------|--------------|---------|
| **Foundry (checkpoints)** | Read last checkpoint | O(1) — constant regardless of history size |
| **Temporal (event-sourced)** | Replay all events | O(n) — linear with event count |

For an agent workflow with 200 events (50 iterations × 4 events each), Temporal must replay all 200 events on recovery. Foundry reads a single checkpoint.

## Worker Pool Sizing

Worker pool sizes directly affect throughput and resource usage:

| Pool | Default | CPU-Bound | IO-Bound | Recommendation |
|------|---------|-----------|----------|----------------|
| `inference` | 2 | Low | High | Size for concurrent LLM API calls |
| `io` | 4 | Low | High | Size for concurrent external calls |
| `cpu` | 2 | High | Low | Size for CPU cores available |
| `human_approval` | 1 | None | None | Usually 1 is sufficient |
| `default` | 2 | Varies | Varies | Fallback for unknown types |

**Tuning guidelines:**

- **Inference pool**: Set to the number of concurrent LLM API calls you expect. Most LLM APIs have their own rate limits (typically 60-500 RPM), so 2-8 workers is usually sufficient.
- **IO pool**: Set higher if you have many external API calls. 4-16 is typical.
- **CPU pool**: Match to available CPU cores. 2-4 for most deployments.

```bash
# Example: high-throughput configuration
export FOUNDRY_INFERENCE_WORKERS=8
export FOUNDRY_IO_WORKERS=16
export FOUNDRY_CPU_WORKERS=4
export FOUNDRY_HUMAN_APPROVAL_WORKERS=2
```

## Memory Efficiency

Foundry's memory usage is primarily driven by:

1. **Active executions**: Each execution holds step state in memory during processing
2. **Cost tracker**: TTL-based eviction after 1 hour of inactivity prevents leaks
3. **Worker pool queues**: Bounded by `maxDispatchPerTick` (50 per tick)

The tick-loop architecture means Foundry doesn't hold persistent connections per execution (unlike long-poll systems), keeping memory usage predictable.

## Database Performance

### SQLite (Development)

SQLite is single-writer, which limits write throughput. It's ideal for:
- Local development and testing
- Single-instance deployments with low concurrency
- Prototyping workflows

### PostgreSQL (Production)

PostgreSQL provides concurrent writes and is recommended for production:

```bash
# Connection pooling is handled by pgx
export FOUNDRY_DATABASE_URL="postgres://foundry:foundry@localhost:5432/foundry?sslmode=disable&pool_max_conns=20"
```

**Optimization tips:**
- Use connection pooling (pgx handles this automatically)
- Place the database close to the Foundry server (same datacenter/region)
- Monitor query performance with `pg_stat_statements`

## Running Benchmarks

Foundry includes built-in benchmarks:

```bash
# Run all benchmarks
make bench

# Example output:
# BenchmarkSchedulerTick-8     10000    105234 ns/op    8192 B/op    42 allocs/op
# BenchmarkDAGSort-8           50000     28456 ns/op    4096 B/op    15 allocs/op
```

The benchmark suite covers:
- Scheduler tick loop performance
- DAG topological sort
- Store read/write operations
- YAML parsing and validation

## See Also

- [Architecture](/docs/core-concepts/architecture) — Scheduler internals and tick loop
- [Deployment](/docs/guides/deployment) — Production configuration
- [Why Foundry](/docs/why-foundry) — Comparison with alternatives
