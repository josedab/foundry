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

// GoogleProvider implements the LLMProvider interface for Google Gemini.
type GoogleProvider struct {
	baseHTTPProvider
}

var googlePricing = map[string]ModelPricing{
	"gemini-2.0-flash": {InputPer1K: 0.0001, OutputPer1K: 0.0004},
	"gemini-1.5-pro":   {InputPer1K: 0.00125, OutputPer1K: 0.005},
	"gemini-1.5-flash": {InputPer1K: 0.000075, OutputPer1K: 0.0003},
}

// NewGoogleProvider creates a new Google Gemini provider.
func NewGoogleProvider(apiKey, baseURL string) *GoogleProvider {
	if baseURL == "" {
		baseURL = "https://generativelanguage.googleapis.com/v1beta"
	}
	return &GoogleProvider{
		baseHTTPProvider: baseHTTPProvider{
			client:  newHTTPClient(),
			apiKey:  apiKey,
			baseURL: baseURL,
		},
	}
}

func (p *GoogleProvider) Name() Provider { return ProviderGoogle }

func (p *GoogleProvider) Models() []string {
	return []string{"gemini-2.0-flash", "gemini-1.5-pro", "gemini-1.5-flash"}
}

type googleRequest struct {
	Contents         []googleContent        `json:"contents"`
	GenerationConfig googleGenerationConfig `json:"generationConfig,omitempty"`
	Tools            []googleTool           `json:"tools,omitempty"`
}

type googleContent struct {
	Role  string       `json:"role"`
	Parts []googlePart `json:"parts"`
}

type googlePart struct {
	Text         string              `json:"text,omitempty"`
	FunctionCall *googleFunctionCall `json:"functionCall,omitempty"`
	FunctionResponse *googleFunctionResponse `json:"functionResponse,omitempty"`
}

type googleFunctionCall struct {
	Name string                 `json:"name"`
	Args map[string]interface{} `json:"args"`
}

type googleFunctionResponse struct {
	Name     string                 `json:"name"`
	Response map[string]interface{} `json:"response"`
}

type googleTool struct {
	FunctionDeclarations []googleFunctionDecl `json:"functionDeclarations"`
}

type googleFunctionDecl struct {
	Name        string                 `json:"name"`
	Description string                 `json:"description"`
	Parameters  map[string]interface{} `json:"parameters"`
}

type googleGenerationConfig struct {
	MaxOutputTokens int     `json:"maxOutputTokens,omitempty"`
	Temperature     float64 `json:"temperature,omitempty"`
}

type googleResponse struct {
	Candidates []struct {
		Content struct {
			Parts []struct {
				Text         string              `json:"text,omitempty"`
				FunctionCall *googleFunctionCall `json:"functionCall,omitempty"`
			} `json:"parts"`
		} `json:"content"`
	} `json:"candidates"`
	UsageMetadata struct {
		PromptTokenCount     int `json:"promptTokenCount"`
		CandidatesTokenCount int `json:"candidatesTokenCount"`
	} `json:"usageMetadata"`
}

func (p *GoogleProvider) Call(ctx context.Context, req *Request) (*Response, error) {
	start := time.Now()
	var contents []googleContent
	for _, m := range req.Messages {
		role := m.Role
		if role == "system" || role == "assistant" {
			role = "model"
		}
		if role == "" {
			role = "user"
		}
		if role == "tool" {
			// Tool results go back as user messages with functionResponse parts
			var respData map[string]interface{}
			json.Unmarshal([]byte(m.Content), &respData)
			if respData == nil {
				respData = map[string]interface{}{"result": m.Content}
			}
			contents = append(contents, googleContent{
				Role: "user",
				Parts: []googlePart{{
					FunctionResponse: &googleFunctionResponse{
						Name:     m.ToolCallID,
						Response: respData,
					},
				}},
			})
			continue
		}
		parts := []googlePart{}
		if m.Content != "" {
			parts = append(parts, googlePart{Text: m.Content})
		}
		for _, tc := range m.ToolCalls {
			var args map[string]interface{}
			json.Unmarshal(tc.Arguments, &args)
			parts = append(parts, googlePart{
				FunctionCall: &googleFunctionCall{Name: tc.Name, Args: args},
			})
		}
		if len(parts) == 0 {
			parts = append(parts, googlePart{Text: ""})
		}
		contents = append(contents, googleContent{Role: role, Parts: parts})
	}

	body := googleRequest{
		Contents: contents,
		GenerationConfig: googleGenerationConfig{
			MaxOutputTokens: req.MaxTokens,
			Temperature:     req.Temperature,
		},
	}

	if len(req.Tools) > 0 {
		var decls []googleFunctionDecl
		for _, t := range req.Tools {
			decls = append(decls, googleFunctionDecl{
				Name:        t.Name,
				Description: t.Description,
				Parameters:  t.Parameters,
			})
		}
		body.Tools = []googleTool{{FunctionDeclarations: decls}}
	}

	bodyBytes, err := json.Marshal(body)
	if err != nil {
		return nil, fmt.Errorf("marshaling request: %w", err)
	}

	url := fmt.Sprintf("%s/models/%s:generateContent", p.baseURL, req.Model)
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, url, strings.NewReader(string(bodyBytes)))
	if err != nil {
		return nil, fmt.Errorf("creating request: %w", err)
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("X-Goog-Api-Key", p.apiKey)

	httpResp, err := p.client.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("calling Google: %w", err)
	}
	defer httpResp.Body.Close()

	if httpResp.StatusCode != http.StatusOK {
		respBody, _ := io.ReadAll(io.LimitReader(httpResp.Body, 1024))
		slog.Error("Google API error", slog.Int("status", httpResp.StatusCode), slog.String("body", string(respBody)))
		return nil, fmt.Errorf("Google API error (status %d)", httpResp.StatusCode)
	}

	var gResp googleResponse
	if err := json.NewDecoder(httpResp.Body).Decode(&gResp); err != nil {
		return nil, fmt.Errorf("decoding response: %w", err)
	}

	content := ""
	var toolCalls []ToolCall
	if len(gResp.Candidates) > 0 {
		for _, part := range gResp.Candidates[0].Content.Parts {
			if part.Text != "" {
				content += part.Text
			}
			if part.FunctionCall != nil {
				args, _ := json.Marshal(part.FunctionCall.Args)
				toolCalls = append(toolCalls, ToolCall{
					ID:        fmt.Sprintf("call_%s", part.FunctionCall.Name),
					Name:      part.FunctionCall.Name,
					Arguments: args,
				})
			}
		}
	}

	pricing := googlePricing[req.Model]
	costUSD := pricing.CalculateCost(gResp.UsageMetadata.PromptTokenCount, gResp.UsageMetadata.CandidatesTokenCount)

	return &Response{
		Content:      content,
		Model:        req.Model,
		Provider:     string(ProviderGoogle),
		InputTokens:  gResp.UsageMetadata.PromptTokenCount,
		OutputTokens: gResp.UsageMetadata.CandidatesTokenCount,
		CostUSD:      costUSD,
		Latency:      time.Since(start).Seconds(),
		ToolCalls:    toolCalls,
	}, nil
}

func (p *GoogleProvider) CallStream(ctx context.Context, req *Request, onChunk func(StreamChunk)) (*Response, error) {
	return p.Call(ctx, req)
}
