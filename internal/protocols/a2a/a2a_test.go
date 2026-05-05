package a2a

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"log/slog"

	"github.com/foundry-ai/foundry/internal/model"
)

func TestAgentCardDiscovery(t *testing.T) {
	card := AgentCard{
		Name:        "test-agent",
		Description: "A test agent",
		URL:         "http://localhost:8080",
		Capabilities: Capabilities{Streaming: true},
		Skills: []Skill{{ID: "s1", Name: "search", Description: "search the web"}},
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == AgentCardPath {
			w.Header().Set("Content-Type", "application/json")
			json.NewEncoder(w).Encode(card)
			return
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()

	logger := slog.Default()
	client := NewClient(srv.URL, "", logger)
	discovered, err := client.DiscoverAgent(context.Background())
	if err != nil {
		t.Fatalf("DiscoverAgent: %v", err)
	}
	if discovered.Name != "test-agent" {
		t.Errorf("expected name 'test-agent', got %q", discovered.Name)
	}
	if len(discovered.Skills) != 1 {
		t.Errorf("expected 1 skill, got %d", len(discovered.Skills))
	}
}

func TestSendTask(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req JSONRPCRequest
		json.NewDecoder(r.Body).Decode(&req)

		task := Task{
			ID:    "task-1",
			State: TaskStateCompleted,
			Artifacts: []Artifact{{
				Parts: []Part{{Type: "text", Text: "result"}},
			}},
		}
		data, _ := json.Marshal(task)
		resp := JSONRPCResponse{JSONRPC: "2.0", ID: req.ID, Result: data}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(resp)
	}))
	defer srv.Close()

	client := NewClient(srv.URL, "", slog.Default())
	task, err := client.SendTask(context.Background(), SendTaskParams{
		ID:      "task-1",
		Message: TaskMessage{Role: "user", Parts: []Part{{Type: "text", Text: "hello"}}},
	})
	if err != nil {
		t.Fatalf("SendTask: %v", err)
	}
	if task.State != TaskStateCompleted {
		t.Errorf("expected completed, got %s", task.State)
	}
}

func TestServer(t *testing.T) {
	card := AgentCard{Name: "foundry", URL: "http://localhost"}
	server := NewServer(card, func(ctx context.Context, task *Task) (*Task, error) {
		task.State = TaskStateCompleted
		task.Artifacts = []Artifact{{
			Parts: []Part{{Type: "text", Text: "done"}},
		}}
		return task, nil
	}, slog.Default())

	// Test agent card discovery
	req := httptest.NewRequest(http.MethodGet, AgentCardPath, nil)
	w := httptest.NewRecorder()
	server.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", w.Code)
	}

	// Test task submission
	params, _ := json.Marshal(SendTaskParams{
		ID:      "t1",
		Message: TaskMessage{Role: "user", Parts: []Part{{Type: "text", Text: "test"}}},
	})
	rpcReq, _ := json.Marshal(JSONRPCRequest{
		JSONRPC: "2.0", ID: 1, Method: MethodSendTask, Params: params,
	})
	req = httptest.NewRequest(http.MethodPost, "/", bytes.NewReader(rpcReq))
	w = httptest.NewRecorder()
	server.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", w.Code)
	}
}

func TestStepHandler(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == AgentCardPath {
			card := AgentCard{Name: "test"}
			json.NewEncoder(w).Encode(card)
			return
		}
		var req JSONRPCRequest
		json.NewDecoder(r.Body).Decode(&req)
		task := Task{ID: "s1", State: TaskStateCompleted}
		data, _ := json.Marshal(task)
		resp := JSONRPCResponse{JSONRPC: "2.0", ID: req.ID, Result: data}
		json.NewEncoder(w).Encode(resp)
	}))
	defer srv.Close()

	handler := NewStepHandler(slog.Default())
	step := model.Step{
		ID:      "s1",
		Config:  map[string]interface{}{"agent_url": srv.URL, "prompt": "hello"},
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
