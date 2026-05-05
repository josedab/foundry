package dashboard

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"strings"

	"github.com/foundry-ai/foundry/internal/model"
	"github.com/foundry-ai/foundry/internal/parser"
	"gopkg.in/yaml.v3"
)

// ConnectionValidation holds the result of validating a connection between nodes.
type ConnectionValidation struct {
	Valid   bool     `json:"valid"`
	Errors  []string `json:"errors,omitempty"`
}

// CostEstimate provides cost estimation for a workflow graph.
type CostEstimate struct {
	TotalEstimatedUSD float64            `json:"total_estimated_usd"`
	TotalMaxUSD       float64            `json:"total_max_usd"`
	StepCosts         []StepCostEstimate `json:"step_costs"`
	Warnings          []string           `json:"warnings,omitempty"`
}

// StepCostEstimate is the cost estimate for a single step.
type StepCostEstimate struct {
	StepID       string  `json:"step_id"`
	StepName     string  `json:"step_name"`
	StepType     string  `json:"step_type"`
	EstimatedUSD float64 `json:"estimated_usd"`
	MaxUSD       float64 `json:"max_usd"`
}

// DeployRequest represents a request to deploy a workflow from the builder.
type DeployRequest struct {
	SessionID string `json:"session_id"`
	CommitToGit bool  `json:"commit_to_git,omitempty"`
	GitRepo     string `json:"git_repo,omitempty"`
	GitBranch   string `json:"git_branch,omitempty"`
	GitPath     string `json:"git_path,omitempty"`
}

// DeployResult is the result of deploying a workflow.
type DeployResult struct {
	WorkflowID string `json:"workflow_id"`
	Success    bool   `json:"success"`
	YAML       string `json:"yaml"`
	Message    string `json:"message,omitempty"`
	GitCommit  string `json:"git_commit,omitempty"`
}

// ValidateConnection checks if a connection between two nodes is valid.
func ValidateConnection(graph WorkflowGraph, sourceID, targetID string) ConnectionValidation {
	var errors []string

	if sourceID == targetID {
		errors = append(errors, "cannot connect a node to itself")
		return ConnectionValidation{Valid: false, Errors: errors}
	}

	var sourceNode, targetNode *GraphNode
	for i := range graph.Nodes {
		if graph.Nodes[i].ID == sourceID {
			sourceNode = &graph.Nodes[i]
		}
		if graph.Nodes[i].ID == targetID {
			targetNode = &graph.Nodes[i]
		}
	}

	if sourceNode == nil {
		errors = append(errors, fmt.Sprintf("source node %q not found", sourceID))
	}
	if targetNode == nil {
		errors = append(errors, fmt.Sprintf("target node %q not found", targetID))
	}
	if len(errors) > 0 {
		return ConnectionValidation{Valid: false, Errors: errors}
	}

	// Check for duplicate edges
	for _, edge := range graph.Edges {
		if edge.Source == sourceID && edge.Target == targetID {
			errors = append(errors, "connection already exists")
			return ConnectionValidation{Valid: false, Errors: errors}
		}
	}

	// Check for cycles: adding this edge would create a cycle if target can reach source
	if wouldCreateCycle(graph, sourceID, targetID) {
		errors = append(errors, "connection would create a cycle")
		return ConnectionValidation{Valid: false, Errors: errors}
	}

	return ConnectionValidation{Valid: true}
}

// wouldCreateCycle checks if adding an edge from source→target would create a cycle.
func wouldCreateCycle(graph WorkflowGraph, sourceID, targetID string) bool {
	adjacency := make(map[string][]string)
	for _, edge := range graph.Edges {
		adjacency[edge.Source] = append(adjacency[edge.Source], edge.Target)
	}
	// Add the proposed edge
	adjacency[sourceID] = append(adjacency[sourceID], targetID)

	// BFS from targetID to see if we can reach sourceID (back-edge)
	visited := make(map[string]bool)
	queue := []string{targetID}
	for len(queue) > 0 {
		current := queue[0]
		queue = queue[1:]
		if current == sourceID {
			return true
		}
		if visited[current] {
			continue
		}
		visited[current] = true
		queue = append(queue, adjacency[current]...)
	}
	return false
}

// EstimateCost estimates the total cost for a workflow graph.
func EstimateCost(graph WorkflowGraph) CostEstimate {
	var estimate CostEstimate
	var warnings []string

	// Default cost estimates by step type
	defaultCosts := map[string]StepCostEstimate{
		"inference":      {EstimatedUSD: 0.05, MaxUSD: 0.50},
		"agent_loop":     {EstimatedUSD: 0.20, MaxUSD: 2.00},
		"ensemble":       {EstimatedUSD: 0.15, MaxUSD: 1.50},
		"a2a":            {EstimatedUSD: 0.10, MaxUSD: 1.00},
		"mcp":            {EstimatedUSD: 0.01, MaxUSD: 0.10},
		"io":             {EstimatedUSD: 0.001, MaxUSD: 0.01},
		"cpu":            {EstimatedUSD: 0.001, MaxUSD: 0.01},
		"eval":           {EstimatedUSD: 0.01, MaxUSD: 0.10},
		"memory":         {EstimatedUSD: 0.005, MaxUSD: 0.05},
		"human_approval": {EstimatedUSD: 0.0, MaxUSD: 0.0},
		"workflow":       {EstimatedUSD: 0.05, MaxUSD: 0.50},
	}

	for _, node := range graph.Nodes {
		stepCost := StepCostEstimate{
			StepID:   node.ID,
			StepName: node.Label,
			StepType: node.Type,
		}

		if defaults, ok := defaultCosts[node.Type]; ok {
			stepCost.EstimatedUSD = defaults.EstimatedUSD
			stepCost.MaxUSD = defaults.MaxUSD
		} else {
			warnings = append(warnings, fmt.Sprintf("unknown step type %q for node %q; using zero cost", node.Type, node.ID))
		}

		estimate.StepCosts = append(estimate.StepCosts, stepCost)
		estimate.TotalEstimatedUSD += stepCost.EstimatedUSD
		estimate.TotalMaxUSD += stepCost.MaxUSD
	}

	estimate.Warnings = warnings
	return estimate
}

// YAMLToGraph converts a YAML workflow definition to a visual graph.
func YAMLToGraph(yamlContent string) (WorkflowGraph, error) {
	wf, err := parser.Parse([]byte(yamlContent))
	if err != nil {
		return WorkflowGraph{}, fmt.Errorf("parsing YAML: %w", err)
	}
	return workflowToGraph(wf), nil
}

func workflowToGraph(wf *model.Workflow) WorkflowGraph {
	graph := WorkflowGraph{
		ID:      wf.ID,
		Name:    wf.Name,
		Version: wf.Version,
		Viewport: Viewport{X: 0, Y: 0, Zoom: 1.0},
	}

	// Auto-layout: arrange nodes in columns by dependency depth
	depths := computeDepths(wf)

	for i, step := range wf.Steps {
		depth := depths[step.ID]
		node := GraphNode{
			ID:       step.ID,
			Type:     string(step.Type),
			Label:    step.Name,
			Handler:  step.Handler,
			Config:   step.Config,
			Position: Position{
				X: float64(depth) * 300,
				Y: float64(i%5) * 150,
			},
		}
		graph.Nodes = append(graph.Nodes, node)

		for _, dep := range step.Dependencies {
			graph.Edges = append(graph.Edges, GraphEdge{
				ID:     fmt.Sprintf("%s-%s", dep, step.ID),
				Source: dep,
				Target: step.ID,
			})
		}
	}

	return graph
}

func computeDepths(wf *model.Workflow) map[string]int {
	depths := make(map[string]int)
	depMap := make(map[string][]string)
	for _, step := range wf.Steps {
		depMap[step.ID] = step.Dependencies
	}

	var getDepth func(id string) int
	getDepth = func(id string) int {
		if d, ok := depths[id]; ok {
			return d
		}
		maxDep := 0
		for _, dep := range depMap[id] {
			d := getDepth(dep)
			if d+1 > maxDep {
				maxDep = d + 1
			}
		}
		depths[id] = maxDep
		return maxDep
	}

	for _, step := range wf.Steps {
		getDepth(step.ID)
	}
	return depths
}

// ValidateGraph validates the entire graph for deployment readiness.
func ValidateGraph(graph WorkflowGraph) []string {
	var errors []string

	if graph.Name == "" {
		errors = append(errors, "workflow name is required")
	}
	if len(graph.Nodes) == 0 {
		errors = append(errors, "workflow must have at least one step")
	}

	nodeIDs := make(map[string]bool)
	for _, node := range graph.Nodes {
		if node.ID == "" {
			errors = append(errors, "all nodes must have an ID")
		}
		if nodeIDs[node.ID] {
			errors = append(errors, fmt.Sprintf("duplicate node ID: %s", node.ID))
		}
		nodeIDs[node.ID] = true

		if node.Type == "" {
			errors = append(errors, fmt.Sprintf("node %q has no step type", node.ID))
		}
	}

	for _, edge := range graph.Edges {
		if !nodeIDs[edge.Source] {
			errors = append(errors, fmt.Sprintf("edge references unknown source: %s", edge.Source))
		}
		if !nodeIDs[edge.Target] {
			errors = append(errors, fmt.Sprintf("edge references unknown target: %s", edge.Target))
		}
	}

	// Validate via YAML round-trip
	preview := GraphToYAML(graph)
	if !preview.Valid {
		errors = append(errors, preview.Errors...)
	}

	return errors
}

// BuilderAPIHandler provides HTTP handlers for the visual workflow builder.
type BuilderAPIHandler struct {
	studio     *StudioManager
	deployFunc func(yamlDef string) (string, error) // returns workflow ID
	logger     *slog.Logger
}

// NewBuilderAPIHandler creates builder API handlers.
func NewBuilderAPIHandler(studio *StudioManager, deployFunc func(string) (string, error), logger *slog.Logger) *BuilderAPIHandler {
	return &BuilderAPIHandler{studio: studio, deployFunc: deployFunc, logger: logger}
}

// HandleValidateConnection validates a proposed connection.
func (h *BuilderAPIHandler) HandleValidateConnection(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	var req struct {
		Graph    WorkflowGraph `json:"graph"`
		SourceID string        `json:"source_id"`
		TargetID string        `json:"target_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeStudioError(w, http.StatusBadRequest, "invalid request")
		return
	}
	result := ValidateConnection(req.Graph, req.SourceID, req.TargetID)
	writeStudioJSON(w, http.StatusOK, result)
}

// HandleEstimateCost estimates cost for a graph.
func (h *BuilderAPIHandler) HandleEstimateCost(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	var graph WorkflowGraph
	if err := json.NewDecoder(r.Body).Decode(&graph); err != nil {
		writeStudioError(w, http.StatusBadRequest, "invalid graph")
		return
	}
	estimate := EstimateCost(graph)
	writeStudioJSON(w, http.StatusOK, estimate)
}

// HandleYAMLToGraph converts YAML to visual graph.
func (h *BuilderAPIHandler) HandleYAMLToGraph(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	var req struct {
		YAML string `json:"yaml"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeStudioError(w, http.StatusBadRequest, "invalid request")
		return
	}
	graph, err := YAMLToGraph(req.YAML)
	if err != nil {
		writeStudioJSON(w, http.StatusOK, map[string]interface{}{
			"valid":  false,
			"errors": []string{"invalid YAML syntax"},
		})
		return
	}
	writeStudioJSON(w, http.StatusOK, map[string]interface{}{
		"valid": true,
		"graph": graph,
	})
}

// HandleValidateGraph validates a graph for deployment.
func (h *BuilderAPIHandler) HandleValidateGraph(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	var graph WorkflowGraph
	if err := json.NewDecoder(r.Body).Decode(&graph); err != nil {
		writeStudioError(w, http.StatusBadRequest, "invalid graph")
		return
	}
	errors := ValidateGraph(graph)
	writeStudioJSON(w, http.StatusOK, map[string]interface{}{
		"valid":  len(errors) == 0,
		"errors": errors,
	})
}

// HandleDeploy deploys a workflow from the visual builder.
func (h *BuilderAPIHandler) HandleDeploy(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	var req DeployRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeStudioError(w, http.StatusBadRequest, "invalid request")
		return
	}

	session, err := h.studio.GetSession(req.SessionID)
	if err != nil {
		writeStudioError(w, http.StatusNotFound, "session not found")
		return
	}

	// Validate
	validationErrors := ValidateGraph(session.Graph)
	if len(validationErrors) > 0 {
		writeStudioJSON(w, http.StatusUnprocessableEntity, DeployResult{
			Success: false,
			Message: fmt.Sprintf("validation failed: %s", strings.Join(validationErrors, "; ")),
		})
		return
	}

	// Generate YAML
	preview := GraphToYAML(session.Graph)
	if !preview.Valid {
		writeStudioJSON(w, http.StatusUnprocessableEntity, DeployResult{
			Success: false,
			Message: "YAML generation failed",
		})
		return
	}

	// Deploy
	if h.deployFunc == nil {
		writeStudioError(w, http.StatusServiceUnavailable, "deploy function not configured")
		return
	}

	workflowID, err := h.deployFunc(preview.YAML)
	if err != nil {
		writeStudioJSON(w, http.StatusInternalServerError, DeployResult{
			Success: false,
			Message: fmt.Sprintf("deploy failed: %v", err),
		})
		return
	}

	writeStudioJSON(w, http.StatusOK, DeployResult{
		WorkflowID: workflowID,
		Success:    true,
		YAML:       preview.YAML,
		Message:    "workflow deployed successfully",
	})
}

// graphToWorkflowYAML converts graph to raw YAML using yaml.v3 for proper formatting.
func graphToWorkflowYAML(graph WorkflowGraph) (string, error) {
	deps := make(map[string][]string)
	for _, edge := range graph.Edges {
		deps[edge.Target] = append(deps[edge.Target], edge.Source)
	}

	type yamlStep struct {
		ID           string                 `yaml:"id"`
		Name         string                 `yaml:"name"`
		Type         string                 `yaml:"type"`
		Handler      string                 `yaml:"handler,omitempty"`
		Dependencies []string               `yaml:"dependencies,omitempty"`
		Config       map[string]interface{} `yaml:"config,omitempty"`
	}

	type yamlWorkflow struct {
		Name    string     `yaml:"name"`
		Version string     `yaml:"version"`
		Steps   []yamlStep `yaml:"steps"`
	}

	wf := yamlWorkflow{
		Name:    graph.Name,
		Version: graph.Version,
	}

	for _, node := range graph.Nodes {
		step := yamlStep{
			ID:           node.ID,
			Name:         node.Label,
			Type:         node.Type,
			Handler:      node.Handler,
			Dependencies: deps[node.ID],
			Config:       node.Config,
		}
		wf.Steps = append(wf.Steps, step)
	}

	data, err := yaml.Marshal(wf)
	if err != nil {
		return "", err
	}
	return string(data), nil
}
