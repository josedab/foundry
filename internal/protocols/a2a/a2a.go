// Package a2a implements Google's Agent-to-Agent (A2A) protocol for inter-agent
// communication via JSON-RPC 2.0. It provides both client and server capabilities
// for agent card discovery, task management, and streaming message exchange.
package a2a

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/foundry-ai/foundry/internal/model"
)

// JSON-RPC method names per A2A specification.
const (
	MethodSendTask         = "tasks/send"
	MethodGetTask          = "tasks/get"
	MethodCancelTask       = "tasks/cancel"
	MethodSendSubscribe    = "tasks/sendSubscribe"
	MethodGetPushNotif     = "tasks/pushNotification/get"
	MethodSetPushNotif     = "tasks/pushNotification/set"
	MethodDeletePushNotif  = "tasks/pushNotification/delete"
	MethodResubscribe      = "tasks/resubscribe"
	AgentCardPath          = "/.well-known/agent.json"
)

// TaskState represents the state of an A2A task.
type TaskState string

const (
	TaskStateSubmitted  TaskState = "submitted"
	TaskStateWorking    TaskState = "working"
	TaskStateCompleted  TaskState = "completed"
	TaskStateFailed     TaskState = "failed"
	TaskStateCanceled   TaskState = "canceled"
	TaskStateInputNeeded TaskState = "input-needed"
)

// AgentCard describes an agent's capabilities per .well-known/agent.json.
type AgentCard struct {
	Name            string         `json:"name"`
	Description     string         `json:"description,omitempty"`
	URL             string         `json:"url"`
	Version         string         `json:"version,omitempty"`
	Provider        *AgentProvider `json:"provider,omitempty"`
	Capabilities    Capabilities   `json:"capabilities"`
	Skills          []Skill        `json:"skills,omitempty"`
	Authentication  *AuthConfig    `json:"authentication,omitempty"`
	DefaultInputModes  []string    `json:"defaultInputModes,omitempty"`
	DefaultOutputModes []string    `json:"defaultOutputModes,omitempty"`
}

// AgentProvider identifies the organization providing the agent.
type AgentProvider struct {
	Organization string `json:"organization"`
	URL          string `json:"url,omitempty"`
}

// Capabilities declares what the agent supports.
type Capabilities struct {
	Streaming        bool `json:"streaming,omitempty"`
	PushNotifications bool `json:"pushNotifications,omitempty"`
	StateTransitions  bool `json:"stateTransitionHistory,omitempty"`
}

// Skill describes a specific capability of the agent.
type Skill struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Description string   `json:"description,omitempty"`
	Tags        []string `json:"tags,omitempty"`
	InputModes  []string `json:"inputModes,omitempty"`
	OutputModes []string `json:"outputModes,omitempty"`
}

// AuthConfig describes authentication requirements.
type AuthConfig struct {
	Schemes []string `json:"schemes"`
}

// JSONRPCRequest is a JSON-RPC 2.0 request envelope.
type JSONRPCRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      interface{}     `json:"id"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

// JSONRPCResponse is a JSON-RPC 2.0 response envelope.
type JSONRPCResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      interface{}     `json:"id"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *JSONRPCError   `json:"error,omitempty"`
}

// JSONRPCError represents a JSON-RPC error.
type JSONRPCError struct {
	Code    int             `json:"code"`
	Message string          `json:"message"`
	Data    json.RawMessage `json:"data,omitempty"`
}

// Task represents an A2A task.
type Task struct {
	ID       string         `json:"id"`
	State    TaskState      `json:"status"`
	Messages []TaskMessage  `json:"messages,omitempty"`
	Artifacts []Artifact    `json:"artifacts,omitempty"`
	Metadata map[string]interface{} `json:"metadata,omitempty"`
}

// TaskMessage is a message within a task.
type TaskMessage struct {
	Role  string `json:"role"` // "user" or "agent"
	Parts []Part `json:"parts"`
}

// Part is a content part within a message.
type Part struct {
	Type     string                 `json:"type"` // "text", "data", "file"
	Text     string                 `json:"text,omitempty"`
	Data     map[string]interface{} `json:"data,omitempty"`
	MimeType string                 `json:"mimeType,omitempty"`
}

// Artifact is a task output artifact.
type Artifact struct {
	Name     string `json:"name,omitempty"`
	Parts    []Part `json:"parts"`
	Index    int    `json:"index,omitempty"`
}

// SendTaskParams are the parameters for tasks/send.
type SendTaskParams struct {
	ID       string        `json:"id"`
	Message  TaskMessage   `json:"message"`
	Metadata map[string]interface{} `json:"metadata,omitempty"`
}

// GetTaskParams are the parameters for tasks/get.
type GetTaskParams struct {
	ID string `json:"id"`
}

// CancelTaskParams are the parameters for tasks/cancel.
type CancelTaskParams struct {
	ID string `json:"id"`
}

// Client sends A2A JSON-RPC requests to a remote agent.
type Client struct {
	httpClient *http.Client
	baseURL    string
	apiKey     string
	logger     *slog.Logger
}

// NewClient creates an A2A client for the given agent URL.
func NewClient(baseURL string, apiKey string, logger *slog.Logger) *Client {
	return &Client{
		httpClient: &http.Client{Timeout: 120 * time.Second},
		baseURL:    baseURL,
		apiKey:     apiKey,
		logger:     logger,
	}
}

// DiscoverAgent fetches the agent card from .well-known/agent.json.
func (c *Client) DiscoverAgent(ctx context.Context) (*AgentCard, error) {
	url := c.baseURL + AgentCardPath
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, fmt.Errorf("creating discovery request: %w", err)
	}
	if c.apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+c.apiKey)
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("fetching agent card: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("agent card discovery failed: HTTP %d", resp.StatusCode)
	}

	var card AgentCard
	if err := json.NewDecoder(resp.Body).Decode(&card); err != nil {
		return nil, fmt.Errorf("decoding agent card: %w", err)
	}
	return &card, nil
}

// SendTask sends a task to the remote agent.
func (c *Client) SendTask(ctx context.Context, params SendTaskParams) (*Task, error) {
	result, err := c.call(ctx, MethodSendTask, params)
	if err != nil {
		return nil, err
	}
	var task Task
	if err := json.Unmarshal(result, &task); err != nil {
		return nil, fmt.Errorf("decoding task: %w", err)
	}
	return &task, nil
}

// GetTask retrieves a task by ID.
func (c *Client) GetTask(ctx context.Context, taskID string) (*Task, error) {
	result, err := c.call(ctx, MethodGetTask, GetTaskParams{ID: taskID})
	if err != nil {
		return nil, err
	}
	var task Task
	if err := json.Unmarshal(result, &task); err != nil {
		return nil, fmt.Errorf("decoding task: %w", err)
	}
	return &task, nil
}

// CancelTask cancels a running task.
func (c *Client) CancelTask(ctx context.Context, taskID string) (*Task, error) {
	result, err := c.call(ctx, MethodCancelTask, CancelTaskParams{ID: taskID})
	if err != nil {
		return nil, err
	}
	var task Task
	if err := json.Unmarshal(result, &task); err != nil {
		return nil, fmt.Errorf("decoding task: %w", err)
	}
	return &task, nil
}

func (c *Client) call(ctx context.Context, method string, params interface{}) (json.RawMessage, error) {
	paramsJSON, err := json.Marshal(params)
	if err != nil {
		return nil, fmt.Errorf("marshaling params: %w", err)
	}

	rpcReq := JSONRPCRequest{
		JSONRPC: "2.0",
		ID:      1,
		Method:  method,
		Params:  paramsJSON,
	}

	body, err := json.Marshal(rpcReq)
	if err != nil {
		return nil, fmt.Errorf("marshaling request: %w", err)
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL, bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("creating request: %w", err)
	}
	httpReq.Header.Set("Content-Type", "application/json")
	if c.apiKey != "" {
		httpReq.Header.Set("Authorization", "Bearer "+c.apiKey)
	}

	resp, err := c.httpClient.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("sending request: %w", err)
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("reading response: %w", err)
	}

	var rpcResp JSONRPCResponse
	if err := json.Unmarshal(respBody, &rpcResp); err != nil {
		return nil, fmt.Errorf("decoding response: %w", err)
	}
	if rpcResp.Error != nil {
		return nil, fmt.Errorf("A2A error %d: %s", rpcResp.Error.Code, rpcResp.Error.Message)
	}
	return rpcResp.Result, nil
}

// Server handles incoming A2A JSON-RPC requests.
type Server struct {
	card     AgentCard
	mu       sync.RWMutex
	tasks    map[string]*Task
	handler  TaskHandler
	logger   *slog.Logger
}

// TaskHandler processes A2A task requests.
type TaskHandler func(ctx context.Context, task *Task) (*Task, error)

// NewServer creates an A2A server with the given agent card and task handler.
func NewServer(card AgentCard, handler TaskHandler, logger *slog.Logger) *Server {
	return &Server{
		card:    card,
		tasks:   make(map[string]*Task),
		handler: handler,
		logger:  logger,
	}
}

// ServeHTTP handles incoming HTTP requests (agent card discovery and JSON-RPC).
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == AgentCardPath && r.Method == http.MethodGet {
		s.serveAgentCard(w)
		return
	}
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	s.handleJSONRPC(w, r)
}

func (s *Server) serveAgentCard(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(s.card) //nolint:errcheck
}

func (s *Server) handleJSONRPC(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	var req JSONRPCRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSONRPCError(w, nil, -32700, "parse error")
		return
	}

	switch req.Method {
	case MethodSendTask:
		s.handleSendTask(w, r.Context(), req)
	case MethodGetTask:
		s.handleGetTask(w, req)
	case MethodCancelTask:
		s.handleCancelTask(w, r.Context(), req)
	default:
		writeJSONRPCError(w, req.ID, -32601, "method not found")
	}
}

func (s *Server) handleSendTask(w http.ResponseWriter, ctx context.Context, req JSONRPCRequest) {
	var params SendTaskParams
	if err := json.Unmarshal(req.Params, &params); err != nil {
		writeJSONRPCError(w, req.ID, -32602, "invalid params")
		return
	}

	task := &Task{
		ID:       params.ID,
		State:    TaskStateSubmitted,
		Messages: []TaskMessage{params.Message},
		Metadata: params.Metadata,
	}

	s.mu.Lock()
	s.tasks[task.ID] = task
	s.mu.Unlock()

	task.State = TaskStateWorking
	result, err := s.handler(ctx, task)
	if err != nil {
		task.State = TaskStateFailed
		s.logger.Error("task handler failed", slog.String("task_id", task.ID), slog.String("error", err.Error()))
		writeJSONRPCError(w, req.ID, -32000, "internal error")
		return
	}

	s.mu.Lock()
	s.tasks[result.ID] = result
	s.mu.Unlock()

	writeJSONRPCResult(w, req.ID, result)
}

func (s *Server) handleGetTask(w http.ResponseWriter, req JSONRPCRequest) {
	var params GetTaskParams
	if err := json.Unmarshal(req.Params, &params); err != nil {
		writeJSONRPCError(w, req.ID, -32602, "invalid params")
		return
	}

	s.mu.RLock()
	task, ok := s.tasks[params.ID]
	s.mu.RUnlock()

	if !ok {
		writeJSONRPCError(w, req.ID, -32001, "task not found")
		return
	}
	writeJSONRPCResult(w, req.ID, task)
}

func (s *Server) handleCancelTask(w http.ResponseWriter, ctx context.Context, req JSONRPCRequest) {
	var params CancelTaskParams
	if err := json.Unmarshal(req.Params, &params); err != nil {
		writeJSONRPCError(w, req.ID, -32602, "invalid params")
		return
	}

	s.mu.Lock()
	task, ok := s.tasks[params.ID]
	if ok {
		task.State = TaskStateCanceled
	}
	s.mu.Unlock()

	if !ok {
		writeJSONRPCError(w, req.ID, -32001, "task not found")
		return
	}
	_ = ctx // context available for future cleanup
	writeJSONRPCResult(w, req.ID, task)
}

func writeJSONRPCResult(w http.ResponseWriter, id interface{}, result interface{}) {
	data, _ := json.Marshal(result)
	resp := JSONRPCResponse{JSONRPC: "2.0", ID: id, Result: data}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(resp) //nolint:errcheck
}

func writeJSONRPCError(w http.ResponseWriter, id interface{}, code int, message string) {
	resp := JSONRPCResponse{
		JSONRPC: "2.0",
		ID:      id,
		Error:   &JSONRPCError{Code: code, Message: message},
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(resp) //nolint:errcheck
}

// NewStepHandler creates a Foundry step handler that delegates to an A2A agent.
func NewStepHandler(logger *slog.Logger) func(ctx context.Context, step model.Step, input []byte) ([]byte, float64, error) {
	return func(ctx context.Context, step model.Step, input []byte) ([]byte, float64, error) {
		agentURL, _ := step.Config["agent_url"].(string)
		if agentURL == "" {
			return nil, 0, fmt.Errorf("a2a step requires 'agent_url' in config")
		}
		apiKey, _ := step.Config["api_key"].(string)

		client := NewClient(agentURL, apiKey, logger)

		// Discover agent capabilities
		card, err := client.DiscoverAgent(ctx)
		if err != nil {
			logger.Warn("agent discovery failed, proceeding without card", slog.String("error", err.Error()))
		} else {
			logger.Debug("discovered A2A agent", slog.String("agent", card.Name))
		}

		taskID, _ := step.Config["task_id"].(string)
		if taskID == "" {
			taskID = step.ID
		}

		prompt, _ := step.Config["prompt"].(string)
		content := prompt
		if content == "" && len(input) > 0 {
			content = string(input)
		}

		params := SendTaskParams{
			ID: taskID,
			Message: TaskMessage{
				Role: "user",
				Parts: []Part{{Type: "text", Text: content}},
			},
		}

		task, err := client.SendTask(ctx, params)
		if err != nil {
			return nil, 0, fmt.Errorf("a2a send task: %w", err)
		}

		output, err := json.Marshal(task)
		if err != nil {
			return nil, 0, fmt.Errorf("marshaling a2a response: %w", err)
		}
		return output, 0, nil
	}
}
