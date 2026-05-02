package agentloop

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"testing"

	"github.com/foundry-ai/foundry/internal/llm"
	"github.com/foundry-ai/foundry/internal/model"
)

func agentTestLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError}))
}

// mockLLMProvider implements llm.LLMProvider for agent loop tests.
type mockLLMProvider struct {
	responses []*llm.Response
	errors    []error
	callIdx   int
}

func (m *mockLLMProvider) Name() llm.Provider   { return "mock" }
func (m *mockLLMProvider) Models() []string      { return []string{"mock-model"} }
func (m *mockLLMProvider) CallStream(ctx context.Context, req *llm.Request, onChunk func(llm.StreamChunk)) (*llm.Response, error) {
	return m.Call(ctx, req)
}
func (m *mockLLMProvider) Call(ctx context.Context, req *llm.Request) (*llm.Response, error) {
	if m.callIdx >= len(m.responses) {
		return nil, fmt.Errorf("no more mock responses")
	}
	idx := m.callIdx
	m.callIdx++
	if m.errors != nil && idx < len(m.errors) && m.errors[idx] != nil {
		return nil, m.errors[idx]
	}
	return m.responses[idx], nil
}

func setupAgentHandler(mock *mockLLMProvider) *Handler {
	registry := llm.NewRegistry(agentTestLogger())
	registry.Register(mock)
	return NewHandler(registry, agentTestLogger())
}

func TestExecute_LLMDecidesDoneImmediately(t *testing.T) {
	mock := &mockLLMProvider{
		responses: []*llm.Response{
			{Content: `{"thought":"done","action":"final_answer","final_answer":"42"}`, CostUSD: 0.01},
		},
	}
	handler := setupAgentHandler(mock)

	step := model.Step{
		ID:   "agent-step",
		Type: model.StepTypeAgentLoop,
		Config: map[string]interface{}{
			"max_iterations": float64(5),
			"max_cost_usd":   1.0,
			"model":          "mock/mock-model",
		},
	}

	output, cost, err := handler.Execute(context.Background(), step, []byte("what is the answer?"))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cost != 0.01 {
		t.Errorf("expected cost 0.01, got %f", cost)
	}

	var result LoopResult
	json.Unmarshal(output, &result)
	if result.FinalAnswer != "42" {
		t.Errorf("expected final answer '42', got %s", result.FinalAnswer)
	}
	if result.StopReason != "completed" {
		t.Errorf("expected stop reason 'completed', got %s", result.StopReason)
	}
	if len(result.Iterations) != 1 {
		t.Errorf("expected 1 iteration, got %d", len(result.Iterations))
	}
}

func TestExecute_MultiIterationWithToolCalls(t *testing.T) {
	mock := &mockLLMProvider{
		responses: []*llm.Response{
			{Content: `{"thought":"need to search","action":"search","action_input":{"query":"test"}}`, CostUSD: 0.005},
			{Content: `{"thought":"got result, done","action":"final_answer","final_answer":"found it"}`, CostUSD: 0.005},
		},
	}
	handler := setupAgentHandler(mock)
	handler.RegisterTool("search", func(ctx context.Context, step model.Step, input []byte) ([]byte, float64, error) {
		return []byte(`{"results":["result1"]}`), 0.001, nil
	})

	step := model.Step{
		ID: "agent-step",
		Config: map[string]interface{}{
			"max_iterations": float64(10),
			"max_cost_usd":   1.0,
			"model":          "mock/mock-model",
			"tools": []interface{}{
				map[string]interface{}{"name": "search", "description": "Search for info"},
			},
		},
	}

	output, cost, err := handler.Execute(context.Background(), step, []byte("find something"))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	var result LoopResult
	json.Unmarshal(output, &result)
	if len(result.Iterations) != 2 {
		t.Errorf("expected 2 iterations, got %d", len(result.Iterations))
	}
	if result.FinalAnswer != "found it" {
		t.Errorf("expected 'found it', got %s", result.FinalAnswer)
	}
	if cost < 0.01 {
		t.Errorf("expected cost >= 0.01, got %f", cost)
	}
}

func TestExecute_MaxIterationsReached(t *testing.T) {
	mock := &mockLLMProvider{
		responses: []*llm.Response{
			{Content: `{"thought":"thinking","action":"search","action_input":{}}`, CostUSD: 0.001},
			{Content: `{"thought":"thinking more","action":"search","action_input":{}}`, CostUSD: 0.001},
			{Content: `{"thought":"still thinking","action":"search","action_input":{}}`, CostUSD: 0.001},
		},
	}
	handler := setupAgentHandler(mock)

	step := model.Step{
		ID: "agent-step",
		Config: map[string]interface{}{
			"max_iterations": float64(2),
			"max_cost_usd":   10.0,
			"model":          "mock/mock-model",
		},
	}

	output, _, err := handler.Execute(context.Background(), step, []byte("task"))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	var result LoopResult
	json.Unmarshal(output, &result)
	if result.StopReason != "max_iterations" {
		t.Errorf("expected stop reason 'max_iterations', got %s", result.StopReason)
	}
}

func TestExecute_BudgetExhausted(t *testing.T) {
	mock := &mockLLMProvider{
		responses: []*llm.Response{
			{Content: `{"thought":"thinking","action":"search","action_input":{}}`, CostUSD: 0.5},
			{Content: `{"thought":"thinking","action":"search","action_input":{}}`, CostUSD: 0.6},
		},
	}
	handler := setupAgentHandler(mock)

	step := model.Step{
		ID: "agent-step",
		Config: map[string]interface{}{
			"max_iterations": float64(10),
			"max_cost_usd":   0.8,
			"model":          "mock/mock-model",
		},
	}

	output, _, err := handler.Execute(context.Background(), step, []byte("task"))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	var result LoopResult
	json.Unmarshal(output, &result)
	if result.StopReason != "budget_exceeded" {
		t.Errorf("expected stop reason 'budget_exceeded', got %s", result.StopReason)
	}
}

func TestParseDecision_ValidJSON(t *testing.T) {
	handler := NewHandler(nil, agentTestLogger())
	decision := handler.parseDecision(`{"thought":"reasoning","action":"search","action_input":{"q":"test"}}`)
	if decision.Thought != "reasoning" {
		t.Errorf("expected thought 'reasoning', got %s", decision.Thought)
	}
	if decision.Action != "search" {
		t.Errorf("expected action 'search', got %s", decision.Action)
	}
}

func TestParseDecision_MalformedJSON(t *testing.T) {
	handler := NewHandler(nil, agentTestLogger())
	decision := handler.parseDecision("not valid json at all")
	if decision.Action != "final_answer" {
		t.Errorf("expected fallback to final_answer, got %s", decision.Action)
	}
	if decision.FinalAnswer != "not valid json at all" {
		t.Errorf("expected content as final answer, got %s", decision.FinalAnswer)
	}
}

func TestParseDecision_EmptyFields(t *testing.T) {
	handler := NewHandler(nil, agentTestLogger())
	decision := handler.parseDecision(`{}`)
	if decision.Action != "" {
		t.Errorf("expected empty action, got %s", decision.Action)
	}
}

func TestExecuteTool_UnregisteredTool(t *testing.T) {
	handler := NewHandler(nil, agentTestLogger())
	output, cost, err := handler.executeTool(context.Background(), model.Step{}, "unknown_tool", nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cost != 0 {
		t.Errorf("expected 0 cost for unknown tool, got %f", cost)
	}
	if output == nil {
		t.Fatal("expected output with error message")
	}
}

func TestExecuteTool_RegisteredTool(t *testing.T) {
	handler := NewHandler(nil, agentTestLogger())
	handler.RegisterTool("my_tool", func(ctx context.Context, step model.Step, input []byte) ([]byte, float64, error) {
		return []byte(`{"result":"ok"}`), 0.01, nil
	})

	output, cost, err := handler.executeTool(context.Background(), model.Step{}, "my_tool", []byte(`{}`))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cost != 0.01 {
		t.Errorf("expected cost 0.01, got %f", cost)
	}
	if string(output) != `{"result":"ok"}` {
		t.Errorf("unexpected output: %s", output)
	}
}

func TestExecuteTool_ToolError(t *testing.T) {
	handler := NewHandler(nil, agentTestLogger())
	handler.RegisterTool("failing_tool", func(ctx context.Context, step model.Step, input []byte) ([]byte, float64, error) {
		return nil, 0, fmt.Errorf("tool broke")
	})

	_, _, err := handler.executeTool(context.Background(), model.Step{}, "failing_tool", nil)
	if err == nil {
		t.Fatal("expected error from failing tool")
	}
}

func TestExecute_ContextCancellation(t *testing.T) {
	mock := &mockLLMProvider{
		responses: []*llm.Response{
			{Content: `{"thought":"thinking","action":"search","action_input":{}}`, CostUSD: 0.001},
		},
	}
	handler := setupAgentHandler(mock)

	ctx, cancel := context.WithCancel(context.Background())
	cancel() // Cancel immediately

	step := model.Step{
		ID: "agent-step",
		Config: map[string]interface{}{
			"max_iterations": float64(10),
			"max_cost_usd":   10.0,
			"model":          "mock/mock-model",
		},
	}

	output, _, err := handler.Execute(ctx, step, []byte("task"))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	var result LoopResult
	json.Unmarshal(output, &result)
	if result.StopReason != "context_cancelled" {
		t.Errorf("expected stop reason 'context_cancelled', got %s", result.StopReason)
	}
}

func TestExecute_LLMError(t *testing.T) {
	mock := &mockLLMProvider{
		responses: []*llm.Response{nil},
		errors:    []error{fmt.Errorf("LLM service down")},
	}
	handler := setupAgentHandler(mock)

	step := model.Step{
		ID: "agent-step",
		Config: map[string]interface{}{
			"max_iterations": float64(5),
			"max_cost_usd":   1.0,
			"model":          "mock/mock-model",
		},
	}

	output, _, err := handler.Execute(context.Background(), step, []byte("task"))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	var result LoopResult
	json.Unmarshal(output, &result)
	if result.StopReason != "llm_error" {
		t.Errorf("expected stop reason 'llm_error', got %s", result.StopReason)
	}
}

func TestExecute_DefaultConfig(t *testing.T) {
	mock := &mockLLMProvider{
		responses: []*llm.Response{
			{Content: `{"thought":"done","action":"final_answer","final_answer":"ok"}`, CostUSD: 0.001},
		},
	}
	handler := setupAgentHandler(mock)

	step := model.Step{
		ID: "agent-step",
		Config: map[string]interface{}{
			"model": "mock/mock-model",
		},
	}

	output, _, err := handler.Execute(context.Background(), step, []byte("task"))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	var result LoopResult
	json.Unmarshal(output, &result)
	if result.StopReason != "completed" {
		t.Errorf("expected completed, got %s", result.StopReason)
	}
}

func TestBuildToolDescriptions(t *testing.T) {
	handler := NewHandler(nil, agentTestLogger())

	desc := handler.buildToolDescriptions(nil)
	if desc != "No tools available." {
		t.Errorf("expected 'No tools available.', got %s", desc)
	}

	desc = handler.buildToolDescriptions([]ToolConfig{
		{Name: "search", Description: "Search the web"},
	})
	if desc == "No tools available." {
		t.Error("expected tool descriptions")
	}
}

func TestBuildSystemPrompt(t *testing.T) {
	handler := NewHandler(nil, agentTestLogger())

	prompt := handler.buildSystemPrompt("", "No tools available.")
	if prompt == "" {
		t.Error("expected non-empty system prompt")
	}

	prompt = handler.buildSystemPrompt("Custom instructions", "No tools available.")
	if len(prompt) == 0 {
		t.Error("expected non-empty prompt with custom instructions")
	}
}
