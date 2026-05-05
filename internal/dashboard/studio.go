// Package dashboard - Workflow Studio API providing DAG builder endpoints,
// step palette, property panels, YAML preview, and live execution SSE view.
package dashboard

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
)

// StepPaletteItem represents a step type available in the visual builder.
type StepPaletteItem struct {
	Type        string            `json:"type"`
	Name        string            `json:"name"`
	Description string            `json:"description"`
	Icon        string            `json:"icon"`
	Category    string            `json:"category"`
	ConfigSchema map[string]PropertySchema `json:"config_schema"`
	DefaultConfig map[string]interface{} `json:"default_config"`
}

// PropertySchema defines a configuration property for validation.
type PropertySchema struct {
	Type        string        `json:"type"` // string, number, boolean, select, array
	Label       string        `json:"label"`
	Description string        `json:"description,omitempty"`
	Required    bool          `json:"required"`
	Default     interface{}   `json:"default,omitempty"`
	Options     []string      `json:"options,omitempty"`
	Min         *float64      `json:"min,omitempty"`
	Max         *float64      `json:"max,omitempty"`
	Pattern     string        `json:"pattern,omitempty"`
}

// WorkflowGraph represents the visual graph state for the DAG editor.
type WorkflowGraph struct {
	ID        string          `json:"id"`
	Name      string          `json:"name"`
	Version   string          `json:"version"`
	Nodes     []GraphNode     `json:"nodes"`
	Edges     []GraphEdge     `json:"edges"`
	Viewport  Viewport        `json:"viewport"`
	UpdatedAt time.Time       `json:"updated_at"`
}

// GraphNode represents a step in the visual DAG editor.
type GraphNode struct {
	ID       string                 `json:"id"`
	Type     string                 `json:"type"`
	Label    string                 `json:"label"`
	Handler  string                 `json:"handler"`
	Config   map[string]interface{} `json:"config,omitempty"`
	Position Position               `json:"position"`
	Status   string                 `json:"status,omitempty"`
}

// GraphEdge represents a dependency between nodes.
type GraphEdge struct {
	ID     string `json:"id"`
	Source string `json:"source"`
	Target string `json:"target"`
}

// Position is a 2D coordinate in the graph canvas.
type Position struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
}

// Viewport tracks the user's view of the canvas.
type Viewport struct {
	X    float64 `json:"x"`
	Y    float64 `json:"y"`
	Zoom float64 `json:"zoom"`
}

// YAMLPreview wraps the YAML output from a graph.
type YAMLPreview struct {
	YAML     string `json:"yaml"`
	Valid    bool   `json:"valid"`
	Errors   []string `json:"errors,omitempty"`
}

// LiveExecutionState tracks live execution for SSE streaming.
type LiveExecutionState struct {
	ExecutionID  string                 `json:"execution_id"`
	Status       string                 `json:"status"`
	TotalCost    float64                `json:"total_cost"`
	ElapsedMs    int64                  `json:"elapsed_ms"`
	StepStatuses map[string]StepStatus  `json:"step_statuses"`
	Logs         []LogEntry             `json:"logs"`
}

// StepStatus is the status of a single step in the live view.
type StepStatus struct {
	ID        string  `json:"id"`
	Status    string  `json:"status"`
	CostUSD   float64 `json:"cost_usd"`
	DurationMs int64  `json:"duration_ms"`
	Output    string  `json:"output,omitempty"`
}

// LogEntry is a log line from execution.
type LogEntry struct {
	Timestamp time.Time `json:"timestamp"`
	Level     string    `json:"level"`
	StepID    string    `json:"step_id,omitempty"`
	Message   string    `json:"message"`
}

// StudioSession tracks a user's workflow editing session.
type StudioSession struct {
	ID        string        `json:"id"`
	UserID    string        `json:"user_id"`
	Graph     WorkflowGraph `json:"graph"`
	CreatedAt time.Time     `json:"created_at"`
	UpdatedAt time.Time     `json:"updated_at"`
}

// StudioManager manages workflow studio sessions and provides APIs.
type StudioManager struct {
	mu       sync.RWMutex
	sessions map[string]*StudioSession // sessionID → session
	logger   *slog.Logger
}

// NewStudioManager creates a new studio manager.
func NewStudioManager(logger *slog.Logger) *StudioManager {
	return &StudioManager{
		sessions: make(map[string]*StudioSession),
		logger:   logger,
	}
}

// GetStepPalette returns all available step types for the visual builder.
func GetStepPalette() []StepPaletteItem {
	return []StepPaletteItem{
		{
			Type: "inference", Name: "LLM Inference", Description: "Call a language model",
			Icon: "🤖", Category: "AI",
			ConfigSchema: map[string]PropertySchema{
				"model":       {Type: "select", Label: "Model", Required: true, Options: []string{"openai.chat", "anthropic.chat", "google.chat", "ollama.chat"}},
				"prompt":      {Type: "string", Label: "Prompt", Required: true},
				"temperature": {Type: "number", Label: "Temperature", Default: 0.7},
				"max_tokens":  {Type: "number", Label: "Max Tokens", Default: float64(1024)},
			},
		},
		{
			Type: "io", Name: "I/O Operation", Description: "External API call or file operation",
			Icon: "🔌", Category: "Integration",
			ConfigSchema: map[string]PropertySchema{
				"handler":  {Type: "string", Label: "Handler", Required: true},
				"endpoint": {Type: "string", Label: "Endpoint"},
				"method":   {Type: "select", Label: "Method", Options: []string{"GET", "POST", "PUT", "DELETE"}},
			},
		},
		{
			Type: "cpu", Name: "CPU Computation", Description: "Local data processing",
			Icon: "⚡", Category: "Processing",
			ConfigSchema: map[string]PropertySchema{
				"handler":    {Type: "string", Label: "Handler", Required: true},
				"expression": {Type: "string", Label: "Expression"},
			},
		},
		{
			Type: "human_approval", Name: "Human Approval", Description: "Human review gate",
			Icon: "👤", Category: "Collaboration",
			ConfigSchema: map[string]PropertySchema{
				"prompt":     {Type: "string", Label: "Review Prompt", Required: true},
				"timeout":    {Type: "string", Label: "Timeout", Default: "1h"},
				"assigned_to": {Type: "array", Label: "Assignees"},
			},
		},
		{
			Type: "agent_loop", Name: "Agent Loop", Description: "Autonomous agent with tools",
			Icon: "🔄", Category: "AI",
			ConfigSchema: map[string]PropertySchema{
				"model":          {Type: "select", Label: "Model", Required: true, Options: []string{"openai.chat", "anthropic.chat"}},
				"max_iterations": {Type: "number", Label: "Max Iterations", Default: float64(10)},
				"max_cost_usd":   {Type: "number", Label: "Max Cost ($)", Default: 1.0},
				"system_prompt":  {Type: "string", Label: "System Prompt"},
			},
		},
		{
			Type: "workflow", Name: "Sub-Workflow", Description: "Invoke another workflow",
			Icon: "📋", Category: "Orchestration",
			ConfigSchema: map[string]PropertySchema{
				"workflow_id": {Type: "string", Label: "Workflow ID", Required: true},
				"version":     {Type: "string", Label: "Version"},
			},
		},
		{
			Type: "eval", Name: "Evaluation", Description: "Score or evaluate output quality",
			Icon: "📊", Category: "Quality",
			ConfigSchema: map[string]PropertySchema{
				"criteria": {Type: "string", Label: "Evaluation Criteria", Required: true},
				"rubric":   {Type: "string", Label: "Rubric"},
			},
		},
		{
			Type: "memory", Name: "Memory/RAG", Description: "Retrieve or store context memory",
			Icon: "🧠", Category: "AI",
			ConfigSchema: map[string]PropertySchema{
				"operation": {Type: "select", Label: "Operation", Required: true, Options: []string{"store", "query", "summarize"}},
				"provider":  {Type: "select", Label: "Provider", Default: "local", Options: []string{"local", "pgvector", "pinecone", "weaviate"}},
				"namespace": {Type: "string", Label: "Namespace"},
				"top_k":     {Type: "number", Label: "Top K Results", Default: float64(5)},
			},
		},
		{
			Type: "ensemble", Name: "Ensemble", Description: "Multi-model aggregation",
			Icon: "🎭", Category: "AI",
			ConfigSchema: map[string]PropertySchema{
				"models":   {Type: "array", Label: "Models", Required: true},
				"strategy": {Type: "select", Label: "Strategy", Options: []string{"vote", "average", "best_of"}},
			},
		},
	}
}

// CreateSession starts a new studio editing session.
func (sm *StudioManager) CreateSession(userID string) *StudioSession {
	session := &StudioSession{
		ID:     uuid.New().String(),
		UserID: userID,
		Graph: WorkflowGraph{
			ID:       uuid.New().String(),
			Name:     "Untitled Workflow",
			Version:  "1.0.0",
			Viewport: Viewport{X: 0, Y: 0, Zoom: 1.0},
		},
		CreatedAt: time.Now().UTC(),
		UpdatedAt: time.Now().UTC(),
	}

	sm.mu.Lock()
	sm.sessions[session.ID] = session
	sm.mu.Unlock()
	return session
}

// GetSession retrieves a studio session.
func (sm *StudioManager) GetSession(sessionID string) (*StudioSession, error) {
	sm.mu.RLock()
	defer sm.mu.RUnlock()
	session, ok := sm.sessions[sessionID]
	if !ok {
		return nil, fmt.Errorf("session %s not found", sessionID)
	}
	return session, nil
}

// UpdateGraph updates the graph in a session.
func (sm *StudioManager) UpdateGraph(sessionID string, graph WorkflowGraph) error {
	sm.mu.Lock()
	defer sm.mu.Unlock()
	session, ok := sm.sessions[sessionID]
	if !ok {
		return fmt.Errorf("session %s not found", sessionID)
	}
	graph.UpdatedAt = time.Now().UTC()
	session.Graph = graph
	session.UpdatedAt = time.Now().UTC()
	return nil
}

// GraphToYAML converts a visual graph to YAML workflow definition.
func GraphToYAML(graph WorkflowGraph) YAMLPreview {
	var sb strings.Builder
	var errors []string

	sb.WriteString(fmt.Sprintf("name: %s\n", graph.Name))
	sb.WriteString(fmt.Sprintf("version: %s\n", graph.Version))
	sb.WriteString("steps:\n")

	// Build dependency map from edges
	deps := make(map[string][]string)
	for _, edge := range graph.Edges {
		deps[edge.Target] = append(deps[edge.Target], edge.Source)
	}

	for _, node := range graph.Nodes {
		if node.Type == "" {
			errors = append(errors, fmt.Sprintf("node %s has no type", node.ID))
			continue
		}
		sb.WriteString(fmt.Sprintf("  - id: %s\n", node.ID))
		sb.WriteString(fmt.Sprintf("    name: %s\n", node.Label))
		sb.WriteString(fmt.Sprintf("    type: %s\n", node.Type))
		if node.Handler != "" {
			sb.WriteString(fmt.Sprintf("    handler: %s\n", node.Handler))
		}

		if nodeDeps, ok := deps[node.ID]; ok && len(nodeDeps) > 0 {
			sb.WriteString("    dependencies:\n")
			for _, dep := range nodeDeps {
				sb.WriteString(fmt.Sprintf("      - %s\n", dep))
			}
		}

		if len(node.Config) > 0 {
			sb.WriteString("    config:\n")
			for k, v := range node.Config {
				sb.WriteString(fmt.Sprintf("      %s: %v\n", k, v))
			}
		}
	}

	if len(graph.Nodes) == 0 {
		errors = append(errors, "workflow has no steps")
	}

	return YAMLPreview{
		YAML:   sb.String(),
		Valid:  len(errors) == 0,
		Errors: errors,
	}
}

// StudioAPIHandler provides HTTP handlers for the workflow studio.
type StudioAPIHandler struct {
	studio *StudioManager
	logger *slog.Logger
}

// NewStudioAPIHandler creates studio API handlers.
func NewStudioAPIHandler(studio *StudioManager, logger *slog.Logger) *StudioAPIHandler {
	return &StudioAPIHandler{studio: studio, logger: logger}
}

// HandleGetPalette returns the step palette.
func (h *StudioAPIHandler) HandleGetPalette(w http.ResponseWriter, _ *http.Request) {
	writeStudioJSON(w, http.StatusOK, GetStepPalette())
}

// HandleCreateSession creates a new studio session.
func (h *StudioAPIHandler) HandleCreateSession(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	var req struct {
		UserID string `json:"user_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		req.UserID = "anonymous"
	}
	session := h.studio.CreateSession(req.UserID)
	writeStudioJSON(w, http.StatusCreated, session)
}

// HandleGetSession retrieves a session.
func (h *StudioAPIHandler) HandleGetSession(w http.ResponseWriter, r *http.Request) {
	sessionID := r.URL.Query().Get("session_id")
	if sessionID == "" {
		writeStudioError(w, http.StatusBadRequest, "session_id required")
		return
	}
	session, err := h.studio.GetSession(sessionID)
	if err != nil {
		writeStudioError(w, http.StatusNotFound, "session not found")
		return
	}
	writeStudioJSON(w, http.StatusOK, session)
}

// HandleUpdateGraph updates the graph in a session.
func (h *StudioAPIHandler) HandleUpdateGraph(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	var req struct {
		SessionID string        `json:"session_id"`
		Graph     WorkflowGraph `json:"graph"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeStudioError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if err := h.studio.UpdateGraph(req.SessionID, req.Graph); err != nil {
		writeStudioError(w, http.StatusNotFound, "session not found")
		return
	}
	writeStudioJSON(w, http.StatusOK, map[string]bool{"success": true})
}

// HandlePreviewYAML converts a graph to YAML preview.
func (h *StudioAPIHandler) HandlePreviewYAML(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	var graph WorkflowGraph
	if err := json.NewDecoder(r.Body).Decode(&graph); err != nil {
		writeStudioError(w, http.StatusBadRequest, "invalid graph")
		return
	}
	preview := GraphToYAML(graph)
	writeStudioJSON(w, http.StatusOK, preview)
}

func writeStudioJSON(w http.ResponseWriter, code int, v interface{}) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(v)
}

func writeStudioError(w http.ResponseWriter, code int, msg string) {
	writeStudioJSON(w, code, map[string]string{"error": msg})
}
