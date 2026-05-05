// Package playground provides a browser-based sandbox for writing, running, and sharing workflows.
package playground

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/foundry-ai/foundry/internal/dag"
	"github.com/foundry-ai/foundry/internal/parser"
	"github.com/google/uuid"
)

// PlaygroundConfig holds configuration for the playground service.
type PlaygroundConfig struct {
	MaxExecutionTime time.Duration
	MaxSteps         int
	DefaultCostBudget float64
	ShareURLBase     string
}

// Sandbox represents a saved playground session.
type Sandbox struct {
	ID         string          `json:"id"`
	Code       string          `json:"code"`
	Input      json.RawMessage `json:"input,omitempty"`
	CreatedAt  time.Time       `json:"created_at"`
	ExpiresAt  time.Time       `json:"expires_at"`
	ShareToken string          `json:"share_token"`
	OwnerIP    string          `json:"owner_ip,omitempty"`
}

// DAGNode represents a node in the DAG visualization.
type DAGNode struct {
	ID           string   `json:"id"`
	Name         string   `json:"name"`
	Type         string   `json:"type"`
	Handler      string   `json:"handler,omitempty"`
	Dependencies []string `json:"dependencies,omitempty"`
}

// DAGEdge represents an edge in the DAG visualization.
type DAGEdge struct {
	From string `json:"from"`
	To   string `json:"to"`
}

// SimulatedStep describes what a step would do when executed.
type SimulatedStep struct {
	ID            string  `json:"id"`
	Name          string  `json:"name"`
	Type          string  `json:"type"`
	Handler       string  `json:"handler"`
	Order         int     `json:"order"`
	EstimatedCost float64 `json:"estimated_cost_usd"`
}

// SandboxResult contains the results of simulating a sandbox execution.
type SandboxResult struct {
	SandboxID        string           `json:"sandbox_id"`
	Parsed           bool             `json:"parsed"`
	Nodes            []DAGNode        `json:"nodes,omitempty"`
	Edges            []DAGEdge        `json:"edges,omitempty"`
	ValidationErrors []string         `json:"validation_errors,omitempty"`
	SimulatedSteps   []SimulatedStep  `json:"simulated_steps,omitempty"`
	EstimatedCost    float64          `json:"estimated_cost_usd"`
	WorkflowName     string           `json:"workflow_name,omitempty"`
	StepCount        int              `json:"step_count"`
	ExecutionOrder   []string         `json:"execution_order,omitempty"`
}

// Service manages playground sandboxes.
type Service struct {
	mu        sync.RWMutex
	sandboxes map[string]*Sandbox
	byToken   map[string]string // share_token -> sandbox ID
	config    PlaygroundConfig
	logger    *slog.Logger
}

// NewService creates a new playground service.
func NewService(config PlaygroundConfig, logger *slog.Logger) *Service {
	if config.MaxExecutionTime == 0 {
		config.MaxExecutionTime = 30 * time.Second
	}
	if config.MaxSteps == 0 {
		config.MaxSteps = 50
	}
	if config.DefaultCostBudget == 0 {
		config.DefaultCostBudget = 10.0
	}
	if config.ShareURLBase == "" {
		config.ShareURLBase = "/playground/"
	}
	return &Service{
		sandboxes: make(map[string]*Sandbox),
		byToken:   make(map[string]string),
		config:    config,
		logger:    logger,
	}
}

func generateShareToken() string {
	b := make([]byte, 4)
	if _, err := rand.Read(b); err != nil {
		return hex.EncodeToString([]byte(uuid.New().String()[:4]))
	}
	return hex.EncodeToString(b)
}

// CreateSandbox creates a new sandbox with the given code and optional input.
func (s *Service) CreateSandbox(code string, input json.RawMessage) (*Sandbox, error) {
	if code == "" {
		return nil, fmt.Errorf("code is required")
	}

	now := time.Now().UTC()
	sb := &Sandbox{
		ID:         uuid.New().String(),
		Code:       code,
		Input:      input,
		CreatedAt:  now,
		ExpiresAt:  now.Add(24 * time.Hour),
		ShareToken: generateShareToken(),
	}

	s.mu.Lock()
	s.sandboxes[sb.ID] = sb
	s.byToken[sb.ShareToken] = sb.ID
	s.mu.Unlock()

	s.logger.Info("sandbox created", slog.String("id", sb.ID), slog.String("token", sb.ShareToken))
	return sb, nil
}

// GetSandbox retrieves a sandbox by ID.
func (s *Service) GetSandbox(id string) (*Sandbox, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	sb, ok := s.sandboxes[id]
	if !ok {
		return nil, fmt.Errorf("sandbox not found: %s", id)
	}
	return sb, nil
}

// GetByShareToken retrieves a sandbox by its share token.
func (s *Service) GetByShareToken(token string) (*Sandbox, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	id, ok := s.byToken[token]
	if !ok {
		return nil, fmt.Errorf("sandbox not found for token: %s", token)
	}
	sb, ok := s.sandboxes[id]
	if !ok {
		return nil, fmt.Errorf("sandbox not found: %s", id)
	}
	return sb, nil
}

// SimulateExecution parses the sandbox YAML, validates the DAG, and simulates execution.
func (s *Service) SimulateExecution(id string) (*SandboxResult, error) {
	sb, err := s.GetSandbox(id)
	if err != nil {
		return nil, err
	}

	result := &SandboxResult{
		SandboxID: id,
	}

	// Parse the YAML workflow
	wf, err := parser.Parse([]byte(sb.Code))
	if err != nil {
		result.ValidationErrors = append(result.ValidationErrors, fmt.Sprintf("parse error: %v", err))
		return result, nil
	}
	result.Parsed = true
	result.WorkflowName = wf.Name
	result.StepCount = len(wf.Steps)

	if len(wf.Steps) > s.config.MaxSteps {
		result.ValidationErrors = append(result.ValidationErrors,
			fmt.Sprintf("workflow has %d steps, maximum allowed is %d", len(wf.Steps), s.config.MaxSteps))
		return result, nil
	}

	// Build the DAG
	g, err := dag.BuildFromWorkflow(wf)
	if err != nil {
		result.ValidationErrors = append(result.ValidationErrors, fmt.Sprintf("DAG error: %v", err))
		return result, nil
	}

	// Build visualization nodes and edges
	for _, step := range wf.Steps {
		result.Nodes = append(result.Nodes, DAGNode{
			ID:           step.ID,
			Name:         step.Name,
			Type:         string(step.Type),
			Handler:      step.Handler,
			Dependencies: step.Dependencies,
		})
		for _, dep := range step.Dependencies {
			result.Edges = append(result.Edges, DAGEdge{
				From: dep,
				To:   step.ID,
			})
		}
	}

	// Get topological order
	order := g.TopologicalOrder()
	result.ExecutionOrder = order

	// Simulate steps
	var totalCost float64
	for i, stepID := range order {
		step := wf.StepByID(stepID)
		if step == nil {
			continue
		}
		var estCost float64
		if step.CostModel != nil {
			estCost = step.CostModel.EstimatedCostUSD
		}
		totalCost += estCost
		result.SimulatedSteps = append(result.SimulatedSteps, SimulatedStep{
			ID:            step.ID,
			Name:          step.Name,
			Type:          string(step.Type),
			Handler:       step.Handler,
			Order:         i + 1,
			EstimatedCost: estCost,
		})
	}
	result.EstimatedCost = totalCost

	// Budget check
	if wf.CostBudget > 0 && totalCost > wf.CostBudget {
		result.ValidationErrors = append(result.ValidationErrors,
			fmt.Sprintf("estimated cost $%.4f exceeds budget $%.4f", totalCost, wf.CostBudget))
	}

	return result, nil
}

// ListRecent returns the most recently created sandboxes.
func (s *Service) ListRecent(limit int) []*Sandbox {
	s.mu.RLock()
	defer s.mu.RUnlock()

	if limit <= 0 {
		limit = 10
	}

	all := make([]*Sandbox, 0, len(s.sandboxes))
	now := time.Now()
	for _, sb := range s.sandboxes {
		if sb.ExpiresAt.After(now) {
			all = append(all, sb)
		}
	}

	// Sort by created_at descending (simple insertion sort for small sets)
	for i := 1; i < len(all); i++ {
		for j := i; j > 0 && all[j].CreatedAt.After(all[j-1].CreatedAt); j-- {
			all[j], all[j-1] = all[j-1], all[j]
		}
	}

	if len(all) > limit {
		all = all[:limit]
	}
	return all
}

// GenerateShareURL returns the shareable URL for a sandbox.
func (s *Service) GenerateShareURL(id string) string {
	s.mu.RLock()
	defer s.mu.RUnlock()

	sb, ok := s.sandboxes[id]
	if !ok {
		return ""
	}
	return s.config.ShareURLBase + "?share=" + sb.ShareToken
}

// Cleanup removes expired sandboxes.
func (s *Service) Cleanup() {
	s.mu.Lock()
	defer s.mu.Unlock()

	now := time.Now()
	for id, sb := range s.sandboxes {
		if sb.ExpiresAt.Before(now) {
			delete(s.byToken, sb.ShareToken)
			delete(s.sandboxes, id)
			s.logger.Debug("expired sandbox removed", slog.String("id", id))
		}
	}
}

// ExampleWorkflow represents a built-in example.
type ExampleWorkflow struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Code        string `json:"code"`
}

// BuiltinExamples returns the built-in example workflows.
func BuiltinExamples() []ExampleWorkflow {
	return []ExampleWorkflow{
		{
			Name:        "RAG Pipeline",
			Description: "Retrieval-Augmented Generation pipeline with embedding, search, and synthesis steps",
			Code: `name: rag-pipeline
version: "1.0"
description: RAG pipeline with retrieval and synthesis
cost_budget: 5.0
steps:
  - id: embed
    name: Embed Query
    type: inference
    handler: openai/embedding
    config:
      model: text-embedding-3-small
    cost_model:
      estimated_cost_usd: 0.001
  - id: search
    name: Vector Search
    type: io
    handler: pinecone/query
    dependencies: [embed]
    config:
      top_k: 5
    cost_model:
      estimated_cost_usd: 0.0
  - id: synthesize
    name: Synthesize Answer
    type: inference
    handler: openai/chat
    dependencies: [search]
    config:
      model: gpt-4o
      temperature: 0.3
    cost_model:
      estimated_cost_usd: 0.03
`,
		},
		{
			Name:        "Content Moderation",
			Description: "Multi-stage content moderation with classification and human review",
			Code: `name: content-moderation
version: "1.0"
description: Content moderation pipeline with AI and human review
cost_budget: 2.0
steps:
  - id: classify
    name: Content Classification
    type: inference
    handler: openai/chat
    config:
      model: gpt-4o-mini
      temperature: 0.0
    cost_model:
      estimated_cost_usd: 0.005
  - id: toxicity
    name: Toxicity Check
    type: inference
    handler: openai/moderation
    dependencies: [classify]
    cost_model:
      estimated_cost_usd: 0.001
  - id: review
    name: Human Review
    type: human_approval
    handler: internal/review-queue
    dependencies: [toxicity]
    cost_model:
      estimated_cost_usd: 0.0
  - id: publish
    name: Publish Content
    type: io
    handler: cms/publish
    dependencies: [review]
    cost_model:
      estimated_cost_usd: 0.0
`,
		},
		{
			Name:        "Data Pipeline",
			Description: "ETL data pipeline with extraction, transformation, and loading",
			Code: `name: data-pipeline
version: "1.0"
description: ETL pipeline with parallel extraction and aggregation
cost_budget: 1.0
steps:
  - id: extract_api
    name: Extract from API
    type: io
    handler: http/get
    config:
      url: https://api.example.com/data
    cost_model:
      estimated_cost_usd: 0.0
  - id: extract_db
    name: Extract from Database
    type: io
    handler: postgres/query
    config:
      query: SELECT * FROM events
    cost_model:
      estimated_cost_usd: 0.0
  - id: transform
    name: Transform & Enrich
    type: cpu
    handler: internal/transform
    dependencies: [extract_api, extract_db]
    cost_model:
      estimated_cost_usd: 0.0
  - id: summarize
    name: AI Summary
    type: inference
    handler: openai/chat
    dependencies: [transform]
    config:
      model: gpt-4o-mini
    cost_model:
      estimated_cost_usd: 0.01
  - id: load
    name: Load to Warehouse
    type: io
    handler: bigquery/insert
    dependencies: [summarize]
    cost_model:
      estimated_cost_usd: 0.0
`,
		},
	}
}
