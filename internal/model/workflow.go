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
	StepTypeWorkflow      StepType = "workflow"
	StepTypeEval          StepType = "eval"
	StepTypeMemory        StepType = "memory"
	StepTypeEnsemble      StepType = "ensemble"
	StepTypeA2A           StepType = "a2a"
	StepTypeMCP           StepType = "mcp"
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

// GuardrailConfig defines pre/post execution hooks for safety checks.
type GuardrailConfig struct {
	Pre  []GuardrailHook `yaml:"pre,omitempty" json:"pre,omitempty"`
	Post []GuardrailHook `yaml:"post,omitempty" json:"post,omitempty"`
}

// GuardrailHook defines a single guardrail check.
type GuardrailHook struct {
	Type     string            `yaml:"type" json:"type"` // pii_detection, content_filter, prompt_injection, regex, external
	Severity string            `yaml:"severity" json:"severity"` // warn, block
	Config   map[string]interface{} `yaml:"config,omitempty" json:"config,omitempty"`
}

// SubWorkflowConfig configures a sub-workflow step.
type SubWorkflowConfig struct {
	WorkflowRef string            `yaml:"workflow_ref" json:"workflow_ref"`
	Version     string            `yaml:"version,omitempty" json:"version,omitempty"`
	InputMap    map[string]string `yaml:"input_map,omitempty" json:"input_map,omitempty"`
	OutputMap   map[string]string `yaml:"output_map,omitempty" json:"output_map,omitempty"`
}

// Step represents a single unit of work in a workflow.
type Step struct {
	ID           string                 `yaml:"id" json:"id"`
	Name         string                 `yaml:"name" json:"name"`
	Type         StepType               `yaml:"type" json:"type"`
	Dependencies []string               `yaml:"dependencies,omitempty" json:"dependencies,omitempty"`
	Handler      string                 `yaml:"handler" json:"handler"`
	Uses         string                 `yaml:"uses,omitempty" json:"uses,omitempty"` // component ref
	Config       map[string]interface{} `yaml:"config,omitempty" json:"config,omitempty"`
	CostModel    *CostModel             `yaml:"cost_model,omitempty" json:"cost_model,omitempty"`
	RetryPolicy  *RetryPolicy           `yaml:"retry_policy,omitempty" json:"retry_policy,omitempty"`
	Timeout      time.Duration          `yaml:"timeout,omitempty" json:"timeout,omitempty"`
	Guardrails   *GuardrailConfig       `yaml:"guardrails,omitempty" json:"guardrails,omitempty"`
	SubWorkflow  *SubWorkflowConfig     `yaml:"sub_workflow,omitempty" json:"sub_workflow,omitempty"`
}

// RoutingConfig configures auto-model routing for a workflow.
type RoutingConfig struct {
	Policy           string   `yaml:"policy" json:"policy"`                       // cost_optimized, quality_first, balanced
	BudgetThresholds []float64 `yaml:"budget_thresholds" json:"budget_thresholds"` // e.g., [0.8, 0.5, 0.2]
	PreferredModels  []string `yaml:"preferred_models" json:"preferred_models"`
	FallbackChain    []string `yaml:"fallback_chain" json:"fallback_chain"`
	MaxCostPerStep   float64  `yaml:"max_cost_per_step" json:"max_cost_per_step"`
	QualityThreshold float64  `yaml:"quality_threshold" json:"quality_threshold"`
}

// ImportRef references a reusable workflow component.
type ImportRef struct {
	Uses      string            `yaml:"uses" json:"uses"`             // e.g. "rag-pipeline@1.2"
	Alias     string            `yaml:"alias,omitempty" json:"alias,omitempty"`
	InputMap  map[string]string `yaml:"input_map,omitempty" json:"input_map,omitempty"`
	OutputMap map[string]string `yaml:"output_map,omitempty" json:"output_map,omitempty"`
}

// CacheConfig configures step-level caching for semantic deduplication.
type CacheConfig struct {
	Enabled             bool              `yaml:"enabled" json:"enabled"`
	SimilarityThreshold float64           `yaml:"similarity_threshold,omitempty" json:"similarity_threshold,omitempty"`
	TTL                 string            `yaml:"ttl,omitempty" json:"ttl,omitempty"`
	MaxEntries          int               `yaml:"max_entries,omitempty" json:"max_entries,omitempty"`
	PerModelLimits      map[string]int    `yaml:"per_model_limits,omitempty" json:"per_model_limits,omitempty"`
}

// ExperimentConfig configures A/B testing for workflow variants.
type ExperimentConfig struct {
	Name     string           `yaml:"name" json:"name"`
	Variants []VariantConfig  `yaml:"variants" json:"variants"`
}

// VariantConfig defines a single experiment variant.
type VariantConfig struct {
	Name       string                 `yaml:"name" json:"name"`
	Weight     float64                `yaml:"weight" json:"weight"`
	Overrides  map[string]interface{} `yaml:"overrides,omitempty" json:"overrides,omitempty"`
}

// Workflow is a declarative capability graph.
type Workflow struct {
	ID          string            `yaml:"id" json:"id"`
	Name        string            `yaml:"name" json:"name"`
	Version     string            `yaml:"version" json:"version"`
	Description string            `yaml:"description,omitempty" json:"description,omitempty"`
	Steps       []Step            `yaml:"steps" json:"steps"`
	CostBudget  float64           `yaml:"cost_budget,omitempty" json:"cost_budget,omitempty"`
	Routing     *RoutingConfig    `yaml:"routing,omitempty" json:"routing,omitempty"`
	Schedule    string            `yaml:"schedule,omitempty" json:"schedule,omitempty"`
	Namespace   string            `yaml:"namespace,omitempty" json:"namespace,omitempty"`
	Imports     []ImportRef       `yaml:"imports,omitempty" json:"imports,omitempty"`
	Cache       *CacheConfig      `yaml:"cache,omitempty" json:"cache,omitempty"`
	Experiment  *ExperimentConfig `yaml:"experiment,omitempty" json:"experiment,omitempty"`
	CreatedAt   time.Time         `json:"created_at"`
	UpdatedAt   time.Time         `json:"updated_at"`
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
