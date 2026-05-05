---
sidebar_position: 1
---

# Examples

Foundry ships with ready-to-use workflow examples in the [`examples/`](https://github.com/foundry-ai/foundry/tree/main/examples) directory. This guide walks through each one, explaining the patterns and how to adapt them.

## Quick Deploy

Deploy any example to a running Foundry server:

```bash
# Start Foundry
./bin/foundry

# Deploy an example workflow
curl -s -X POST http://localhost:8080/api/v1/workflows \
  -H "Content-Type: application/json" \
  -d "$(jq -n --arg def "$(cat examples/simple-inference.yaml)" '{definition: $def}')"
```

Or seed all examples at once:

```bash
make seed
```

---

## Simple Inference

**File:** [`examples/simple-inference.yaml`](https://github.com/foundry-ai/foundry/blob/main/examples/simple-inference.yaml)

The simplest possible Foundry workflow: one LLM call with cost tracking and retry.

```yaml
name: simple-inference
version: "1.0"
cost_budget: 1.00

steps:
  - id: generate
    name: Generate Response
    type: inference
    handler: openai.chat
    config:
      model: gpt-4o-mini
      system_prompt: "You are a helpful assistant. Answer the user's question concisely."
      temperature: 0.7
      max_tokens: 512
    cost_model:
      estimated_cost_usd: 0.01
      max_cost_usd: 0.10
    timeout: 30s
    retry_policy:
      max_attempts: 2
      initial_interval: 1s
```

**What this demonstrates:**
- Single-step workflow with `inference` type
- Cost model with estimated and max limits
- Retry policy with exponential backoff
- Temperature control for response creativity

**Run it:**

```bash
curl -X POST http://localhost:8080/api/v1/workflows/<ID>/run \
  -H "Content-Type: application/json" \
  -d '{"input": {"question": "What is declarative workflow orchestration?"}}'
```

---

## Customer Support Agent

**File:** [`examples/customer-support.yaml`](https://github.com/foundry-ai/foundry/blob/main/examples/customer-support.yaml)

A multi-step agent pipeline that classifies tickets, searches a knowledge base, drafts a response, and escalates to humans when needed.

```mermaid
graph LR
    A["classify_ticket<br/>(inference)"] --> B["search_kb<br/>(io)"]
    A --> C["escalation_check<br/>(cpu)"]
    A --> D["draft_response<br/>(inference)"]
    B --> D
    D --> E["human_review<br/>(human_approval)"]
    C --> E
    E --> F["send_response<br/>(io)"]
```

**Key patterns:**

1. **Parallel fan-out**: `search_kb` and `escalation_check` both depend on `classify_ticket` and run in parallel
2. **Mixed step types**: inference (LLM), io (KB search, email), cpu (condition evaluation), human_approval (escalation gate)
3. **Conditional escalation**: The `escalation_check` step evaluates `classify_ticket.urgency == 'high'`
4. **Cost-aware model selection**: Uses `gpt-4o-mini` for cheap classification and `gpt-4o` for response generation

**Run it:**

```bash
curl -X POST http://localhost:8080/api/v1/workflows/<ID>/run \
  -H "Content-Type: application/json" \
  -d '{"input": {"text": "I was charged twice for my subscription and need a refund immediately", "customer_id": "cust-12345"}}'
```

**Adapt it for:**
- IT helpdesk automation
- Sales lead qualification
- Bug report triage

---

## AI Code Review

**File:** [`examples/code-review.yaml`](https://github.com/foundry-ai/foundry/blob/main/examples/code-review.yaml)

An AI-powered code review pipeline that analyzes PRs for security and quality issues, gates on human approval, then posts comments.

```mermaid
graph LR
    A["fetch_diff<br/>(io)"] --> B["analyze_security<br/>(inference)"]
    A --> C["analyze_quality<br/>(inference)"]
    B --> D["merge_analysis<br/>(cpu)"]
    C --> D
    D --> E["human_review<br/>(human_approval)"]
    E --> F["post_comments<br/>(io)"]
```

**Key patterns:**

1. **Parallel analysis**: Security and quality analysis run simultaneously on the same diff
2. **Result merging**: A `cpu` step merges parallel outputs before human review
3. **Human gate**: Ensures AI-generated review comments are vetted before posting
4. **Template variables**: `{{repo}}` and `{{pr_number}}` are resolved from execution input
5. **Generous budget**: `$5.00` allows for large diffs with GPT-4o

**Run it:**

```bash
curl -X POST http://localhost:8080/api/v1/workflows/<ID>/run \
  -H "Content-Type: application/json" \
  -d '{"input": {"repo": "myorg/myrepo", "pr_number": 42}}'
```

**Adapt it for:**
- Documentation review pipelines
- Compliance checking
- Automated test generation from PRs

---

## Human Approval (Content Pipeline)

**File:** [`examples/human-approval.yaml`](https://github.com/foundry-ai/foundry/blob/main/examples/human-approval.yaml)

A content generation workflow with mandatory editorial review before publishing.

```mermaid
graph LR
    A["research<br/>(io)"] --> B["generate_draft<br/>(inference)"]
    B --> C["quality_check<br/>(cpu)"]
    B --> D["human_approval<br/>(human_approval)"]
    C --> D
    D --> E["publish<br/>(io)"]
```

**Key patterns:**

1. **Research-then-generate**: Web search feeds context to the content generation step
2. **Automated quality gate**: Checks word count and citation presence before human review
3. **Long human timeout**: 48-hour window for editorial review
4. **Publishing step**: Publishes to a CMS only after human approval

**Run it:**

```bash
curl -X POST http://localhost:8080/api/v1/workflows/<ID>/run \
  -H "Content-Type: application/json" \
  -d '{"input": {"topic": "The future of AI workflow orchestration"}}'
```

**Adapt it for:**
- Blog post pipelines
- Social media content workflows
- Report generation with sign-off

---

## Common Patterns

### Fan-Out / Fan-In

Run multiple steps in parallel, then merge results:

```yaml
steps:
  - id: fetch_data
    type: io
    handler: api.fetch

  - id: analyze_a
    type: inference
    handler: openai.chat
    dependencies: [fetch_data]

  - id: analyze_b
    type: inference
    handler: anthropic.chat
    dependencies: [fetch_data]

  - id: merge
    type: cpu
    handler: foundry.merge_json
    dependencies: [analyze_a, analyze_b]
```

### Sequential Pipeline

Steps run one after another:

```yaml
steps:
  - id: step1
    type: inference
    handler: openai.chat

  - id: step2
    type: inference
    handler: openai.chat
    dependencies: [step1]

  - id: step3
    type: io
    handler: api.send
    dependencies: [step2]
```

### Conditional Branching

Use a `cpu` step to evaluate conditions:

```yaml
steps:
  - id: classify
    type: inference
    handler: openai.chat

  - id: check_urgent
    type: cpu
    handler: foundry.evaluate_condition
    dependencies: [classify]
    config:
      expression: "classify.urgency == 'high'"

  - id: escalate
    type: human_approval
    handler: approval.slack_gate
    dependencies: [check_urgent]
```

## Next Steps

- [Agent Loops](/docs/guides/agent-loops) — Building autonomous agents
- [Custom Step Handlers](/docs/guides/custom-step-handlers) — Adding your own step types
- [Workflow Schema](/docs/core-concepts/workflow-schema) — Complete YAML field reference
