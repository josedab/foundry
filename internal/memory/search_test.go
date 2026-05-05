package memory

import (
	"context"
	"testing"
)

func TestWorkflowIndex_Search(t *testing.T) {
	index := NewWorkflowIndex(nil, nil)

	index.IndexWorkflow(IndexEntry{
		WorkflowID:  "wf1",
		Name:        "Customer Support Bot",
		Description: "Automated customer support with LLM inference and human approval",
		Tags:        []string{"support", "bot", "llm"},
		StepTypes:   []string{"inference", "human_approval"},
		Handlers:    []string{"openai.chat", "notify.slack"},
		StepCount:   4,
		CostBudget:  5.0,
	})
	index.IndexWorkflow(IndexEntry{
		WorkflowID:  "wf2",
		Name:        "Code Review Pipeline",
		Description: "Automated code review with testing and approval",
		Tags:        []string{"code", "review", "ci"},
		StepTypes:   []string{"inference", "cpu", "io"},
		Handlers:    []string{"openai.chat", "util.shell"},
		StepCount:   3,
		CostBudget:  2.0,
	})
	index.IndexWorkflow(IndexEntry{
		WorkflowID:  "wf3",
		Name:        "Data Pipeline",
		Description: "ETL data processing pipeline",
		Tags:        []string{"data", "etl", "processing"},
		StepTypes:   []string{"cpu", "io"},
		Handlers:    []string{"sql.query", "data.transform"},
		StepCount:   5,
		CostBudget:  0.50,
	})

	// Text search
	resp := index.Search(context.Background(), SearchRequest{Query: "customer support"})
	if len(resp.Results) == 0 {
		t.Fatal("expected results for 'customer support'")
	}
	if resp.Results[0].Entry.WorkflowID != "wf1" {
		t.Errorf("expected wf1 as top result, got %s", resp.Results[0].Entry.WorkflowID)
	}

	// Filter by step type
	resp = index.Search(context.Background(), SearchRequest{
		Query:   "",
		Filters: SearchFilters{StepTypes: []string{"cpu"}},
	})
	if len(resp.Results) < 2 {
		t.Errorf("expected at least 2 results with cpu step type, got %d", len(resp.Results))
	}

	// Cost filter
	resp = index.Search(context.Background(), SearchRequest{
		Filters: SearchFilters{MaxCost: 1.0},
	})
	if len(resp.Results) != 1 {
		t.Errorf("expected 1 result with max cost 1.0, got %d", len(resp.Results))
	}
}

func TestWorkflowIndex_FindSimilar(t *testing.T) {
	index := NewWorkflowIndex(nil, nil)

	index.IndexWorkflow(IndexEntry{
		WorkflowID: "wf1", Name: "Bot A",
		StepTypes: []string{"inference", "io"}, Handlers: []string{"openai.chat"},
		Tags: []string{"bot"},
	})
	index.IndexWorkflow(IndexEntry{
		WorkflowID: "wf2", Name: "Bot B",
		StepTypes: []string{"inference", "io"}, Handlers: []string{"anthropic.chat"},
		Tags: []string{"bot"},
	})
	index.IndexWorkflow(IndexEntry{
		WorkflowID: "wf3", Name: "ETL",
		StepTypes: []string{"cpu", "io"}, Handlers: []string{"sql.query"},
		Tags: []string{"data"},
	})

	similar := index.FindSimilar(context.Background(), "wf1", 5)
	if len(similar) == 0 {
		t.Fatal("expected similar workflows")
	}
	if similar[0].Entry.WorkflowID != "wf2" {
		t.Errorf("expected wf2 as most similar, got %s", similar[0].Entry.WorkflowID)
	}
}

func TestJaccardSimilarity(t *testing.T) {
	tests := []struct {
		a, b     []string
		expected float64
	}{
		{[]string{"a", "b"}, []string{"a", "b"}, 1.0},
		{[]string{"a", "b"}, []string{"c", "d"}, 0.0},
		{[]string{"a", "b", "c"}, []string{"b", "c", "d"}, 0.5},
		{[]string{}, []string{}, 1.0},
	}
	for _, tt := range tests {
		got := jaccardSimilarity(tt.a, tt.b)
		if got != tt.expected {
			t.Errorf("jaccard(%v, %v) = %f, want %f", tt.a, tt.b, got, tt.expected)
		}
	}
}
