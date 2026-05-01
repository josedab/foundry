// Package model defines the core domain types for workflows, steps, and executions.
package model

import (
	"time"

	"github.com/google/uuid"
)

// StepType classifies a step for latency-aware scheduling.
type StepType string

const (
	StepTypeInference     StepType = "inference"
	StepTypeIO            StepType = "io"
	StepTypeCPU           StepType = "cpu"
	StepTypeHumanApproval StepType = "human_approval"
	StepTypeAgentLoop     StepType = "agent_loop"
)

// CostModel defines the cost parameters for a step.
type CostModel struct {
	EstimatedCostUSD float64 `yaml:"estimated_cost_usd" json:"estimated_cost_usd"`
	MaxCostUSD       float64 `yaml:"max_cost_usd" json:"max_cost_usd"`
	CostPerToken     float64 `yaml:"cost_per_token,omitempty" json:"cost_per_token,omitempty"`
	Model            string  `yaml:"model,omitempty" json:"model,omitempty"`
}

// RetryPolicy configures retry behavior for a step.
type RetryPolicy struct {
	MaxAttempts     int           `yaml:"max_attempts" json:"max_attempts"`
	InitialInterval time.Duration `yaml:"initial_interval" json:"initial_interval"`
	MaxInterval     time.Duration `yaml:"max_interval" json:"max_interval"`
	BackoffFactor   float64       `yaml:"backoff_factor" json:"backoff_factor"`
}

// Step represents a single unit of work in a workflow.
type Step struct {
	ID           string       `yaml:"id" json:"id"`
	Name         string       `yaml:"name" json:"name"`
	Type         StepType     `yaml:"type" json:"type"`
	Dependencies []string     `yaml:"dependencies,omitempty" json:"dependencies,omitempty"`
	Handler      string       `yaml:"handler" json:"handler"`
	Config       map[string]interface{} `yaml:"config,omitempty" json:"config,omitempty"`
	CostModel    *CostModel   `yaml:"cost_model,omitempty" json:"cost_model,omitempty"`
	RetryPolicy  *RetryPolicy `yaml:"retry_policy,omitempty" json:"retry_policy,omitempty"`
	Timeout      time.Duration `yaml:"timeout,omitempty" json:"timeout,omitempty"`
}

// Workflow is a declarative capability graph.
type Workflow struct {
	ID          string    `yaml:"id" json:"id"`
	Name        string    `yaml:"name" json:"name"`
	Version     string    `yaml:"version" json:"version"`
	Description string    `yaml:"description,omitempty" json:"description,omitempty"`
	Steps       []Step    `yaml:"steps" json:"steps"`
	CostBudget  float64   `yaml:"cost_budget,omitempty" json:"cost_budget,omitempty"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

// DefaultRetryPolicy returns a sane default retry policy.
func DefaultRetryPolicy() RetryPolicy {
	return RetryPolicy{
		MaxAttempts:     3,
		InitialInterval: 1 * time.Second,
		MaxInterval:     30 * time.Second,
		BackoffFactor:   2.0,
	}
}

// NewWorkflow creates a workflow with generated ID and timestamps.
func NewWorkflow(name, version string, steps []Step) *Workflow {
	now := time.Now().UTC()
	return &Workflow{
		ID:        uuid.New().String(),
		Name:      name,
		Version:   version,
		Steps:     steps,
		CreatedAt: now,
		UpdatedAt: now,
	}
}

// StepByID returns a step by its ID, or nil if not found.
func (w *Workflow) StepByID(id string) *Step {
	for i := range w.Steps {
		if w.Steps[i].ID == id {
			return &w.Steps[i]
		}
	}
	return nil
}
