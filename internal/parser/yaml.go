// Package parser provides YAML workflow definition parsing and validation.
package parser

import (
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/foundry-ai/foundry/internal/dag"
	"github.com/foundry-ai/foundry/internal/model"
	"github.com/google/uuid"
	"gopkg.in/yaml.v3"
)

// rawWorkflow is the YAML-friendly representation before conversion.
type rawWorkflow struct {
	Name        string          `yaml:"name"`
	Version     string          `yaml:"version"`
	Description string          `yaml:"description,omitempty"`
	CostBudget  float64         `yaml:"cost_budget,omitempty"`
	Routing     *rawRouting     `yaml:"routing,omitempty"`
	Schedule    string          `yaml:"schedule,omitempty"`
	Namespace   string          `yaml:"namespace,omitempty"`
	Imports     []rawImport     `yaml:"imports,omitempty"`
	Steps       []rawStep       `yaml:"steps"`
}

type rawRouting struct {
	Policy           string    `yaml:"policy"`
	BudgetThresholds []float64 `yaml:"budget_thresholds,omitempty"`
	PreferredModels  []string  `yaml:"preferred_models,omitempty"`
	FallbackChain    []string  `yaml:"fallback_chain,omitempty"`
	MaxCostPerStep   float64   `yaml:"max_cost_per_step,omitempty"`
	QualityThreshold float64   `yaml:"quality_threshold,omitempty"`
}

type rawImport struct {
	Uses      string            `yaml:"uses"`       // e.g. "rag-pipeline@1.2"
	Alias     string            `yaml:"alias,omitempty"`
	InputMap  map[string]string `yaml:"input_map,omitempty"`
	OutputMap map[string]string `yaml:"output_map,omitempty"`
}

type rawStep struct {
	ID           string                 `yaml:"id"`
	Name         string                 `yaml:"name"`
	Type         string                 `yaml:"type"`
	Handler      string                 `yaml:"handler"`
	Uses         string                 `yaml:"uses,omitempty"` // component ref, e.g. "rag-pipeline@1.2"
	Dependencies []string               `yaml:"dependencies,omitempty"`
	Config       map[string]interface{} `yaml:"config,omitempty"`
	Timeout      string                 `yaml:"timeout,omitempty"`
	CostModel    *rawCostModel          `yaml:"cost_model,omitempty"`
	RetryPolicy  *rawRetryPolicy        `yaml:"retry_policy,omitempty"`
	Guardrails   *rawGuardrails         `yaml:"guardrails,omitempty"`
	SubWorkflow  *rawSubWorkflow        `yaml:"sub_workflow,omitempty"`
}

type rawGuardrails struct {
	Pre  []rawGuardrailHook `yaml:"pre,omitempty"`
	Post []rawGuardrailHook `yaml:"post,omitempty"`
}

type rawGuardrailHook struct {
	Type     string                 `yaml:"type"`
	Severity string                 `yaml:"severity"`
	Config   map[string]interface{} `yaml:"config,omitempty"`
}

type rawSubWorkflow struct {
	WorkflowRef string            `yaml:"workflow_ref"`
	Version     string            `yaml:"version,omitempty"`
	InputMap    map[string]string `yaml:"input_map,omitempty"`
	OutputMap   map[string]string `yaml:"output_map,omitempty"`
}

type rawCostModel struct {
	EstimatedCostUSD float64 `yaml:"estimated_cost_usd"`
	MaxCostUSD       float64 `yaml:"max_cost_usd"`
	CostPerToken     float64 `yaml:"cost_per_token,omitempty"`
	Model            string  `yaml:"model,omitempty"`
}

type rawRetryPolicy struct {
	MaxAttempts     int    `yaml:"max_attempts"`
	InitialInterval string `yaml:"initial_interval"`
	MaxInterval     string `yaml:"max_interval"`
	BackoffFactor   float64 `yaml:"backoff_factor"`
}

// ParseFile reads and parses a YAML workflow definition file.
func ParseFile(path string) (*model.Workflow, error) {
	absPath, err := filepath.Abs(path)
	if err != nil {
		return nil, fmt.Errorf("resolving path: %w", err)
	}
	data, err := os.ReadFile(absPath)
	if err != nil {
		return nil, fmt.Errorf("reading workflow file: %w", err)
	}
	return Parse(data)
}

// Parse parses a YAML workflow definition from bytes.
func Parse(data []byte) (*model.Workflow, error) {
	var raw rawWorkflow
	if err := yaml.Unmarshal(data, &raw); err != nil {
		return nil, fmt.Errorf("parsing YAML: %w", err)
	}
	return convert(raw)
}

// maxSteps is the maximum number of steps allowed in a workflow.
const maxSteps = 1000

// maxRetryAttempts is the upper bound for retry attempts per step.
const maxRetryAttempts = 100

// convert validates a rawWorkflow and transforms it into a model.Workflow.
// It checks: non-empty workflow name, non-negative cost budget, at least one step
// (up to 1000), unique step IDs, valid step types, parseable timeouts and retry
// policies, existing dependency references, and absence of DAG cycles.
// Returns an error describing the first validation failure encountered.
func convert(raw rawWorkflow) (*model.Workflow, error) {
	if raw.Name == "" {
		return nil, fmt.Errorf("workflow name is required")
	}
	if raw.CostBudget < 0 {
		return nil, fmt.Errorf("cost_budget must be non-negative")
	}
	if len(raw.Steps) == 0 {
		return nil, fmt.Errorf("workflow must have at least one step")
	}
	if len(raw.Steps) > maxSteps {
		return nil, fmt.Errorf("workflow exceeds maximum step count (%d > %d)", len(raw.Steps), maxSteps)
	}

	steps := make([]model.Step, 0, len(raw.Steps))
	stepIDs := make(map[string]bool)

	for _, rs := range raw.Steps {
		if rs.ID == "" {
			return nil, fmt.Errorf("step id is required")
		}
		if stepIDs[rs.ID] {
			return nil, fmt.Errorf("duplicate step id: %s", rs.ID)
		}
		stepIDs[rs.ID] = true

		if rs.Handler == "" && rs.Uses == "" {
			return nil, fmt.Errorf("step %s: handler or uses is required", rs.ID)
		}

		// Steps using a component ref default to "workflow" type
		stepTypeStr := rs.Type
		if rs.Uses != "" && stepTypeStr == "" {
			stepTypeStr = "workflow"
		}

		stepType, err := parseStepType(stepTypeStr)
		if err != nil {
			return nil, fmt.Errorf("step %s: %w", rs.ID, err)
		}

		handler := rs.Handler
		if handler == "" && rs.Uses != "" {
			handler = "component.resolve"
		}

		step := model.Step{
			ID:           rs.ID,
			Name:         rs.Name,
			Type:         stepType,
			Handler:      handler,
			Uses:         rs.Uses,
			Dependencies: rs.Dependencies,
			Config:       rs.Config,
		}

		if rs.Timeout != "" {
			d, err := time.ParseDuration(rs.Timeout)
			if err != nil {
				return nil, fmt.Errorf("step %s: invalid timeout %q: %w", rs.ID, rs.Timeout, err)
			}
			step.Timeout = d
		}

		if rs.CostModel != nil {
			step.CostModel = &model.CostModel{
				EstimatedCostUSD: rs.CostModel.EstimatedCostUSD,
				MaxCostUSD:       rs.CostModel.MaxCostUSD,
				CostPerToken:     rs.CostModel.CostPerToken,
				Model:            rs.CostModel.Model,
			}
		}

		if rs.RetryPolicy != nil {
			rp, err := parseRetryPolicy(rs.RetryPolicy)
			if err != nil {
				return nil, fmt.Errorf("step %s: %w", rs.ID, err)
			}
			step.RetryPolicy = rp
		}

		if rs.Guardrails != nil {
			step.Guardrails = convertGuardrails(rs.Guardrails)
		}

		if rs.SubWorkflow != nil {
			if stepType != model.StepTypeWorkflow {
				return nil, fmt.Errorf("step %s: sub_workflow config requires type 'workflow'", rs.ID)
			}
			step.SubWorkflow = &model.SubWorkflowConfig{
				WorkflowRef: rs.SubWorkflow.WorkflowRef,
				Version:     rs.SubWorkflow.Version,
				InputMap:    rs.SubWorkflow.InputMap,
				OutputMap:   rs.SubWorkflow.OutputMap,
			}
		}

		steps = append(steps, step)
	}

	// Validate dependencies reference existing steps
	for _, s := range steps {
		for _, dep := range s.Dependencies {
			if !stepIDs[dep] {
				return nil, fmt.Errorf("step %s depends on unknown step %s", s.ID, dep)
			}
		}
	}

	// Detect cycles using DAG
	tempWf := &model.Workflow{Steps: steps}
	if _, err := dag.BuildFromWorkflow(tempWf); err != nil {
		return nil, fmt.Errorf("dependency cycle: %w", err)
	}

	// Convert routing config
	var routing *model.RoutingConfig
	if raw.Routing != nil {
		routing = &model.RoutingConfig{
			Policy:           raw.Routing.Policy,
			BudgetThresholds: raw.Routing.BudgetThresholds,
			PreferredModels:  raw.Routing.PreferredModels,
			FallbackChain:    raw.Routing.FallbackChain,
			MaxCostPerStep:   raw.Routing.MaxCostPerStep,
			QualityThreshold: raw.Routing.QualityThreshold,
		}
	}

	// Convert imports
	var imports []model.ImportRef
	for _, ri := range raw.Imports {
		if ri.Uses == "" {
			return nil, fmt.Errorf("import missing 'uses' field")
		}
		imports = append(imports, model.ImportRef{
			Uses:      ri.Uses,
			Alias:     ri.Alias,
			InputMap:  ri.InputMap,
			OutputMap: ri.OutputMap,
		})
	}

	now := time.Now().UTC()
	return &model.Workflow{
		ID:          uuid.New().String(),
		Name:        raw.Name,
		Version:     raw.Version,
		Description: raw.Description,
		Steps:       steps,
		CostBudget:  raw.CostBudget,
		Routing:     routing,
		Schedule:    raw.Schedule,
		Namespace:   raw.Namespace,
		Imports:     imports,
		CreatedAt:   now,
		UpdatedAt:   now,
	}, nil
}

func parseStepType(s string) (model.StepType, error) {
	switch model.StepType(s) {
	case model.StepTypeInference, model.StepTypeIO, model.StepTypeCPU, model.StepTypeHumanApproval, model.StepTypeAgentLoop, model.StepTypeWorkflow, model.StepTypeEval, model.StepTypeMemory, model.StepTypeEnsemble, model.StepTypeA2A, model.StepTypeMCP:
		return model.StepType(s), nil
	default:
		return "", fmt.Errorf("unknown step type: %s", s)
	}
}

func parseRetryPolicy(raw *rawRetryPolicy) (*model.RetryPolicy, error) {
	if raw.MaxAttempts > maxRetryAttempts {
		raw.MaxAttempts = maxRetryAttempts
	}
	rp := &model.RetryPolicy{
		MaxAttempts:   raw.MaxAttempts,
		BackoffFactor: raw.BackoffFactor,
	}
	if raw.InitialInterval != "" {
		d, err := time.ParseDuration(raw.InitialInterval)
		if err != nil {
			return nil, fmt.Errorf("invalid initial_interval: %w", err)
		}
		rp.InitialInterval = d
	}
	if raw.MaxInterval != "" {
		d, err := time.ParseDuration(raw.MaxInterval)
		if err != nil {
			return nil, fmt.Errorf("invalid max_interval: %w", err)
		}
		rp.MaxInterval = d
	}
	return rp, nil
}

func convertGuardrails(raw *rawGuardrails) *model.GuardrailConfig {
	gc := &model.GuardrailConfig{}
	for _, h := range raw.Pre {
		gc.Pre = append(gc.Pre, model.GuardrailHook{
			Type:     h.Type,
			Severity: h.Severity,
			Config:   h.Config,
		})
	}
	for _, h := range raw.Post {
		gc.Post = append(gc.Post, model.GuardrailHook{
			Type:     h.Type,
			Severity: h.Severity,
			Config:   h.Config,
		})
	}
	return gc
}
