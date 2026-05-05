---
sidebar_position: 6
---

# Migration Guide

Foundry includes built-in migration tools that convert workflows from Temporal and Airflow to Foundry's YAML format. This guide walks through the migration process step by step.

## Overview

Foundry's migration tooling lives in `internal/migrate/` and is exposed through the CLI:

```bash
# Convert a workflow from another system
foundry migrate convert --from <source> --input <file> --output <output.yaml>

# Validate the converted workflow
foundry migrate validate --input <output.yaml>
```

Supported source formats:

| Source | Input Type | Description |
|--------|-----------|-------------|
| `temporal` | Go workflow file | Converts Temporal workflow definitions |
| `airflow` | Python DAG file | Converts Airflow DAG definitions |

## Migrating from Temporal

### Concept Mapping

| Temporal Concept | Foundry Equivalent |
|---|---|
| Workflow | Workflow (YAML definition) |
| Activity | Step (typed: inference, io, cpu, human_approval) |
| Task Queue | Worker Pool (latency-class aware) |
| Signal | Event (pub/sub lifecycle events) |
| Query | `GET /api/v1/executions/{id}` |
| Timer | Step `timeout` field |
| Child Workflow | `workflow` step type (sub-workflow invocation) |
| Saga / Compensation | Choreography with saga pattern (`internal/choreography/`) |

### Example: Temporal Go Workflow → Foundry YAML

**Before (Temporal):**

```go
@workflow.defn
type SupportWorkflow struct{}

func (w *SupportWorkflow) Run(ctx workflow.Context, ticket Ticket) (string, error) {
    // Activity 1: Classify
    var category string
    err := workflow.ExecuteActivity(ctx, ClassifyTicket, ticket).Get(ctx, &category)
    if err != nil {
        return "", err
    }

    // Activity 2: Search KB
    var results []string
    err = workflow.ExecuteActivity(ctx, SearchKnowledgeBase, category).Get(ctx, &results)
    if err != nil {
        return "", err
    }

    // Activity 3: Generate response
    var response string
    err = workflow.ExecuteActivity(ctx, GenerateResponse, ticket, results).Get(ctx, &response)
    if err != nil {
        return "", err
    }

    return response, nil
}
```

**After (Foundry YAML):**

```yaml
name: customer-support
version: "1.0"
cost_budget: 2.00

steps:
  - id: classify
    name: Classify Ticket
    type: inference
    handler: openai.chat
    config:
      model: gpt-4o-mini
      system_prompt: "Classify this ticket: {input.text}"
    timeout: 30s

  - id: search_kb
    name: Search Knowledge Base
    type: io
    handler: knowledge_base.search
    dependencies: [classify]
    config:
      query: "{classify.output.category}"
    timeout: 15s

  - id: generate_response
    name: Generate Response
    type: inference
    handler: openai.chat
    dependencies: [classify, search_kb]
    config:
      model: gpt-4o
      system_prompt: |
        Ticket: {input.text}
        Category: {classify.output.category}
        Context: {search_kb.output.results}
        Generate a helpful response.
    timeout: 60s
```

**What changed:**
- Activities become typed steps (`inference`, `io`, `cpu`)
- Sequential activity calls become DAG dependencies
- No boilerplate error handling — Foundry manages retries declaratively
- Cost budget added — Temporal has no equivalent

### Migration Steps

1. **Identify activities**: Each Temporal activity becomes a Foundry step
2. **Map activity types**: Classify each activity as `inference`, `io`, `cpu`, or `human_approval`
3. **Extract dependencies**: Sequential `Get()` calls become `dependencies` in the YAML
4. **Add cost models**: Estimate costs for LLM-calling activities
5. **Set timeouts**: Convert `start_to_close_timeout` to step `timeout`
6. **Configure retry**: Map `RetryPolicy` to Foundry's `retry_policy`

### Using the CLI

```bash
# Convert a Temporal workflow file
foundry migrate convert --from temporal \
  --input workflows/support.go \
  --output foundry-workflows/support.yaml

# Validate the output
foundry migrate validate --input foundry-workflows/support.yaml
```

## Migrating from Airflow

### Concept Mapping

| Airflow Concept | Foundry Equivalent |
|---|---|
| DAG | Workflow |
| Task / Operator | Step |
| `>>` (bitshift) dependencies | `dependencies` list |
| XCom | Step output references `{step_id.output.field}` |
| Variable | Template variables `{input.field}` |
| Connection | Secrets `{secret.NAME}` |
| Schedule interval | Cron scheduling (`internal/schedule/`) |
| Sensor | `io` step with retry policy |

### Example: Airflow DAG → Foundry YAML

**Before (Airflow):**

```python
from airflow import DAG
from airflow.operators.python import PythonOperator
from datetime import datetime

with DAG("etl_pipeline", start_date=datetime(2024, 1, 1), schedule="@daily") as dag:
    extract = PythonOperator(task_id="extract", python_callable=extract_data)
    transform = PythonOperator(task_id="transform", python_callable=transform_data)
    load = PythonOperator(task_id="load", python_callable=load_data)
    notify = PythonOperator(task_id="notify", python_callable=send_notification)

    extract >> transform >> load >> notify
```

**After (Foundry YAML):**

```yaml
name: etl-pipeline
version: "1.0"
description: Daily ETL pipeline

steps:
  - id: extract
    name: Extract Data
    type: io
    handler: database.query
    config:
      source: "production-db"
    timeout: 5m
    retry_policy:
      max_attempts: 3
      initial_interval: 10s

  - id: transform
    name: Transform Data
    type: cpu
    handler: data.transform
    dependencies: [extract]
    config:
      operations: [clean, normalize, aggregate]
    timeout: 10m

  - id: load
    name: Load Data
    type: io
    handler: database.insert
    dependencies: [transform]
    config:
      target: "analytics-db"
    timeout: 5m

  - id: notify
    name: Send Notification
    type: io
    handler: email.send
    dependencies: [load]
    config:
      template: "etl-complete"
    timeout: 30s
```

### Using the CLI

```bash
# Convert an Airflow DAG file
foundry migrate convert --from airflow \
  --input dags/etl_pipeline.py \
  --output foundry-workflows/etl-pipeline.yaml

# Validate
foundry migrate validate --input foundry-workflows/etl-pipeline.yaml
```

## Migrating from Custom Solutions

If you're running workflows on a custom queue (Redis, Celery, custom scripts), follow this general approach:

1. **Map your steps**: Identify each task/job and classify it as `inference`, `io`, `cpu`, or `human_approval`
2. **Define the DAG**: Draw out the dependency graph — which tasks depend on which
3. **Write the YAML**: Translate to Foundry's workflow format
4. **Add cost budgets**: If any steps call LLMs, add `cost_budget` and `cost_model`
5. **Test locally**: Run against Foundry with SQLite before deploying to production

## Post-Migration Checklist

After converting your workflows:

- [ ] Run `foundry migrate validate` on all converted YAML files
- [ ] Deploy to a dev Foundry instance and test with sample inputs
- [ ] Verify cost budgets are appropriate for your workload
- [ ] Set up [observability](/docs/guides/observability) (Prometheus + Grafana)
- [ ] Configure [secrets](/docs/core-concepts/secrets) for API keys and credentials
- [ ] Run side-by-side with the old system during a transition period
- [ ] Monitor cost and latency in the [dashboard](/docs/guides/observability#grafana-dashboard)

## See Also

- [Why Foundry](/docs/why-foundry) — Detailed comparison with Temporal, Airflow, and alternatives
- [Getting Started](/docs/getting-started) — Quick start guide
- [Workflow Schema](/docs/core-concepts/workflow-schema) — Complete YAML reference
