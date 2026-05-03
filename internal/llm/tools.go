package llm

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
)

// Tool represents a function/tool that can be called by the LLM.
type Tool struct {
	Name        string                 `json:"name"`
	Description string                 `json:"description"`
	Parameters  map[string]interface{} `json:"parameters"` // JSON Schema
}

// ToolCall represents a tool invocation requested by the LLM.
type ToolCall struct {
	ID        string          `json:"id"`
	Name      string          `json:"name"`
	Arguments json.RawMessage `json:"arguments"`
}

// ToolResult represents the result of executing a tool call.
type ToolResult struct {
	ToolCallID string `json:"tool_call_id"`
	Content    string `json:"content"`
	IsError    bool   `json:"is_error,omitempty"`
}

// ToolExecutor is a function that executes a tool call and returns the result.
type ToolExecutor func(ctx context.Context, call ToolCall) (string, error)

// ToolLoopConfig configures the multi-turn tool-use loop.
type ToolLoopConfig struct {
	MaxIterations int          `json:"max_iterations"`
	Tools         []Tool       `json:"tools"`
	Executor      ToolExecutor `json:"-"`
}

const defaultMaxToolIterations = 10

// RunToolLoop executes a multi-turn tool-use conversation loop.
// The LLM is called repeatedly until it stops requesting tool calls
// or the max iteration limit is reached.
func (r *Registry) RunToolLoop(ctx context.Context, req *Request, config *ToolLoopConfig) (*Response, error) {
	if config == nil || len(config.Tools) == 0 {
		return r.Call(ctx, req)
	}
	if config.Executor == nil {
		return nil, fmt.Errorf("tool executor is required for tool loop")
	}

	maxIter := config.MaxIterations
	if maxIter <= 0 {
		maxIter = defaultMaxToolIterations
	}

	req.Tools = config.Tools
	messages := make([]Message, len(req.Messages))
	copy(messages, req.Messages)

	var totalInputTokens, totalOutputTokens int
	var totalCost, totalLatency float64
	var lastResp *Response

	for i := 0; i < maxIter; i++ {
		req.Messages = messages

		resp, err := r.Call(ctx, req)
		if err != nil {
			return nil, fmt.Errorf("tool loop iteration %d: %w", i+1, err)
		}

		totalInputTokens += resp.InputTokens
		totalOutputTokens += resp.OutputTokens
		totalCost += resp.CostUSD
		totalLatency += resp.Latency
		lastResp = resp

		if len(resp.ToolCalls) == 0 {
			break
		}

		// Add assistant message with tool calls
		messages = append(messages, Message{
			Role:      "assistant",
			Content:   resp.Content,
			ToolCalls: resp.ToolCalls,
		})

		// Execute each tool call and collect results
		for _, tc := range resp.ToolCalls {
			result, execErr := config.Executor(ctx, tc)
			isError := execErr != nil
			content := result
			if execErr != nil {
				content = execErr.Error()
			}

			messages = append(messages, Message{
				Role:       "tool",
				Content:    content,
				ToolCallID: tc.ID,
			})

			r.logger.Debug("tool call executed",
				slog.String("tool", tc.Name),
				slog.String("call_id", tc.ID),
				slog.Bool("error", isError))
		}
	}

	if lastResp != nil {
		lastResp.InputTokens = totalInputTokens
		lastResp.OutputTokens = totalOutputTokens
		lastResp.CostUSD = totalCost
		lastResp.Latency = totalLatency
	}

	return lastResp, nil
}
