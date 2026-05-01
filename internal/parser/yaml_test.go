package parser

import (
	"testing"
)

const validYAML = `
name: code-review
version: "1.0"
description: AI-powered code review workflow
cost_budget: 5.0
steps:
  - id: fetch_diff
    name: Fetch PR Diff
    type: io
    handler: github.fetch_diff
    timeout: 30s
    retry_policy:
      max_attempts: 3
      initial_interval: 1s
      max_interval: 10s
      backoff_factor: 2.0
  - id: analyze_code
    name: Analyze Code
    type: inference
    handler: openai.chat
    dependencies:
      - fetch_diff
    config:
      model: gpt-4o
      temperature: 0.2
    cost_model:
      estimated_cost_usd: 0.05
      max_cost_usd: 0.50
      model: gpt-4o
    timeout: 120s
  - id: human_review
    name: Human Review Gate
    type: human_approval
    handler: approval.gate
    dependencies:
      - analyze_code
    timeout: 24h
  - id: post_comments
    name: Post Review Comments
    type: io
    handler: github.post_comments
    dependencies:
      - human_review
    timeout: 30s
`

func TestParse(t *testing.T) {
	wf, err := Parse([]byte(validYAML))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if wf.Name != "code-review" {
		t.Errorf("expected name 'code-review', got %q", wf.Name)
	}
	if wf.Version != "1.0" {
		t.Errorf("expected version '1.0', got %q", wf.Version)
	}
	if wf.CostBudget != 5.0 {
		t.Errorf("expected cost_budget 5.0, got %f", wf.CostBudget)
	}
	if len(wf.Steps) != 4 {
		t.Fatalf("expected 4 steps, got %d", len(wf.Steps))
	}

	// Check step types
	if wf.Steps[0].Type != "io" {
		t.Errorf("step 0: expected type io, got %s", wf.Steps[0].Type)
	}
	if wf.Steps[1].Type != "inference" {
		t.Errorf("step 1: expected type inference, got %s", wf.Steps[1].Type)
	}
	if wf.Steps[2].Type != "human_approval" {
		t.Errorf("step 2: expected type human_approval, got %s", wf.Steps[2].Type)
	}

	// Check dependencies
	if len(wf.Steps[1].Dependencies) != 1 || wf.Steps[1].Dependencies[0] != "fetch_diff" {
		t.Errorf("step 1: unexpected dependencies %v", wf.Steps[1].Dependencies)
	}

	// Check cost model
	if wf.Steps[1].CostModel == nil {
		t.Fatal("step 1: expected cost model")
	}
	if wf.Steps[1].CostModel.Model != "gpt-4o" {
		t.Errorf("step 1: expected model gpt-4o, got %s", wf.Steps[1].CostModel.Model)
	}

	// Check retry policy
	if wf.Steps[0].RetryPolicy == nil {
		t.Fatal("step 0: expected retry policy")
	}
	if wf.Steps[0].RetryPolicy.MaxAttempts != 3 {
		t.Errorf("step 0: expected max_attempts 3, got %d", wf.Steps[0].RetryPolicy.MaxAttempts)
	}
}

func TestParse_EmptyName(t *testing.T) {
	_, err := Parse([]byte(`
version: "1.0"
steps:
  - id: step1
    name: Step 1
    type: io
    handler: test
`))
	if err == nil {
		t.Fatal("expected error for empty workflow name")
	}
}

func TestParse_DuplicateStepID(t *testing.T) {
	_, err := Parse([]byte(`
name: test
steps:
  - id: step1
    name: Step 1
    type: io
    handler: test
  - id: step1
    name: Step 1 again
    type: io
    handler: test
`))
	if err == nil {
		t.Fatal("expected error for duplicate step ID")
	}
}

func TestParse_InvalidDependency(t *testing.T) {
	_, err := Parse([]byte(`
name: test
steps:
  - id: step1
    name: Step 1
    type: io
    handler: test
    dependencies:
      - nonexistent
`))
	if err == nil {
		t.Fatal("expected error for invalid dependency")
	}
}

func TestParse_InvalidStepType(t *testing.T) {
	_, err := Parse([]byte(`
name: test
steps:
  - id: step1
    name: Step 1
    type: magic
    handler: test
`))
	if err == nil {
		t.Fatal("expected error for invalid step type")
	}
}
