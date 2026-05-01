// Package agentloop provides the agent_loop step type that iterates:
// LLM decides action → execute tool → observe result → repeat until done/budget exhausted.
package agentloop

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"time"

	"github.com/foundry-ai/foundry/internal/llm"
	"github.com/foundry-ai/foundry/internal/model"
)

// LoopConfig configures the agent loop behavior.
type LoopConfig struct {
	MaxIterations int          `json:"max_iterations"`
	MaxCostUSD    float64      `json:"max_cost_usd"`
	StopCondition string       `json:"stop_condition"`
	Tools         []ToolConfig `json:"tools"`
	Model         string       `json:"model"`
	SystemPrompt  string       `json:"system_prompt"`
}

// ToolConfig defines a tool available to the agent.
type ToolConfig struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Handler     string `json:"handler"`
}

// IterationResult records a single iteration.
type IterationResult struct {
	Iteration  int             `json:"iteration"`
	Action     string          `json:"action"`
	ToolName   string          `json:"tool_name,omitempty"`
	ToolInput  json.RawMessage `json:"tool_input,omitempty"`
	ToolOutput json.RawMessage `json:"tool_output,omitempty"`
	Reasoning  string          `json:"reasoning"`
	CostUSD    float64         `json:"cost_usd"`
	Done       bool            `json:"done"`
}

// LoopResult is the output of an agent loop execution.
type LoopResult struct {
	FinalAnswer string            `json:"final_answer"`
	Iterations  []IterationResult `json:"iterations"`
	TotalCost   float64           `json:"total_cost"`
	StopReason  string            `json:"stop_reason"`
}

type agentDecision struct {
	Thought     string          `json:"thought"`
	Action      string          `json:"action"`
	ActionInput json.RawMessage `json:"action_input,omitempty"`
	FinalAnswer string          `json:"final_answer,omitempty"`
}

// Handler implements the agent_loop step handler.
type Handler struct {
	registry     *llm.Registry
	toolHandlers map[string]func(ctx context.Context, step model.Step, input []byte) ([]byte, float64, error)
	logger       *slog.Logger
}

// NewHandler creates a new agent loop handler.
func NewHandler(registry *llm.Registry, logger *slog.Logger) *Handler {
	return &Handler{
		registry:     registry,
		toolHandlers: make(map[string]func(ctx context.Context, step model.Step, input []byte) ([]byte, float64, error)),
		logger:       logger,
	}
}

// RegisterTool registers a tool handler that the agent can invoke.
func (h *Handler) RegisterTool(name string, handler func(ctx context.Context, step model.Step, input []byte) ([]byte, float64, error)) {
	h.toolHandlers[name] = handler
}

// Execute runs the agent loop: LLM decides → tool executes → observe → repeat.
func (h *Handler) Execute(ctx context.Context, step model.Step, input []byte) ([]byte, float64, error) {
	cfg, err := parseLoopConfig(step.Config)
	if err != nil {
		return nil, 0, fmt.Errorf("parsing agent loop config: %w", err)
	}

	if cfg.MaxIterations <= 0 {
		cfg.MaxIterations = 10
	}
	if cfg.MaxCostUSD <= 0 {
		cfg.MaxCostUSD = 1.0
	}

	result := &LoopResult{
		Iterations: make([]IterationResult, 0, cfg.MaxIterations),
	}

	toolDescriptions := h.buildToolDescriptions(cfg.Tools)
	systemPrompt := h.buildSystemPrompt(cfg.SystemPrompt, toolDescriptions)

	var history []llm.Message
	history = append(history, llm.Message{Role: "system", Content: systemPrompt})
	history = append(history, llm.Message{Role: "user", Content: string(input)})

	totalCost := 0.0

	for i := 1; i <= cfg.MaxIterations; i++ {
		select {
		case <-ctx.Done():
			result.StopReason = "context_cancelled"
			result.TotalCost = totalCost
			return h.marshalResult(result)
		default:
		}

		if totalCost >= cfg.MaxCostUSD {
			result.StopReason = "budget_exceeded"
			result.TotalCost = totalCost
			return h.marshalResult(result)
		}

		llmResp, err := h.registry.Call(ctx, &llm.Request{
			Model:       cfg.Model,
			Messages:    history,
			MaxTokens:   1024,
			Temperature: 0.3,
		})
		if err != nil {
			h.logger.Warn("agent loop LLM call failed",
				slog.String("step_id", step.ID), slog.Int("iteration", i),
				slog.String("error", err.Error()))
			result.StopReason = "llm_error"
			result.TotalCost = totalCost
			return h.marshalResult(result)
		}

		totalCost += llmResp.CostUSD
		iterResult := IterationResult{Iteration: i, CostUSD: llmResp.CostUSD}

		decision := h.parseDecision(llmResp.Content)
		iterResult.Reasoning = decision.Thought
		iterResult.Action = decision.Action

		if decision.FinalAnswer != "" || decision.Action == "finish" || decision.Action == "final_answer" {
			iterResult.Done = true
			result.FinalAnswer = decision.FinalAnswer
			if result.FinalAnswer == "" {
				result.FinalAnswer = llmResp.Content
			}
			result.Iterations = append(result.Iterations, iterResult)
			result.StopReason = "completed"
			result.TotalCost = totalCost
			return h.marshalResult(result)
		}

		if decision.Action != "" {
			iterResult.ToolName = decision.Action
			iterResult.ToolInput = decision.ActionInput

			toolOutput, toolCost, toolErr := h.executeTool(ctx, step, decision.Action, decision.ActionInput)
			totalCost += toolCost
			if toolErr != nil {
				toolOutput = []byte(fmt.Sprintf(`{"error": %q}`, toolErr.Error()))
			}
			iterResult.ToolOutput = toolOutput

			history = append(history,
				llm.Message{Role: "assistant", Content: llmResp.Content},
				llm.Message{Role: "user", Content: fmt.Sprintf("Observation: %s", string(toolOutput))},
			)
		} else {
			history = append(history, llm.Message{Role: "assistant", Content: llmResp.Content})
		}

		result.Iterations = append(result.Iterations, iterResult)
	}

	result.StopReason = "max_iterations"
	result.TotalCost = totalCost
	return h.marshalResult(result)
}

func (h *Handler) buildToolDescriptions(tools []ToolConfig) string {
	if len(tools) == 0 {
		return "No tools available."
	}
	desc := "Available tools:\n"
	for _, t := range tools {
		desc += fmt.Sprintf("- %s: %s\n", t.Name, t.Description)
	}
	return desc
}

func (h *Handler) buildSystemPrompt(userPrompt, toolDescriptions string) string {
	base := `You are an AI agent that solves tasks by reasoning and using tools.
Follow the ReAct pattern: Thought → Action → Observation → repeat.

Respond in JSON format:
{"thought": "your reasoning", "action": "tool_name", "action_input": {...}}
When done, respond with:
{"thought": "reasoning", "action": "final_answer", "final_answer": "your answer"}

` + toolDescriptions

	if userPrompt != "" {
		base = userPrompt + "\n\n" + base
	}
	return base
}

func (h *Handler) parseDecision(content string) agentDecision {
	var decision agentDecision
	if err := json.Unmarshal([]byte(content), &decision); err != nil {
		return agentDecision{FinalAnswer: content, Action: "final_answer"}
	}
	return decision
}

func (h *Handler) executeTool(ctx context.Context, step model.Step, toolName string, input json.RawMessage) ([]byte, float64, error) {
	handler, ok := h.toolHandlers[toolName]
	if !ok {
		return []byte(fmt.Sprintf(`{"error": "unknown tool: %s"}`, toolName)), 0, nil
	}
	toolCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	output, cost, err := handler(toolCtx, step, input)
	if err != nil {
		return nil, cost, fmt.Errorf("tool %s failed: %w", toolName, err)
	}
	return output, cost, nil
}

func (h *Handler) marshalResult(result *LoopResult) ([]byte, float64, error) {
	output, err := json.Marshal(result)
	if err != nil {
		return nil, result.TotalCost, fmt.Errorf("marshaling agent loop result: %w", err)
	}
	return output, result.TotalCost, nil
}

func parseLoopConfig(config map[string]interface{}) (*LoopConfig, error) {
	data, err := json.Marshal(config)
	if err != nil {
		return nil, err
	}
	var cfg LoopConfig
	if err := json.Unmarshal(data, &cfg); err != nil {
		return nil, err
	}
	return &cfg, nil
}
