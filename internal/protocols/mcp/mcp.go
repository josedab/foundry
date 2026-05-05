// Package mcp implements Anthropic's Model Context Protocol (MCP) for tool and
// resource access. It provides client capabilities for connecting to MCP servers,
// discovering tools/resources, and invoking them as workflow steps.
package mcp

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

// JSON-RPC method names per MCP specification.
const (
	MethodInitialize     = "initialize"
	MethodToolsList      = "tools/list"
	MethodToolsCall      = "tools/call"
	MethodResourcesList  = "resources/list"
	MethodResourcesRead  = "resources/read"
	MethodPromptsList    = "prompts/list"
	MethodPromptsGet     = "prompts/get"
	MethodPing           = "ping"
)

// JSONRPCRequest is a JSON-RPC 2.0 request.
type JSONRPCRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      interface{}     `json:"id"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

// JSONRPCResponse is a JSON-RPC 2.0 response.
type JSONRPCResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      interface{}     `json:"id"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *JSONRPCError   `json:"error,omitempty"`
}

// JSONRPCError represents a JSON-RPC error.
type JSONRPCError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

// Tool describes an MCP tool.
type Tool struct {
	Name        string                 `json:"name"`
	Description string                 `json:"description,omitempty"`
	InputSchema map[string]interface{} `json:"inputSchema,omitempty"`
}

// ToolCallParams are the parameters for tools/call.
type ToolCallParams struct {
	Name      string                 `json:"name"`
	Arguments map[string]interface{} `json:"arguments,omitempty"`
}

// ToolResult is the result of a tool call.
type ToolResult struct {
	Content []ContentPart `json:"content"`
	IsError bool          `json:"isError,omitempty"`
}

// ContentPart represents a content part in MCP responses.
type ContentPart struct {
	Type     string `json:"type"` // "text", "image", "resource"
	Text     string `json:"text,omitempty"`
	MimeType string `json:"mimeType,omitempty"`
	Data     string `json:"data,omitempty"`
}

// Resource describes an MCP resource.
type Resource struct {
	URI         string `json:"uri"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	MimeType    string `json:"mimeType,omitempty"`
}

// ResourceContent holds the contents of a resource.
type ResourceContent struct {
	URI      string `json:"uri"`
	MimeType string `json:"mimeType,omitempty"`
	Text     string `json:"text,omitempty"`
}

// Prompt describes an MCP prompt template.
type Prompt struct {
	Name        string           `json:"name"`
	Description string           `json:"description,omitempty"`
	Arguments   []PromptArgument `json:"arguments,omitempty"`
}

// PromptArgument describes a prompt argument.
type PromptArgument struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Required    bool   `json:"required,omitempty"`
}

// ServerCapabilities describes what an MCP server supports.
type ServerCapabilities struct {
	Tools     *struct{} `json:"tools,omitempty"`
	Resources *struct{} `json:"resources,omitempty"`
	Prompts   *struct{} `json:"prompts,omitempty"`
}

// InitializeResult is returned by the initialize method.
type InitializeResult struct {
	ProtocolVersion string             `json:"protocolVersion"`
	ServerInfo      ServerInfo         `json:"serverInfo"`
	Capabilities    ServerCapabilities `json:"capabilities"`
}

// ServerInfo describes the MCP server.
type ServerInfo struct {
	Name    string `json:"name"`
	Version string `json:"version,omitempty"`
}

// Client connects to an MCP server via HTTP+JSON-RPC.
type Client struct {
	httpClient *http.Client
	baseURL    string
	apiKey     string
	logger     *slog.Logger
	nextID     int
	mu         sync.Mutex
}

// NewClient creates an MCP client for the given server URL.
func NewClient(baseURL string, apiKey string, logger *slog.Logger) *Client {
	return &Client{
		httpClient: &http.Client{Timeout: 120 * time.Second},
		baseURL:    baseURL,
		apiKey:     apiKey,
		logger:     logger,
	}
}

// Initialize performs the MCP initialization handshake.
func (c *Client) Initialize(ctx context.Context) (*InitializeResult, error) {
	params := map[string]interface{}{
		"protocolVersion": "2024-11-05",
		"capabilities":    map[string]interface{}{},
		"clientInfo": map[string]string{
			"name":    "foundry",
			"version": "1.0.0",
		},
	}
	result, err := c.call(ctx, MethodInitialize, params)
	if err != nil {
		return nil, err
	}
	var initResult InitializeResult
	if err := json.Unmarshal(result, &initResult); err != nil {
		return nil, fmt.Errorf("decoding init result: %w", err)
	}
	return &initResult, nil
}

// ListTools fetches available tools from the MCP server.
func (c *Client) ListTools(ctx context.Context) ([]Tool, error) {
	result, err := c.call(ctx, MethodToolsList, nil)
	if err != nil {
		return nil, err
	}
	var resp struct {
		Tools []Tool `json:"tools"`
	}
	if err := json.Unmarshal(result, &resp); err != nil {
		return nil, fmt.Errorf("decoding tools: %w", err)
	}
	return resp.Tools, nil
}

// CallTool invokes a tool on the MCP server.
func (c *Client) CallTool(ctx context.Context, name string, arguments map[string]interface{}) (*ToolResult, error) {
	params := ToolCallParams{Name: name, Arguments: arguments}
	result, err := c.call(ctx, MethodToolsCall, params)
	if err != nil {
		return nil, err
	}
	var toolResult ToolResult
	if err := json.Unmarshal(result, &toolResult); err != nil {
		return nil, fmt.Errorf("decoding tool result: %w", err)
	}
	if toolResult.IsError {
		text := ""
		for _, part := range toolResult.Content {
			if part.Type == "text" {
				text = part.Text
				break
			}
		}
		return &toolResult, fmt.Errorf("tool error: %s", text)
	}
	return &toolResult, nil
}

// ListResources fetches available resources from the MCP server.
func (c *Client) ListResources(ctx context.Context) ([]Resource, error) {
	result, err := c.call(ctx, MethodResourcesList, nil)
	if err != nil {
		return nil, err
	}
	var resp struct {
		Resources []Resource `json:"resources"`
	}
	if err := json.Unmarshal(result, &resp); err != nil {
		return nil, fmt.Errorf("decoding resources: %w", err)
	}
	return resp.Resources, nil
}

// ReadResource reads a resource by URI.
func (c *Client) ReadResource(ctx context.Context, uri string) ([]ResourceContent, error) {
	params := map[string]string{"uri": uri}
	result, err := c.call(ctx, MethodResourcesRead, params)
	if err != nil {
		return nil, err
	}
	var resp struct {
		Contents []ResourceContent `json:"contents"`
	}
	if err := json.Unmarshal(result, &resp); err != nil {
		return nil, fmt.Errorf("decoding resource contents: %w", err)
	}
	return resp.Contents, nil
}

// Ping checks server health.
func (c *Client) Ping(ctx context.Context) error {
	_, err := c.call(ctx, MethodPing, nil)
	return err
}

func (c *Client) call(ctx context.Context, method string, params interface{}) (json.RawMessage, error) {
	c.mu.Lock()
	c.nextID++
	id := c.nextID
	c.mu.Unlock()

	var paramsJSON json.RawMessage
	if params != nil {
		var err error
		paramsJSON, err = json.Marshal(params)
		if err != nil {
			return nil, fmt.Errorf("marshaling params: %w", err)
		}
	}

	rpcReq := JSONRPCRequest{
		JSONRPC: "2.0",
		ID:      id,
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
		return nil, fmt.Errorf("MCP error %d: %s", rpcResp.Error.Code, rpcResp.Error.Message)
	}
	return rpcResp.Result, nil
}

// ServerRegistry manages connections to multiple MCP servers.
type ServerRegistry struct {
	mu      sync.RWMutex
	servers map[string]*RegisteredServer
	logger  *slog.Logger
}

// RegisteredServer tracks a registered MCP server and its health.
type RegisteredServer struct {
	Name    string    `json:"name"`
	URL     string    `json:"url"`
	APIKey  string    `json:"-"`
	Healthy bool      `json:"healthy"`
	Tools   []Tool    `json:"tools,omitempty"`
	LastCheck time.Time `json:"last_check"`
}

// NewServerRegistry creates a new MCP server registry.
func NewServerRegistry(logger *slog.Logger) *ServerRegistry {
	return &ServerRegistry{
		servers: make(map[string]*RegisteredServer),
		logger:  logger,
	}
}

// Register adds an MCP server to the registry.
func (r *ServerRegistry) Register(name, url, apiKey string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.servers[name] = &RegisteredServer{
		Name:   name,
		URL:    url,
		APIKey: apiKey,
	}
}

// Get returns a registered server by name.
func (r *ServerRegistry) Get(name string) (*RegisteredServer, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	s, ok := r.servers[name]
	return s, ok
}

// List returns all registered servers.
func (r *ServerRegistry) List() []*RegisteredServer {
	r.mu.RLock()
	defer r.mu.RUnlock()
	servers := make([]*RegisteredServer, 0, len(r.servers))
	for _, s := range r.servers {
		servers = append(servers, s)
	}
	return servers
}

// HealthCheck pings all servers and updates their health status.
func (r *ServerRegistry) HealthCheck(ctx context.Context) {
	r.mu.RLock()
	servers := make([]*RegisteredServer, 0, len(r.servers))
	for _, s := range r.servers {
		servers = append(servers, s)
	}
	r.mu.RUnlock()

	for _, srv := range servers {
		client := NewClient(srv.URL, srv.APIKey, r.logger)
		err := client.Ping(ctx)

		r.mu.Lock()
		srv.Healthy = err == nil
		srv.LastCheck = time.Now().UTC()
		if err == nil {
			tools, toolErr := client.ListTools(ctx)
			if toolErr == nil {
				srv.Tools = tools
			}
		}
		r.mu.Unlock()

		if err != nil {
			r.logger.Warn("MCP server health check failed",
				slog.String("server", srv.Name), slog.String("error", err.Error()))
		}
	}
}

// StartHealthMonitor starts periodic health checks.
func (r *ServerRegistry) StartHealthMonitor(ctx context.Context, interval time.Duration) {
	go func() {
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				r.HealthCheck(ctx)
			}
		}
	}()
}

// NewStepHandler creates a Foundry step handler that calls an MCP tool.
func NewStepHandler(registry *ServerRegistry, logger *slog.Logger) func(ctx context.Context, step model.Step, input []byte) ([]byte, float64, error) {
	return func(ctx context.Context, step model.Step, input []byte) ([]byte, float64, error) {
		serverName, _ := step.Config["server"].(string)
		toolName, _ := step.Config["tool"].(string)

		if serverName == "" && toolName == "" {
			return nil, 0, fmt.Errorf("mcp step requires 'server' and 'tool' in config")
		}

		// Allow direct URL specification
		serverURL, _ := step.Config["server_url"].(string)
		apiKey, _ := step.Config["api_key"].(string)

		var client *Client
		if serverURL != "" {
			client = NewClient(serverURL, apiKey, logger)
		} else if registry != nil {
			srv, ok := registry.Get(serverName)
			if !ok {
				return nil, 0, fmt.Errorf("MCP server %q not found in registry", serverName)
			}
			if !srv.Healthy {
				logger.Warn("MCP server is unhealthy", slog.String("server", serverName))
			}
			client = NewClient(srv.URL, srv.APIKey, logger)
		} else {
			return nil, 0, fmt.Errorf("no MCP server URL or registry available")
		}

		// Build tool arguments from step config and input
		arguments := make(map[string]interface{})
		if args, ok := step.Config["arguments"].(map[string]interface{}); ok {
			for k, v := range args {
				arguments[k] = v
			}
		}
		if len(input) > 0 {
			var inputData map[string]interface{}
			if err := json.Unmarshal(input, &inputData); err == nil {
				for k, v := range inputData {
					if _, exists := arguments[k]; !exists {
						arguments[k] = v
					}
				}
			}
		}

		result, err := client.CallTool(ctx, toolName, arguments)
		if err != nil {
			return nil, 0, fmt.Errorf("mcp tool call: %w", err)
		}

		output, err := json.Marshal(result)
		if err != nil {
			return nil, 0, fmt.Errorf("marshaling mcp result: %w", err)
		}
		return output, 0, nil
	}
}
