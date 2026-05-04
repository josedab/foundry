package llm

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"
)

func TestRunToolLoop_SingleTurn(t *testing.T) {
	reg := NewRegistry(testLogger())
	reg.Register(&mockProvider{
		name:   ProviderOpenAI,
		models: []string{"gpt-4o"},
		callFunc: func(_ context.Context, req *Request) (*Response, error) {
			return &Response{
				Content:      "final answer",
				InputTokens:  10,
				OutputTokens: 20,
				CostUSD:      0.001,
				Latency:      0.5,
			}, nil
		},
	})

	resp, err := reg.RunToolLoop(context.Background(), &Request{
		Model:    "gpt-4o",
		Messages: []Message{{Role: "user", Content: "hello"}},
	}, &ToolLoopConfig{
		MaxIterations: 5,
		Tools:         []Tool{{Name: "search", Description: "search"}},
		Executor: func(_ context.Context, call ToolCall) (string, error) {
			return "result", nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if resp.Content != "final answer" {
		t.Fatalf("expected 'final answer', got %q", resp.Content)
	}
}

func TestRunToolLoop_MultiTurn(t *testing.T) {
	callNum := 0
	reg := NewRegistry(testLogger())
	reg.Register(&mockProvider{
		name:   ProviderOpenAI,
		models: []string{"gpt-4o"},
		callFunc: func(_ context.Context, req *Request) (*Response, error) {
			callNum++
			if callNum <= 2 {
				return &Response{
					Content:      fmt.Sprintf("thinking %d", callNum),
					InputTokens:  10,
					OutputTokens: 5,
					CostUSD:      0.001,
					Latency:      0.1,
					ToolCalls: []ToolCall{{
						ID:        fmt.Sprintf("call_%d", callNum),
						Name:      "search",
						Arguments: json.RawMessage(`{"q":"test"}`),
					}},
				}, nil
			}
			return &Response{
				Content:      "done",
				InputTokens:  10,
				OutputTokens: 5,
				CostUSD:      0.001,
				Latency:      0.1,
			}, nil
		},
	})

	toolCallCount := 0
	resp, err := reg.RunToolLoop(context.Background(), &Request{
		Model:    "gpt-4o",
		Messages: []Message{{Role: "user", Content: "search for stuff"}},
	}, &ToolLoopConfig{
		MaxIterations: 10,
		Tools:         []Tool{{Name: "search", Description: "search"}},
		Executor: func(_ context.Context, call ToolCall) (string, error) {
			toolCallCount++
			return "found something", nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if resp.Content != "done" {
		t.Fatalf("expected 'done', got %q", resp.Content)
	}
	if toolCallCount != 2 {
		t.Fatalf("expected 2 tool calls, got %d", toolCallCount)
	}

	// Token aggregation
	if resp.InputTokens != 30 {
		t.Fatalf("expected 30 total input tokens, got %d", resp.InputTokens)
	}
	if resp.OutputTokens != 15 {
		t.Fatalf("expected 15 total output tokens, got %d", resp.OutputTokens)
	}
	if resp.CostUSD != 0.003 {
		t.Fatalf("expected $0.003 total cost, got %f", resp.CostUSD)
	}
}

func TestRunToolLoop_MaxIterations(t *testing.T) {
	reg := NewRegistry(testLogger())
	reg.Register(&mockProvider{
		name:   ProviderOpenAI,
		models: []string{"gpt-4o"},
		callFunc: func(_ context.Context, req *Request) (*Response, error) {
			return &Response{
				ToolCalls: []ToolCall{{ID: "c1", Name: "loop", Arguments: json.RawMessage(`{}`)}},
			}, nil
		},
	})

	resp, err := reg.RunToolLoop(context.Background(), &Request{
		Model:    "gpt-4o",
		Messages: []Message{{Role: "user", Content: "loop"}},
	}, &ToolLoopConfig{
		MaxIterations: 3,
		Tools:         []Tool{{Name: "loop", Description: "loop"}},
		Executor: func(_ context.Context, call ToolCall) (string, error) {
			return "looped", nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if resp == nil {
		t.Fatal("expected non-nil response even at max iterations")
	}
}

func TestRunToolLoop_NoTools(t *testing.T) {
	reg := NewRegistry(testLogger())
	reg.Register(&mockProvider{
		name:   ProviderOpenAI,
		models: []string{"gpt-4o"},
	})

	resp, err := reg.RunToolLoop(context.Background(), &Request{
		Model:    "gpt-4o",
		Messages: []Message{{Role: "user", Content: "hi"}},
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if resp.Content != "mock response" {
		t.Fatalf("expected mock response, got %q", resp.Content)
	}
}

func TestRunToolLoop_NilExecutor(t *testing.T) {
	reg := NewRegistry(testLogger())

	_, err := reg.RunToolLoop(context.Background(), &Request{
		Model:    "gpt-4o",
		Messages: []Message{{Role: "user", Content: "hi"}},
	}, &ToolLoopConfig{
		Tools: []Tool{{Name: "test", Description: "test"}},
	})
	if err == nil {
		t.Fatal("expected error for nil executor")
	}
}

func TestRunToolLoop_ToolExecutorError(t *testing.T) {
	reg := NewRegistry(testLogger())
	callNum := 0
	reg.Register(&mockProvider{
		name:   ProviderOpenAI,
		models: []string{"gpt-4o"},
		callFunc: func(_ context.Context, req *Request) (*Response, error) {
			callNum++
			if callNum == 1 {
				return &Response{
					ToolCalls: []ToolCall{{ID: "c1", Name: "fail", Arguments: json.RawMessage(`{}`)}},
				}, nil
			}
			return &Response{Content: "handled error"}, nil
		},
	})

	resp, err := reg.RunToolLoop(context.Background(), &Request{
		Model:    "gpt-4o",
		Messages: []Message{{Role: "user", Content: "test"}},
	}, &ToolLoopConfig{
		MaxIterations: 5,
		Tools:         []Tool{{Name: "fail", Description: "fail"}},
		Executor: func(_ context.Context, call ToolCall) (string, error) {
			return "", fmt.Errorf("tool execution failed")
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if resp.Content != "handled error" {
		t.Fatalf("expected 'handled error', got %q", resp.Content)
	}
}

func TestRunToolLoop_LLMError(t *testing.T) {
	reg := NewRegistry(testLogger())
	reg.Register(&mockProvider{
		name:   ProviderOpenAI,
		models: []string{"gpt-4o"},
		callFunc: func(_ context.Context, req *Request) (*Response, error) {
			return nil, fmt.Errorf("LLM unavailable")
		},
	})

	_, err := reg.RunToolLoop(context.Background(), &Request{
		Model:    "gpt-4o",
		Messages: []Message{{Role: "user", Content: "test"}},
	}, &ToolLoopConfig{
		MaxIterations: 5,
		Tools:         []Tool{{Name: "test", Description: "test"}},
		Executor: func(_ context.Context, call ToolCall) (string, error) {
			return "ok", nil
		},
	})
	if err == nil {
		t.Fatal("expected error when LLM fails")
	}
}

func TestRunToolLoop_DefaultMaxIterations(t *testing.T) {
	reg := NewRegistry(testLogger())
	callCount := 0
	reg.Register(&mockProvider{
		name:   ProviderOpenAI,
		models: []string{"gpt-4o"},
		callFunc: func(_ context.Context, req *Request) (*Response, error) {
			callCount++
			return &Response{
				ToolCalls: []ToolCall{{ID: "c1", Name: "loop", Arguments: json.RawMessage(`{}`)}},
			}, nil
		},
	})

	reg.RunToolLoop(context.Background(), &Request{
		Model:    "gpt-4o",
		Messages: []Message{{Role: "user", Content: "loop"}},
	}, &ToolLoopConfig{
		MaxIterations: 0, // should default to 10
		Tools:         []Tool{{Name: "loop", Description: "loop"}},
		Executor: func(_ context.Context, call ToolCall) (string, error) {
			return "ok", nil
		},
	})
	if callCount != defaultMaxToolIterations {
		t.Fatalf("expected %d iterations (default), got %d", defaultMaxToolIterations, callCount)
	}
}
