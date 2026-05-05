package marketplace

import (
	"sync"
	"time"
)

// ProductionTemplates returns a curated set of 10+ production-ready templates.
func ProductionTemplates() []Template {
	now := time.Now().UTC()
	return []Template{
		{
			ID: "tpl-customer-support", Name: "customer-support-agent", Version: "1.0.0",
			Category: CategoryAI, Author: "foundry", Rating: 4.8, Downloads: 1250,
			Tags:     []string{"support", "agent", "rag", "chatbot"},
			Description: "Multi-turn customer support agent with RAG knowledge base, sentiment analysis, and escalation routing",
			Metadata: map[string]string{"complexity": "medium", "estimated_cost": "$0.05/conversation", "providers": "openai,anthropic"},
			Definition: `name: customer-support-agent
version: "1.0"
description: Customer support agent with RAG and escalation
cost_budget: 1.0
steps:
  - id: embed_query
    name: Embed Query
    type: inference
    handler: openai/embedding
    config: { model: text-embedding-3-small }
    cost_model: { estimated_cost_usd: 0.001 }
  - id: search_kb
    name: Search Knowledge Base
    type: io
    handler: vector/search
    dependencies: [embed_query]
    config: { top_k: 5, min_score: 0.7 }
  - id: sentiment
    name: Sentiment Analysis
    type: inference
    handler: openai/chat
    config: { model: gpt-4o-mini, temperature: 0 }
    cost_model: { estimated_cost_usd: 0.002 }
  - id: generate_response
    name: Generate Response
    type: inference
    handler: openai/chat
    dependencies: [search_kb, sentiment]
    config: { model: gpt-4o, temperature: 0.3 }
    cost_model: { estimated_cost_usd: 0.03 }
  - id: escalation_check
    name: Escalation Check
    type: cpu
    handler: internal/escalation
    dependencies: [sentiment, generate_response]
`,
			CreatedAt: now, UpdatedAt: now,
		},
		{
			ID: "tpl-rag-pipeline", Name: "rag-pipeline", Version: "1.0.0",
			Category: CategoryAI, Author: "foundry", Rating: 4.9, Downloads: 2100,
			Tags:     []string{"rag", "search", "embedding", "synthesis"},
			Description: "Production RAG pipeline with embedding, vector search, reranking, and answer synthesis",
			Metadata: map[string]string{"complexity": "low", "estimated_cost": "$0.03/query", "providers": "openai"},
			Definition: `name: rag-pipeline
version: "1.0"
cost_budget: 5.0
steps:
  - id: embed
    name: Embed Query
    type: inference
    handler: openai/embedding
    config: { model: text-embedding-3-small }
    cost_model: { estimated_cost_usd: 0.001 }
  - id: search
    name: Vector Search
    type: io
    handler: pinecone/query
    dependencies: [embed]
    config: { top_k: 10 }
  - id: rerank
    name: Rerank Results
    type: inference
    handler: cohere/rerank
    dependencies: [search]
    cost_model: { estimated_cost_usd: 0.002 }
  - id: synthesize
    name: Synthesize Answer
    type: inference
    handler: openai/chat
    dependencies: [rerank]
    config: { model: gpt-4o, temperature: 0.3 }
    cost_model: { estimated_cost_usd: 0.03 }
`,
			CreatedAt: now, UpdatedAt: now,
		},
		{
			ID: "tpl-code-review", Name: "ai-code-review", Version: "1.0.0",
			Category: CategoryDevOps, Author: "foundry", Rating: 4.7, Downloads: 890,
			Tags:     []string{"code-review", "devops", "quality", "ci-cd"},
			Description: "Automated code review pipeline with security scanning, style checking, and AI-powered suggestions",
			Metadata: map[string]string{"complexity": "medium", "estimated_cost": "$0.10/review", "providers": "openai,anthropic"},
			Definition: `name: ai-code-review
version: "1.0"
cost_budget: 2.0
steps:
  - id: parse_diff
    name: Parse Diff
    type: cpu
    handler: git/parse-diff
  - id: security_scan
    name: Security Scan
    type: cpu
    handler: semgrep/scan
    dependencies: [parse_diff]
  - id: ai_review
    name: AI Code Review
    type: inference
    handler: anthropic/chat
    dependencies: [parse_diff]
    config: { model: claude-sonnet-4-20250514, temperature: 0.2 }
    cost_model: { estimated_cost_usd: 0.08 }
  - id: combine_feedback
    name: Combine Feedback
    type: cpu
    handler: internal/merge-feedback
    dependencies: [security_scan, ai_review]
`,
			CreatedAt: now, UpdatedAt: now,
		},
		{
			ID: "tpl-data-extraction", Name: "data-extraction", Version: "1.0.0",
			Category: CategoryDataPipeline, Author: "foundry", Rating: 4.6, Downloads: 670,
			Tags:     []string{"extraction", "parsing", "etl", "structured-data"},
			Description: "Extract structured data from unstructured documents using multi-model consensus",
			Metadata: map[string]string{"complexity": "medium", "estimated_cost": "$0.05/document", "providers": "openai"},
			Definition: `name: data-extraction
version: "1.0"
cost_budget: 1.0
steps:
  - id: preprocess
    name: Preprocess Document
    type: cpu
    handler: internal/preprocess
  - id: extract_gpt4
    name: Extract with GPT-4o
    type: inference
    handler: openai/chat
    dependencies: [preprocess]
    config: { model: gpt-4o, response_format: json }
    cost_model: { estimated_cost_usd: 0.03 }
  - id: extract_mini
    name: Extract with GPT-4o-mini
    type: inference
    handler: openai/chat
    dependencies: [preprocess]
    config: { model: gpt-4o-mini, response_format: json }
    cost_model: { estimated_cost_usd: 0.002 }
  - id: consensus
    name: Consensus Merge
    type: cpu
    handler: internal/consensus
    dependencies: [extract_gpt4, extract_mini]
`,
			CreatedAt: now, UpdatedAt: now,
		},
		{
			ID: "tpl-content-gen", Name: "content-generation", Version: "1.0.0",
			Category: CategoryContentGen, Author: "foundry", Rating: 4.5, Downloads: 540,
			Tags:     []string{"content", "blog", "seo", "writing"},
			Description: "SEO-optimized content generation pipeline with research, drafting, and editorial review",
			Metadata: map[string]string{"complexity": "high", "estimated_cost": "$0.20/article", "providers": "openai,anthropic"},
			Definition: `name: content-generation
version: "1.0"
cost_budget: 3.0
steps:
  - id: research
    name: Research Topic
    type: inference
    handler: openai/chat
    config: { model: gpt-4o, temperature: 0.5 }
    cost_model: { estimated_cost_usd: 0.05 }
  - id: outline
    name: Generate Outline
    type: inference
    handler: openai/chat
    dependencies: [research]
    config: { model: gpt-4o, temperature: 0.3 }
    cost_model: { estimated_cost_usd: 0.03 }
  - id: draft
    name: Write Draft
    type: inference
    handler: anthropic/chat
    dependencies: [outline]
    config: { model: claude-sonnet-4-20250514, temperature: 0.7 }
    cost_model: { estimated_cost_usd: 0.10 }
  - id: seo_optimize
    name: SEO Optimization
    type: inference
    handler: openai/chat
    dependencies: [draft]
    config: { model: gpt-4o-mini }
    cost_model: { estimated_cost_usd: 0.01 }
`,
			CreatedAt: now, UpdatedAt: now,
		},
		{
			ID: "tpl-sentiment-analytics", Name: "sentiment-analytics", Version: "1.0.0",
			Category: CategoryAnalytics, Author: "foundry", Rating: 4.4, Downloads: 420,
			Tags:     []string{"sentiment", "analytics", "nlp", "batch"},
			Description: "Batch sentiment analysis pipeline with classification, entity extraction, and trend reporting",
			Metadata: map[string]string{"complexity": "low", "estimated_cost": "$0.01/item", "providers": "openai"},
			Definition: `name: sentiment-analytics
version: "1.0"
cost_budget: 5.0
steps:
  - id: classify
    name: Classify Sentiment
    type: inference
    handler: openai/chat
    config: { model: gpt-4o-mini, temperature: 0 }
    cost_model: { estimated_cost_usd: 0.002 }
  - id: extract_entities
    name: Extract Entities
    type: inference
    handler: openai/chat
    dependencies: [classify]
    config: { model: gpt-4o-mini, response_format: json }
    cost_model: { estimated_cost_usd: 0.003 }
  - id: aggregate
    name: Aggregate Results
    type: cpu
    handler: internal/aggregate
    dependencies: [extract_entities]
`,
			CreatedAt: now, UpdatedAt: now,
		},
		{
			ID: "tpl-email-automation", Name: "email-automation", Version: "1.0.0",
			Category: CategoryAutomation, Author: "foundry", Rating: 4.3, Downloads: 380,
			Tags:     []string{"email", "automation", "personalization"},
			Description: "Personalized email generation and scheduling with A/B testing support",
			Metadata: map[string]string{"complexity": "medium", "estimated_cost": "$0.02/email", "providers": "openai"},
			Definition: `name: email-automation
version: "1.0"
cost_budget: 2.0
steps:
  - id: segment
    name: Audience Segmentation
    type: cpu
    handler: internal/segment
  - id: personalize
    name: Personalize Content
    type: inference
    handler: openai/chat
    dependencies: [segment]
    config: { model: gpt-4o-mini, temperature: 0.5 }
    cost_model: { estimated_cost_usd: 0.005 }
  - id: generate_subject
    name: Generate Subject Lines
    type: inference
    handler: openai/chat
    dependencies: [segment]
    config: { model: gpt-4o-mini }
    cost_model: { estimated_cost_usd: 0.002 }
  - id: send
    name: Send Email
    type: io
    handler: sendgrid/send
    dependencies: [personalize, generate_subject]
`,
			CreatedAt: now, UpdatedAt: now,
		},
		{
			ID: "tpl-doc-summarizer", Name: "document-summarizer", Version: "1.0.0",
			Category: CategoryAI, Author: "foundry", Rating: 4.6, Downloads: 750,
			Tags:     []string{"summarization", "documents", "pdf", "text"},
			Description: "Multi-document summarization with chunking, parallel processing, and hierarchical merging",
			Metadata: map[string]string{"complexity": "medium", "estimated_cost": "$0.05/document", "providers": "openai,anthropic"},
			Definition: `name: document-summarizer
version: "1.0"
cost_budget: 2.0
steps:
  - id: chunk
    name: Chunk Documents
    type: cpu
    handler: internal/chunker
    config: { chunk_size: 4000, overlap: 200 }
  - id: summarize_chunks
    name: Summarize Chunks
    type: inference
    handler: openai/chat
    dependencies: [chunk]
    config: { model: gpt-4o-mini, temperature: 0.2 }
    cost_model: { estimated_cost_usd: 0.02 }
  - id: merge_summaries
    name: Merge Summaries
    type: inference
    handler: openai/chat
    dependencies: [summarize_chunks]
    config: { model: gpt-4o, temperature: 0.3 }
    cost_model: { estimated_cost_usd: 0.03 }
`,
			CreatedAt: now, UpdatedAt: now,
		},
		{
			ID: "tpl-multi-agent", Name: "multi-agent-research", Version: "1.0.0",
			Category: CategoryAgents, Author: "foundry", Rating: 4.7, Downloads: 320,
			Tags:     []string{"agents", "research", "multi-agent", "collaboration"},
			Description: "Multi-agent research pipeline with specialized researcher, critic, and synthesizer agents",
			Metadata: map[string]string{"complexity": "high", "estimated_cost": "$0.30/research", "providers": "openai,anthropic"},
			Definition: `name: multi-agent-research
version: "1.0"
cost_budget: 5.0
steps:
  - id: researcher
    name: Research Agent
    type: agent_loop
    handler: openai/chat
    config: { model: gpt-4o, max_iterations: 5 }
    cost_model: { estimated_cost_usd: 0.15 }
  - id: critic
    name: Critic Agent
    type: agent_loop
    handler: anthropic/chat
    dependencies: [researcher]
    config: { model: claude-sonnet-4-20250514, max_iterations: 3 }
    cost_model: { estimated_cost_usd: 0.10 }
  - id: synthesize
    name: Synthesize Findings
    type: inference
    handler: openai/chat
    dependencies: [researcher, critic]
    config: { model: gpt-4o, temperature: 0.3 }
    cost_model: { estimated_cost_usd: 0.05 }
`,
			CreatedAt: now, UpdatedAt: now,
		},
		{
			ID: "tpl-incident-response", Name: "incident-response", Version: "1.0.0",
			Category: CategoryDevOps, Author: "foundry", Rating: 4.5, Downloads: 290,
			Tags:     []string{"incident", "devops", "alerting", "diagnosis"},
			Description: "Automated incident response with log analysis, root cause identification, and runbook execution",
			Metadata: map[string]string{"complexity": "high", "estimated_cost": "$0.10/incident", "providers": "openai"},
			Definition: `name: incident-response
version: "1.0"
cost_budget: 3.0
steps:
  - id: collect_logs
    name: Collect Logs
    type: io
    handler: datadog/query
    config: { window: 30m }
  - id: analyze_logs
    name: Analyze Logs
    type: inference
    handler: openai/chat
    dependencies: [collect_logs]
    config: { model: gpt-4o, temperature: 0.1 }
    cost_model: { estimated_cost_usd: 0.05 }
  - id: identify_rca
    name: Root Cause Analysis
    type: inference
    handler: openai/chat
    dependencies: [analyze_logs]
    config: { model: gpt-4o }
    cost_model: { estimated_cost_usd: 0.03 }
  - id: suggest_fix
    name: Suggest Fix
    type: inference
    handler: openai/chat
    dependencies: [identify_rca]
    config: { model: gpt-4o, temperature: 0.2 }
    cost_model: { estimated_cost_usd: 0.03 }
  - id: notify
    name: Notify Team
    type: io
    handler: slack/post
    dependencies: [suggest_fix]
`,
			CreatedAt: now, UpdatedAt: now,
		},
		{
			ID: "tpl-translation", Name: "translation-pipeline", Version: "1.0.0",
			Category: CategoryAI, Author: "foundry", Rating: 4.4, Downloads: 410,
			Tags:     []string{"translation", "localization", "i18n", "multilingual"},
			Description: "Multi-language translation with quality validation and terminology consistency checking",
			Metadata: map[string]string{"complexity": "medium", "estimated_cost": "$0.03/page", "providers": "openai"},
			Definition: `name: translation-pipeline
version: "1.0"
cost_budget: 2.0
steps:
  - id: detect_language
    name: Detect Language
    type: inference
    handler: openai/chat
    config: { model: gpt-4o-mini, temperature: 0 }
    cost_model: { estimated_cost_usd: 0.001 }
  - id: translate
    name: Translate Content
    type: inference
    handler: openai/chat
    dependencies: [detect_language]
    config: { model: gpt-4o, temperature: 0.2 }
    cost_model: { estimated_cost_usd: 0.02 }
  - id: validate
    name: Quality Validation
    type: inference
    handler: openai/chat
    dependencies: [translate]
    config: { model: gpt-4o-mini }
    cost_model: { estimated_cost_usd: 0.005 }
`,
			CreatedAt: now, UpdatedAt: now,
		},
	}
}

var productionTemplatesOnce sync.Once
var cachedTemplates []Template

// GetProductionTemplates returns cached production templates (thread-safe, lazy init).
func GetProductionTemplates() []Template {
	productionTemplatesOnce.Do(func() {
		cachedTemplates = ProductionTemplates()
	})
	return cachedTemplates
}
