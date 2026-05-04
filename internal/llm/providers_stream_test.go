package llm

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestOpenAICallStream_DelegatesToCall(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		resp := openAIResponse{
			Model: "gpt-4o",
		}
		resp.Choices = append(resp.Choices, struct {
			Message struct {
				Content   string           `json:"content"`
				ToolCalls []openAIToolCall `json:"tool_calls,omitempty"`
			} `json:"message"`
			FinishReason string `json:"finish_reason"`
		}{
			Message: struct {
				Content   string           `json:"content"`
				ToolCalls []openAIToolCall `json:"tool_calls,omitempty"`
			}{Content: "streamed response"},
			FinishReason: "stop",
		})
		resp.Usage.PromptTokens = 10
		resp.Usage.CompletionTokens = 5
		json.NewEncoder(w).Encode(resp)
	}))
	defer srv.Close()

	p := NewOpenAIProvider("test-key", srv.URL)
	resp, err := p.CallStream(context.Background(), &Request{
		Model:    "gpt-4o",
		Messages: []Message{{Role: "user", Content: "hi"}},
	}, func(sc StreamChunk) {})
	if err != nil {
		t.Fatalf("CallStream error: %v", err)
	}
	if resp.Content != "streamed response" {
		t.Errorf("content = %q, want %q", resp.Content, "streamed response")
	}
	if resp.Provider != "openai" {
		t.Errorf("provider = %q", resp.Provider)
	}
}

func TestAnthropicCallStream_DelegatesToCall(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("x-api-key") != "test-key" {
			t.Error("missing x-api-key header")
		}
		resp := anthropicResponse{
			Model: "claude-sonnet-4-20250514",
		}
		resp.Content = append(resp.Content, struct {
			Type  string          `json:"type"`
			Text  string          `json:"text,omitempty"`
			ID    string          `json:"id,omitempty"`
			Name  string          `json:"name,omitempty"`
			Input json.RawMessage `json:"input,omitempty"`
		}{Type: "text", Text: "anthropic response"})
		resp.Usage.InputTokens = 10
		resp.Usage.OutputTokens = 5
		json.NewEncoder(w).Encode(resp)
	}))
	defer srv.Close()

	p := NewAnthropicProvider("test-key", srv.URL)
	resp, err := p.CallStream(context.Background(), &Request{
		Model:     "claude-sonnet-4-20250514",
		Messages:  []Message{{Role: "user", Content: "hi"}},
		MaxTokens: 100,
	}, func(sc StreamChunk) {})
	if err != nil {
		t.Fatalf("CallStream error: %v", err)
	}
	if resp.Content != "anthropic response" {
		t.Errorf("content = %q", resp.Content)
	}
}

func TestGoogleCallStream_DelegatesToCall(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Goog-Api-Key") != "test-key" {
			t.Error("missing API key header")
		}
		resp := googleResponse{}
		resp.Candidates = append(resp.Candidates, struct {
			Content struct {
				Parts []struct {
					Text         string              `json:"text,omitempty"`
					FunctionCall *googleFunctionCall `json:"functionCall,omitempty"`
				} `json:"parts"`
			} `json:"content"`
		}{
			Content: struct {
				Parts []struct {
					Text         string              `json:"text,omitempty"`
					FunctionCall *googleFunctionCall `json:"functionCall,omitempty"`
				} `json:"parts"`
			}{
				Parts: []struct {
					Text         string              `json:"text,omitempty"`
					FunctionCall *googleFunctionCall `json:"functionCall,omitempty"`
				}{{Text: "google response"}},
			},
		})
		resp.UsageMetadata.PromptTokenCount = 10
		resp.UsageMetadata.CandidatesTokenCount = 5
		json.NewEncoder(w).Encode(resp)
	}))
	defer srv.Close()

	p := NewGoogleProvider("test-key", srv.URL)
	resp, err := p.CallStream(context.Background(), &Request{
		Model:    "gemini-2.0-flash",
		Messages: []Message{{Role: "user", Content: "hi"}},
	}, func(sc StreamChunk) {})
	if err != nil {
		t.Fatalf("CallStream error: %v", err)
	}
	if resp.Content != "google response" {
		t.Errorf("content = %q", resp.Content)
	}
}

func TestOllamaCallStream_DelegatesToCall(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		resp := ollamaResponse{Model: "llama3"}
		resp.Message.Content = "ollama response"
		resp.PromptEvalCount = 10
		resp.EvalCount = 5
		json.NewEncoder(w).Encode(resp)
	}))
	defer srv.Close()

	p := NewOllamaProvider(srv.URL)
	resp, err := p.CallStream(context.Background(), &Request{
		Model:    "llama3",
		Messages: []Message{{Role: "user", Content: "hi"}},
	}, func(sc StreamChunk) {})
	if err != nil {
		t.Fatalf("CallStream error: %v", err)
	}
	if resp.Content != "ollama response" {
		t.Errorf("content = %q", resp.Content)
	}
	if resp.CostUSD != 0 {
		t.Errorf("ollama cost should be 0, got %f", resp.CostUSD)
	}
}

func TestProviderCallStream_HTTPErrors(t *testing.T) {
	for _, statusCode := range []int{401, 429, 500} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Error(w, "error", statusCode)
		}))

		t.Run(fmt.Sprintf("OpenAI_%d", statusCode), func(t *testing.T) {
			p := NewOpenAIProvider("key", srv.URL)
			_, err := p.CallStream(context.Background(), &Request{
				Model: "gpt-4o", Messages: []Message{{Role: "user", Content: "hi"}},
			}, nil)
			if err == nil {
				t.Error("expected error")
			}
		})

		t.Run(fmt.Sprintf("Anthropic_%d", statusCode), func(t *testing.T) {
			p := NewAnthropicProvider("key", srv.URL)
			_, err := p.CallStream(context.Background(), &Request{
				Model: "claude-sonnet-4-20250514", Messages: []Message{{Role: "user", Content: "hi"}},
			}, nil)
			if err == nil {
				t.Error("expected error")
			}
		})

		t.Run(fmt.Sprintf("Google_%d", statusCode), func(t *testing.T) {
			p := NewGoogleProvider("key", srv.URL)
			_, err := p.CallStream(context.Background(), &Request{
				Model: "gemini-2.0-flash", Messages: []Message{{Role: "user", Content: "hi"}},
			}, nil)
			if err == nil {
				t.Error("expected error")
			}
		})

		t.Run(fmt.Sprintf("Ollama_%d", statusCode), func(t *testing.T) {
			p := NewOllamaProvider(srv.URL)
			_, err := p.CallStream(context.Background(), &Request{
				Model: "llama3", Messages: []Message{{Role: "user", Content: "hi"}},
			}, nil)
			if err == nil {
				t.Error("expected error")
			}
		})

		srv.Close()
	}
}

func TestProviderCallStream_ContextCancellation(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Hang forever — the client should cancel
		<-r.Context().Done()
	}))
	defer srv.Close()

	ctx, cancel := context.WithCancel(context.Background())
	cancel() // cancel immediately

	p := NewOpenAIProvider("key", srv.URL)
	_, err := p.CallStream(ctx, &Request{
		Model: "gpt-4o", Messages: []Message{{Role: "user", Content: "hi"}},
	}, nil)
	if err == nil {
		t.Error("expected error from cancelled context")
	}
}

func TestProviderCallStream_MalformedJSON(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(200)
		w.Write([]byte("{invalid json"))
	}))
	defer srv.Close()

	providers := []struct {
		name string
		p    LLMProvider
	}{
		{"openai", NewOpenAIProvider("key", srv.URL)},
		{"anthropic", NewAnthropicProvider("key", srv.URL)},
		{"google", NewGoogleProvider("key", srv.URL)},
		{"ollama", NewOllamaProvider(srv.URL)},
	}
	for _, prov := range providers {
		t.Run(prov.name, func(t *testing.T) {
			_, err := prov.p.CallStream(context.Background(), &Request{
				Model: "model", Messages: []Message{{Role: "user", Content: "hi"}},
			}, func(sc StreamChunk) {})
			if err == nil {
				t.Error("expected error for malformed JSON")
			}
		})
	}
}
