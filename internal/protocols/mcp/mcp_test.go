package mcp

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"log/slog"

	"github.com/foundry-ai/foundry/internal/model"
)

func TestListTools(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req JSONRPCRequest
		json.NewDecoder(r.Body).Decode(&req)

		result := map[string]interface{}{
			"tools": []Tool{
				{Name: "search", Description: "Search the web"},
				{Name: "calculate", Description: "Do math"},
			},
		}
		data, _ := json.Marshal(result)
		resp := JSONRPCResponse{JSONRPC: "2.0", ID: req.ID, Result: data}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(resp)
	}))
	defer srv.Close()

	client := NewClient(srv.URL, "", slog.Default())
	tools, err := client.ListTools(context.Background())
	if err != nil {
		t.Fatalf("ListTools: %v", err)
	}
	if len(tools) != 2 {
		t.Fatalf("expected 2 tools, got %d", len(tools))
	}
	if tools[0].Name != "search" {
		t.Errorf("expected 'search', got %q", tools[0].Name)
	}
}

func TestCallTool(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req JSONRPCRequest
		json.NewDecoder(r.Body).Decode(&req)

		result := ToolResult{
			Content: []ContentPart{{Type: "text", Text: "42"}},
		}
		data, _ := json.Marshal(result)
		resp := JSONRPCResponse{JSONRPC: "2.0", ID: req.ID, Result: data}
		json.NewEncoder(w).Encode(resp)
	}))
	defer srv.Close()

	client := NewClient(srv.URL, "", slog.Default())
	result, err := client.CallTool(context.Background(), "calculate", map[string]interface{}{"expr": "6*7"})
	if err != nil {
		t.Fatalf("CallTool: %v", err)
	}
	if len(result.Content) != 1 || result.Content[0].Text != "42" {
		t.Errorf("unexpected result: %+v", result)
	}
}

func TestServerRegistry(t *testing.T) {
	logger := slog.Default()
	registry := NewServerRegistry(logger)

	registry.Register("test-server", "http://localhost:9999", "key123")
	srv, ok := registry.Get("test-server")
	if !ok {
		t.Fatal("server not found")
	}
	if srv.Name != "test-server" {
		t.Errorf("expected 'test-server', got %q", srv.Name)
	}

	all := registry.List()
	if len(all) != 1 {
		t.Errorf("expected 1 server, got %d", len(all))
	}
}

func TestMCPStepHandler(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req JSONRPCRequest
		json.NewDecoder(r.Body).Decode(&req)

		result := ToolResult{
			Content: []ContentPart{{Type: "text", Text: "result"}},
		}
		data, _ := json.Marshal(result)
		resp := JSONRPCResponse{JSONRPC: "2.0", ID: req.ID, Result: data}
		json.NewEncoder(w).Encode(resp)
	}))
	defer srv.Close()

	logger := slog.Default()
	registry := NewServerRegistry(logger)
	handler := NewStepHandler(registry, logger)

	step := model.Step{
		ID: "mcp-step",
		Config: map[string]interface{}{
			"server_url": srv.URL,
			"tool":       "search",
			"arguments":  map[string]interface{}{"query": "test"},
		},
	}

	output, cost, err := handler(context.Background(), step, nil)
	if err != nil {
		t.Fatalf("handler: %v", err)
	}
	if cost != 0 {
		t.Errorf("expected 0 cost, got %f", cost)
	}
	if len(output) == 0 {
		t.Error("expected non-empty output")
	}
}
