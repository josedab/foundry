package parser

import (
	"fmt"
	"os"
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
	t.Parallel()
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

func TestParse_ErrorCases(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		yaml  string
		desc  string
	}{
		{
			name: "empty name",
			yaml: `
version: "1.0"
steps:
  - id: step1
    name: Step 1
    type: io
    handler: test
`,
			desc: "expected error for empty workflow name",
		},
		{
			name: "duplicate step ID",
			yaml: `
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
`,
			desc: "expected error for duplicate step ID",
		},
		{
			name: "invalid dependency",
			yaml: `
name: test
steps:
  - id: step1
    name: Step 1
    type: io
    handler: test
    dependencies:
      - nonexistent
`,
			desc: "expected error for invalid dependency",
		},
		{
			name: "invalid step type",
			yaml: `
name: test
steps:
  - id: step1
    name: Step 1
    type: magic
    handler: test
`,
			desc: "expected error for invalid step type",
		},
		{
			name: "negative cost_budget",
			yaml: `
name: test
cost_budget: -1.0
steps:
  - id: step1
    name: Step 1
    type: io
    handler: test
`,
			desc: "expected error for negative cost_budget",
		},
		{
			name: "no steps",
			yaml: `
name: test
steps: []
`,
			desc: "expected error for empty steps",
		},
		{
			name: "empty step id",
			yaml: `
name: test
steps:
  - name: Step 1
    type: io
    handler: test
`,
			desc: "expected error for empty step id",
		},
		{
			name: "missing handler",
			yaml: `
name: test
steps:
  - id: step1
    name: Step 1
    type: io
`,
			desc: "expected error for missing handler",
		},
		{
			name: "invalid step timeout",
			yaml: `
name: test
steps:
  - id: step1
    name: Step 1
    type: io
    handler: test
    timeout: "not-a-duration"
`,
			desc: "expected error for invalid timeout string",
		},
		{
			name: "invalid retry initial_interval",
			yaml: `
name: test
steps:
  - id: step1
    name: Step 1
    type: io
    handler: test
    retry_policy:
      max_attempts: 3
      initial_interval: "bad"
      max_interval: "1s"
      backoff_factor: 2.0
`,
			desc: "expected error for invalid initial_interval",
		},
		{
			name: "invalid retry max_interval",
			yaml: `
name: test
steps:
  - id: step1
    name: Step 1
    type: io
    handler: test
    retry_policy:
      max_attempts: 3
      initial_interval: "1s"
      max_interval: "bad"
      backoff_factor: 2.0
`,
			desc: "expected error for invalid max_interval",
		},
		{
			name: "cycle detection",
			yaml: `
name: test
steps:
  - id: step1
    name: Step 1
    type: io
    handler: test
    dependencies:
      - step2
  - id: step2
    name: Step 2
    type: io
    handler: test
    dependencies:
      - step1
`,
			desc: "expected error for dependency cycle",
		},
		{
			name: "sub_workflow on non-workflow type",
			yaml: `
name: test
steps:
  - id: step1
    name: Step 1
    type: io
    handler: test
    sub_workflow:
      workflow_ref: other-wf
`,
			desc: "expected error for sub_workflow with non-workflow type",
		},
		{
			name: "invalid YAML syntax",
			yaml: `{{{invalid yaml`,
			desc: "expected error for invalid YAML",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			_, err := Parse([]byte(tt.yaml))
			if err == nil {
				t.Fatal(tt.desc)
			}
		})
	}
}

func TestParseFile_NonexistentFile(t *testing.T) {
	t.Parallel()
	_, err := ParseFile("/nonexistent/path/to/file.yaml")
	if err == nil {
		t.Fatal("expected error for nonexistent file")
	}
}

func TestParseFile_Valid(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := dir + "/workflow.yaml"
	if err := os.WriteFile(path, []byte(validYAML), 0644); err != nil {
		t.Fatal(err)
	}
	wf, err := ParseFile(path)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if wf.Name != "code-review" {
		t.Errorf("expected code-review, got %s", wf.Name)
	}
}

func TestParse_Guardrails(t *testing.T) {
	t.Parallel()
	yaml := `
name: guardrails-test
version: "1.0"
steps:
  - id: step1
    name: Step 1
    type: inference
    handler: test
    guardrails:
      pre:
        - type: pii_detection
          severity: warn
      post:
        - type: content_filter
          severity: block
          config:
            blocklist: ["bad"]
`
	wf, err := Parse([]byte(yaml))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if wf.Steps[0].Guardrails == nil {
		t.Fatal("expected guardrails")
	}
	if len(wf.Steps[0].Guardrails.Pre) != 1 {
		t.Errorf("expected 1 pre hook, got %d", len(wf.Steps[0].Guardrails.Pre))
	}
	if len(wf.Steps[0].Guardrails.Post) != 1 {
		t.Errorf("expected 1 post hook, got %d", len(wf.Steps[0].Guardrails.Post))
	}
}

func TestParse_SubWorkflow(t *testing.T) {
	t.Parallel()
	yaml := `
name: sub-workflow-test
version: "1.0"
steps:
  - id: step1
    name: Step 1
    type: workflow
    handler: sub.workflow
    sub_workflow:
      workflow_ref: child-wf
      version: "2.0"
      input_map:
        a: b
      output_map:
        c: d
`
	wf, err := Parse([]byte(yaml))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if wf.Steps[0].SubWorkflow == nil {
		t.Fatal("expected sub_workflow config")
	}
	if wf.Steps[0].SubWorkflow.WorkflowRef != "child-wf" {
		t.Errorf("expected child-wf, got %s", wf.Steps[0].SubWorkflow.WorkflowRef)
	}
}

func TestParse_Routing(t *testing.T) {
	t.Parallel()
	yaml := `
name: routing-test
version: "1.0"
routing:
  policy: cost_optimized
  budget_thresholds: [0.8, 0.5]
  preferred_models: ["gpt-4o"]
  fallback_chain: ["gpt-3.5"]
  max_cost_per_step: 0.10
  quality_threshold: 0.9
steps:
  - id: step1
    name: Step 1
    type: inference
    handler: test
`
	wf, err := Parse([]byte(yaml))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if wf.Routing == nil {
		t.Fatal("expected routing config")
	}
	if wf.Routing.Policy != "cost_optimized" {
		t.Errorf("expected cost_optimized, got %s", wf.Routing.Policy)
	}
}

func TestParse_RetryPolicyMaxAttemptsCapped(t *testing.T) {
	t.Parallel()
	yaml := `
name: retry-cap-test
version: "1.0"
steps:
  - id: step1
    name: Step 1
    type: io
    handler: test
    retry_policy:
      max_attempts: 999
      initial_interval: "1s"
      max_interval: "10s"
      backoff_factor: 2.0
`
	wf, err := Parse([]byte(yaml))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if wf.Steps[0].RetryPolicy.MaxAttempts != 100 {
		t.Errorf("expected capped at 100, got %d", wf.Steps[0].RetryPolicy.MaxAttempts)
	}
}

func TestParse_AllStepTypes(t *testing.T) {
	t.Parallel()
	types := []string{"inference", "io", "cpu", "human_approval", "agent_loop", "workflow", "eval", "memory", "ensemble"}
	for _, st := range types {
		yaml := fmt.Sprintf(`
name: type-test
steps:
  - id: step1
    name: Step 1
    type: %s
    handler: test
`, st)
		_, err := Parse([]byte(yaml))
		if err != nil {
			t.Errorf("unexpected error for type %s: %v", st, err)
		}
	}
}

func TestParse_UsesComponent(t *testing.T) {
	t.Parallel()
	yamlStr := `
name: composition-test
version: "1.0"
imports:
  - uses: "rag-pipeline@1.2"
    alias: rag
steps:
  - id: fetch
    name: Fetch Data
    type: io
    handler: http.get
  - id: rag_step
    name: RAG Pipeline
    uses: "rag-pipeline@1.2"
    dependencies:
      - fetch
`
	wf, err := Parse([]byte(yamlStr))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(wf.Imports) != 1 {
		t.Fatalf("expected 1 import, got %d", len(wf.Imports))
	}
	if wf.Imports[0].Uses != "rag-pipeline@1.2" {
		t.Errorf("expected uses 'rag-pipeline@1.2', got %q", wf.Imports[0].Uses)
	}
	if wf.Steps[1].Uses != "rag-pipeline@1.2" {
		t.Errorf("expected step uses 'rag-pipeline@1.2', got %q", wf.Steps[1].Uses)
	}
	if wf.Steps[1].Handler != "component.resolve" {
		t.Errorf("expected handler 'component.resolve', got %q", wf.Steps[1].Handler)
	}
}
