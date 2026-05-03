package llm

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"time"
)

// OllamaProvider implements the LLMProvider interface for Ollama (local models).
type OllamaProvider struct {
	baseHTTPProvider
}

// NewOllamaProvider creates a new Ollama provider.
func NewOllamaProvider(baseURL string) *OllamaProvider {
	if baseURL == "" {
		baseURL = "http://localhost:11434"
	}
	return &OllamaProvider{
		baseHTTPProvider: baseHTTPProvider{
			client:  newHTTPClient(),
			baseURL: baseURL,
		},
	}
}

func (p *OllamaProvider) Name() Provider { return ProviderOllama }

func (p *OllamaProvider) Models() []string {
	return []string{"llama3", "llama3:70b", "mistral", "codellama", "mixtral"}
}

type ollamaRequest struct {
	Model    string                 `json:"model"`
	Messages []ollamaMessage        `json:"messages"`
	Stream   bool                   `json:"stream"`
	Options  map[string]interface{} `json:"options,omitempty"`
	Tools    []ollamaTool           `json:"tools,omitempty"`
}

type ollamaMessage struct {
	Role      string           `json:"role"`
	Content   string           `json:"content"`
	ToolCalls []ollamaToolCall `json:"tool_calls,omitempty"`
}

type ollamaTool struct {
	Type     string `json:"type"`
	Function struct {
		Name        string                 `json:"name"`
		Description string                 `json:"description"`
		Parameters  map[string]interface{} `json:"parameters"`
	} `json:"function"`
}

type ollamaToolCall struct {
	Function struct {
		Name      string                 `json:"name"`
		Arguments map[string]interface{} `json:"arguments"`
	} `json:"function"`
}

type ollamaResponse struct {
	Message struct {
		Content   string           `json:"content"`
		ToolCalls []ollamaToolCall `json:"tool_calls,omitempty"`
	} `json:"message"`
	Model           string `json:"model"`
	PromptEvalCount int    `json:"prompt_eval_count"`
	EvalCount       int    `json:"eval_count"`
}

func (p *OllamaProvider) Call(ctx context.Context, req *Request) (*Response, error) {
	start := time.Now()
	messages := make([]ollamaMessage, len(req.Messages))
	for i, m := range req.Messages {
		msg := ollamaMessage{Role: m.Role, Content: m.Content}
		for _, tc := range m.ToolCalls {
			var args map[string]interface{}
			json.Unmarshal(tc.Arguments, &args)
			msg.ToolCalls = append(msg.ToolCalls, ollamaToolCall{
				Function: struct {
					Name      string                 `json:"name"`
					Arguments map[string]interface{} `json:"arguments"`
				}{Name: tc.Name, Arguments: args},
			})
		}
		messages[i] = msg
	}

	options := make(map[string]interface{})
	if req.Temperature > 0 {
		options["temperature"] = req.Temperature
	}
	if req.MaxTokens > 0 {
		options["num_predict"] = req.MaxTokens
	}

	body := ollamaRequest{
		Model:    req.Model,
		Messages: messages,
		Stream:   false,
		Options:  options,
	}

	for _, t := range req.Tools {
		ot := ollamaTool{Type: "function"}
		ot.Function.Name = t.Name
		ot.Function.Description = t.Description
		ot.Function.Parameters = t.Parameters
		body.Tools = append(body.Tools, ot)
	}

	bodyBytes, err := json.Marshal(body)
	if err != nil {
		return nil, fmt.Errorf("marshaling request: %w", err)
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, p.baseURL+"/api/chat", strings.NewReader(string(bodyBytes)))
	if err != nil {
		return nil, fmt.Errorf("creating request: %w", err)
	}
	httpReq.Header.Set("Content-Type", "application/json")

	httpResp, err := p.client.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("calling Ollama: %w", err)
	}
	defer httpResp.Body.Close()

	if httpResp.StatusCode != http.StatusOK {
		respBody, _ := io.ReadAll(io.LimitReader(httpResp.Body, 1024))
		slog.Error("Ollama API error", slog.Int("status", httpResp.StatusCode), slog.String("body", string(respBody)))
		return nil, fmt.Errorf("Ollama API error (status %d)", httpResp.StatusCode)
	}

	var ollamaResp ollamaResponse
	if err := json.NewDecoder(httpResp.Body).Decode(&ollamaResp); err != nil {
		return nil, fmt.Errorf("decoding response: %w", err)
	}

	var toolCalls []ToolCall
	for _, tc := range ollamaResp.Message.ToolCalls {
		args, _ := json.Marshal(tc.Function.Arguments)
		toolCalls = append(toolCalls, ToolCall{
			ID:        fmt.Sprintf("call_%s_%d", tc.Function.Name, start.UnixNano()),
			Name:      tc.Function.Name,
			Arguments: args,
		})
	}

	return &Response{
		Content:      ollamaResp.Message.Content,
		Model:        ollamaResp.Model,
		Provider:     string(ProviderOllama),
		InputTokens:  ollamaResp.PromptEvalCount,
		OutputTokens: ollamaResp.EvalCount,
		CostUSD:      0,
		Latency:      time.Since(start).Seconds(),
		ToolCalls:    toolCalls,
	}, nil
}

func (p *OllamaProvider) CallStream(ctx context.Context, req *Request, onChunk func(StreamChunk)) (*Response, error) {
	return p.Call(ctx, req)
}
