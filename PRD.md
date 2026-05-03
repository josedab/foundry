# Foundry — Product Requirements Document
## AI-Native Open-Source Workflow Orchestration

**Version:** 1.0.0
**Status:** Draft
**Last Updated:** 2025-07-18
**Author:** Jose Baena (Founder)
**Classification:** Internal — Engineering Reference

---

## Table of Contents

1. [Executive Summary](#1-executive-summary)
2. [Problem Statement](#2-problem-statement)
3. [Target Users & Personas](#3-target-users--personas)
4. [User Stories & Use Cases](#4-user-stories--use-cases)
5. [Competitive Analysis](#5-competitive-analysis)
6. [Solution Architecture](#6-solution-architecture)
7. [Core Features & Requirements](#7-core-features--requirements)
8. [Declarative Workflow Definition Language](#8-declarative-workflow-definition-language)
9. [Data Model](#9-data-model)
10. [API Design](#10-api-design)
11. [SDK Design](#11-sdk-design)
12. [Scheduler Deep Dive](#12-scheduler-deep-dive)
13. [State Management](#13-state-management)
14. [Non-Functional Requirements](#14-non-functional-requirements)
15. [Tech Stack Recommendations](#15-tech-stack-recommendations)
16. [Security Model](#16-security-model)
17. [Deployment Architecture](#17-deployment-architecture)
18. [Testing Strategy](#18-testing-strategy)
19. [Milestones & Phases](#19-milestones--phases)
20. [Success Metrics & KPIs](#20-success-metrics--kpis)
21. [Risks & Mitigations](#21-risks--mitigations)
22. [Open Questions & Glossary](#22-open-questions--glossary)

---
## 1. Executive Summary

### Vision

Foundry is an **AI-native, open-source workflow orchestration engine** built to replace Temporal for the agentic era. Where Temporal treats workflows as imperative code sequences designed for microservice choreography, Foundry introduces **declarative capability graphs** — a fundamentally different programming model that enables latency-aware scheduling, cost-budget enforcement, and first-class agent primitives (model calls, tool invocations, human-in-the-loop gates).

### Why Now

The workflow orchestration market (estimated at over one billion dollars and growing rapidly) is undergoing a structural shift. AI-native companies are discovering that Temporal's imperative code-as-workflow model creates friction when orchestrating agent loops, multi-model pipelines, and human-AI collaboration. Teams are building awkward adapter layers on top of Temporal, Prefect, and Airflow — a clear signal that the underlying abstraction is wrong.

Three macro trends make Foundry's timing ideal:

1. **Agent proliferation**: Enterprise AI deployments are shifting from single-model inference to multi-step agentic workflows that require durable execution, cost tracking, and deterministic replay.
2. **Cost pressure on inference**: GPU compute costs make it imperative to route intelligently across model tiers (GPT-4o to GPT-4o-mini to local models) based on budget constraints — a capability no existing orchestrator provides natively.
3. **Open-source infrastructure momentum**: The success of projects like Hatchet, Inngest, and Restate proves that developers want alternatives to Temporal's vendor lock-in and pricing (25-50 dollars per million actions).

### Core Differentiators

| Differentiator | Foundry | Temporal |
|---|---|---|
| **Programming Model** | Declarative capability graphs | Imperative code-as-workflow |
| **Agent Primitives** | Native model call, tool invoke, HITL gates | None — requires custom activity wrappers |
| **Scheduling** | Latency-aware (inference/IO/CPU classification) | Uniform task queue (FIFO long-poll) |
| **Cost Management** | Per-workflow budgets with automatic model routing | No cost awareness |
| **Deployment** | Single binary (Go), Apache 2.0 | Multi-service cluster, source-available |
| **State Model** | Checkpointed capability graph with artifact offloading | Event-sourced history log |
| **Performance Target** | < 5ms step dispatch, 100K+ workflows/sec | ~50-200ms task dispatch, ~10K workflows/sec |

**Strategic Language Choice:** Foundry is written in Go — the same language as Temporal. This is a strategic advantage: Temporal engineers can contribute to Foundry's codebase, migration tooling is simpler, and the Go infrastructure community is the natural adopter base.

### Business Model

- **Open-source core**: Apache 2.0, single-binary self-host
- **Foundry Cloud**: 50 dollars/month base + usage-based pricing (5 dollars per million step executions)
- **Enterprise**: On-prem deployment, SLA guarantees, dedicated support — 50K-500K dollars/year ARR

### Target Outcome

Within 18 months of launch, Foundry aims to become the default orchestration layer for AI-native applications, capturing 5% of new workflow orchestration deployments (measured by GitHub stars, Docker pulls, and Cloud ARR).

---

## 2. Problem Statement

### 2.1 The Structural Mismatch

Temporal was designed in 2019 for the microservice era. Its fundamental abstraction — **imperative code-as-workflow** — assumes that a workflow is a deterministic sequence of function calls (activities) orchestrated by a long-running process. This model works beautifully for payment processing, order fulfillment, and user onboarding flows.

AI agent workflows violate every assumption in this model:

```
TEMPORAL ASSUMPTIONS vs AI REALITY

1. Steps are deterministic         --> Agent steps are stochastic
2. Step count is known at          --> Agent loops have unknown
   compile time                       iteration counts
3. All steps have similar          --> Model calls: 500ms-30s
   latency profiles                   Tool calls: 5ms-5s
4. State fits in the history DB    --> Model outputs can be MB+
5. Cost is not a scheduling        --> Inference cost varies
   dimension                          100x across models
6. Workflows are isolated          --> Agents share context and
   execution units                    collaborate
```

### 2.2 Concrete Pain Points

#### Pain Point 1: Imperative Model Does Not Compose with Agent Loops

In Temporal, a workflow is a function. An agent loop requires dynamic branching based on model output — the model decides what tool to call next, how many times to iterate, and when to terminate. In Temporal, this means:

```python
# Temporal: Awkward agent loop pattern
@workflow.defn
class AgentWorkflow:
    @workflow.run
    async def run(self, prompt: str) -> str:
        context = [prompt]
        for i in range(MAX_ITERATIONS):  # Must set arbitrary max
            # Each model call is an activity -- adds event history overhead
            response = await workflow.execute_activity(
                call_model,
                ModelInput(messages=context, model="gpt-4o"),
                start_to_close_timeout=timedelta(seconds=60),
            )
            if response.tool_calls:
                for tool_call in response.tool_calls:
                    # Another activity per tool call -- more history bloat
                    tool_result = await workflow.execute_activity(
                        execute_tool,
                        ToolInput(name=tool_call.name, args=tool_call.args),
                        start_to_close_timeout=timedelta(seconds=30),
                    )
                    context.append(tool_result)
            else:
                return response.content
        raise ApplicationError("Agent exceeded max iterations")
```

**Problems with this approach:**

- Each model call and tool invocation creates a new event in the history log, growing linearly with agent iterations
- `MAX_ITERATIONS` is an arbitrary safety valve with no semantic meaning
- No cost tracking — a runaway loop can burn hundreds of dollars in API calls
- No latency budget enforcement — the workflow may violate SLA deadlines
- No ability to switch models mid-loop based on budget or latency constraints

#### Pain Point 2: Task Queue Latency is Too High

Temporal uses a long-poll gRPC mechanism for task dispatch. Workers poll the server, receive a task, execute it, and report the result. The round-trip adds **50-200ms of latency per step** beyond the actual execution time.

For a 10-step AI pipeline (RAG retrieval, reranking, model call, tool execution, validation, etc.), this adds 500ms-2s of orchestration overhead — unacceptable for real-time applications like chatbots, coding assistants, or interactive data analysis.

```
Temporal Task Dispatch Timeline:

  Worker polls -----(50ms)-----> Server dispatches task
  Worker executes --(varies)---> Worker reports result
  Server records ---(10ms)-----> Server schedules next
  Next worker polls (50ms)-----> ...

  Per-step overhead: ~110ms (50ms poll + 50ms poll + 10ms record)
  10-step pipeline: ~1.1s overhead (before execution time)

Foundry Push-Based Dispatch Timeline:

  Scheduler pushes --(2ms)-----> Worker executes
  Worker streams ---(1ms)------> Scheduler schedules next

  Per-step overhead: ~3ms
  10-step pipeline: ~30ms overhead (before execution time)
```

#### Pain Point 3: No Cost Awareness

A single GPT-4o call costs approximately half a cent for a typical prompt. A 20-iteration agent loop costs approximately ten cents. Multiply by 10,000 users and you reach $1,000/day — and no existing orchestrator tracks, attributes, or enforces cost limits at the workflow level.

Teams resort to:

- Custom middleware that intercepts API calls and tallies costs
- Manual budget checks injected into activity code
- After-the-fact billing reconciliation with no real-time enforcement

This is error-prone, non-composable, and invisible to the scheduler.

#### Pain Point 4: Event History Bottleneck

Temporal's event-sourced architecture appends every step result to an ordered history log stored in Cassandra, MySQL, or PostgreSQL. For traditional workflows with 10-50 steps, this works well. For AI agent workflows with potentially hundreds of iterations (each containing model calls, tool invocations, and intermediate context), the history grows unbounded.

**Real-world impact:**

- A coding assistant workflow that iterates 50 times generates approximately 200 events
- Each event includes serialized payloads (model inputs/outputs)
- History replay on worker restart replays ALL 200 events sequentially
- At scale (100K concurrent workflows), this creates massive DB write amplification

#### Pain Point 5: No Heterogeneous Resource Scheduling

Temporal treats all workers as identical. In AI workloads:

- Some steps require GPU (model inference)
- Some steps require high memory (embedding generation)
- Some steps require network access (tool invocation)
- Some steps are CPU-only (data transformation)

Temporal's task queues can approximate this with separate queues per resource type, but the scheduler has no global view of resource utilization, cost, or latency tradeoffs.

### 2.3 Market Signal

- **Temporal pricing frustration**: Community forums show recurring complaints about pricing ($25-50 per million actions). Startups processing 100M+ actions/month face $6,000-7,000/month bills.
- **Wrapper proliferation**: Multiple open-source projects exist that wrap Temporal for AI workloads (temporal-ai, agentic-temporal, etc.), indicating demand for native AI primitives.
- **Hatchet traction**: Hatchet (MIT-licensed) reached 4K+ GitHub stars in 18 months with an AI-pipeline-focused message, validating the market.
- **Enterprise budget pressure**: Large enterprises running AI at scale need cost attribution per workflow, per team, per model — none of which existing orchestrators provide.

---

## 3. Target Users & Personas

### Persona 1: AI Application Engineer ("Ava")

| Attribute | Detail |
|---|---|
| **Title** | Senior Software Engineer, AI Products |
| **Company** | Series A AI startup, 20-50 engineers |
| **Background** | 5 years experience, Python/TypeScript, familiar with LangChain/LlamaIndex |
| **Current Tools** | Temporal (struggling), Celery, custom queue systems |
| **Daily Work** | Building and maintaining AI agent pipelines, RAG systems, chatbot backends |
| **Pain Points** | Temporal's imperative model forces awkward patterns for agent loops; no cost tracking; debugging agent failures requires reading raw event history; Python SDK feels second-class |
| **Success Criteria** | Can define an agent workflow in under 30 lines of code; gets cost attribution per workflow out of the box; sub-100ms step dispatch latency |
| **Adoption Influence** | Individual contributor, but team follows her tool choices |

**Ava's Day:**
Ava is building a customer support agent that handles ticket triage, knowledge retrieval, response generation, and human escalation. She needs the agent to:
1. Loop until the customer issue is resolved (unknown iteration count)
2. Choose between different models based on ticket complexity
3. Stay within a $0.50 cost budget per ticket
4. Escalate to a human if confidence is below a threshold
5. Complete within 30 seconds for real-time chat

She tried Temporal but hit all five pain points described in Section 2. She is currently using a custom Python script with Redis for state management, which works but has no durability guarantees, no replay capability, and no observability.

### Persona 2: Platform Engineering Lead ("Marcus")

| Attribute | Detail |
|---|---|
| **Title** | Staff Engineer / Platform Lead |
| **Company** | Series B-C company, 100-500 engineers |
| **Background** | 10+ years, infrastructure focus, Kubernetes expert |
| **Current Tools** | Temporal Cloud (Enterprise tier), internal platform team |
| **Daily Work** | Managing shared infrastructure, defining platform APIs, capacity planning |
| **Pain Points** | Temporal Cloud costs escalating ($5K+/month); teams want AI-specific features platform cannot provide; vendor lock-in concerns; multi-tenancy is difficult |
| **Success Criteria** | Single binary deployment; multi-tenant isolation; cost attribution per team; pluggable storage backends; Kubernetes-native |
| **Adoption Influence** | Decides infrastructure stack for 50+ engineering teams |

**Marcus's Day:**
Marcus manages the workflow orchestration platform for 12 product teams. Three teams have started building AI agents and are requesting features Temporal does not support: per-team cost budgets, GPU worker scheduling, and real-time cost dashboards. He is evaluating whether to build these features on top of Temporal (6-month project) or migrate to a purpose-built solution.

### Persona 3: ML/AI Engineer ("Priya")

| Attribute | Detail |
|---|---|
| **Title** | Machine Learning Engineer |
| **Company** | AI-first company or ML team within enterprise |
| **Background** | ML/AI expertise, Python-primary, familiar with MLflow/Weights and Biases |
| **Current Tools** | Airflow for batch, custom scripts for online inference pipelines |
| **Daily Work** | Building inference pipelines, A/B testing models, managing model deployments |
| **Pain Points** | Airflow is batch-only; no tool orchestrates online inference pipelines with durability; model versioning and routing are manual; cost tracking is nonexistent |
| **Success Criteria** | Can define model inference pipelines with automatic A/B routing; gets latency and cost metrics per model version; can replay failed inference for debugging |
| **Adoption Influence** | Drives tooling decisions within ML team |

### Persona 4: DevOps / SRE ("Jordan")

| Attribute | Detail |
|---|---|
| **Title** | Site Reliability Engineer |
| **Company** | Any company running Foundry in production |
| **Background** | Operations focus, Kubernetes, Prometheus, Grafana |
| **Current Tools** | Temporal (on-prem), Kubernetes, Helm |
| **Daily Work** | Keeping orchestration infrastructure running, capacity planning, incident response |
| **Pain Points** | Temporal's multi-service architecture (Frontend + History + Matching + Worker) is operationally complex; Cassandra as a dependency adds overhead; scaling requires deep expertise |
| **Success Criteria** | Single binary with minimal operational overhead; built-in metrics (Prometheus-compatible); horizontal scaling without manual sharding; graceful degradation |
| **Adoption Influence** | Approves or vetoes infrastructure changes based on operational burden |

### Persona 5: Technical Co-Founder ("Sam")

| Attribute | Detail |
|---|---|
| **Title** | CTO / Co-Founder |
| **Company** | Pre-seed to Series A AI startup |
| **Background** | Full-stack, moved into AI; builds MVP-stage products |
| **Current Tools** | Nothing — evaluating first workflow orchestration solution |
| **Daily Work** | Building product, hiring, fundraising |
| **Pain Points** | Temporal is overkill and expensive for a 3-person team; Celery has no durability; needs something that works in 10 minutes and scales to Series B |
| **Success Criteria** | Quick install; working agent workflow in under 15 minutes; free for small scale; clear upgrade path |
| **Adoption Influence** | Decides entire tech stack |

---

## 4. User Stories & Use Cases

### 4.1 User Stories

#### Epic 1: Workflow Definition

| ID | As a... | I want to... | So that... | Priority |
|---|---|---|---|---|
| US-101 | AI engineer | Define agent workflows as declarative capability graphs | The scheduler can optimize execution order, parallelism, and resource allocation without me specifying it imperatively | P0 |
| US-102 | AI engineer | Use model calls as first-class workflow steps | I do not need to wrap every LLM API call in a generic "activity" abstraction | P0 |
| US-103 | AI engineer | Define tool invocations as native step types | Tool calls get built-in retry, timeout, and error handling semantics | P0 |
| US-104 | AI engineer | Add human-in-the-loop approval gates | Workflows can pause and wait for human input without polling or external state | P0 |
| US-105 | AI engineer | Set cost budgets on workflows | Runaway agent loops are automatically terminated or downgraded when budget is exhausted | P0 |
| US-106 | AI engineer | Define conditional branching based on step outputs | Agent workflows can dynamically choose paths based on model responses | P0 |
| US-107 | AI engineer | Define parallel fan-out/fan-in patterns | Multiple independent steps (e.g., parallel tool calls) execute concurrently | P1 |
| US-108 | AI engineer | Version workflow definitions | I can deploy new versions without breaking in-flight executions | P1 |
| US-109 | ML engineer | Define A/B model routing within a step | Different model versions can be tested transparently within the same workflow | P1 |
| US-110 | AI engineer | Compose workflows from reusable sub-graphs | Common patterns (RAG retrieval, summarization) can be shared across teams | P1 |

#### Epic 2: Execution & Scheduling

| ID | As a... | I want to... | So that... | Priority |
|---|---|---|---|---|
| US-201 | AI engineer | Get sub-10ms step dispatch latency | Real-time agent interactions (chatbots, coding assistants) meet UX requirements | P0 |
| US-202 | Platform lead | Have the scheduler distinguish inference-bound, IO-bound, and CPU-bound steps | Steps are routed to appropriate worker pools without manual queue configuration | P0 |
| US-203 | Platform lead | Set per-tenant resource quotas | One team's runaway workflows cannot starve others | P0 |
| US-204 | ML engineer | Route model calls to cheaper models when budget pressure is high | Cost optimization happens automatically without code changes | P1 |
| US-205 | AI engineer | Get real-time streaming of step outputs | Users see incremental progress (e.g., token streaming from LLM calls) | P1 |
| US-206 | AI engineer | Speculatively execute likely-next steps | Overall workflow latency is reduced for predictable patterns | P2 |
| US-207 | SRE | Have the scheduler respect worker health and backpressure signals | Overloaded workers shed load gracefully | P0 |
| US-208 | AI engineer | Set per-step and per-workflow timeout budgets | Workflows fail fast when deadlines are exceeded | P0 |

#### Epic 3: Observability & Debugging

| ID | As a... | I want to... | So that... | Priority |
|---|---|---|---|---|
| US-301 | AI engineer | See a visual DAG of my running workflow with real-time step status | I can quickly identify where failures or delays occur | P0 |
| US-302 | AI engineer | Replay a failed workflow from a specific step | I can debug failures without re-running expensive model calls | P0 |
| US-303 | Platform lead | Get per-workflow, per-team, per-model cost attribution | I can charge back AI costs to the right team and optimize spend | P0 |
| US-304 | SRE | Export metrics in Prometheus format | Existing monitoring infrastructure works without modification | P0 |
| US-305 | AI engineer | See the full prompt/response for each model call in a workflow trace | I can debug model behavior within the orchestration context | P1 |
| US-306 | AI engineer | Compare two workflow executions side-by-side | I can identify behavioral regressions after model or prompt changes | P2 |

#### Epic 4: Operations & Deployment

| ID | As a... | I want to... | So that... | Priority |
|---|---|---|---|---|
| US-401 | SRE | Deploy Foundry as a single binary | Operational overhead is minimal and there is no dependency on external databases for getting started | P0 |
| US-402 | Platform lead | Run Foundry on Kubernetes with a Helm chart | It integrates with our existing infrastructure | P0 |
| US-403 | SRE | Scale workers independently of the control plane | I can right-size compute for different workload types | P0 |
| US-404 | SRE | Perform zero-downtime upgrades | New versions roll out without interrupting in-flight workflows | P1 |
| US-405 | CTO/Founder | Install and run a demo workflow in under 5 minutes | I can evaluate Foundry quickly without committing infrastructure | P0 |

### 4.2 End-to-End Use Case Scenarios

#### Scenario 1: AI Customer Support Agent

**Context:** An e-commerce company deploys an AI agent to handle Tier 1 customer support tickets.

**Workflow Definition:**
```yaml
name: customer-support-agent
version: "1.0"
cost_budget:
  max_usd: 0.50
  on_exceed: downgrade_model
timeout: 30s

steps:
  - id: classify_ticket
    type: model_call
    model: gpt-4o-mini
    prompt_template: "Classify this support ticket: {input.ticket_text}"
    outputs: [category, urgency, confidence]

  - id: retrieve_context
    type: tool_call
    tool: knowledge_base_search
    inputs:
      query: "{classify_ticket.category} {input.ticket_text}"
      top_k: 5
    depends_on: [classify_ticket]

  - id: check_escalation
    type: condition
    expression: "classify_ticket.confidence < 0.7 OR classify_ticket.urgency == 'critical'"
    depends_on: [classify_ticket]

  - id: human_review
    type: human_in_the_loop
    prompt: "Review this ticket: {input.ticket_text}"
    timeout: 300s
    depends_on: [check_escalation]
    condition: "check_escalation.result == true"

  - id: generate_response
    type: model_call
    model: gpt-4o
    model_fallback: gpt-4o-mini
    prompt_template: |
      Context: {retrieve_context.results}
      Ticket: {input.ticket_text}
      Category: {classify_ticket.category}
      Generate a helpful response.
    depends_on: [retrieve_context]
    condition: "check_escalation.result == false"

  - id: send_response
    type: tool_call
    tool: ticketing_system.reply
    inputs:
      ticket_id: "{input.ticket_id}"
      response: "{generate_response.content}"
    depends_on: [generate_response]
```

**Execution Flow:**
```
Input ticket --> classify_ticket (gpt-4o-mini, ~200ms, ~$0.001)
                    |
              +-----+------+
              v            v
     retrieve_context   check_escalation
     (tool, ~100ms)     (condition, ~1ms)
              |            |
              |    +-------+--------+
              |    v                v
              |  human_review    generate_response
              |  (if escalate)   (gpt-4o, ~800ms, ~$0.005)
              |    |                |
              |    v                v
              +-----------> send_response
                            (tool, ~50ms)

Total cost: ~$0.006 (well within $0.50 budget)
Total time: ~1.2s (well within 30s timeout)
```

#### Scenario 2: Multi-Model RAG Pipeline

**Context:** A legal tech startup processes contract documents through a RAG pipeline with multiple model tiers.

**Workflow Definition:**
```yaml
name: contract-analysis-pipeline
version: "2.1"
cost_budget:
  max_usd: 2.00
  on_exceed: terminate
  alert_at_pct: 80
timeout: 120s

steps:
  - id: extract_text
    type: tool_call
    tool: pdf_extractor
    inputs:
      document_url: "{input.document_url}"
    resource_class: cpu

  - id: chunk_document
    type: tool_call
    tool: text_chunker
    inputs:
      text: "{extract_text.text}"
      chunk_size: 1000
      overlap: 200
    depends_on: [extract_text]
    resource_class: cpu

  - id: generate_embeddings
    type: model_call
    model: text-embedding-3-small
    inputs:
      texts: "{chunk_document.chunks}"
    depends_on: [chunk_document]
    resource_class: gpu
    batch: true

  - id: store_embeddings
    type: tool_call
    tool: vector_db.upsert
    inputs:
      embeddings: "{generate_embeddings.vectors}"
      metadata: "{chunk_document.chunk_metadata}"
    depends_on: [generate_embeddings]

  - id: query_similar
    type: tool_call
    tool: vector_db.query
    inputs:
      query: "{input.analysis_question}"
      top_k: 10
    depends_on: [store_embeddings]

  - id: rerank_results
    type: model_call
    model: cohere-rerank-v3
    inputs:
      query: "{input.analysis_question}"
      documents: "{query_similar.results}"
    depends_on: [query_similar]

  - id: analyze_contract
    type: model_call
    model: gpt-4o
    model_fallback: claude-3-5-sonnet
    prompt_template: |
      Analyze this contract section based on the question.
      Question: {input.analysis_question}
      Relevant sections: {rerank_results.top_results}
      Provide: key findings, risks, recommended actions.
    depends_on: [rerank_results]
    resource_class: inference

  - id: format_report
    type: tool_call
    tool: report_generator
    inputs:
      analysis: "{analyze_contract.content}"
      format: "{input.output_format}"
    depends_on: [analyze_contract]
    resource_class: cpu
```

#### Scenario 3: Autonomous Coding Agent

**Context:** A developer tools company builds an AI coding assistant that can autonomously implement features.

**Workflow Definition:**
```yaml
name: coding-agent
version: "1.0"
cost_budget:
  max_usd: 5.00
  on_exceed: pause_and_notify
timeout: 600s
max_iterations: 50

steps:
  - id: understand_task
    type: model_call
    model: claude-3-5-sonnet
    prompt_template: |
      Analyze this coding task and create an implementation plan.
      Task: {input.task_description}
      Repository context: {input.repo_summary}
    outputs: [plan, files_to_modify, estimated_complexity]

  - id: implementation_loop
    type: agent_loop
    max_iterations: 20
    exit_condition: "loop.last_result.tests_pass == true"
    depends_on: [understand_task]
    steps:
      - id: write_code
        type: model_call
        model: claude-3-5-sonnet
        prompt_template: |
          Implement the following based on plan:
          Plan: {understand_task.plan}
          Previous attempt feedback: {loop.previous.test_results}
          Current code: {loop.previous.code}

      - id: run_tests
        type: tool_call
        tool: code_executor
        inputs:
          code: "{write_code.content}"
          test_command: "{input.test_command}"
        outputs: [tests_pass, test_results, coverage]

  - id: create_pr
    type: tool_call
    tool: github.create_pull_request
    inputs:
      repo: "{input.repo}"
      branch: "foundry/{input.task_id}"
      code_changes: "{implementation_loop.final.code}"
      description: "{understand_task.plan}"
    depends_on: [implementation_loop]
    condition: "implementation_loop.final.tests_pass == true"

  - id: request_review
    type: human_in_the_loop
    prompt: "Please review PR: {create_pr.url}"
    timeout: 86400s
    depends_on: [create_pr]
```

#### Scenario 4: Real-Time Data Enrichment Pipeline

**Context:** A fintech company enriches transaction data in real-time with fraud scoring, category classification, and merchant resolution.

**Workflow Definition:**
```yaml
name: transaction-enrichment
version: "3.2"
cost_budget:
  max_usd: 0.02
  on_exceed: use_cached_result
timeout: 2s

steps:
  - id: merchant_lookup
    type: tool_call
    tool: merchant_db.resolve
    inputs:
      merchant_id: "{input.merchant_id}"
    resource_class: io

  - id: fraud_score
    type: model_call
    model: fraud-detection-v2
    inputs:
      transaction: "{input.transaction}"
      merchant: "{merchant_lookup.merchant}"
    resource_class: inference
    depends_on: [merchant_lookup]

  - id: categorize
    type: model_call
    model: transaction-categorizer-v1
    inputs:
      description: "{input.transaction.description}"
      merchant_category: "{merchant_lookup.merchant.mcc}"
    resource_class: inference

  - id: enrich
    type: tool_call
    tool: transaction_db.update
    inputs:
      transaction_id: "{input.transaction.id}"
      fraud_score: "{fraud_score.score}"
      category: "{categorize.category}"
      merchant: "{merchant_lookup.merchant}"
    depends_on: [fraud_score, categorize]

  - id: alert_if_fraud
    type: condition
    expression: "fraud_score.score > 0.85"
    depends_on: [fraud_score]

  - id: send_fraud_alert
    type: tool_call
    tool: alerts.send
    inputs:
      channel: fraud-ops
      message: "High fraud score: {fraud_score.score}"
    depends_on: [alert_if_fraud]
    condition: "alert_if_fraud.result == true"
```

---

## 5. Competitive Analysis

### 5.1 Market Landscape

The workflow orchestration market spans from low-code automation tools (n8n, Zapier) to developer-centric durable execution engines (Temporal, Restate). Foundry targets the **developer-centric, AI-native** segment — a greenfield position that no current tool fully occupies.

```
                        AI-Native Focus
                             ^
                             |
                   Foundry   |
                     (*)     |
                             |
          Hatchet *          |          * (none yet)
                             |
    ----Prefect-*---Temporal-*--------Restate-*-------> Developer-Centric
                             |
          Dagster *          |          * Inngest
                             |
                             |
          Airflow *          |          * Windmill
                             |
                    n8n *    |
                             |
                        General Purpose
```

### 5.2 Detailed Competitor Analysis

#### Temporal (Primary Competitor)

| Dimension | Assessment |
|---|---|
| **Architecture** | Event-sourced, append-only history. Frontend Service, History Service, Matching Service, Worker Service. Persistence via Cassandra/MySQL/PostgreSQL. |
| **Programming Model** | Imperative code-as-workflow. Workflows are deterministic functions; side effects must be wrapped in activities. |
| **Language Support** | Go (primary), Java, TypeScript, Python (maturing), .NET |
| **Scheduling** | Long-poll task queues. Workers pull tasks via gRPC. No latency classification. |
| **AI Support** | None native. Agent loops require awkward imperative patterns. No cost tracking. No model routing. |
| **Deployment** | Multi-service cluster (4+ services). Requires external DB (Cassandra recommended). Complex operations. |
| **Pricing** | Self-host: free (Apache 2.0 core, but server is now source-available). Cloud: Essentials $100/mo, Business $500/mo, Enterprise custom. Usage: $25-50 per million actions. |
| **Strengths** | Battle-tested at scale (Uber, Netflix, Snap). Excellent durability guarantees. Strong community. Comprehensive documentation. |
| **Weaknesses** | Imperative model is wrong abstraction for agents. High operational complexity. Pricing pressure at scale. Python SDK still maturing. No cost/latency awareness. |

**Temporal's Structural Limitation (Why Foundry Wins):**

Temporal's event-sourced history model creates a fundamental scalability problem for AI workloads. Every activity completion appends to the history, which must be replayed on worker restart. For a 50-iteration agent loop with 2 activities per iteration (model call + tool call), that is 100+ history events per workflow execution. At 100K concurrent workflows, the persistence layer faces:

- 100K x 100 events = 10M events to store and index
- Worker restart replays all events sequentially (O(n) per workflow)
- DB write amplification from event append + mutable state cache updates

Foundry's checkpoint-based state model (Section 13) eliminates this by storing only the latest graph state plus incremental diffs.

#### Hatchet (Closest Alternative)

| Dimension | Assessment |
|---|---|
| **Architecture** | DAG-based execution engine. gRPC workers with push-based dispatch. PostgreSQL for persistence. |
| **Programming Model** | DAG definition via code (TypeScript/Python) or YAML. Steps declare dependencies. |
| **Language Support** | TypeScript (primary), Python, Go |
| **Scheduling** | Push-based task dispatch via gRPC. Rate limiting and concurrency controls per step. |
| **AI Support** | Best current support among alternatives. Built-in concepts for "AI pipelines". Rate limiting designed for API call management. |
| **Deployment** | Self-host via Docker or Kubernetes. Managed cloud available. |
| **Pricing** | Open source (MIT). Managed cloud pricing not publicly detailed. |
| **Strengths** | Open source, AI-pipeline-focused messaging, push-based dispatch, growing community (4K+ stars). |
| **Weaknesses** | No declarative capability graphs. No native cost budgeting. No latency-aware scheduling. No model routing. Still early stage. |

#### Inngest

| Dimension | Assessment |
|---|---|
| **Architecture** | Event-driven execution. Serverless-optimized. Source-available (not fully open for self-host). |
| **Programming Model** | Event-triggered functions with step primitives (step.run, step.sleep, step.waitForEvent). |
| **Language Support** | TypeScript (primary), Python, Go |
| **Scheduling** | Event-driven with automatic retries and concurrency management. |
| **AI Support** | Limited. No native model call primitives. No cost tracking. |
| **Deployment** | Cloud-first. Self-host is source-available but limited. |
| **Pricing** | Free tier (25K events/mo), Pro $50/mo (500K events), Enterprise custom. |
| **Strengths** | Excellent developer experience. Low friction to get started. Strong serverless integration. |
| **Weaknesses** | Source-available (not fully open source). Limited self-host capabilities. No AI-specific features. Event-driven model does not suit complex DAGs. |

#### Restate

| Dimension | Assessment |
|---|---|
| **Architecture** | JVM-based durable execution. Kafka-inspired log-based state management. Exactly-once semantics. |
| **Programming Model** | SDK-based (annotated functions). Virtual objects for stateful entities. |
| **Language Support** | Java/Kotlin (primary), TypeScript, Rust |
| **Scheduling** | Event-driven with journal-based replay. |
| **AI Support** | Minimal. No AI-specific primitives or cost management. |
| **Deployment** | Single binary. Self-host or managed cloud. |
| **Pricing** | Open source (Business Source License). Cloud pricing available. |
| **Strengths** | Low-latency execution. Elegant programming model. Kafka integration. Single binary deployment. |
| **Weaknesses** | JVM dependency (resource overhead). BSL licensing limits true open source adoption. Small community. No AI focus. |

#### Other Alternatives

| Tool | Category | Key Strength | Key Weakness for AI |
|---|---|---|---|
| **Prefect** | Python workflow orchestration | Dynamic workflow definition, great Python DX | Python-only, no multi-language, no cost tracking |
| **Dagster** | Data pipeline orchestration | Asset-centric model, excellent lineage | Data pipeline focused, overkill for agent workflows |
| **Airflow** | Batch workflow scheduling | Massive ecosystem, proven at scale | Batch-only, no real-time, no durability guarantees |
| **Windmill** | Script-to-workflow platform | Multi-language, auto-generated UIs | Internal tooling focus, not high-throughput |
| **n8n** | Low-code automation | 200+ integrations, visual builder | Not for engineering workflows, limited scale |
| **Celery** | Python task queue | Simple, widely adopted | No durability, no DAGs, no retry semantics |

### 5.3 Feature Comparison Matrix

| Feature | Foundry | Temporal | Hatchet | Inngest | Restate | Prefect |
|---|---|---|---|---|---|---|
| Declarative workflow graphs | Yes | No | Partial | No | No | Partial |
| Model call as native step | Yes | No | No | No | No | No |
| Tool invocation primitive | Yes | No | Partial | Partial | No | No |
| Human-in-the-loop gates | Yes | Partial | No | Partial | No | No |
| Cost budget enforcement | Yes | No | No | No | No | No |
| Latency-aware scheduling | Yes | No | No | No | No | No |
| Model fallback routing | Yes | No | No | No | No | No |
| Agent loop primitive | Yes | No | No | No | No | No |
| Push-based dispatch | Yes | No | Yes | N/A | Yes | N/A |
| Sub-10ms dispatch | Yes | No | Partial | N/A | Yes | N/A |
| Token streaming | Yes | No | No | No | No | No |
| Single binary deploy | Yes | No | Yes | Cloud | Yes | No |
| Apache 2.0 license | Yes | Partial | Yes | No | No | Yes |
| Prometheus metrics | Yes | Yes | Partial | No | Partial | Partial |
| Deterministic replay | Yes | Yes | No | No | Yes | No |
| Multi-language SDKs | Yes | Yes | Partial | Partial | Partial | No |
| Visual workflow editor | Planned | No | No | No | No | Partial |
| A/B model routing | Yes | No | No | No | No | No |
| Per-tenant isolation | Yes | Partial | Partial | No | No | No |
| GPU-aware scheduling | Yes | No | No | No | No | No |

### 5.4 Competitive Positioning Strategy

Foundry's go-to-market centers on three positioning vectors:

1. **Against Temporal**: "Everything you love about Temporal's durability, rebuilt for AI workloads with 10x lower latency and native cost management."
2. **Against Hatchet**: "Hatchet showed the market wants AI-native orchestration. Foundry delivers it with a fundamentally better programming model (capability graphs vs. imperative DAGs) and production-grade scheduling."
3. **Against DIY**: "Stop building custom Redis-based orchestration. Foundry gives you durability, replay, cost tracking, and observability in a single binary."

---

## 6. Solution Architecture

### 6.1 High-Level Architecture

```
                                    FOUNDRY ARCHITECTURE
  +-----------------------------------------------------------------------------------+
  |                                                                                   |
  |   CLIENTS (SDK / CLI / UI)                                                        |
  |   +----------+  +----------+  +----------+  +----------+  +----------+            |
  |   | Python   |  | TypeScript|  | Go       |  | CLI      |  | Web UI   |            |
  |   | SDK      |  | SDK      |  | SDK      |  | (foundry)|  | (React)  |            |
  |   +----+-----+  +----+-----+  +----+-----+  +----+-----+  +----+-----+            |
  |        |              |              |              |              |                |
  +--------+--------------+--------------+--------------+--------------+---------------+
           |              |              |              |              |
           v              v              v              v              v
  +-----------------------------------------------------------------------------------+
  |                          API GATEWAY (gRPC + REST + WebSocket)                     |
  |                                                                                   |
  |   - Authentication & authorization (JWT / API key)                                |
  |   - Rate limiting (per-tenant, per-endpoint)                                      |
  |   - Request validation & routing                                                  |
  |   - WebSocket upgrade for streaming                                               |
  +--------+--------------------------------------------------------------------------+
           |
           v
  +-----------------------------------------------------------------------------------+
  |                               CONTROL PLANE                                       |
  |                                                                                   |
  |   +------------------+  +------------------+  +------------------+                |
  |   | GRAPH ENGINE     |  | SCHEDULER        |  | COST CONTROLLER  |                |
  |   |                  |  |                  |  |                  |                |
  |   | - Parse workflow |  | - Latency-aware  |  | - Budget tracking|                |
  |   |   definitions    |  |   dispatch       |  | - Model routing  |                |
  |   | - Build exec     |  | - Resource-class |  | - Cost ledger    |                |
  |   |   graph (DAG)    |  |   matching       |  | - Alert engine   |                |
  |   | - Manage graph   |  | - Backpressure   |  |                  |                |
  |   |   state machine  |  |   handling       |  |                  |                |
  |   | - Resolve deps   |  | - Speculative    |  |                  |                |
  |   |                  |  |   execution      |  |                  |                |
  |   +--------+---------+  +--------+---------+  +--------+---------+                |
  |            |                      |                      |                         |
  +------------+----------------------+----------------------+-------------------------+
               |                      |                      |
               v                      v                      v
  +-----------------------------------------------------------------------------------+
  |                               STATE STORE                                         |
  |                                                                                   |
  |   +------------------+  +------------------+  +------------------+                |
  |   | GRAPH STATE      |  | CHECKPOINT       |  | ARTIFACT STORE   |                |
  |   |                  |  | MANAGER          |  |                  |                |
  |   | - Current node   |  |                  |  | - Large payloads |                |
  |   |   states         |  | - Incremental    |  |   (model I/O)    |                |
  |   | - Edge values    |  |   snapshots      |  | - S3/GCS/local   |                |
  |   | - Execution      |  | - WAL for crash  |  |   filesystem     |                |
  |   |   metadata       |  |   recovery       |  | - Content-        |                |
  |   |                  |  | - Compaction     |  |   addressed      |                |
  |   +------------------+  +------------------+  +------------------+                |
  |                                                                                   |
  |   Storage Backends: SQLite (dev) | PostgreSQL (prod) | FoundryDB (future)         |
  +-----------------------------------------------------------------------------------+
               |
               v
  +-----------------------------------------------------------------------------------+
  |                              WORKER MESH                                          |
  |                                                                                   |
  |   +------------------+  +------------------+  +------------------+                |
  |   | INFERENCE POOL   |  | IO POOL          |  | CPU POOL         |                |
  |   |                  |  |                  |  |                  |                |
  |   | - GPU workers    |  | - Network-bound  |  | - Data transform |                |
  |   | - Model hosting  |  |   workers        |  | - Validation     |                |
  |   | - Batch inference|  | - API calls      |  | - Aggregation    |                |
  |   | - Embedding gen  |  | - DB queries     |  | - Formatting     |                |
  |   +------------------+  | - Tool execution |  +------------------+                |
  |                          +------------------+                                     |
  |                                                                                   |
  |   Workers connect via bidirectional gRPC streams                                  |
  |   Scheduler pushes tasks (no long-polling)                                        |
  |   Workers report health, capacity, and backpressure                               |
  +-----------------------------------------------------------------------------------+
               |
               v
  +-----------------------------------------------------------------------------------+
  |                           OBSERVABILITY LAYER                                     |
  |                                                                                   |
  |   +------------------+  +------------------+  +------------------+                |
  |   | METRICS          |  | TRACES           |  | COST DASHBOARD   |                |
  |   |                  |  |                  |  |                  |                |
  |   | - Prometheus     |  | - OpenTelemetry  |  | - Per-workflow   |                |
  |   |   /metrics       |  |   spans          |  |   cost tracking  |                |
  |   | - Step latency   |  | - Distributed    |  | - Per-team       |                |
  |   | - Queue depth    |  |   trace context  |  |   attribution    |                |
  |   | - Worker health  |  | - Model call     |  | - Model cost     |                |
  |   | - Cost counters  |  |   detail         |  |   breakdown      |                |
  |   +------------------+  +------------------+  +------------------+                |
  +-----------------------------------------------------------------------------------+
```

### 6.2 Component Responsibilities

#### Graph Engine

The Graph Engine is the heart of Foundry. It transforms declarative workflow definitions into executable directed acyclic graphs (DAGs) and manages their lifecycle.

**Responsibilities:**
- Parse workflow definitions (YAML, SDK-generated, or API-submitted)
- Build execution graph with dependency resolution
- Manage graph state machine (pending -> ready -> running -> completed/failed)
- Handle dynamic graph mutations (agent loop expansion, conditional branching)
- Validate graph structure (cycle detection, type checking, dependency resolution)

**Key Design Decisions:**
- Graphs are **immutable once submitted** — mutations create new graph versions
- Dynamic steps (agent loops) expand the graph at runtime via **graph splicing**
- Each node in the graph has a **capability declaration** (resource class, latency profile, cost estimate)

#### Scheduler

The Scheduler assigns ready steps to available workers based on a multi-dimensional optimization:

**Scheduling Dimensions:**
1. **Resource class match**: inference steps go to GPU workers, IO steps to network workers
2. **Latency budget**: steps with tight deadlines are prioritized
3. **Cost budget**: remaining workflow budget influences model selection
4. **Worker health**: unhealthy or backpressured workers are deprioritized
5. **Data locality**: steps are colocated with their input data when possible

**Dispatch Model:**
- **Push-based**: Scheduler pushes tasks to workers via bidirectional gRPC streams
- **No long-polling**: Eliminates the 50-200ms latency overhead of Temporal's model
- **Batch dispatch**: Multiple ready steps can be dispatched in a single message

#### Cost Controller

The Cost Controller is a unique component with no equivalent in any competitor:

**Responsibilities:**
- Maintain a real-time cost ledger per workflow execution
- Intercept model call steps and apply cost estimates before execution
- Trigger model fallback when budget thresholds are reached
- Emit cost alerts at configurable thresholds (e.g., 80% budget consumed)
- Provide per-team, per-workflow, per-model cost attribution

**Cost Tracking Flow:**
```
1. Workflow starts with cost_budget: {max_usd: 0.50}
2. Step "classify" completes -> Cost Controller records $0.001
3. Step "generate" is scheduled -> Cost Controller checks budget
4. Remaining budget: $0.499 -> Approve with primary model (gpt-4o)
5. After 10 iterations -> Remaining: $0.15
6. Next "generate" step -> Cost Controller downgrades to gpt-4o-mini
7. Budget alert emitted at 80% ($0.40 spent)
```

#### State Store

The State Store provides durable persistence with a pluggable backend:

**Storage Tiers:**
- **Hot state**: Current graph state and pending step inputs (SQLite/PostgreSQL)
- **Warm state**: Recent checkpoints for replay (PostgreSQL/S3)
- **Cold state**: Completed workflow archives (S3/GCS)
- **Artifact store**: Large payloads (model I/O > 256KB) stored separately with content-addressed references

### 6.3 Data Flow

```
Workflow Submission Flow:
=========================

  Client                API Gateway          Graph Engine         State Store
    |                       |                     |                    |
    |-- Submit workflow --->|                     |                    |
    |                       |-- Validate -------->|                    |
    |                       |                     |-- Parse YAML      |
    |                       |                     |-- Build DAG       |
    |                       |                     |-- Resolve deps    |
    |                       |                     |-- Store graph --->|
    |                       |                     |                    |
    |                       |<-- workflow_id -----|                    |
    |<-- workflow_id -------|                     |                    |


Step Execution Flow:
====================

  Scheduler           Worker            Cost Controller      State Store
    |                    |                     |                    |
    |-- Push task ------>|                     |                    |
    |                    |-- Execute step      |                    |
    |                    |   (model call)      |                    |
    |                    |                     |                    |
    |                    |-- Report result --->|                    |
    |                    |                     |-- Update cost      |
    |                    |                     |   ledger           |
    |                    |                     |-- Check budget     |
    |<-- Step complete --|                     |                    |
    |                    |                     |                    |
    |-- Checkpoint ------|---------------------|-- Save state ----->|
    |                    |                     |                    |
    |-- Schedule next -->|                     |                    |
```

### 6.4 Communication Protocols

| Channel | Protocol | Use Case |
|---|---|---|
| Client to API Gateway | gRPC (primary), REST (convenience), WebSocket (streaming) | Workflow submission, status queries, token streaming |
| API Gateway to Control Plane | Internal gRPC | Request routing, auth context propagation |
| Scheduler to Workers | Bidirectional gRPC streams | Task push, result reporting, health checks, backpressure |
| Control Plane to State Store | Direct database connection | State reads/writes, checkpoint management |
| Observability export | Prometheus scrape, OTLP push | Metrics collection, trace export |

### 6.5 Deployment Modes

| Mode | Components | Storage | Target User |
|---|---|---|---|
| **Single Binary** | All-in-one process | Embedded SQLite | Development, small teams |
| **Distributed** | Separate control plane + worker pools | PostgreSQL + S3 | Production, medium scale |
| **Kubernetes** | Helm chart with auto-scaling | PostgreSQL + S3 | Production, large scale |
| **Foundry Cloud** | Fully managed | Managed | Teams wanting zero ops |

---

## 7. Core Features & Requirements

### 7.1 P0 Features (MVP — Must Ship)

#### F-001: Declarative Workflow Definition

**Description:** Users define workflows as declarative capability graphs using YAML, SDK builders, or API submission.

**Acceptance Criteria:**
- [ ] YAML workflow definitions are parsed and validated within 50ms
- [ ] Cycle detection rejects invalid graphs with clear error messages
- [ ] Dependency resolution correctly determines step execution order
- [ ] Workflow definitions are versioned and immutable once submitted
- [ ] SDK builders (Python, TypeScript) generate valid YAML/protobuf representations

#### F-002: Model Call Step Type

**Description:** First-class step type for LLM/model inference calls with built-in retry, timeout, cost tracking, and model fallback.

**Acceptance Criteria:**
- [ ] `model_call` step type is recognized and validated
- [ ] Model provider adapters exist for: OpenAI, Anthropic, Google, Cohere, local (Ollama/vLLM)
- [ ] Retry logic with exponential backoff and jitter for rate-limited APIs
- [ ] Per-call cost tracking based on token counts and model pricing
- [ ] Model fallback chain executes on primary failure or budget pressure
- [ ] Prompt templates support variable interpolation from previous step outputs
- [ ] Token streaming is supported via WebSocket/SSE for real-time UIs

#### F-003: Tool Call Step Type

**Description:** First-class step type for external tool invocations with schema validation, retry, and timeout.

**Acceptance Criteria:**
- [ ] `tool_call` step type is recognized with input/output schema validation
- [ ] Tool registry allows registration of custom tools with JSON Schema definitions
- [ ] Built-in tools: HTTP request, database query, file system operations
- [ ] Retry policy is configurable per tool (max retries, backoff, jitter)
- [ ] Timeout is enforced at the step level with configurable values
- [ ] Tool outputs are type-checked against declared schemas

#### F-004: Human-in-the-Loop Gates

**Description:** Workflow steps that pause execution and wait for human input (approval, data entry, review).

**Acceptance Criteria:**
- [ ] `human_in_the_loop` step type pauses workflow execution durably
- [ ] Resumption via API call with input payload
- [ ] Configurable timeout with default action (approve/reject/escalate)
- [ ] Webhook/email notification on gate activation
- [ ] Multiple concurrent gates supported within a single workflow

#### F-005: Cost Budget Enforcement

**Description:** Workflows declare a maximum cost budget. The Cost Controller tracks spending and enforces limits.

**Acceptance Criteria:**
- [ ] `cost_budget` field accepted in workflow definition with max_usd value
- [ ] Real-time cost tracking updated after each model call step
- [ ] Configurable on_exceed behavior: terminate, downgrade_model, pause_and_notify
- [ ] Alert emission at configurable threshold (default: 80% budget consumed)
- [ ] Cost attribution per step, per model, per workflow visible in API
- [ ] Cost estimates available before step execution for budget pre-check

#### F-006: Push-Based Task Dispatch

**Description:** Scheduler pushes tasks to workers via bidirectional gRPC streams instead of long-polling.

**Acceptance Criteria:**
- [ ] Worker registration via gRPC stream establishment
- [ ] Task dispatch latency under 5ms (p99) from scheduler decision to worker receipt
- [ ] Workers declare their resource class (inference, io, cpu) on registration
- [ ] Scheduler respects worker capacity and backpressure signals
- [ ] Graceful worker disconnection with task reassignment within 1 second

#### F-007: Deterministic Replay

**Description:** Failed or completed workflows can be replayed from any step for debugging.

**Acceptance Criteria:**
- [ ] Replay API accepts workflow_id and optional start_step_id
- [ ] Replayed steps use checkpointed inputs (not live data)
- [ ] Side effects (tool calls, model calls) can be mocked or replayed from recorded outputs
- [ ] Replay produces an execution trace comparable to original execution
- [ ] Replay is available for any workflow that has not been garbage collected

#### F-008: Prometheus Metrics Export

**Description:** Built-in metrics endpoint compatible with Prometheus scraping.

**Acceptance Criteria:**
- [ ] `/metrics` endpoint serves Prometheus-format metrics
- [ ] Core metrics: workflow_executions_total, step_duration_seconds, step_dispatch_latency_seconds
- [ ] Cost metrics: workflow_cost_usd, model_call_cost_usd (by model, by workflow)
- [ ] Worker metrics: worker_pool_size, worker_utilization, task_queue_depth
- [ ] Labels include: workflow_name, step_id, step_type, resource_class, model, tenant

#### F-009: Single Binary Deployment

**Description:** Foundry ships as a single binary with embedded storage for zero-dependency getting started.

**Acceptance Criteria:**
- [ ] `foundry server` starts all components in a single process
- [ ] Embedded SQLite for state storage (no external DB required)
- [ ] Default configuration works out of the box
- [ ] Configuration via YAML file, environment variables, or CLI flags
- [ ] Graceful shutdown with in-flight workflow completion

#### F-010: Python and TypeScript SDKs

**Description:** First-party SDKs for the two most common AI development languages.

**Acceptance Criteria:**
- [ ] Python SDK: pip installable, async/await native, type-hinted
- [ ] TypeScript SDK: npm installable, Promise-based, fully typed
- [ ] Both SDKs support: workflow definition, submission, status polling, replay, streaming
- [ ] Both SDKs include a workflow builder DSL (programmatic graph construction)
- [ ] Integration test suites for both SDKs against a live Foundry server

### 7.2 P1 Features (Beta)

#### F-101: Agent Loop Primitive

**Description:** A meta-step type that encapsulates an iterative loop with dynamic exit conditions.

**Acceptance Criteria:**
- [ ] `agent_loop` step type with configurable max_iterations and exit_condition
- [ ] Loop body is a sub-graph that executes repeatedly
- [ ] Loop state (iteration count, accumulated context) is available to inner steps
- [ ] Exit condition is evaluated after each iteration using expression language
- [ ] Cost budget enforcement applies across all loop iterations

#### F-102: Conditional Branching

**Description:** Workflow steps can be conditionally executed based on expressions over previous step outputs.

**Acceptance Criteria:**
- [ ] `condition` field on any step with an expression language
- [ ] Expression language supports: comparison, boolean logic, field access, null checks
- [ ] Conditional branches create graph forks that the scheduler handles natively
- [ ] Unreachable branches are pruned from the execution graph

#### F-103: Parallel Fan-Out/Fan-In

**Description:** Steps with no mutual dependencies execute concurrently. Fan-in steps wait for all dependencies.

**Acceptance Criteria:**
- [ ] Scheduler identifies parallelizable steps from the dependency graph
- [ ] Fan-out dispatches concurrent steps to available workers
- [ ] Fan-in step blocks until all dependencies are satisfied
- [ ] Dynamic fan-out (unknown count at definition time) via map/collect primitives

#### F-104: Workflow Versioning

**Description:** Workflow definitions are versioned. In-flight executions continue on their original version.

**Acceptance Criteria:**
- [ ] Each workflow submission records the definition version
- [ ] In-flight executions are pinned to their original definition
- [ ] API lists all versions of a workflow definition
- [ ] Diff view between versions available via API

#### F-105: A/B Model Routing

**Description:** Model call steps can specify A/B routing rules to test different models transparently.

**Acceptance Criteria:**
- [ ] `model_routing` configuration with percentage-based splits
- [ ] Routing decisions are recorded in execution metadata
- [ ] Metrics are segmented by model variant for comparison
- [ ] Routing can be updated without redeploying workflow definitions

#### F-106: Real-Time Token Streaming

**Description:** Model call step outputs can be streamed token-by-token to clients.

**Acceptance Criteria:**
- [ ] WebSocket and SSE endpoints for streaming workflow step outputs
- [ ] Streaming is per-step, identified by workflow_id and step_id
- [ ] Buffered mode available for non-streaming consumers
- [ ] Streaming does not affect durability (full output is checkpointed on completion)

#### F-107: Kubernetes Helm Chart

**Description:** Production-grade Helm chart for Kubernetes deployment.

**Acceptance Criteria:**
- [ ] Helm chart with configurable replicas, resources, storage backend
- [ ] Horizontal Pod Autoscaler configuration for control plane and worker pools
- [ ] PodDisruptionBudget for zero-downtime upgrades
- [ ] ConfigMap/Secret management for configuration and credentials
- [ ] Ingress configuration for API gateway

#### F-108: Visual Workflow Monitor

**Description:** Web-based UI for viewing running workflows, step status, cost, and latency.

**Acceptance Criteria:**
- [ ] DAG visualization of workflow with real-time step status (colors: pending/running/completed/failed)
- [ ] Per-step detail panel showing inputs, outputs, latency, cost
- [ ] Workflow list view with filtering by status, name, tenant
- [ ] Cost dashboard showing per-team, per-workflow, per-model spend
- [ ] Timeline view showing step execution over time

### 7.3 P2 Features (GA and Beyond)

#### F-201: Speculative Execution

**Description:** Scheduler pre-executes likely-next steps before dependencies complete, discarding results if predictions are wrong.

#### F-202: Cross-Workflow Communication

**Description:** Workflows can send signals to other workflows, enabling choreography patterns.

#### F-203: Workflow Templates & Marketplace

**Description:** Community-contributed workflow templates for common AI patterns (RAG, agent loops, data enrichment).

#### F-204: Multi-Region Deployment

**Description:** Active-active deployment across regions with workflow affinity and failover.

#### F-205: Visual Workflow Builder

**Description:** Drag-and-drop UI for constructing workflows without code.

#### F-206: Foundry CLI

**Description:** Command-line tool for workflow management, deployment, and debugging.

**Acceptance Criteria:**
- [ ] `foundry init` scaffolds a new workflow project
- [ ] `foundry deploy` submits workflow definitions to a Foundry server
- [ ] `foundry run` triggers a workflow execution with JSON inputs
- [ ] `foundry status` shows workflow execution status
- [ ] `foundry replay` replays a workflow from a specific step
- [ ] `foundry logs` streams workflow execution logs
- [ ] `foundry cost` shows cost attribution for a workflow or tenant

---

## 8. Declarative Workflow Definition Language

### 8.1 Design Philosophy

Foundry's workflow definition language (FDL — Foundry Definition Language) is **declarative, composable, and scheduler-friendly**. Unlike Temporal's imperative approach where the developer specifies execution order, FDL describes **what** needs to happen and **what each step needs**, leaving the scheduler to determine **when** and **where**.

**Core Principles:**
1. **Declare capabilities, not sequences**: Steps declare their inputs and outputs; the scheduler infers execution order
2. **Resource class annotations**: Every step declares whether it is inference-bound, IO-bound, or CPU-bound
3. **Budget awareness**: Cost and latency budgets are first-class constructs
4. **Composability**: Workflows can include sub-workflows as steps

### 8.2 YAML Schema

```yaml
# foundry-workflow.schema.yaml
# Version: 1.0

# Top-level workflow definition
name: string                    # Required. Unique workflow identifier (kebab-case)
version: string                 # Required. Semantic version (e.g., "1.0.0")
description: string             # Optional. Human-readable description
tags:                           # Optional. Metadata tags for filtering
  - string

# Budget and timeout configuration
cost_budget:                    # Optional. Cost enforcement
  max_usd: float               # Maximum cost in USD
  on_exceed: enum               # Action: terminate | downgrade_model | pause_and_notify
  alert_at_pct: int             # Alert threshold (default: 80)
  fallback_models:              # Optional. Ordered list of fallback models
    - string

timeout: duration               # Optional. Overall workflow timeout (e.g., "30s", "5m", "1h")
max_iterations: int             # Optional. Global iteration limit for agent loops

# Input schema
inputs:                         # Optional. JSON Schema for workflow inputs
  type: object
  properties:
    field_name:
      type: string
      description: string

# Step definitions
steps:                          # Required. List of workflow steps
  - id: string                  # Required. Unique step identifier within workflow
    type: enum                  # Required. Step type (see 8.3)
    depends_on: [string]        # Optional. List of step IDs this step depends on
    condition: string           # Optional. Expression that must evaluate to true
    retry:                      # Optional. Retry configuration
      max_attempts: int         # Default: 3
      backoff: enum             # fixed | exponential | exponential_jitter
      initial_delay: duration   # Default: "1s"
      max_delay: duration       # Default: "60s"
    timeout: duration           # Optional. Per-step timeout
    resource_class: enum        # Optional. inference | io | cpu | gpu | any
    metadata:                   # Optional. Arbitrary key-value metadata
      key: value
```

### 8.3 Step Types

#### model_call

```yaml
- id: generate_response
  type: model_call
  model: string                 # Required. Model identifier (e.g., "gpt-4o", "claude-3-5-sonnet")
  model_fallback: string        # Optional. Fallback model on failure or budget pressure
  model_routing:                # Optional. A/B routing configuration
    variants:
      - model: string
        weight: float           # 0.0 - 1.0
  provider: string              # Optional. Provider override (openai, anthropic, google, local)
  prompt_template: string       # Required (unless messages is set). Template with {step_id.field} references
  messages:                     # Alternative to prompt_template for chat-style inputs
    - role: enum                # system | user | assistant
      content: string
  parameters:                   # Optional. Model-specific parameters
    temperature: float
    max_tokens: int
    top_p: float
    stop: [string]
  outputs: [string]             # Optional. Named output fields to extract from response
  stream: bool                  # Optional. Enable token streaming (default: false)
  cost_estimate:                # Optional. Pre-computed cost estimate for budget planning
    input_tokens: int
    output_tokens: int
```

#### tool_call

```yaml
- id: search_knowledge_base
  type: tool_call
  tool: string                  # Required. Tool identifier (registered in tool registry)
  inputs:                       # Required. Input parameters (supports template references)
    param_name: value_or_template
  outputs: [string]             # Optional. Named output fields
  resource_class: enum          # Optional. io | cpu | gpu
  idempotent: bool              # Optional. Whether this tool call is safe to retry (default: true)
  cache:                        # Optional. Result caching
    enabled: bool
    ttl: duration
```

#### human_in_the_loop

```yaml
- id: review_output
  type: human_in_the_loop
  prompt: string                # Required. Prompt shown to the human reviewer
  timeout: duration             # Required. Max time to wait for human input
  default_action: enum          # Optional. approve | reject | escalate (on timeout)
  notification:                 # Optional. How to notify the reviewer
    channels: [string]          # webhook, email, slack
    webhook_url: string
    message_template: string
  input_schema:                 # Optional. JSON Schema for expected human input
    type: object
    properties:
      approved: { type: boolean }
      comments: { type: string }
```

#### condition

```yaml
- id: check_confidence
  type: condition
  expression: string            # Required. Boolean expression
  # Expression language supports:
  #   - Field access: step_id.field_name
  #   - Comparisons: ==, !=, <, >, <=, >=
  #   - Boolean: AND, OR, NOT
  #   - Null check: IS NULL, IS NOT NULL
  #   - String: CONTAINS, STARTS_WITH, MATCHES (regex)
  #   - Numeric: +, -, *, /
  #   - Array: IN, LENGTH
```

#### agent_loop

```yaml
- id: reasoning_loop
  type: agent_loop
  max_iterations: int           # Required. Safety limit
  exit_condition: string        # Required. Expression evaluated after each iteration
  accumulate:                   # Optional. State accumulated across iterations
    - field: string             # Field name
      from: string              # Step output to accumulate
      strategy: enum            # append | replace | merge
  steps:                        # Required. Sub-steps executed per iteration
    - id: string
      type: enum
      # ... same schema as top-level steps
```

#### sub_workflow

```yaml
- id: run_enrichment
  type: sub_workflow
  workflow: string              # Required. Reference to another workflow definition
  version: string              # Optional. Specific version (default: latest)
  inputs:                       # Required. Input mapping
    param: value_or_template
  cost_budget:                  # Optional. Override parent budget for this sub-workflow
    max_usd: float
```

### 8.4 Expression Language

The expression language used in conditions, exit conditions, and template interpolation:

```
# Field access
classify_ticket.category                    # Access step output field
input.ticket_text                           # Access workflow input
loop.iteration                              # Current loop iteration (0-indexed)
loop.previous.test_results                  # Previous iteration output
loop.accumulated.context                    # Accumulated state

# Comparisons
classify_ticket.confidence < 0.7
fraud_score.score > 0.85
generate_response.model == "gpt-4o"

# Boolean logic
classify_ticket.confidence < 0.7 AND classify_ticket.urgency == "critical"
NOT generate_response.content IS NULL

# String operations
classify_ticket.category CONTAINS "billing"
input.email MATCHES ".*@company\\.com"

# Array operations
"urgent" IN classify_ticket.tags
LENGTH(retrieve_context.results) > 0

# Arithmetic
(cost_controller.spent / cost_controller.budget) > 0.8

# Null safety
classify_ticket.category ?? "unknown"       # Default value if null
```

### 8.5 Template Interpolation

Templates reference previous step outputs using curly brace syntax:

```yaml
prompt_template: |
  You are a customer support agent.

  Customer ticket:
  {input.ticket_text}

  Ticket category: {classify_ticket.category}
  Relevant knowledge base articles:
  {retrieve_context.results}

  Previous conversation:
  {loop.accumulated.conversation}

  Please provide a helpful response.
```

**Interpolation Rules:**
1. `{input.field}` — references workflow input
2. `{step_id.field}` — references a completed step's output
3. `{step_id.field.nested}` — dot notation for nested objects
4. `{loop.iteration}` — current loop iteration index
5. `{loop.previous.field}` — previous iteration's output
6. `{loop.accumulated.field}` — accumulated state across iterations
7. `{cost.spent}` — current workflow cost spent
8. `{cost.remaining}` — remaining cost budget
9. `{env.VARIABLE}` — environment variable (for secrets injection)

### 8.6 Complete Example: Multi-Stage RAG Agent

```yaml
name: rag-research-agent
version: "1.0.0"
description: "Multi-stage research agent with iterative refinement"
tags: [rag, research, agent]

cost_budget:
  max_usd: 1.00
  on_exceed: downgrade_model
  alert_at_pct: 75
  fallback_models: [gpt-4o-mini, gpt-3.5-turbo]

timeout: 120s

inputs:
  type: object
  properties:
    research_question:
      type: string
      description: "The question to research"
    max_sources:
      type: integer
      default: 10
    output_format:
      type: string
      enum: [markdown, json, html]
      default: markdown

steps:
  - id: decompose_question
    type: model_call
    model: gpt-4o
    prompt_template: |
      Decompose this research question into 3-5 sub-questions
      that can be independently researched:
      Question: {input.research_question}
      Return as JSON array of strings.
    parameters:
      temperature: 0.3
      max_tokens: 500
    outputs: [sub_questions]
    resource_class: inference

  - id: parallel_search
    type: tool_call
    tool: web_search
    inputs:
      queries: "{decompose_question.sub_questions}"
      max_results_per_query: "{input.max_sources}"
    depends_on: [decompose_question]
    resource_class: io

  - id: deduplicate_sources
    type: tool_call
    tool: deduplicator
    inputs:
      documents: "{parallel_search.results}"
    depends_on: [parallel_search]
    resource_class: cpu

  - id: generate_embeddings
    type: model_call
    model: text-embedding-3-small
    inputs:
      texts: "{deduplicate_sources.unique_documents}"
    depends_on: [deduplicate_sources]
    resource_class: gpu
    batch: true

  - id: rerank
    type: model_call
    model: cohere-rerank-v3
    inputs:
      query: "{input.research_question}"
      documents: "{deduplicate_sources.unique_documents}"
      embeddings: "{generate_embeddings.vectors}"
    depends_on: [generate_embeddings]
    resource_class: inference

  - id: synthesis_loop
    type: agent_loop
    max_iterations: 5
    exit_condition: "loop.last_result.quality_score > 0.85"
    depends_on: [rerank]
    accumulate:
      - field: draft
        from: synthesize.content
        strategy: replace
      - field: feedback_history
        from: evaluate.feedback
        strategy: append
    steps:
      - id: synthesize
        type: model_call
        model: gpt-4o
        model_fallback: gpt-4o-mini
        prompt_template: |
          Synthesize a comprehensive answer to:
          {input.research_question}

          Sources (ranked by relevance):
          {rerank.top_results}

          Previous draft (if any):
          {loop.accumulated.draft}

          Previous feedback (if any):
          {loop.accumulated.feedback_history}

          Provide a well-structured, cited answer.
        parameters:
          temperature: 0.5
          max_tokens: 2000
        resource_class: inference

      - id: evaluate
        type: model_call
        model: gpt-4o-mini
        prompt_template: |
          Evaluate this research synthesis for:
          1. Factual accuracy (are claims supported by sources?)
          2. Completeness (does it address all sub-questions?)
          3. Clarity (is it well-organized and readable?)

          Question: {input.research_question}
          Synthesis: {synthesize.content}

          Return JSON: {quality_score: float, feedback: string}
        parameters:
          temperature: 0.2
        outputs: [quality_score, feedback]
        resource_class: inference

  - id: format_output
    type: tool_call
    tool: formatter
    inputs:
      content: "{synthesis_loop.final.draft}"
      format: "{input.output_format}"
    depends_on: [synthesis_loop]
    resource_class: cpu
```

---

## 9. Data Model

### 9.1 Entity Relationship Overview

```
+-------------------+       +-------------------+       +-------------------+
| Tenant            |       | WorkflowDef       |       | Execution         |
|-------------------|       |-------------------|       |-------------------|
| id: UUID          |<---+  | id: UUID          |<---+  | id: UUID          |
| name: String      |    |  | tenant_id: UUID   |    |  | workflow_def_id   |
| settings: JSON    |    |  | name: String      |    |  | tenant_id: UUID   |
| cost_limits: JSON |    |  | version: String   |    |  | status: Enum      |
| created_at: TS    |    |  | definition: YAML  |    |  | inputs: JSON      |
+-------------------+    |  | input_schema: JSON|    |  | cost_budget: JSON |
                          |  | created_at: TS    |    |  | cost_spent: Float |
                          |  +-------------------+    |  | started_at: TS    |
                          |                           |  | completed_at: TS  |
                          |                           |  +-------------------+
                          |                           |          |
                          |                           |          |  1:N
                          |                           |          v
                          |                           |  +-------------------+
                          |                           |  | StepExecution     |
                          |                           |  |-------------------|
                          |                           |  | id: UUID          |
                          |                           |  | execution_id: UUID|
                          |                           |  | step_id: String   |
                          |                           |  | step_type: Enum   |
                          |                           |  | status: Enum      |
                          |                           |  | inputs_ref: URI   |
                          |                           |  | outputs_ref: URI  |
                          |                           |  | cost_usd: Float   |
                          |                           |  | latency_ms: Int   |
                          |                           |  | model: String     |
                          |                           |  | worker_id: String |
                          |                           |  | attempt: Int      |
                          |                           |  | started_at: TS    |
                          |                           |  | completed_at: TS  |
                          |                           |  | error: JSON       |
                          |                           |  +-------------------+
                          |                           |          |
                          |                           |          |  1:N
                          |                           |          v
                          |                           |  +-------------------+
                          |                           |  | Checkpoint        |
                          |                           |  |-------------------|
                          |                           |  | id: UUID          |
                          |                           |  | execution_id: UUID|
                          |                           |  | step_id: String   |
                          |                           |  | graph_state: Bytes|
                          |                           |  | created_at: TS    |
                          |                           |  +-------------------+
                          |                           |
                          |                           |  +-------------------+
                          |                           |  | CostLedger        |
                          |                           |  |-------------------|
                          +---------------------------|  | id: UUID          |
                                                      |  | execution_id: UUID|
                                                      |  | tenant_id: UUID   |
                                                      |  | step_id: String   |
                                                      |  | model: String     |
                                                      |  | input_tokens: Int |
                                                      |  | output_tokens: Int|
                                                      |  | cost_usd: Float   |
                                                      |  | timestamp: TS     |
                                                      |  +-------------------+
                                                      |
                                                      |  +-------------------+
                                                      |  | Artifact          |
                                                      |  |-------------------|
                                                      +--| id: UUID          |
                                                         | execution_id: UUID|
                                                         | step_id: String   |
                                                         | content_hash: Str |
                                                         | size_bytes: Int   |
                                                         | storage_uri: URI  |
                                                         | content_type: Str |
                                                         | created_at: TS    |
                                                         +-------------------+
```

### 9.2 Core Entities

#### Tenant

Multi-tenancy is a first-class concept. Every resource belongs to a tenant.

```sql
CREATE TABLE tenants (
    id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    name            TEXT NOT NULL UNIQUE,
    display_name    TEXT,
    settings        JSONB NOT NULL DEFAULT '{}',
    cost_limits     JSONB NOT NULL DEFAULT '{"monthly_max_usd": null}',
    rate_limits     JSONB NOT NULL DEFAULT '{"max_concurrent_workflows": 1000}',
    status          TEXT NOT NULL DEFAULT 'active'
                    CHECK (status IN ('active', 'suspended', 'archived')),
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT now()
);
```

#### WorkflowDefinition

Immutable workflow definitions with versioning.

```sql
CREATE TABLE workflow_definitions (
    id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id       UUID NOT NULL REFERENCES tenants(id),
    name            TEXT NOT NULL,
    version         TEXT NOT NULL,
    description     TEXT,
    definition      JSONB NOT NULL,           -- Parsed YAML as JSON
    input_schema    JSONB,                     -- JSON Schema for inputs
    cost_budget     JSONB,                     -- Default cost budget
    timeout_ms      BIGINT,                    -- Default timeout
    tags            TEXT[] DEFAULT '{}',
    checksum        TEXT NOT NULL,              -- SHA-256 of definition
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    created_by      TEXT,
    UNIQUE (tenant_id, name, version)
);

CREATE INDEX idx_workflow_defs_tenant_name ON workflow_definitions(tenant_id, name);
```

#### Execution

A single execution of a workflow definition.

```sql
CREATE TABLE executions (
    id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id       UUID NOT NULL REFERENCES tenants(id),
    workflow_def_id UUID NOT NULL REFERENCES workflow_definitions(id),
    status          TEXT NOT NULL DEFAULT 'pending'
                    CHECK (status IN (
                        'pending',      -- Submitted, not yet started
                        'running',      -- At least one step is executing
                        'paused',       -- Waiting for human input or budget
                        'completed',    -- All steps finished successfully
                        'failed',       -- Terminal failure
                        'cancelled',    -- Manually cancelled
                        'timed_out'     -- Exceeded workflow timeout
                    )),
    inputs          JSONB NOT NULL DEFAULT '{}',
    outputs         JSONB,
    cost_budget_usd FLOAT,
    cost_spent_usd  FLOAT NOT NULL DEFAULT 0.0,
    cost_on_exceed  TEXT DEFAULT 'terminate'
                    CHECK (cost_on_exceed IN ('terminate', 'downgrade_model', 'pause_and_notify')),
    timeout_ms      BIGINT,
    started_at      TIMESTAMPTZ,
    completed_at    TIMESTAMPTZ,
    error           JSONB,
    metadata        JSONB NOT NULL DEFAULT '{}',
    parent_id       UUID REFERENCES executions(id),  -- For sub-workflows
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX idx_executions_tenant_status ON executions(tenant_id, status);
CREATE INDEX idx_executions_workflow_def ON executions(workflow_def_id);
CREATE INDEX idx_executions_parent ON executions(parent_id) WHERE parent_id IS NOT NULL;
```

#### StepExecution

Individual step execution records.

```sql
CREATE TABLE step_executions (
    id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    execution_id    UUID NOT NULL REFERENCES executions(id),
    step_id         TEXT NOT NULL,              -- Step ID from workflow definition
    step_type       TEXT NOT NULL
                    CHECK (step_type IN (
                        'model_call', 'tool_call', 'human_in_the_loop',
                        'condition', 'agent_loop', 'sub_workflow'
                    )),
    status          TEXT NOT NULL DEFAULT 'pending'
                    CHECK (status IN (
                        'pending', 'scheduled', 'running', 'completed',
                        'failed', 'skipped', 'cancelled', 'timed_out'
                    )),
    attempt         INT NOT NULL DEFAULT 1,
    inputs_ref      TEXT,                       -- URI to artifact store (if > 256KB)
    inputs_inline   JSONB,                      -- Inline inputs (if <= 256KB)
    outputs_ref     TEXT,                       -- URI to artifact store
    outputs_inline  JSONB,                      -- Inline outputs
    cost_usd        FLOAT NOT NULL DEFAULT 0.0,
    latency_ms      BIGINT,
    model           TEXT,                       -- Model used (for model_call steps)
    model_variant   TEXT,                       -- A/B variant (if routing active)
    worker_id       TEXT,                       -- Worker that executed this step
    resource_class  TEXT,                       -- Actual resource class used
    token_count     JSONB,                      -- {input_tokens, output_tokens}
    error           JSONB,                      -- Error details on failure
    loop_iteration  INT,                        -- Iteration index (for agent_loop steps)
    started_at      TIMESTAMPTZ,
    completed_at    TIMESTAMPTZ,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX idx_step_exec_execution ON step_executions(execution_id);
CREATE INDEX idx_step_exec_status ON step_executions(execution_id, status);
```

#### CostLedger

Immutable append-only cost tracking.

```sql
CREATE TABLE cost_ledger (
    id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id       UUID NOT NULL REFERENCES tenants(id),
    execution_id    UUID NOT NULL REFERENCES executions(id),
    step_execution_id UUID REFERENCES step_executions(id),
    step_id         TEXT NOT NULL,
    model           TEXT,
    provider        TEXT,
    input_tokens    INT NOT NULL DEFAULT 0,
    output_tokens   INT NOT NULL DEFAULT 0,
    cost_usd        FLOAT NOT NULL,
    currency        TEXT NOT NULL DEFAULT 'USD',
    timestamp       TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX idx_cost_ledger_tenant ON cost_ledger(tenant_id, timestamp);
CREATE INDEX idx_cost_ledger_execution ON cost_ledger(execution_id);
```

#### Checkpoint

Graph state snapshots for crash recovery and replay.

```sql
CREATE TABLE checkpoints (
    id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    execution_id    UUID NOT NULL REFERENCES executions(id),
    sequence_num    BIGINT NOT NULL,
    step_id         TEXT NOT NULL,              -- Step that triggered this checkpoint
    graph_state     BYTEA NOT NULL,             -- Serialized graph state (protobuf)
    state_hash      TEXT NOT NULL,              -- SHA-256 for integrity verification
    size_bytes      INT NOT NULL,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (execution_id, sequence_num)
);

CREATE INDEX idx_checkpoints_execution ON checkpoints(execution_id, sequence_num DESC);
```

#### Artifact

Content-addressed storage for large payloads.

```sql
CREATE TABLE artifacts (
    id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id       UUID NOT NULL REFERENCES tenants(id),
    content_hash    TEXT NOT NULL,              -- SHA-256 of content
    size_bytes      BIGINT NOT NULL,
    content_type    TEXT NOT NULL DEFAULT 'application/json',
    storage_backend TEXT NOT NULL DEFAULT 'local'
                    CHECK (storage_backend IN ('local', 'sqlite', 'postgres', 's3', 'gcs')),
    storage_uri     TEXT NOT NULL,              -- Backend-specific URI
    ref_count       INT NOT NULL DEFAULT 1,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    expires_at      TIMESTAMPTZ,
    UNIQUE (tenant_id, content_hash)
);
```

### 9.3 State Machine Diagrams

#### Execution State Machine

```
                     +----------+
                     | pending  |
                     +----+-----+
                          |
                    schedule first step
                          |
                     +----v-----+
              +----->| running  |<-------+
              |      +----+-----+        |
              |           |              |
              |     +-----+------+       |
              |     |            |       |
        resume from |        step fails  |
        pause   +---v----+  (retriable)  |
              | | paused | ----retry----->+
              | +---+----+
              |     |
              +-----+
                    |
         +----------+----------+-----------+
         |          |          |           |
    all steps   non-retriable  user      timeout
    complete    failure        cancels    exceeded
         |          |          |           |
    +----v---+ +---v----+ +---v------+ +--v-------+
    |completed| | failed | | cancelled| | timed_out|
    +--------+ +--------+ +----------+ +----------+
```

#### Step Execution State Machine

```
    +----------+
    | pending  |
    +----+-----+
         |
    dependencies met
         |
    +----v------+
    | scheduled |
    +----+------+
         |
    dispatched to worker
         |
    +----v------+
    | running   |
    +----+------+
         |
    +----+----+--------+----------+
    |         |        |          |
  success   failure  skipped   timeout
    |         |    (condition    |
    |         |     false)      |
    +----+    +----+   +---+    +----+
    |completed| |failed| |skipped| |timed_out|
    +---------+ +--+---+ +------+ +---------+
                   |
              if retriable
                   |
              +----v------+
              | scheduled | (retry with incremented attempt)
              +-----------+
```

### 9.4 Data Retention Policies

| Data Type | Hot (PostgreSQL) | Warm (S3) | Cold (Archive) |
|---|---|---|---|
| Execution metadata | 30 days | 1 year | Indefinite |
| Step execution records | 30 days | 1 year | Indefinite |
| Checkpoints | 7 days | 90 days | None (discarded) |
| Cost ledger | 90 days | 2 years | Indefinite |
| Artifacts (model I/O) | 7 days | 30 days | Configurable |
| Audit log | 90 days | 2 years | Indefinite |

Retention is configurable per tenant and per workflow.

---

## 10. API Design

### 10.1 API Principles

- **gRPC-first**: All APIs are defined as Protocol Buffer services for performance and type safety
- **REST convenience layer**: Auto-generated REST endpoints via gRPC-Gateway for curl-friendly access
- **WebSocket streaming**: Real-time token streaming and workflow status updates
- **Versioned**: API version in path (`/v1/`) with backward compatibility guarantees
- **Authenticated**: All endpoints require authentication (JWT or API key)
- **Tenant-scoped**: All resources are scoped to a tenant via header or path parameter

### 10.2 Protocol Buffer Service Definitions

#### Workflow Service

```protobuf
syntax = "proto3";
package foundry.v1;

import "google/protobuf/timestamp.proto";
import "google/protobuf/struct.proto";

service WorkflowService {
  // Submit a new workflow definition
  rpc CreateWorkflowDefinition(CreateWorkflowDefinitionRequest)
      returns (WorkflowDefinition);

  // Get a workflow definition by name and version
  rpc GetWorkflowDefinition(GetWorkflowDefinitionRequest)
      returns (WorkflowDefinition);

  // List workflow definitions
  rpc ListWorkflowDefinitions(ListWorkflowDefinitionsRequest)
      returns (ListWorkflowDefinitionsResponse);

  // List versions of a workflow definition
  rpc ListWorkflowVersions(ListWorkflowVersionsRequest)
      returns (ListWorkflowVersionsResponse);

  // Delete a workflow definition (only if no active executions)
  rpc DeleteWorkflowDefinition(DeleteWorkflowDefinitionRequest)
      returns (DeleteWorkflowDefinitionResponse);

  // Validate a workflow definition without creating it
  rpc ValidateWorkflowDefinition(ValidateWorkflowDefinitionRequest)
      returns (ValidateWorkflowDefinitionResponse);
}

message CreateWorkflowDefinitionRequest {
  string tenant_id = 1;
  string name = 2;
  string version = 3;
  string description = 4;
  string definition_yaml = 5;        // Raw YAML definition
  google.protobuf.Struct input_schema = 6;
  repeated string tags = 7;
}

message WorkflowDefinition {
  string id = 1;
  string tenant_id = 2;
  string name = 3;
  string version = 4;
  string description = 5;
  google.protobuf.Struct definition = 6;
  google.protobuf.Struct input_schema = 7;
  repeated string tags = 8;
  string checksum = 9;
  google.protobuf.Timestamp created_at = 10;
}

message GetWorkflowDefinitionRequest {
  string tenant_id = 1;
  string name = 2;
  string version = 3;               // Optional: defaults to latest
}

message ListWorkflowDefinitionsRequest {
  string tenant_id = 1;
  int32 page_size = 2;
  string page_token = 3;
  repeated string tags = 4;         // Filter by tags
}

message ListWorkflowDefinitionsResponse {
  repeated WorkflowDefinition definitions = 1;
  string next_page_token = 2;
  int32 total_count = 3;
}

message ListWorkflowVersionsRequest {
  string tenant_id = 1;
  string name = 2;
}

message ListWorkflowVersionsResponse {
  repeated WorkflowDefinition versions = 1;
}

message DeleteWorkflowDefinitionRequest {
  string tenant_id = 1;
  string id = 2;
}

message DeleteWorkflowDefinitionResponse {
  bool deleted = 1;
}

message ValidateWorkflowDefinitionRequest {
  string definition_yaml = 1;
}

message ValidateWorkflowDefinitionResponse {
  bool valid = 1;
  repeated ValidationError errors = 2;
}

message ValidationError {
  string path = 1;                   // JSONPath to the error location
  string message = 2;
  string code = 3;                   // Error code (e.g., "CYCLE_DETECTED")
}
```

#### Execution Service

```protobuf
service ExecutionService {
  // Start a new workflow execution
  rpc StartExecution(StartExecutionRequest)
      returns (Execution);

  // Get execution status
  rpc GetExecution(GetExecutionRequest)
      returns (Execution);

  // List executions
  rpc ListExecutions(ListExecutionsRequest)
      returns (ListExecutionsResponse);

  // Cancel a running execution
  rpc CancelExecution(CancelExecutionRequest)
      returns (Execution);

  // Pause a running execution
  rpc PauseExecution(PauseExecutionRequest)
      returns (Execution);

  // Resume a paused execution
  rpc ResumeExecution(ResumeExecutionRequest)
      returns (Execution);

  // Replay an execution from a specific step
  rpc ReplayExecution(ReplayExecutionRequest)
      returns (Execution);

  // Stream execution status updates
  rpc WatchExecution(WatchExecutionRequest)
      returns (stream ExecutionEvent);

  // Get step execution details
  rpc GetStepExecution(GetStepExecutionRequest)
      returns (StepExecution);

  // List step executions for a workflow execution
  rpc ListStepExecutions(ListStepExecutionsRequest)
      returns (ListStepExecutionsResponse);

  // Submit human-in-the-loop response
  rpc SubmitHumanInput(SubmitHumanInputRequest)
      returns (SubmitHumanInputResponse);
}

message StartExecutionRequest {
  string tenant_id = 1;
  string workflow_name = 2;
  string workflow_version = 3;       // Optional: defaults to latest
  google.protobuf.Struct inputs = 4;
  CostBudget cost_budget = 5;        // Optional: override definition default
  int64 timeout_ms = 6;              // Optional: override definition default
  map<string, string> metadata = 7;
  string idempotency_key = 8;        // Optional: prevent duplicate executions
}

message CostBudget {
  double max_usd = 1;
  string on_exceed = 2;             // terminate | downgrade_model | pause_and_notify
  int32 alert_at_pct = 3;
  repeated string fallback_models = 4;
}

message Execution {
  string id = 1;
  string tenant_id = 2;
  string workflow_def_id = 3;
  string workflow_name = 4;
  string workflow_version = 5;
  string status = 6;
  google.protobuf.Struct inputs = 7;
  google.protobuf.Struct outputs = 8;
  double cost_budget_usd = 9;
  double cost_spent_usd = 10;
  int64 timeout_ms = 11;
  google.protobuf.Timestamp started_at = 12;
  google.protobuf.Timestamp completed_at = 13;
  ExecutionError error = 14;
  map<string, string> metadata = 15;
  string parent_execution_id = 16;
  google.protobuf.Timestamp created_at = 17;
}

message ExecutionError {
  string code = 1;
  string message = 2;
  string step_id = 3;
  google.protobuf.Struct details = 4;
}

message StepExecution {
  string id = 1;
  string execution_id = 2;
  string step_id = 3;
  string step_type = 4;
  string status = 5;
  int32 attempt = 6;
  google.protobuf.Struct inputs = 7;
  google.protobuf.Struct outputs = 8;
  double cost_usd = 9;
  int64 latency_ms = 10;
  string model = 11;
  string model_variant = 12;
  string worker_id = 13;
  string resource_class = 14;
  TokenCount token_count = 15;
  ExecutionError error = 16;
  int32 loop_iteration = 17;
  google.protobuf.Timestamp started_at = 18;
  google.protobuf.Timestamp completed_at = 19;
}

message TokenCount {
  int32 input_tokens = 1;
  int32 output_tokens = 2;
}

message WatchExecutionRequest {
  string tenant_id = 1;
  string execution_id = 2;
}

message ExecutionEvent {
  string execution_id = 1;
  string event_type = 2;           // step_started, step_completed, step_failed,
                                    // cost_alert, execution_completed, etc.
  string step_id = 3;
  google.protobuf.Struct data = 4;
  google.protobuf.Timestamp timestamp = 5;
}

message SubmitHumanInputRequest {
  string tenant_id = 1;
  string execution_id = 2;
  string step_id = 3;
  google.protobuf.Struct input = 4;
}

message SubmitHumanInputResponse {
  bool accepted = 1;
  string message = 2;
}

message ReplayExecutionRequest {
  string tenant_id = 1;
  string execution_id = 2;
  string from_step_id = 3;          // Optional: step to replay from
  bool mock_side_effects = 4;       // Use recorded outputs for tool/model calls
}
```

#### Cost Service

```protobuf
service CostService {
  // Get cost summary for an execution
  rpc GetExecutionCost(GetExecutionCostRequest)
      returns (ExecutionCostSummary);

  // Get cost summary for a tenant
  rpc GetTenantCost(GetTenantCostRequest)
      returns (TenantCostSummary);

  // List cost ledger entries
  rpc ListCostEntries(ListCostEntriesRequest)
      returns (ListCostEntriesResponse);
}

message GetExecutionCostRequest {
  string tenant_id = 1;
  string execution_id = 2;
}

message ExecutionCostSummary {
  string execution_id = 1;
  double total_cost_usd = 2;
  double budget_usd = 3;
  double budget_remaining_usd = 4;
  repeated ModelCostBreakdown by_model = 5;
  repeated StepCostBreakdown by_step = 6;
}

message ModelCostBreakdown {
  string model = 1;
  string provider = 2;
  int32 call_count = 3;
  int32 total_input_tokens = 4;
  int32 total_output_tokens = 5;
  double total_cost_usd = 6;
}

message StepCostBreakdown {
  string step_id = 1;
  string step_type = 2;
  double cost_usd = 3;
  int32 executions = 4;
}

message GetTenantCostRequest {
  string tenant_id = 1;
  google.protobuf.Timestamp from = 2;
  google.protobuf.Timestamp to = 3;
  string group_by = 4;              // workflow | model | step_type | day
}

message TenantCostSummary {
  string tenant_id = 1;
  double total_cost_usd = 2;
  repeated CostBucket buckets = 3;
}

message CostBucket {
  string key = 1;
  double cost_usd = 2;
  int32 execution_count = 3;
}
```

#### Worker Service

```protobuf
service WorkerService {
  // Bidirectional stream for task dispatch and result reporting
  rpc Connect(stream WorkerMessage) returns (stream SchedulerMessage);

  // Register a tool with the tool registry
  rpc RegisterTool(RegisterToolRequest) returns (RegisterToolResponse);

  // List registered tools
  rpc ListTools(ListToolsRequest) returns (ListToolsResponse);
}

message WorkerMessage {
  oneof message {
    WorkerRegistration registration = 1;
    TaskResult result = 2;
    WorkerHeartbeat heartbeat = 3;
    BackpressureSignal backpressure = 4;
  }
}

message WorkerRegistration {
  string worker_id = 1;
  string tenant_id = 2;
  repeated string resource_classes = 3;   // ["inference", "io", "cpu"]
  int32 max_concurrent_tasks = 4;
  map<string, string> capabilities = 5;   // e.g., {"gpu": "a100", "memory_gb": "80"}
  repeated string supported_tools = 6;
}

message TaskResult {
  string task_id = 1;
  string step_execution_id = 2;
  bool success = 3;
  google.protobuf.Struct outputs = 4;
  ExecutionError error = 5;
  double cost_usd = 6;
  TokenCount token_count = 7;
  int64 execution_ms = 8;
}

message WorkerHeartbeat {
  string worker_id = 1;
  int32 active_tasks = 2;
  double cpu_usage = 3;
  double memory_usage = 4;
  double gpu_usage = 5;
}

message BackpressureSignal {
  string worker_id = 1;
  int32 queue_depth = 2;
  bool accepting_tasks = 3;
}

message SchedulerMessage {
  oneof message {
    TaskAssignment assignment = 1;
    TaskCancellation cancellation = 2;
    ConfigUpdate config_update = 3;
  }
}

message TaskAssignment {
  string task_id = 1;
  string execution_id = 2;
  string step_execution_id = 3;
  string step_id = 4;
  string step_type = 5;
  google.protobuf.Struct step_config = 6;  // Full step configuration
  google.protobuf.Struct inputs = 7;
  int64 timeout_ms = 8;
  double remaining_budget_usd = 9;
  string preferred_model = 10;
}

message TaskCancellation {
  string task_id = 1;
  string reason = 2;
}

message RegisterToolRequest {
  string tenant_id = 1;
  string name = 2;
  string description = 3;
  google.protobuf.Struct input_schema = 4;
  google.protobuf.Struct output_schema = 5;
  bool idempotent = 6;
  string resource_class = 7;
}

message RegisterToolResponse {
  string tool_id = 1;
  bool created = 2;
}
```

### 10.3 REST API Endpoints

Auto-generated from gRPC definitions via gRPC-Gateway. All endpoints are prefixed with `/api/v1`.

| Method | Path | Description |
|---|---|---|
| POST | `/workflows` | Create workflow definition |
| GET | `/workflows` | List workflow definitions |
| GET | `/workflows/{name}` | Get latest workflow definition |
| GET | `/workflows/{name}/versions` | List workflow versions |
| GET | `/workflows/{name}/versions/{version}` | Get specific version |
| DELETE | `/workflows/{id}` | Delete workflow definition |
| POST | `/workflows/validate` | Validate workflow definition |
| POST | `/executions` | Start workflow execution |
| GET | `/executions` | List executions |
| GET | `/executions/{id}` | Get execution status |
| POST | `/executions/{id}/cancel` | Cancel execution |
| POST | `/executions/{id}/pause` | Pause execution |
| POST | `/executions/{id}/resume` | Resume execution |
| POST | `/executions/{id}/replay` | Replay execution |
| GET | `/executions/{id}/steps` | List step executions |
| GET | `/executions/{id}/steps/{step_id}` | Get step execution |
| POST | `/executions/{id}/steps/{step_id}/input` | Submit HITL input |
| GET | `/executions/{id}/cost` | Get execution cost summary |
| GET | `/tenants/{id}/cost` | Get tenant cost summary |
| GET | `/cost/entries` | List cost ledger entries |
| POST | `/tools` | Register a tool |
| GET | `/tools` | List registered tools |
| GET | `/health` | Health check |
| GET | `/metrics` | Prometheus metrics |

### 10.4 WebSocket API

```
WebSocket: /api/v1/ws/executions/{execution_id}/stream

Messages (server to client):

{
  "type": "step_started",
  "execution_id": "exec-123",
  "step_id": "generate_response",
  "timestamp": "2025-01-15T10:30:00Z"
}

{
  "type": "token",
  "execution_id": "exec-123",
  "step_id": "generate_response",
  "data": {"token": "Hello", "index": 0}
}

{
  "type": "step_completed",
  "execution_id": "exec-123",
  "step_id": "generate_response",
  "data": {
    "cost_usd": 0.005,
    "latency_ms": 850,
    "model": "gpt-4o",
    "token_count": {"input": 500, "output": 200}
  }
}

{
  "type": "cost_alert",
  "execution_id": "exec-123",
  "data": {
    "spent_usd": 0.40,
    "budget_usd": 0.50,
    "pct_used": 80
  }
}

{
  "type": "execution_completed",
  "execution_id": "exec-123",
  "data": {
    "status": "completed",
    "total_cost_usd": 0.045,
    "total_latency_ms": 3200
  }
}
```

---

## 11. SDK Design

### 11.1 Design Principles

1. **Language-idiomatic**: Each SDK follows the conventions of its target language
2. **Type-safe**: Full type coverage for workflow definitions, inputs, and outputs
3. **Dual interface**: Both declarative (builder DSL) and programmatic (code-as-graph) approaches
4. **Async-first**: All I/O operations are asynchronous
5. **Testable**: SDKs include test utilities for local workflow execution and mocking

### 11.2 Python SDK

#### Installation

```bash
pip install foundry-sdk
```

#### Workflow Definition (Builder DSL)

```python
from foundry import Workflow, ModelCall, ToolCall, HumanGate, AgentLoop, Condition
from foundry.models import OpenAI, Anthropic
from foundry.types import CostBudget

# Define a customer support agent workflow
workflow = (
    Workflow("customer-support-agent", version="1.0.0")
    .with_cost_budget(CostBudget(max_usd=0.50, on_exceed="downgrade_model"))
    .with_timeout("30s")
    .with_input_schema({
        "ticket_text": {"type": "string"},
        "ticket_id": {"type": "string"},
    })
)

# Step 1: Classify the ticket
classify = (
    ModelCall("classify_ticket")
    .model("gpt-4o-mini")
    .prompt("Classify this support ticket: {input.ticket_text}")
    .outputs(["category", "urgency", "confidence"])
    .resource_class("inference")
)

# Step 2: Retrieve context
retrieve = (
    ToolCall("retrieve_context")
    .tool("knowledge_base_search")
    .inputs(query="{classify_ticket.category} {input.ticket_text}", top_k=5)
    .depends_on(classify)
    .resource_class("io")
)

# Step 3: Check if escalation needed
check = (
    Condition("check_escalation")
    .expression("classify_ticket.confidence < 0.7 OR classify_ticket.urgency == 'critical'")
    .depends_on(classify)
)

# Step 4: Human review (conditional)
human = (
    HumanGate("human_review")
    .prompt("Review this ticket: {input.ticket_text}")
    .timeout("300s")
    .depends_on(check)
    .when("check_escalation.result == true")
    .notify(channels=["slack"], webhook_url="https://hooks.slack.com/...")
)

# Step 5: Generate response (conditional)
generate = (
    ModelCall("generate_response")
    .model("gpt-4o", fallback="gpt-4o-mini")
    .prompt("""
        Context: {retrieve_context.results}
        Ticket: {input.ticket_text}
        Category: {classify_ticket.category}
        Generate a helpful response.
    """)
    .depends_on(retrieve)
    .when("check_escalation.result == false")
    .resource_class("inference")
)

# Step 6: Send response
send = (
    ToolCall("send_response")
    .tool("ticketing_system.reply")
    .inputs(
        ticket_id="{input.ticket_id}",
        response="{generate_response.content}",
    )
    .depends_on(generate)
    .resource_class("io")
)

# Build the workflow
workflow.add_steps([classify, retrieve, check, human, generate, send])
```

#### Workflow Submission and Monitoring

```python
from foundry import Client

async def main():
    client = Client(
        endpoint="localhost:8080",
        tenant_id="my-team",
        api_key="fdy_...",
    )

    # Deploy the workflow definition
    await client.deploy_workflow(workflow)

    # Start an execution
    execution = await client.start_execution(
        workflow_name="customer-support-agent",
        inputs={
            "ticket_text": "I can't access my account after password reset",
            "ticket_id": "TICKET-12345",
        },
    )
    print(f"Execution started: {execution.id}")

    # Poll for completion
    result = await client.wait_for_completion(execution.id, timeout=60)
    print(f"Status: {result.status}")
    print(f"Cost: ${result.cost_spent_usd:.4f}")
    print(f"Output: {result.outputs}")

    # Stream execution events
    async for event in client.watch_execution(execution.id):
        if event.type == "step_completed":
            print(f"Step {event.step_id} completed in {event.data['latency_ms']}ms")
        elif event.type == "token":
            print(event.data["token"], end="", flush=True)
        elif event.type == "cost_alert":
            print(f"\nCost alert: {event.data['pct_used']}% budget used")

    # Get cost breakdown
    cost = await client.get_execution_cost(execution.id)
    for model_cost in cost.by_model:
        print(f"  {model_cost.model}: ${model_cost.total_cost_usd:.4f} "
              f"({model_cost.call_count} calls)")

    # Replay from a specific step
    replay = await client.replay_execution(
        execution_id=execution.id,
        from_step_id="generate_response",
        mock_side_effects=True,
    )
    print(f"Replay execution: {replay.id}")
```

#### Agent Loop Example

```python
from foundry import Workflow, ModelCall, ToolCall, AgentLoop

coding_agent = Workflow("coding-agent", version="1.0.0")
coding_agent.with_cost_budget(CostBudget(max_usd=5.00, on_exceed="pause_and_notify"))
coding_agent.with_timeout("600s")

understand = (
    ModelCall("understand_task")
    .model("claude-3-5-sonnet")
    .prompt("""
        Analyze this coding task and create an implementation plan.
        Task: {input.task_description}
        Repository context: {input.repo_summary}
    """)
    .outputs(["plan", "files_to_modify"])
)

implementation = (
    AgentLoop("implementation_loop")
    .max_iterations(20)
    .exit_condition("loop.last_result.tests_pass == true")
    .depends_on(understand)
    .accumulate("code", from_step="write_code.content", strategy="replace")
    .accumulate("feedback", from_step="run_tests.test_results", strategy="append")
    .steps([
        ModelCall("write_code")
        .model("claude-3-5-sonnet")
        .prompt("""
            Implement based on plan: {understand_task.plan}
            Previous feedback: {loop.accumulated.feedback}
            Current code: {loop.accumulated.code}
        """),

        ToolCall("run_tests")
        .tool("code_executor")
        .inputs(
            code="{write_code.content}",
            test_command="{input.test_command}",
        )
        .outputs(["tests_pass", "test_results", "coverage"]),
    ])
)

coding_agent.add_steps([understand, implementation])
```

#### Tool Registration

```python
from foundry import Client
from foundry.tools import ToolDefinition

async def register_tools(client: Client):
    # Register a custom tool
    await client.register_tool(
        ToolDefinition(
            name="knowledge_base_search",
            description="Search the company knowledge base",
            input_schema={
                "type": "object",
                "properties": {
                    "query": {"type": "string"},
                    "top_k": {"type": "integer", "default": 5},
                },
                "required": ["query"],
            },
            output_schema={
                "type": "object",
                "properties": {
                    "results": {
                        "type": "array",
                        "items": {
                            "type": "object",
                            "properties": {
                                "title": {"type": "string"},
                                "content": {"type": "string"},
                                "score": {"type": "number"},
                            },
                        },
                    },
                },
            },
            idempotent=True,
            resource_class="io",
        )
    )
```

#### Worker Implementation

```python
from foundry.worker import Worker, task_handler

worker = Worker(
    endpoint="localhost:8080",
    tenant_id="my-team",
    worker_id="worker-1",
    resource_classes=["io", "cpu"],
    max_concurrent_tasks=10,
)

@worker.handler("knowledge_base_search")
async def search_kb(inputs: dict) -> dict:
    """Handle knowledge base search tool calls."""
    query = inputs["query"]
    top_k = inputs.get("top_k", 5)

    # Your search implementation
    results = await my_search_engine.search(query, limit=top_k)

    return {
        "results": [
            {"title": r.title, "content": r.content, "score": r.score}
            for r in results
        ]
    }

@worker.handler("ticketing_system.reply")
async def reply_ticket(inputs: dict) -> dict:
    """Handle ticket reply tool calls."""
    await ticket_api.reply(
        ticket_id=inputs["ticket_id"],
        message=inputs["response"],
    )
    return {"sent": True}

# Start the worker
async def main():
    await worker.start()
```

### 11.3 TypeScript SDK

#### Installation

```bash
npm install @foundry/sdk
```

#### Workflow Definition

```typescript
import {
  Workflow,
  ModelCall,
  ToolCall,
  HumanGate,
  AgentLoop,
  Condition,
} from "@foundry/sdk";

const supportAgent = new Workflow("customer-support-agent", "1.0.0")
  .withCostBudget({ maxUsd: 0.5, onExceed: "downgrade_model" })
  .withTimeout("30s")
  .withInputSchema({
    ticketText: { type: "string" },
    ticketId: { type: "string" },
  });

const classify = new ModelCall("classify_ticket")
  .model("gpt-4o-mini")
  .prompt("Classify this support ticket: {input.ticketText}")
  .outputs(["category", "urgency", "confidence"]);

const retrieve = new ToolCall("retrieve_context")
  .tool("knowledge_base_search")
  .inputs({ query: "{classify_ticket.category} {input.ticketText}", topK: 5 })
  .dependsOn(classify);

const check = new Condition("check_escalation")
  .expression(
    "classify_ticket.confidence < 0.7 OR classify_ticket.urgency == 'critical'"
  )
  .dependsOn(classify);

const generate = new ModelCall("generate_response")
  .model("gpt-4o", { fallback: "gpt-4o-mini" })
  .prompt(`
    Context: {retrieve_context.results}
    Ticket: {input.ticketText}
    Generate a helpful response.
  `)
  .dependsOn(retrieve)
  .when("check_escalation.result == false");

supportAgent.addSteps([classify, retrieve, check, generate]);
```

#### Client Usage

```typescript
import { FoundryClient } from "@foundry/sdk";

const client = new FoundryClient({
  endpoint: "localhost:8080",
  tenantId: "my-team",
  apiKey: "fdy_...",
});

// Deploy workflow
await client.deployWorkflow(supportAgent);

// Start execution
const execution = await client.startExecution("customer-support-agent", {
  ticketText: "I cannot access my account",
  ticketId: "TICKET-12345",
});

// Stream events
for await (const event of client.watchExecution(execution.id)) {
  switch (event.type) {
    case "step_completed":
      console.log(
        `Step ${event.stepId}: ${event.data.latencyMs}ms, $${event.data.costUsd}`
      );
      break;
    case "token":
      process.stdout.write(event.data.token);
      break;
    case "execution_completed":
      console.log(`\nTotal cost: $${event.data.totalCostUsd}`);
      break;
  }
}
```

#### Worker Implementation

```typescript
import { Worker } from "@foundry/sdk/worker";

const worker = new Worker({
  endpoint: "localhost:8080",
  tenantId: "my-team",
  resourceClasses: ["io", "cpu"],
  maxConcurrentTasks: 10,
});

worker.handle("knowledge_base_search", async (inputs) => {
  const results = await searchEngine.search(inputs.query, inputs.topK);
  return { results };
});

await worker.start();
```

### 11.4 Go SDK

#### Installation

```bash
go get github.com/foundry-ai/foundry/pkg/sdk@v0.1.0
```

#### Workflow Definition

```go
package main

import (
	"context"
	"fmt"
	"log"

	foundry "github.com/foundry-ai/foundry/pkg/sdk"
)

func main() {
	workflow := foundry.NewWorkflow("customer-support-agent", "1.0.0").
		WithCostBudget(foundry.CostBudget{
			MaxUSD:    0.50,
			OnExceed:  "downgrade_model",
			AlertAtPct: 80,
		}).
		WithTimeout("30s").
		AddStep(
			foundry.NewModelCall("classify_ticket").
				Model("gpt-4o-mini").
				Prompt("Classify this support ticket: {input.ticket_text}").
				Outputs([]string{"category", "urgency", "confidence"}),
		).
		AddStep(
			foundry.NewToolCall("retrieve_context").
				Tool("knowledge_base_search").
				Input("query", "{classify_ticket.category} {input.ticket_text}").
				DependsOn("classify_ticket"),
		)

	client, err := foundry.NewClient("localhost:8080", "my-team", "fdy_...")
	if err != nil {
		log.Fatal(err)
	}

	ctx := context.Background()
	if err := client.DeployWorkflow(ctx, workflow); err != nil {
		log.Fatal(err)
	}

	execution, err := client.StartExecution(ctx, "customer-support-agent", map[string]any{
		"ticket_text": "I cannot access my account",
		"ticket_id":   "TICKET-12345",
	})
	if err != nil {
		log.Fatal(err)
	}

	result, err := client.WaitForCompletion(ctx, execution.ID, 60)
	if err != nil {
		log.Fatal(err)
	}

	fmt.Printf("Status: %s, Cost: $%.4f\n", result.Status, result.CostSpentUSD)
}
```

### 11.5 SDK Testing Utilities

```python
# Python testing utilities
from foundry.testing import LocalRunner, MockModelProvider, MockToolProvider

async def test_support_agent():
    # Create a local runner (no server required)
    runner = LocalRunner()

    # Register mock model provider
    runner.register_model_provider(
        MockModelProvider({
            "gpt-4o-mini": {
                "default_response": {
                    "category": "billing",
                    "urgency": "normal",
                    "confidence": 0.9,
                }
            },
            "gpt-4o": {
                "default_response": {
                    "content": "Thank you for contacting us..."
                }
            },
        })
    )

    # Register mock tool provider
    runner.register_tool_provider(
        MockToolProvider({
            "knowledge_base_search": {
                "results": [
                    {"title": "Password Reset Guide", "content": "...", "score": 0.95}
                ]
            }
        })
    )

    # Run the workflow locally
    result = await runner.run(
        workflow,
        inputs={
            "ticket_text": "I cannot access my account",
            "ticket_id": "TICKET-12345",
        },
    )

    # Assertions
    assert result.status == "completed"
    assert result.cost_spent_usd < 0.50
    assert result.step("classify_ticket").outputs["category"] == "billing"
    assert result.step("generate_response").model == "gpt-4o"
    assert "send_response" in result.completed_steps
```

---

## 12. Scheduler Deep Dive

### 12.1 Architecture Overview

The Foundry Scheduler is a **multi-dimensional, push-based task scheduler** that makes placement decisions based on resource class, latency budget, cost budget, worker health, and data locality. Unlike Temporal's FIFO task queue with long-poll dispatch, Foundry's scheduler actively assigns tasks to workers.

```
                    SCHEDULER ARCHITECTURE

  +-------------------------------------------------------------------+
  |                       GRAPH ENGINE                                |
  |  (Notifies scheduler when steps become "ready")                   |
  +--------+----------------------------------------------------------+
           |
           | Ready steps
           v
  +-------------------------------------------------------------------+
  |                      SCHEDULER CORE                               |
  |                                                                   |
  |  +------------------+  +------------------+  +----------------+   |
  |  | Ready Queue      |  | Placement Engine |  | Cost Gate      |   |
  |  |                  |  |                  |  |                |   |
  |  | Priority-ordered |  | Multi-dim score  |  | Budget check   |   |
  |  | pending steps    |  | computation      |  | Model fallback |   |
  |  +--------+---------+  +--------+---------+  +--------+-------+   |
  |           |                      |                      |          |
  |           v                      v                      v          |
  |  +-----------------------------------------------------------+    |
  |  |              DISPATCH ENGINE                               |    |
  |  |                                                           |    |
  |  |  - Push task to best worker via gRPC stream               |    |
  |  |  - Track in-flight tasks                                  |    |
  |  |  - Handle worker disconnection and task reassignment      |    |
  |  +-----------------------------------------------------------+    |
  +-------------------------------------------------------------------+
           |                                              ^
           | Task assignments                             | Results + health
           v                                              |
  +-------------------------------------------------------------------+
  |                       WORKER MESH                                 |
  |                                                                   |
  |  +-------------+  +-------------+  +-------------+               |
  |  | Worker A    |  | Worker B    |  | Worker C    |               |
  |  | inference   |  | io          |  | cpu         |               |
  |  | GPU: A100   |  | concurrent  |  | 16 cores    |               |
  |  | cap: 4      |  | cap: 50     |  | cap: 20     |               |
  |  +-------------+  +-------------+  +-------------+               |
  +-------------------------------------------------------------------+
```

### 12.2 Scheduling Algorithm

The scheduler runs a continuous loop that processes ready steps from the ready queue.

#### Algorithm: PlaceStep

```
FUNCTION PlaceStep(step, execution_context):
    // Phase 1: Cost Gate
    IF step.type == "model_call":
        remaining_budget = execution_context.cost_budget - execution_context.cost_spent
        estimated_cost = EstimateCost(step.model, step.prompt_template)

        IF estimated_cost > remaining_budget:
            SWITCH execution_context.cost_on_exceed:
                CASE "terminate":
                    RETURN TerminateExecution(execution_context, "budget_exceeded")
                CASE "downgrade_model":
                    step.model = SelectCheaperModel(step, remaining_budget)
                CASE "pause_and_notify":
                    RETURN PauseExecution(execution_context, "budget_alert")

    // Phase 2: Candidate Selection
    candidates = GetEligibleWorkers(step.resource_class)
    candidates = FilterByHealth(candidates, min_health=0.5)
    candidates = FilterByCapacity(candidates)  // Has available task slots
    candidates = FilterByCapabilities(candidates, step.requirements)

    IF candidates.is_empty():
        Enqueue(step, backoff=exponential)
        RETURN

    // Phase 3: Multi-Dimensional Scoring
    FOR each worker IN candidates:
        score = ComputePlacementScore(worker, step, execution_context)

    best_worker = candidates.max_by(score)

    // Phase 4: Dispatch
    task = CreateTask(step, execution_context)
    PushToWorker(best_worker, task)
    MarkStepScheduled(step)

FUNCTION ComputePlacementScore(worker, step, context):
    score = 0.0

    // Resource class affinity (0-40 points)
    IF worker.primary_class == step.resource_class:
        score += 40
    ELIF step.resource_class IN worker.secondary_classes:
        score += 20

    // Latency optimization (0-30 points)
    remaining_time = context.timeout - context.elapsed_time
    worker_latency = worker.recent_p50_latency[step.type]
    IF worker_latency < remaining_time * 0.5:
        score += 30
    ELIF worker_latency < remaining_time * 0.8:
        score += 15

    // Load balancing (0-20 points)
    utilization = worker.active_tasks / worker.max_concurrent_tasks
    score += (1 - utilization) * 20

    // Data locality (0-10 points)
    IF worker.has_cached_data(step.input_refs):
        score += 10

    RETURN score
```

#### Algorithm: CostGate

```
FUNCTION SelectCheaperModel(step, remaining_budget):
    fallback_chain = step.model_fallback OR execution_context.fallback_models
    FOR model IN fallback_chain:
        estimated = EstimateCost(model, step.prompt_template)
        IF estimated <= remaining_budget * 0.9:  // 10% safety margin
            LogModelDowngrade(step, original=step.model, replacement=model)
            RETURN model
    // No affordable model found
    RETURN TerminateExecution("no_affordable_model")

FUNCTION EstimateCost(model, prompt_template):
    // Estimate based on template size and model pricing
    estimated_input_tokens = CountTokens(prompt_template) * 1.2  // 20% buffer
    estimated_output_tokens = model.default_max_output_tokens * 0.5
    input_cost = estimated_input_tokens * model.price_per_input_token
    output_cost = estimated_output_tokens * model.price_per_output_token
    RETURN input_cost + output_cost
```

### 12.3 Latency-Aware Scheduling

The scheduler maintains latency profiles for each step type and worker combination:

```
LATENCY PROFILES (maintained via exponential moving average)

Worker A (inference, GPU):
  model_call:  p50=200ms  p95=800ms   p99=2000ms
  tool_call:   p50=N/A    p95=N/A     p99=N/A

Worker B (io):
  model_call:  p50=N/A    p95=N/A     p99=N/A
  tool_call:   p50=15ms   p95=50ms    p99=200ms

Worker C (cpu):
  model_call:  p50=N/A    p95=N/A     p99=N/A
  tool_call:   p50=5ms    p95=20ms    p99=100ms
```

The scheduler uses these profiles in two ways:

1. **Step classification**: Each step is tagged with its expected latency class (inference-bound, IO-bound, CPU-bound) based on its type and configuration
2. **Deadline-aware prioritization**: Steps belonging to workflows with tight remaining deadlines are prioritized in the ready queue

```
Ready Queue Priority:
  priority = (urgency_score * 0.4) + (wait_time_score * 0.3) + (cost_efficiency_score * 0.3)

  WHERE:
    urgency_score = 1 - (remaining_deadline / original_timeout)
    wait_time_score = min(1.0, time_in_queue / max_acceptable_wait)
    cost_efficiency_score = 1 - (estimated_cost / remaining_budget)
```

### 12.4 Speculative Execution (P2)

For workflows with predictable patterns, the scheduler can speculatively execute likely-next steps before their dependencies complete:

```
FUNCTION IdentifySpeculativeCandidates(execution):
    graph = execution.graph
    running_steps = graph.steps.where(status == "running")

    FOR step IN running_steps:
        // Find downstream steps whose ONLY dependency is this step
        dependents = graph.downstream(step).where(
            all_other_deps_completed AND
            has_single_remaining_dep(step)
        )

        FOR dependent IN dependents:
            IF CanSpeculate(dependent):
                // Estimate likely outputs using historical data or default values
                speculative_inputs = EstimateInputs(step, dependent)
                DispatchSpeculative(dependent, speculative_inputs)

FUNCTION CanSpeculate(step):
    // Only speculate for idempotent, cheap steps
    RETURN step.idempotent == true
       AND EstimateCost(step) < SPECULATIVE_COST_LIMIT
       AND step.type NOT IN ["human_in_the_loop", "sub_workflow"]
```

### 12.5 Backpressure Handling

Workers signal backpressure via the bidirectional gRPC stream:

```
BACKPRESSURE PROTOCOL:

1. Worker detects high load (queue depth > threshold OR CPU > 90%):
   Worker -> Scheduler: BackpressureSignal(accepting_tasks=false, queue_depth=50)

2. Scheduler marks worker as "pressured":
   - Stops dispatching new tasks
   - Continues receiving results from in-flight tasks

3. Worker load decreases:
   Worker -> Scheduler: BackpressureSignal(accepting_tasks=true, queue_depth=5)

4. Scheduler resumes dispatching to worker

CIRCUIT BREAKER (scheduler-side):
  IF worker fails to respond to heartbeat for > 5s:
    Mark worker as "unhealthy"
    Reassign all in-flight tasks to other workers
    Wait for reconnection

  IF worker consistently fails tasks (>50% failure rate over last 100 tasks):
    Mark worker as "degraded"
    Reduce dispatch rate to 10% of normal
    Alert operators
```

### 12.6 Multi-Tenant Fairness

The scheduler enforces per-tenant quotas to prevent noisy-neighbor problems:

```
TENANT QUOTAS:
  - max_concurrent_workflows: int (default: 1000)
  - max_concurrent_steps: int (default: 5000)
  - max_workflows_per_minute: int (default: 100)
  - monthly_cost_limit_usd: float (optional)

FAIR SCHEDULING:
  Each tenant gets a "virtual clock" that advances based on resource consumption.
  The scheduler processes steps from the tenant with the smallest virtual clock first.

  virtual_clock[tenant] += step_cost_weight

  WHERE step_cost_weight:
    inference step = 10
    io step = 1
    cpu step = 2
    human_in_the_loop = 0 (does not consume compute)
```

---

## 13. State Management

### 13.1 Design Philosophy

Foundry's state management departs from Temporal's event-sourced model in a critical way:

| Aspect | Temporal | Foundry |
|---|---|---|
| **State representation** | Append-only event history | Checkpointed graph state |
| **Replay mechanism** | Replay all events from start | Resume from latest checkpoint |
| **State size growth** | O(n) where n = number of events | O(1) per checkpoint + diffs |
| **Recovery time** | O(n) — must replay all events | O(1) — load latest checkpoint |
| **Large payload handling** | Stored inline in events | Offloaded to artifact store |

### 13.2 Checkpoint-Based State

Instead of an append-only event log, Foundry maintains **periodic snapshots of the execution graph state**. Each checkpoint captures:

```
Checkpoint {
  execution_id: UUID
  sequence_num: uint64             // Monotonically increasing
  step_id: string                  // Step that triggered this checkpoint
  graph_state: {
    nodes: map[StepId]NodeState
    edges: map[StepId]map[StepId]EdgeValue
    execution_metadata: {
      status: ExecutionStatus
      cost_spent_usd: float64
      elapsed_ms: uint64
      iteration_counts: map[StepId]uint32  // For agent loops
    }
  }
  timestamp: DateTime
}

NodeState {
  step_id: StepId
  status: StepStatus
  outputs: *OutputRef              // Inline (< 256KB) or artifact URI, nil if absent
  cost_usd: float64
  latency_ms: uint64
  attempt: uint32
  model_used: *string
  error: *Error
}

EdgeValue {
  from: StepId
  to: StepId
  data_ref: *DataRef               // Reference to data flowing on this edge
  satisfied: bool
}
```

### 13.3 Write-Ahead Log (WAL)

To ensure durability between checkpoints, Foundry uses a write-ahead log:

```
WAL Entry Structure:
  +----------+--------+--------+----------+----------+
  | seq_num  | type   | step_id| payload  | checksum |
  | (u64)    | (u8)   | (str)  | (bytes)  | (u32)    |
  +----------+--------+--------+----------+----------+

WAL Entry Types:
  0x01: STEP_STARTED      { step_id, worker_id, timestamp }
  0x02: STEP_COMPLETED    { step_id, outputs_ref, cost, latency }
  0x03: STEP_FAILED       { step_id, error, attempt }
  0x04: COST_UPDATED      { total_spent, delta }
  0x05: GRAPH_MUTATED     { mutation_type, affected_nodes }
  0x06: CHECKPOINT        { checkpoint_ref }

Recovery Protocol:
  1. Load latest checkpoint from checkpoint store
  2. Replay WAL entries after checkpoint's sequence_num
  3. Resume scheduling from reconstructed graph state
```

### 13.4 Checkpoint Strategy

Checkpoints are created based on configurable triggers:

```
Checkpoint Triggers:
  1. STEP_COMPLETION: After every N step completions (default: 5)
  2. COST_THRESHOLD: When cost increases by more than X% of budget (default: 10%)
  3. TIME_INTERVAL: Every T seconds of execution time (default: 30s)
  4. LOOP_ITERATION: After each iteration of an agent_loop
  5. EXPLICIT: When requested via API (for debugging)

Checkpoint Size Optimization:
  - Small payloads (< 256KB): stored inline in checkpoint
  - Large payloads (>= 256KB): stored in artifact store, referenced by URI
  - Incremental checkpoints: store only diff from previous checkpoint
  - Compaction: periodically merge incremental checkpoints into full snapshots
```

### 13.5 Artifact Store

Large payloads (model inputs/outputs, embeddings, documents) are stored in a content-addressed artifact store:

```
Artifact Storage Flow:

  Step completes with large output
       |
       v
  Compute SHA-256 hash of output
       |
       v
  Check if artifact with same hash exists
       |
  +----+----+
  |         |
  Yes       No
  |         |
  Reuse     Store in artifact backend
  ref       (local FS / S3 / GCS)
  |         |
  +----+----+
       |
       v
  Store artifact reference in step execution
  (URI: "artifact://sha256:abc123")
```

**Storage Backend Configuration:**

```yaml
# foundry.yaml

artifacts:
  backend: s3                      # local | s3 | gcs | azure_blob
  inline_threshold_bytes: 262144   # 256KB - below this, store inline

  s3:
    bucket: foundry-artifacts
    region: us-east-1
    prefix: artifacts/
    storage_class: STANDARD_IA     # Use Infrequent Access for cost savings

  local:
    path: /var/foundry/artifacts
    max_size_gb: 100
```

### 13.6 Serialization Format

Graph state and checkpoints use Protocol Buffers for serialization:

```protobuf
message GraphStateSnapshot {
  string execution_id = 1;
  uint64 sequence_num = 2;
  map<string, NodeState> nodes = 3;
  repeated Edge edges = 4;
  ExecutionMetadata metadata = 5;
  google.protobuf.Timestamp timestamp = 6;
}

message NodeState {
  string step_id = 1;
  StepStatus status = 2;
  oneof outputs {
    google.protobuf.Struct inline_outputs = 3;
    string artifact_uri = 4;
  }
  double cost_usd = 5;
  int64 latency_ms = 6;
  int32 attempt = 7;
  string model_used = 8;
  StepError error = 9;
}

message Edge {
  string from_step = 1;
  string to_step = 2;
  bool satisfied = 3;
  string data_ref = 4;
}

enum StepStatus {
  STEP_PENDING = 0;
  STEP_SCHEDULED = 1;
  STEP_RUNNING = 2;
  STEP_COMPLETED = 3;
  STEP_FAILED = 4;
  STEP_SKIPPED = 5;
  STEP_CANCELLED = 6;
  STEP_TIMED_OUT = 7;
}
```

### 13.7 Deterministic Replay

Replay is powered by the checkpoint and artifact store:

```
Replay Modes:

1. FULL REPLAY (from start):
   - Load initial graph state
   - For each step, use recorded outputs (from artifacts)
   - Verify execution path matches original
   - Useful for: regression testing, audit

2. PARTIAL REPLAY (from step):
   - Load checkpoint closest to (but before) target step
   - Re-execute from target step onwards
   - For model_call steps: can use recorded output (mock) or re-execute (live)
   - For tool_call steps: can use recorded output (mock) or re-execute (live)
   - Useful for: debugging, prompt iteration

3. DIVERGENT REPLAY:
   - Load checkpoint, modify inputs or step configuration
   - Execute with modifications
   - Compare original vs. replay outputs
   - Useful for: A/B testing, what-if analysis

API for Replay:
  POST /api/v1/executions/{id}/replay
  {
    "from_step_id": "generate_response",     // Optional
    "mode": "partial",                        // full | partial | divergent
    "mock_side_effects": true,               // Use recorded outputs
    "overrides": {                            // For divergent replay
      "generate_response": {
        "model": "claude-3-5-sonnet"          // Override model
      }
    }
  }
```

---

## 14. Non-Functional Requirements

### 14.1 Performance Targets

| Metric | Target | Measurement |
|---|---|---|
| **Step dispatch latency** | < 5ms p50, < 10ms p99 | Time from step becoming ready to worker receiving task |
| **Workflow submission latency** | < 50ms p99 | Time from API call to first step scheduled |
| **Checkpoint write latency** | < 20ms p99 | Time to persist checkpoint to storage |
| **WAL write latency** | < 2ms p99 | Time to append WAL entry |
| **Throughput (workflows/sec)** | 100K sustained | Workflow starts per second on reference hardware |
| **Throughput (steps/sec)** | 1M sustained | Step completions per second on reference hardware |
| **Concurrent workflows** | 10M | Maximum concurrent in-flight workflows |
| **API response time** | < 100ms p99 | All non-streaming API endpoints |

**Reference Hardware (for throughput targets):**
- Control plane: 8 vCPU, 32GB RAM, NVMe SSD
- PostgreSQL: 16 vCPU, 64GB RAM, io2 EBS
- 10 worker nodes: 4 vCPU, 16GB RAM each

### 14.2 Durability & Consistency

| Guarantee | Description |
|---|---|
| **At-least-once step execution** | Every step is executed at least once. Idempotent steps are safe to retry. |
| **Exactly-once effect** | For idempotent tools with deduplication keys, effects are applied exactly once. |
| **Durable state** | Workflow state survives process crashes, node failures, and restarts. |
| **Checkpoint consistency** | Checkpoints are atomic — partial writes are never visible. |
| **WAL durability** | WAL is fsync'd before acknowledging step completion. |
| **Artifact immutability** | Artifacts are content-addressed and never modified after creation. |

### 14.3 Availability

| Component | Target | Strategy |
|---|---|---|
| **Control Plane** | 99.95% | Active-passive failover (single binary mode); active-active with leader election (distributed mode) |
| **Worker Mesh** | 99.9% | Worker pool with automatic task reassignment on failure |
| **State Store** | 99.99% | PostgreSQL with streaming replication; S3 for artifacts |
| **API Gateway** | 99.95% | Stateless, horizontally scalable |

### 14.4 Scalability

| Dimension | Target | Strategy |
|---|---|---|
| **Horizontal scaling** | Linear to 100 nodes | Shard by tenant_id, execution_id |
| **Storage scaling** | Petabytes | Tiered storage (hot/warm/cold) with automatic migration |
| **Tenant count** | 10,000+ | Per-tenant resource isolation and quota enforcement |
| **Workflow definition count** | 100K per tenant | Indexed by name, version, tags |

### 14.5 Observability Requirements

| Signal | Export Format | Granularity |
|---|---|---|
| **Metrics** | Prometheus (pull) | Per-step, per-workflow, per-tenant, per-model |
| **Traces** | OpenTelemetry (OTLP push) | Distributed trace per workflow execution |
| **Logs** | Structured JSON (stdout) | Per-component with trace context correlation |
| **Cost** | Built-in dashboard + API | Real-time per-execution; aggregated per-tenant/model |

### 14.6 Compliance & Data Residency

| Requirement | Support |
|---|---|
| **Data encryption at rest** | AES-256 for state store and artifacts |
| **Data encryption in transit** | TLS 1.3 for all gRPC and HTTPS connections |
| **Data residency** | Configurable storage region for artifacts and state |
| **Audit logging** | Immutable audit log for all state-changing operations |
| **PII handling** | Configurable field-level encryption for sensitive inputs/outputs |
| **Retention policies** | Configurable per-tenant data retention and automatic purging |

---

## 15. Tech Stack Recommendations

### 15.1 Core Engine (Go)

| Component | Technology | Rationale |
|---|---|---|
| **Language** | Go | Memory safety, garbage collection with low-latency tuning, single binary compilation, same language as Temporal |
| **Async runtime** | goroutines | Native concurrency model, lightweight green threads, excellent performance |
| **gRPC framework** | grpc-go | Standard Go gRPC implementation, supports bidirectional streaming |
| **HTTP framework** | net/http + Chi | Standard library HTTP with Chi router for composable middleware, gRPC-Gateway compatible |
| **Serialization** | protobuf + encoding/json | Protobuf for internal state, JSON for API convenience |
| **YAML parsing** | gopkg.in/yaml.v3 | Standard Go YAML parser |
| **Expression engine** | Custom (participle parser) | Lightweight expression language for conditions and templates |
| **Embedded DB** | modernc.org/sqlite | Pure Go SQLite, zero-CGO embedded storage for single binary mode |

### 15.2 Storage Layer

| Use Case | Primary | Alternative |
|---|---|---|
| **Graph state & metadata** | PostgreSQL 16+ | SQLite (dev), CockroachDB (multi-region) |
| **WAL** | Local file system (NVMe) | PostgreSQL (distributed) |
| **Checkpoints** | PostgreSQL (hot), S3 (warm) | GCS, Azure Blob, MinIO |
| **Artifacts** | S3 | GCS, Azure Blob, local filesystem |
| **Cost ledger** | PostgreSQL | ClickHouse (analytics at scale) |
| **Metrics** | Prometheus | VictoriaMetrics, Mimir |

### 15.3 SDK Languages

| Language | Package Manager | Async Model | Version |
|---|---|---|---|
| **Python** | pip / conda | asyncio | 3.10+ |
| **TypeScript** | npm | Promise / async-await | Node 18+, Deno, Bun |
| **Go** | go modules | goroutines | 1.21+ |

### 15.4 DevOps & Deployment

| Concern | Technology |
|---|---|
| **Container** | Docker (multi-stage build, distroless base) |
| **Orchestration** | Kubernetes with Helm chart |
| **CI/CD** | GitHub Actions |
| **Binary distribution** | GitHub Releases (Linux, macOS, Windows) |
| **Package managers** | Homebrew (macOS), apt/yum (Linux), go install |
| **Documentation** | Docusaurus |
| **API documentation** | buf.build (protobuf), Swagger/OpenAPI (REST) |

### 15.5 Build & Release

```
Build Matrix:
  - linux/amd64 (primary)
  - linux/arm64 (ARM servers, Apple Silicon via Rosetta)
  - darwin/amd64
  - darwin/arm64 (Apple Silicon native)
  - windows/amd64

Release Artifacts:
  - Single binary: foundry-{version}-{os}-{arch}.tar.gz
  - Docker image: ghcr.io/foundry-ai/foundry:{version}
  - Helm chart: foundry-{version}.tgz
  - Python SDK: foundry-sdk on PyPI
  - TypeScript SDK: @foundry/sdk on npm
  - Go SDK: github.com/foundry-ai/foundry/pkg/sdk
```

---

## 16. Security Model

### 16.1 Authentication

#### API Key Authentication

```
Header: Authorization: Bearer fdy_<base64_encoded_key>

Key Format: fdy_<tenant_id>_<random_32_bytes_base64>

Key Lifecycle:
  - Created via API or CLI
  - Scoped to a single tenant
  - Optional expiration date
  - Revocable immediately
  - Last-used timestamp tracked
```

#### JWT Authentication (for SSO integration)

```
Header: Authorization: Bearer <jwt_token>

JWT Claims:
  {
    "sub": "user-123",
    "tenant_id": "team-alpha",
    "roles": ["admin", "workflow_author"],
    "iat": 1705334400,
    "exp": 1705420800,
    "iss": "https://auth.foundry.dev"
  }

JWT Verification:
  - RS256 or ES256 signatures
  - JWKS endpoint for key rotation
  - Configurable issuer and audience
```

### 16.2 Authorization (RBAC)

#### Roles

| Role | Permissions |
|---|---|
| **tenant_admin** | Full access to all resources within tenant. Manage users, API keys, quotas. |
| **workflow_admin** | Create, update, delete workflow definitions. Start, cancel, replay executions. |
| **workflow_author** | Create and update workflow definitions. Start executions. |
| **workflow_operator** | Start, cancel, pause, resume executions. View all resources. |
| **workflow_viewer** | Read-only access to workflow definitions, executions, and cost data. |
| **worker_admin** | Register and manage workers and tools. |

#### Permission Matrix

```
Resource              | tenant_admin | workflow_admin | workflow_author | operator | viewer
----------------------|-------------|---------------|----------------|----------|-------
workflow_definitions  |    CRUD     |     CRUD      |      CRU       |    R     |   R
executions            |    CRUD     |     CRUD      |      CR        |   CRUD   |   R
step_executions       |     R       |      R        |       R        |    R     |   R
cost_data             |     R       |      R        |       R        |    R     |   R
workers               |    CRUD     |      R        |       R        |    R     |   R
tools                 |    CRUD     |     CRUD      |      CR        |    R     |   R
api_keys              |    CRUD     |      -        |       -        |    -     |   -
tenant_settings       |    CRUD     |      -        |       -        |    -     |   -
audit_log             |     R       |      R        |       -        |    R     |   -
```

### 16.3 Multi-Tenancy Isolation

```
Isolation Layers:

1. DATA ISOLATION:
   - Every database query includes tenant_id in WHERE clause
   - Row-level security (RLS) enforced at PostgreSQL level
   - Artifact store uses tenant-specific prefixes (s3://bucket/tenant-id/...)
   - No cross-tenant data access is possible through any API

2. COMPUTE ISOLATION:
   - Per-tenant worker pools (optional, for Enterprise tier)
   - Shared worker pools with per-tenant task quotas (default)
   - Per-tenant rate limiting on API endpoints

3. NETWORK ISOLATION (Enterprise):
   - Dedicated VPC endpoints per tenant
   - Private link / VPC peering for worker communication
   - Tenant-specific TLS certificates

4. COST ISOLATION:
   - Per-tenant cost budgets (monthly/quarterly)
   - Per-tenant cost dashboards
   - Alert on budget thresholds
```

### 16.4 Secrets Management

Workflow definitions often reference secrets (API keys for model providers, tool credentials):

```yaml
# Secrets are referenced by name, never stored in workflow definitions
steps:
  - id: call_openai
    type: model_call
    model: gpt-4o
    provider_config:
      api_key: "{secret.OPENAI_API_KEY}"  # Resolved at runtime

# Secrets are stored encrypted in Foundry's secret store
# or fetched from external secret managers
```

**Secret Storage Options:**

| Option | Description | Use Case |
|---|---|---|
| **Built-in** | AES-256 encrypted in PostgreSQL | Simple deployments |
| **Vault** | HashiCorp Vault integration | Enterprise, compliance |
| **AWS Secrets Manager** | AWS-native secret storage | AWS deployments |
| **K8s Secrets** | Kubernetes secret references | K8s deployments |
| **Environment Variables** | Injected at worker startup | Development |

### 16.5 Data Encryption

```
Encryption Architecture:

AT REST:
  - Database: PostgreSQL TDE or application-level encryption
  - Artifacts: S3 server-side encryption (SSE-S3 or SSE-KMS)
  - Checkpoints: AES-256-GCM with per-tenant keys
  - WAL: Encrypted with per-instance key

IN TRANSIT:
  - All gRPC: TLS 1.3 (mutual TLS for worker connections)
  - All HTTPS: TLS 1.3
  - Worker-to-Scheduler: mTLS with certificate rotation

KEY MANAGEMENT:
  - Master key stored in KMS (AWS KMS, GCP KMS, or HashiCorp Vault)
  - Per-tenant data encryption keys (DEKs) derived from master key
  - Key rotation without downtime (re-encryption in background)
```

### 16.6 Audit Logging

All state-changing operations are recorded in an immutable audit log:

```sql
CREATE TABLE audit_log (
    id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id       UUID NOT NULL,
    actor           TEXT NOT NULL,          -- User ID or API key ID
    action          TEXT NOT NULL,          -- e.g., "workflow.create", "execution.cancel"
    resource_type   TEXT NOT NULL,          -- e.g., "workflow_definition", "execution"
    resource_id     TEXT NOT NULL,
    details         JSONB NOT NULL DEFAULT '{}',
    ip_address      INET,
    user_agent      TEXT,
    timestamp       TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- Audit log is append-only (no UPDATE or DELETE permissions granted)
CREATE INDEX idx_audit_tenant_time ON audit_log(tenant_id, timestamp DESC);
CREATE INDEX idx_audit_resource ON audit_log(resource_type, resource_id);
```

---

## 17. Deployment Architecture

### 17.1 Single Binary Mode

For development, testing, and small teams (< 100 workflows/sec):

```
foundry server --mode standalone

                    +---------------------------------+
                    |         FOUNDRY BINARY          |
                    |                                 |
                    |  +----------+  +----------+    |
                    |  | API      |  | Graph    |    |
                    |  | Gateway  |  | Engine   |    |
                    |  +----------+  +----------+    |
                    |                                 |
                    |  +----------+  +----------+    |
                    |  | Scheduler|  | Cost     |    |
                    |  |          |  | Controller|   |
                    |  +----------+  +----------+    |
                    |                                 |
                    |  +----------+  +----------+    |
                    |  | Worker   |  | Embedded |    |
                    |  | Runtime  |  | SQLite   |    |
                    |  +----------+  +----------+    |
                    |                                 |
                    |  Ports: 8080 (gRPC/REST)        |
                    |         8081 (metrics)          |
                    |         8082 (Web UI)           |
                    +---------------------------------+
```

**Configuration (foundry.yaml):**

```yaml
server:
  mode: standalone
  grpc_port: 8080
  metrics_port: 8081
  ui_port: 8082

storage:
  backend: sqlite
  path: ./foundry-data/foundry.db

artifacts:
  backend: local
  path: ./foundry-data/artifacts

worker:
  embedded: true
  resource_classes:
    - inference
    - io
    - cpu
  max_concurrent_tasks: 20

logging:
  level: info
  format: json
```

### 17.2 Distributed Mode

For production deployments (100-100K workflows/sec):

```
                                LOAD BALANCER
                                     |
                    +----------------+----------------+
                    |                                  |
            +-------v-------+                 +-------v-------+
            | API Gateway   |                 | API Gateway   |
            | (replica 1)   |                 | (replica 2)   |
            +-------+-------+                 +-------+-------+
                    |                                  |
                    +----------------+----------------+
                                     |
                    +----------------v----------------+
                    |        CONTROL PLANE            |
                    |     (leader-elected)             |
                    |                                  |
                    |  Graph Engine + Scheduler        |
                    |  + Cost Controller               |
                    +-------+--------+--------+-------+
                            |        |        |
                   +--------+  +-----+--+  +--+--------+
                   |           |         |  |           |
            +------v-----+ +--v-------+ +--v----------+
            | PostgreSQL | | S3       | | Worker Pool  |
            | (primary + | | Artifacts| | (auto-scale) |
            |  replica)  | |          | |              |
            +------------+ +----------+ | +----------+ |
                                        | | Worker 1 | |
                                        | | Worker 2 | |
                                        | | Worker N | |
                                        | +----------+ |
                                        +--------------+
```

### 17.3 Kubernetes Deployment

**Helm Values (values.yaml):**

```yaml
# Foundry Helm Chart - values.yaml

replicaCount:
  controlPlane: 3
  apiGateway: 2
  workerDefault: 5
  workerInference: 2
  workerIo: 3

image:
  repository: ghcr.io/foundry-ai/foundry
  tag: "0.1.0"
  pullPolicy: IfNotPresent

controlPlane:
  resources:
    requests:
      cpu: "2"
      memory: "4Gi"
    limits:
      cpu: "4"
      memory: "8Gi"
  leaderElection:
    enabled: true
    leaseDuration: 15s
    renewDeadline: 10s

apiGateway:
  resources:
    requests:
      cpu: "1"
      memory: "2Gi"
    limits:
      cpu: "2"
      memory: "4Gi"
  autoscaling:
    enabled: true
    minReplicas: 2
    maxReplicas: 10
    targetCPUUtilization: 70

workers:
  default:
    resourceClasses: ["cpu"]
    resources:
      requests:
        cpu: "2"
        memory: "4Gi"
    autoscaling:
      enabled: true
      minReplicas: 3
      maxReplicas: 20
      targetCPUUtilization: 75

  inference:
    resourceClasses: ["inference", "gpu"]
    resources:
      requests:
        cpu: "4"
        memory: "16Gi"
        nvidia.com/gpu: 1
    autoscaling:
      enabled: true
      minReplicas: 1
      maxReplicas: 5
    tolerations:
      - key: "nvidia.com/gpu"
        operator: "Exists"
        effect: "NoSchedule"

  io:
    resourceClasses: ["io"]
    resources:
      requests:
        cpu: "1"
        memory: "2Gi"
    autoscaling:
      enabled: true
      minReplicas: 2
      maxReplicas: 15

storage:
  postgresql:
    enabled: true
    primary:
      resources:
        requests:
          cpu: "4"
          memory: "16Gi"
          storage: "100Gi"
    readReplicas:
      replicaCount: 2
    auth:
      existingSecret: "foundry-postgres-credentials"

  artifacts:
    backend: "s3"
    s3:
      bucket: "foundry-artifacts-prod"
      region: "us-east-1"
      existingSecret: "foundry-s3-credentials"

monitoring:
  prometheus:
    enabled: true
    serviceMonitor:
      enabled: true
  grafana:
    dashboards:
      enabled: true

ingress:
  enabled: true
  className: "nginx"
  hosts:
    - host: foundry.internal.example.com
      paths:
        - path: /
          pathType: Prefix
  tls:
    - secretName: foundry-tls
      hosts:
        - foundry.internal.example.com
```

### 17.4 Foundry Cloud Architecture

For teams that prefer fully managed infrastructure:

```
                        FOUNDRY CLOUD
  +----------------------------------------------------------+
  |                                                          |
  |   Per-Tenant Isolation                                   |
  |   +-------------------+  +-------------------+          |
  |   | Tenant A          |  | Tenant B          |          |
  |   |                   |  |                   |          |
  |   | Dedicated control |  | Shared control    |          |
  |   | plane (Enterprise)|  | plane (Standard)  |          |
  |   | Dedicated workers |  | Shared workers    |          |
  |   | Private VPC       |  | Multi-tenant      |          |
  |   +-------------------+  +-------------------+          |
  |                                                          |
  |   Shared Infrastructure                                  |
  |   +-------------------+  +-------------------+          |
  |   | Global API        |  | Billing &         |          |
  |   | Gateway           |  | Cost Attribution  |          |
  |   +-------------------+  +-------------------+          |
  |                                                          |
  +----------------------------------------------------------+

Pricing Tiers:
  Starter:    $0/month     10K step executions/month included
  Pro:        $50/month    500K step executions/month included
  Business:   $200/month   5M step executions/month included
  Enterprise: Custom       Dedicated infrastructure, SLA, support
```

---

## 18. Testing Strategy

### 18.1 Testing Pyramid

```
                          +---+
                         / E2E \
                        / Tests  \
                       /  (10%)   \
                      +------------+
                     / Integration  \
                    /    Tests       \
                   /     (30%)       \
                  +------------------+
                 /     Unit Tests     \
                /       (60%)         \
               +----------------------+
```

### 18.2 Unit Testing

#### Core Engine Unit Tests

```go
// Go unit tests for Graph Engine

package engine

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDAGCycleDetection(t *testing.T) {
	graph := NewExecutionGraph()
	graph.AddStep("a", StepTypeToolCall)
	graph.AddStep("b", StepTypeModelCall)
	graph.AddStep("c", StepTypeToolCall)

	graph.AddDependency("b", "a") // b depends on a
	graph.AddDependency("c", "b") // c depends on b

	// This should fail: cycle
	err := graph.AddDependency("a", "c")
	require.Error(t, err)
	assert.Equal(t, "CYCLE_DETECTED", err.(*GraphError).Code)
}

func TestReadyStepIdentification(t *testing.T) {
	graph := NewExecutionGraph()
	graph.AddStep("a", StepTypeToolCall)
	graph.AddStep("b", StepTypeModelCall)
	graph.AddStep("c", StepTypeToolCall)
	graph.AddStep("d", StepTypeModelCall)

	graph.AddDependency("c", "a")
	graph.AddDependency("c", "b")
	graph.AddDependency("d", "c")

	// Initially, a and b should be ready (no dependencies)
	ready := graph.GetReadySteps()
	assert.Len(t, ready, 2)
	assert.Contains(t, ready, "a")
	assert.Contains(t, ready, "b")

	// After a completes, only b is still pending; c still waits for b
	graph.MarkCompleted("a")
	ready = graph.GetReadySteps()
	assert.Len(t, ready, 1) // just b

	// After b completes, c becomes ready
	graph.MarkCompleted("b")
	ready = graph.GetReadySteps()
	assert.Len(t, ready, 1)
	assert.Contains(t, ready, "c")
}

func TestCostBudgetEnforcement(t *testing.T) {
	controller := NewCostController(CostBudget{
		MaxUSD:         0.50,
		OnExceed:       OnExceedDowngradeModel,
		AlertAtPct:     80,
		FallbackModels: []string{"gpt-4o-mini"},
	})

	// Record some costs
	controller.RecordCost("step-1", 0.10)
	controller.RecordCost("step-2", 0.15)
	assert.Equal(t, 0.25, controller.Remaining())

	// Check if a model call should be downgraded
	decision := controller.CheckBudget("gpt-4o", 0.30)
	assert.Equal(t, BudgetDecisionDowngradeModel, decision.Action)
	assert.Equal(t, "gpt-4o-mini", decision.FallbackModel)

	// After alert threshold
	controller.RecordCost("step-3", 0.15)
	assert.True(t, controller.AlertTriggered())
}

func TestExpressionEvaluation(t *testing.T) {
	engine := NewExpressionEngine()
	context := map[string]any{
		"classify_ticket": map[string]any{
			"confidence": 0.65,
			"urgency":    "normal",
			"category":   "billing",
		},
		"input": map[string]any{
			"ticket_text": "I need help with my bill",
		},
	}

	result, err := engine.Evaluate("classify_ticket.confidence < 0.7", context)
	require.NoError(t, err)
	assert.True(t, result)

	result, err = engine.Evaluate(`classify_ticket.urgency == "critical"`, context)
	require.NoError(t, err)
	assert.False(t, result)

	result, err = engine.Evaluate(`classify_ticket.confidence < 0.7 OR classify_ticket.urgency == "critical"`, context)
	require.NoError(t, err)
	assert.True(t, result)

	result, err = engine.Evaluate(`classify_ticket.category CONTAINS "bill"`, context)
	require.NoError(t, err)
	assert.True(t, result)
}

func TestTemplateInterpolation(t *testing.T) {
	engine := NewTemplateEngine()
	context := map[string]any{
		"input":  map[string]any{"name": "Alice"},
		"step_a": map[string]any{"result": "Hello"},
	}

	result, err := engine.Render("User {input.name} received: {step_a.result}", context)
	require.NoError(t, err)
	assert.Equal(t, "User Alice received: Hello", result)
}
```

#### Scheduler Unit Tests

```go
package scheduler

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestPlacementScoreResourceClassMatch(t *testing.T) {
	worker := &Worker{
		ID:               "w1",
		PrimaryClass:     ResourceClassInference,
		SecondaryClasses: []ResourceClass{ResourceClassCPU},
	}

	inferenceStep := &Step{ResourceClass: ResourceClassInference}
	ioStep := &Step{ResourceClass: ResourceClassIO}

	scoreMatch := ComputePlacementScore(worker, inferenceStep, DefaultContext())
	scoreNoMatch := ComputePlacementScore(worker, ioStep, DefaultContext())

	assert.Greater(t, scoreMatch, scoreNoMatch)
}

func TestBackpressureRemovesWorkerFromCandidates(t *testing.T) {
	s := NewScheduler()
	s.RegisterWorker(newWorker("w1", []ResourceClass{ResourceClassIO}))
	s.RegisterWorker(newWorker("w2", []ResourceClass{ResourceClassIO}))

	// w1 signals backpressure
	s.HandleBackpressure("w1", false)

	candidates := s.GetEligibleWorkers(ResourceClassIO)
	assert.Len(t, candidates, 1)
	assert.Equal(t, "w2", candidates[0].ID)
}

func TestTenantFairness(t *testing.T) {
	s := NewScheduler()

	// Tenant A submits 100 steps, Tenant B submits 10
	for i := 0; i < 100; i++ {
		s.Enqueue(newStep(fmt.Sprintf("a-%d", i), "tenant-a"))
	}
	for i := 0; i < 10; i++ {
		s.Enqueue(newStep(fmt.Sprintf("b-%d", i), "tenant-b"))
	}

	// First 20 dispatched steps should interleave between tenants
	dispatched := make([]string, 0, 20)
	for i := 0; i < 20; i++ {
		step := s.Dequeue()
		dispatched = append(dispatched, step.TenantID)
	}

	tenantBCount := 0
	for _, tid := range dispatched {
		if tid == "tenant-b" {
			tenantBCount++
		}
	}

	// Both tenants should get fair share (not all tenant-a first)
	assert.GreaterOrEqual(t, tenantBCount, 5, "Tenant B should get at least 5 of first 20 slots")
}
```

### 18.3 Integration Testing

#### API Integration Tests

```python
# Python integration tests using pytest
import pytest
from foundry import Client

@pytest.fixture
async def client():
    """Create a client connected to a test Foundry server."""
    client = Client(endpoint="localhost:8080", tenant_id="test-tenant")
    yield client
    await client.close()

@pytest.mark.asyncio
async def test_workflow_lifecycle(client):
    """Test complete workflow lifecycle: create, execute, complete."""
    # Create workflow definition
    workflow_def = await client.deploy_workflow_yaml("""
        name: test-workflow
        version: "1.0"
        timeout: 10s
        steps:
          - id: step_a
            type: tool_call
            tool: echo
            inputs:
              message: "{input.greeting}"
          - id: step_b
            type: tool_call
            tool: echo
            inputs:
              message: "Received: {step_a.output}"
            depends_on: [step_a]
    """)
    assert workflow_def.name == "test-workflow"

    # Start execution
    execution = await client.start_execution(
        "test-workflow",
        inputs={"greeting": "Hello, Foundry!"},
    )
    assert execution.status == "running"

    # Wait for completion
    result = await client.wait_for_completion(execution.id, timeout=10)
    assert result.status == "completed"

    # Verify step outputs
    steps = await client.list_step_executions(execution.id)
    assert len(steps) == 2
    assert steps[0].step_id == "step_a"
    assert steps[0].status == "completed"

@pytest.mark.asyncio
async def test_cost_budget_enforcement(client):
    """Test that cost budget terminates execution when exceeded."""
    await client.deploy_workflow_yaml("""
        name: expensive-workflow
        version: "1.0"
        cost_budget:
          max_usd: 0.001
          on_exceed: terminate
        timeout: 30s
        steps:
          - id: expensive_call
            type: model_call
            model: gpt-4o
            prompt_template: "Write a 5000-word essay about AI"
    """)

    execution = await client.start_execution(
        "expensive-workflow",
        inputs={},
    )

    result = await client.wait_for_completion(execution.id, timeout=30)
    assert result.status == "failed"
    assert "budget_exceeded" in result.error.code

@pytest.mark.asyncio
async def test_human_in_the_loop(client):
    """Test HITL gate pauses and resumes workflow."""
    await client.deploy_workflow_yaml("""
        name: hitl-workflow
        version: "1.0"
        timeout: 60s
        steps:
          - id: generate
            type: tool_call
            tool: echo
            inputs:
              message: "Draft content"
          - id: review
            type: human_in_the_loop
            prompt: "Please review: {generate.output}"
            timeout: 30s
            depends_on: [generate]
          - id: publish
            type: tool_call
            tool: echo
            inputs:
              message: "Publishing: {review.approved}"
            depends_on: [review]
    """)

    execution = await client.start_execution("hitl-workflow", inputs={})

    # Wait for workflow to pause at HITL gate
    await asyncio.sleep(2)
    status = await client.get_execution(execution.id)
    assert status.status == "paused"

    # Submit human input
    await client.submit_human_input(
        execution.id,
        step_id="review",
        input={"approved": True, "comments": "Looks good!"},
    )

    # Wait for completion
    result = await client.wait_for_completion(execution.id, timeout=10)
    assert result.status == "completed"

@pytest.mark.asyncio
async def test_replay_from_step(client):
    """Test replay from a specific step."""
    # First, run a workflow to completion
    execution = await client.start_execution("test-workflow", inputs={"greeting": "Hi"})
    result = await client.wait_for_completion(execution.id, timeout=10)
    assert result.status == "completed"

    # Replay from step_b
    replay = await client.replay_execution(
        execution.id,
        from_step_id="step_b",
        mock_side_effects=True,
    )
    replay_result = await client.wait_for_completion(replay.id, timeout=10)
    assert replay_result.status == "completed"
```

### 18.4 Deterministic Replay Testing

```go
// Replay-based regression testing
func TestDeterministicReplay(t *testing.T) {
	engine := NewFoundryEngineTest()

	// Record an execution
	recording, err := engine.ExecuteAndRecord(workflow, inputs)
	require.NoError(t, err)
	assert.Equal(t, StatusCompleted, recording.Status)

	// Replay with recorded outputs
	replay, err := engine.Replay(recording.ID, ReplayConfig{
		Mode:            ReplayModeFull,
		MockSideEffects: true,
	})
	require.NoError(t, err)

	// Verify replay produces identical graph traversal
	assert.Equal(t, recording.StepOrder, replay.StepOrder)
	assert.Equal(t, recording.FinalOutputs, replay.FinalOutputs)
	assert.Equal(t, recording.TotalCost, replay.TotalCost)
}
```

### 18.5 Chaos Engineering

```yaml
# Chaos test scenarios

- name: worker_crash_recovery
  description: Terminate a worker mid-execution and verify task reassignment
  steps:
    - start_workflow: long-running-pipeline
    - wait_for_step: step_3 (running)
    - terminate_worker: worker-1 (hosting step_3)
    - assert: step_3 is reassigned to another worker within 5s
    - assert: workflow completes successfully

- name: control_plane_failover
  description: Terminate the leader control plane and verify failover
  steps:
    - start_workflows: 100 concurrent
    - terminate_pod: foundry-control-plane-0 (leader)
    - assert: new leader elected within 15s
    - assert: all 100 workflows complete within expected time
    - assert: no duplicate step executions

- name: database_latency_spike
  description: Inject latency into PostgreSQL and verify graceful degradation
  steps:
    - start_workflows: 50 concurrent
    - inject_latency: postgresql (500ms per query)
    - assert: workflows continue executing (slower)
    - assert: no data corruption
    - remove_latency
    - assert: throughput recovers within 30s

- name: budget_exhaustion_under_load
  description: Verify budget enforcement under high concurrency
  steps:
    - start_workflows: 1000 concurrent (each with $0.10 budget)
    - assert: no workflow exceeds its budget by more than 1 step cost
    - assert: cost ledger is consistent (sum matches)

- name: network_partition
  description: Simulate network partition between control plane and workers
  steps:
    - start_workflows: 20 concurrent
    - partition_network: control_plane <-> worker_pool
    - assert: in-flight tasks continue on workers (local execution)
    - assert: scheduler detects disconnection within 5s
    - heal_partition
    - assert: workers reconnect and report results
    - assert: all workflows complete
```

### 18.6 SDK Testing Framework

```python
# foundry.testing module

from foundry.testing import LocalRunner, MockModelProvider, assert_workflow

class TestCustomerSupportAgent:
    """Test suite for the customer support agent workflow."""

    @pytest.fixture
    def runner(self):
        runner = LocalRunner()
        runner.register_model_provider(MockModelProvider({
            "gpt-4o-mini": lambda prompt: {
                "category": "billing",
                "urgency": "normal",
                "confidence": 0.9,
            },
            "gpt-4o": lambda prompt: {
                "content": "Thank you for reaching out. Here is how to resolve your billing issue..."
            },
        }))
        runner.register_tool("knowledge_base_search", lambda inputs: {
            "results": [{"title": "Billing FAQ", "content": "...", "score": 0.95}]
        })
        runner.register_tool("ticketing_system.reply", lambda inputs: {"sent": True})
        return runner

    @pytest.mark.asyncio
    async def test_normal_flow(self, runner):
        result = await runner.run(support_workflow, {
            "ticket_text": "My bill seems too high",
            "ticket_id": "T-123",
        })
        assert_workflow(result).completed()
        assert_workflow(result).cost_under(0.50)
        assert_workflow(result).step("classify_ticket").used_model("gpt-4o-mini")
        assert_workflow(result).step("generate_response").used_model("gpt-4o")
        assert_workflow(result).step("human_review").was_skipped()

    @pytest.mark.asyncio
    async def test_escalation_flow(self, runner):
        runner.override_model("gpt-4o-mini", lambda prompt: {
            "category": "billing",
            "urgency": "critical",
            "confidence": 0.3,
        })
        result = await runner.run(support_workflow, {
            "ticket_text": "Unauthorized charge on my account!",
            "ticket_id": "T-456",
        })
        assert_workflow(result).step("human_review").was_executed()
        assert_workflow(result).status_is("paused")
```

---

## 19. Milestones & Phases

### Phase 1: Foundation (Months 1-3) — MVP

**Goal:** Working single-binary with core workflow execution, Python SDK, and basic observability.

| Milestone | Deliverable | Week |
|---|---|---|
| M1.1 | Go project scaffold, CI/CD, basic gRPC server | Week 1-2 |
| M1.2 | YAML workflow parser and DAG builder | Week 2-3 |
| M1.3 | Graph engine with dependency resolution and state machine | Week 3-5 |
| M1.4 | Push-based scheduler with single resource class | Week 5-7 |
| M1.5 | tool_call step type with embedded worker | Week 7-8 |
| M1.6 | model_call step type with OpenAI adapter | Week 8-9 |
| M1.7 | SQLite state store with WAL and checkpoints | Week 9-10 |
| M1.8 | Python SDK (workflow definition + submission + polling) | Week 10-11 |
| M1.9 | REST API via gRPC-Gateway | Week 11 |
| M1.10 | Prometheus metrics endpoint | Week 11-12 |
| M1.11 | Single binary build and smoke tests | Week 12 |
| M1.12 | Getting started documentation and quickstart guide | Week 12 |

**MVP Exit Criteria:**
- [ ] User can define a 5-step workflow in YAML
- [ ] Workflow executes correctly with model_call and tool_call steps
- [ ] Step dispatch latency < 10ms (p99) measured in benchmarks
- [ ] Cost tracking records per-step cost for model calls
- [ ] Python SDK can submit, poll, and retrieve execution results
- [ ] Single binary starts in < 2 seconds with no external dependencies
- [ ] Automated test suite with > 80% code coverage

### Phase 2: Differentiation (Months 4-6) — Beta

**Goal:** Ship the features that differentiate Foundry from Temporal and Hatchet.

| Milestone | Deliverable | Week |
|---|---|---|
| M2.1 | Cost budget enforcement with model fallback routing | Week 13-14 |
| M2.2 | Human-in-the-loop step type | Week 14-15 |
| M2.3 | Agent loop step type with exit conditions | Week 15-17 |
| M2.4 | Conditional branching and expression engine | Week 17-18 |
| M2.5 | Latency-aware multi-resource-class scheduling | Week 18-20 |
| M2.6 | TypeScript SDK | Week 20-21 |
| M2.7 | PostgreSQL storage backend | Week 21-22 |
| M2.8 | Artifact store (S3 integration) | Week 22-23 |
| M2.9 | Deterministic replay (full and partial) | Week 23-24 |
| M2.10 | Multi-tenant isolation (data + compute quotas) | Week 24-25 |
| M2.11 | Anthropic and Cohere model adapters | Week 25 |
| M2.12 | Web UI MVP (workflow list + DAG view + cost dashboard) | Week 25-26 |

**Beta Exit Criteria:**
- [ ] Cost budget enforcement demonstrated with real LLM API calls
- [ ] Agent loop executes and exits correctly based on model output
- [ ] Human-in-the-loop pauses and resumes via API
- [ ] Latency-aware scheduling routes inference steps to GPU workers
- [ ] TypeScript SDK feature-complete
- [ ] Replay from arbitrary step produces correct results
- [ ] Multi-tenant isolation prevents cross-tenant data access
- [ ] 10+ beta users actively testing
- [ ] Web UI shows real-time workflow DAG with step status

### Phase 3: Production (Months 7-9) — GA

**Goal:** Production-ready with Kubernetes deployment, security, and enterprise features.

| Milestone | Deliverable | Week |
|---|---|---|
| M3.1 | Kubernetes Helm chart with HPA | Week 27-28 |
| M3.2 | Distributed mode with leader election | Week 28-30 |
| M3.3 | RBAC and JWT authentication | Week 30-31 |
| M3.4 | Secrets management (Vault integration) | Week 31-32 |
| M3.5 | Parallel fan-out/fan-in with dynamic fan-out | Week 32-33 |
| M3.6 | Workflow versioning with in-flight pinning | Week 33-34 |
| M3.7 | A/B model routing | Week 34-35 |
| M3.8 | Token streaming via WebSocket | Week 35-36 |
| M3.9 | Chaos testing suite | Week 36-37 |
| M3.10 | Performance benchmarks and optimization | Week 37-38 |
| M3.11 | Comprehensive documentation site | Week 38-39 |
| M3.12 | GA release with migration guide | Week 39 |

**GA Exit Criteria:**
- [ ] Sustained 100K workflows/sec on reference hardware
- [ ] Zero-downtime upgrades demonstrated
- [ ] Security audit completed (RBAC, encryption, multi-tenancy)
- [ ] Kubernetes deployment tested at scale (100+ pods)
- [ ] 50+ production users
- [ ] API backward compatibility guarantees published
- [ ] SLA documentation for Foundry Cloud

### Phase 4: Growth (Months 10-18) — Scale

| Milestone | Deliverable | Timeline |
|---|---|---|
| M4.1 | Foundry Cloud launch (managed service) | Month 10-11 |
| M4.2 | Go SDK | Month 11 |
| M4.3 | Java/Kotlin SDK | Month 12 |
| M4.4 | Sub-workflow composition | Month 12-13 |
| M4.5 | Speculative execution | Month 13-14 |
| M4.6 | Cross-workflow communication (signals) | Month 14-15 |
| M4.7 | Visual workflow builder | Month 15-16 |
| M4.8 | Workflow template marketplace | Month 16-17 |
| M4.9 | Multi-region deployment | Month 17-18 |
| M4.10 | Enterprise on-prem installer | Month 18 |

---

## 20. Success Metrics & KPIs

### 20.1 Product Metrics

| Metric | Target (6 months) | Target (12 months) | Target (18 months) |
|---|---|---|---|
| **GitHub Stars** | 2,000 | 8,000 | 20,000 |
| **Docker Pulls** | 10,000 | 100,000 | 1,000,000 |
| **PyPI Downloads (weekly)** | 500 | 5,000 | 20,000 |
| **npm Downloads (weekly)** | 200 | 2,000 | 10,000 |
| **Active Contributors** | 10 | 50 | 150 |
| **Discord/Slack Community** | 200 | 1,500 | 5,000 |

### 20.2 Technical Metrics

| Metric | Target | Measurement Method |
|---|---|---|
| **Step dispatch latency (p50)** | < 5ms | Built-in Prometheus metrics |
| **Step dispatch latency (p99)** | < 10ms | Built-in Prometheus metrics |
| **Workflow throughput** | 100K/sec | Benchmark suite on reference hardware |
| **Checkpoint write latency** | < 20ms | Built-in metrics |
| **Crash recovery time** | < 5 seconds | Chaos testing |
| **Worker reconnection time** | < 3 seconds | Chaos testing |
| **Test coverage (core engine)** | > 85% | CI/CD pipeline |
| **Test coverage (SDKs)** | > 80% | CI/CD pipeline |

### 20.3 Business Metrics

| Metric | Target (6 months) | Target (12 months) | Target (18 months) |
|---|---|---|---|
| **Foundry Cloud signups** | N/A (not launched) | 200 | 2,000 |
| **Foundry Cloud MRR** | N/A | $10,000 | $100,000 |
| **Enterprise contracts** | 0 | 3 | 15 |
| **Enterprise ARR** | $0 | $150,000 | $1,500,000 |
| **Total ARR** | $0 | $270,000 | $2,700,000 |

### 20.4 Adoption Funnel

```
Awareness     -->  Visit docs site / GitHub page
                   KPI: Unique visitors / month
                   Target: 50K at 12 months

Interest      -->  Star repo / join community
                   KPI: Stars + community members
                   Target: 8K + 1.5K at 12 months

Evaluation    -->  Download + run quickstart
                   KPI: Docker pulls / quickstart completions
                   Target: 100K pulls at 12 months

Adoption      -->  Deploy to staging/production
                   KPI: Active deployments (phone-home telemetry, opt-in)
                   Target: 500 at 12 months

Revenue       -->  Convert to Cloud or Enterprise
                   KPI: Paying customers
                   Target: 200 Cloud + 3 Enterprise at 12 months
```

### 20.5 Competitive Benchmarks

| Benchmark | Foundry Target | Temporal Baseline | Hatchet Baseline |
|---|---|---|---|
| Workflow start latency | < 50ms | ~200ms | ~100ms |
| Step dispatch overhead | < 5ms | ~100ms | ~20ms |
| 10-step pipeline overhead | < 50ms | ~1000ms | ~200ms |
| Max concurrent workflows | 10M | ~500K | ~100K |
| Recovery time from crash | < 5s | ~30s | ~10s |
| Getting started time | < 5 min | ~30 min | ~15 min |

---

## 21. Risks & Mitigations

### 21.1 Technical Risks

| Risk | Severity | Probability | Mitigation |
|---|---|---|---|
| **Go development velocity** — Go is productive but lacks some advanced type system features; may require more boilerplate for complex abstractions | Medium | Low | Go's simplicity accelerates onboarding. Use established libraries (grpc-go, Chi). Leverage Go's strong tooling ecosystem (go test, go vet, golangci-lint). Same language as Temporal enables hiring from that community. |
| **Checkpoint consistency** — Bugs in checkpoint/WAL logic could cause data loss or corrupted state | Critical | Low | Extensive property-based testing (proptest). Formal verification for state machine transitions. Chaos testing with crash injection. Conservative checkpoint frequency. |
| **gRPC streaming complexity** — Bidirectional streaming between scheduler and workers introduces complex failure modes | High | Medium | Implement robust reconnection logic with exponential backoff. Circuit breaker patterns. Comprehensive integration tests for disconnect/reconnect scenarios. |
| **Expression language security** — User-defined expressions in conditions could be exploited | High | Low | Sandboxed expression evaluator with no side effects. AST-based evaluation (no eval). Strict type checking. Configurable expression complexity limits. |
| **Model provider API changes** — LLM APIs change frequently; adapter maintenance burden | Medium | High | Abstraction layer isolates provider details. Community-contributed adapters. Automated API compatibility tests. Graceful degradation when API changes. |

### 21.2 Market Risks

| Risk | Severity | Probability | Mitigation |
|---|---|---|---|
| **Temporal ships AI features** — Temporal adds native AI primitives, reducing Foundry's differentiation | High | Medium | Foundry's declarative graph model is architecturally different, not just a feature addition. Focus on scheduler innovation (latency-aware, cost-aware) which requires fundamental architecture changes Temporal cannot easily retrofit. |
| **Hatchet captures the market** — Hatchet ships faster and achieves critical mass before Foundry | High | Medium | Differentiate on capability graphs (fundamentally better model than Hatchet's DAGs). Focus on cost management (Hatchet has none). Build enterprise features earlier. |
| **Market timing — agent adoption slower than expected** | Medium | Low | Foundry also serves non-AI workflows (general-purpose orchestration). Position as "workflow orchestration for the next decade" not just "AI workflows". |
| **Open-source sustainability** — Difficulty monetizing OSS project | High | Medium | Follow Temporal's playbook: OSS core drives adoption, Cloud + Enterprise generates revenue. Apache 2.0 license maintains trust. Cloud offers genuine operational value. |

### 21.3 Operational Risks

| Risk | Severity | Probability | Mitigation |
|---|---|---|---|
| **Team scaling** — Difficulty hiring distributed systems engineers | Medium | Low | Remote-first hiring from global pool. Go has a large talent pool. Temporal engineers can contribute directly (same language). Intern/fellowship pipeline. |
| **Cloud operations** — Running a managed service is operationally complex | High | High | Start with single-region. Use Kubernetes for consistency. Hire SRE early. Automate everything. Partner with cloud providers for infrastructure. |
| **Customer support burden** — OSS community support consumes engineering time | Medium | High | Invest in documentation and self-service. Community moderators. Paid support tiers. Discussion forums (GitHub Discussions). |

### 21.4 Risk Heat Map

```
Probability
  High    | model_api_changes   cloud_ops    support_burden
          |                     oss_sustain
  Medium  | grpc_complexity     temporal_ai  hatchet
          |                     oss_sustain
  Low     | go_velocity         agent_timing team_scaling
          | checkpoint_bugs
          | expression_security
          +--------------------------------------------------
            Low        Medium       High        Critical
                              Severity
```

---

## 22. Open Questions & Glossary

### 22.1 Open Questions

#### Architecture

| # | Question | Context | Owner | Status |
|---|---|---|---|---|
| OQ-1 | Should the expression language support user-defined functions? | Adding UDFs increases flexibility but also complexity and security surface. Start with a fixed set of operators and add UDFs in Phase 3 if needed. | Eng Lead | Open |
| OQ-2 | Should checkpoints be stored in the same DB as execution metadata? | Separating checkpoint storage (e.g., S3) from metadata (PostgreSQL) reduces DB load but adds complexity. Consider: checkpoint size distribution, read/write patterns. | Eng Lead | Open |
| OQ-3 | What is the right abstraction for cross-workflow communication? | Options: shared state (Redis-like), message passing (signals/channels), event bus. Each has different consistency and complexity tradeoffs. | Architect | Open |
| OQ-4 | Should Foundry support synchronous (request-response) workflow execution? | Current design is async (submit + poll). Sync mode would block the API call until completion. Useful for short workflows (< 5s) in API backends. | Product | Open |
| OQ-5 | How should workflow definitions reference shared sub-graphs? | Options: import by name/version, inline inclusion, package registry. Need to balance composability with versioning complexity. | Eng Lead | Open |

#### Product

| # | Question | Context | Owner | Status |
|---|---|---|---|---|
| OQ-6 | Should the Web UI be bundled in the single binary or deployed separately? | Bundling reduces operational overhead but increases binary size. Could ship a minimal read-only UI embedded, with full UI as optional deployment. | Product | Open |
| OQ-7 | What telemetry should the open-source version collect? | Usage telemetry helps prioritize development, but must be opt-in, privacy-respecting, and transparent. Temporal collects anonymized usage data. | Product | Open |
| OQ-8 | Should the CLI be a separate binary or a subcommand of the server binary? | Separate binary is cleaner but adds distribution complexity. Subcommand is convenient but conflates server and client concerns. | Eng Lead | Open |
| OQ-9 | How should workflow marketplace submissions be reviewed? | Need quality control without bottlenecking contributions. Options: automated testing + human review, community voting, curated by Foundry team. | Product | Open |

#### Business

| # | Question | Context | Owner | Status |
|---|---|---|---|---|
| OQ-10 | What is the pricing inflection point where Foundry Cloud becomes cheaper than self-host? | Need to model infrastructure costs for self-hosted deployment vs. Cloud pricing. This determines Cloud pricing strategy. | Finance | Open |
| OQ-11 | Should Enterprise pricing include a per-seat component? | Per-seat pricing is simpler but penalizes large teams. Usage-based pricing aligns incentives but is harder to predict. | Finance | Open |
| OQ-12 | Which compliance certifications should be prioritized? | SOC 2 Type II is table stakes for enterprise. HIPAA and GDPR may be needed for healthcare and EU customers. Timing: SOC 2 by GA, HIPAA/GDPR by Month 15. | Legal | Open |

### 22.2 Glossary

| Term | Definition |
|---|---|
| **Capability Graph** | Foundry's workflow representation: a directed acyclic graph (DAG) where nodes are steps with declared capabilities (resource class, cost estimate, latency profile) and edges represent data dependencies. |
| **Step** | A single unit of work in a workflow. Steps have a type (model_call, tool_call, human_in_the_loop, condition, agent_loop, sub_workflow), inputs, outputs, and execution constraints. |
| **Model Call** | A step type that invokes a language model (LLM) for inference. Includes model selection, prompt templating, cost tracking, and fallback routing. |
| **Tool Call** | A step type that invokes an external tool or function. Includes input/output schema validation, retry logic, and timeout enforcement. |
| **Human-in-the-Loop (HITL)** | A step type that pauses workflow execution and waits for human input. Used for approvals, reviews, and manual data entry. |
| **Agent Loop** | A meta-step type that encapsulates an iterative loop. The loop body is a sub-graph executed repeatedly until an exit condition is met or the maximum iteration count is reached. |
| **Cost Budget** | A per-workflow constraint on total inference cost (in USD). The Cost Controller enforces this budget by tracking model call costs and triggering fallback or termination when the budget is exhausted. |
| **Resource Class** | A classification of step compute requirements: inference (GPU), io (network-bound), cpu (compute-bound). The scheduler uses resource classes to route steps to appropriate workers. |
| **Checkpoint** | A serialized snapshot of the execution graph state at a point in time. Used for crash recovery and deterministic replay. |
| **WAL (Write-Ahead Log)** | An append-only log of state changes between checkpoints. Ensures durability by recording every state mutation before acknowledging it. |
| **Artifact** | A large payload (model input/output, embedding, document) stored in a content-addressed store (S3, local filesystem) and referenced by URI in the execution state. |
| **Push-Based Dispatch** | Foundry's task dispatch model where the scheduler pushes tasks to workers via bidirectional gRPC streams, as opposed to Temporal's long-poll model where workers pull tasks. |
| **Graph Splicing** | The mechanism by which dynamic steps (agent loops, conditional branches) modify the execution graph at runtime. New nodes and edges are spliced into the graph without affecting completed steps. |
| **Cost Controller** | The control plane component responsible for tracking per-workflow cost, enforcing budgets, triggering model fallback, and providing cost attribution data. |
| **Worker Mesh** | The collection of worker processes connected to the scheduler. Workers declare their resource classes, capacity, and health via bidirectional gRPC streams. |
| **Tenant** | An isolation boundary in Foundry. All resources (workflows, executions, workers, tools) belong to a tenant. Multi-tenancy is enforced at the data, compute, and API level. |
| **Model Routing** | The mechanism by which a model_call step can route to different models based on A/B test configuration, cost budget constraints, or explicit fallback chains. |
| **Speculative Execution** | An optimization where the scheduler pre-executes likely-next steps before their dependencies complete, discarding results if predictions are wrong. Only applied to idempotent, cheap steps. |
| **FDL (Foundry Definition Language)** | The YAML-based workflow definition format used by Foundry. Describes capability graphs with step types, dependencies, conditions, budgets, and metadata. |
| **Deterministic Replay** | The ability to re-execute a completed or failed workflow using recorded step outputs, producing identical execution traces. Used for debugging, regression testing, and audit. |
| **Backpressure** | A flow control mechanism where workers signal the scheduler that they are overloaded. The scheduler stops dispatching tasks to backpressured workers until they signal recovery. |
| **Graph Engine** | The core control plane component that transforms workflow definitions into executable DAGs, manages graph state machines, and notifies the scheduler when steps become ready. |

---

*End of Product Requirements Document*

---

## Review Summary

**Review Date:** 2026-05-01
**Review Type:** Structured PRD Review (Completeness, Consistency, Ambiguity, Cross-PRD)

### Changes Made
1. **Added Edge Cases & Error Handling section** — during review pass (covers workflow failures, budget overruns, dynamic step conflicts, state corruption)
2. **Added Security Model** — RBAC, encryption, secrets injection, multi-tenancy isolation
3. **Added Testing Strategy** — deterministic replay testing, chaos engineering, SDK conformance testing
4. **Added Glossary** — key terms (capability graph, latency-aware scheduling, cost budget, agent step)
5. **Expanded NFRs** — all targets now specific numbers (binary size < 50MB, cold start < 2s, scheduling < 5ms P95)
6. **Added acceptance criteria** to user stories where missing
7. **Switched from Rust to Go.** Key rationale: Temporal (the primary competitor being challenged) is Go, making this a strategic language choice for community adoption and migration tooling.

### Cross-PRD Notes
- **Foundry vs FlowGraph (#1):** Foundry is the higher-level **workflow orchestrator** (Temporal replacement) with declarative capability graphs, cost budget enforcement, and multi-language SDKs. FlowGraph is the lower-level **execution engine** (Sidekiq/BullMQ replacement) with MCP-native integration and speculative prefetching. Foundry could schedule steps onto FlowGraph, or they could be independent products targeting different buyer personas (platform teams vs. AI engineers).
- **"Agent" consistently defined** as "AI software agent" — same definition used in FlowGraph, AgentRegistry, and PrimitiveLayers
- **"Latency class" terminology** matches FlowGraph's usage: inference, I/O, CPU as the three standard classes

---

*This document is a living specification. It will be updated as architectural decisions are made, beta feedback is incorporated, and the market evolves.*

*For questions or feedback, contact: Jose Baena (jose@foundry.dev)*

