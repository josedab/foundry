// Package importbridge converts workflow definitions from external orchestration
// tools (Temporal, Airflow, Argo, GitHub Actions) into Foundry's declarative format
// to reduce adoption friction during migration.
package importbridge

import (
	"encoding/json"
	"fmt"
	"strings"

	"gopkg.in/yaml.v3"
)

// SourceFormat identifies the source orchestration tool.
type SourceFormat string

const (
	FormatTemporal      SourceFormat = "temporal"
	FormatAirflow       SourceFormat = "airflow"
	FormatArgo          SourceFormat = "argo"
	FormatGitHubActions SourceFormat = "github_actions"
)

// ImportResult contains the converted workflow and any warnings.
type ImportResult struct {
	FoundryYAML string   `json:"foundry_yaml"`
	Warnings    []string `json:"warnings,omitempty"`
	StepCount   int      `json:"step_count"`
	Source      string   `json:"source"`
}

// foundryWorkflow is the intermediate struct for YAML output.
type foundryWorkflow struct {
	Name        string         `yaml:"name"`
	Version     string         `yaml:"version"`
	Description string         `yaml:"description,omitempty"`
	CostBudget  float64        `yaml:"cost_budget,omitempty"`
	Steps       []foundryStep  `yaml:"steps"`
}

type foundryStep struct {
	ID           string                 `yaml:"id"`
	Type         string                 `yaml:"type"`
	Handler      string                 `yaml:"handler,omitempty"`
	Dependencies []string               `yaml:"dependencies,omitempty"`
	Config       map[string]interface{} `yaml:"config,omitempty"`
	Timeout      string                 `yaml:"timeout,omitempty"`
}

// Import converts a workflow definition from the specified source format.
func Import(source SourceFormat, definition []byte) (*ImportResult, error) {
	switch source {
	case FormatTemporal:
		return importTemporal(definition)
	case FormatAirflow:
		return importAirflow(definition)
	case FormatArgo:
		return importArgo(definition)
	case FormatGitHubActions:
		return importGitHubActions(definition)
	default:
		return nil, fmt.Errorf("unsupported source format: %s", source)
	}
}

// --- Temporal ---

type temporalWorkflow struct {
	Name       string              `json:"name" yaml:"name"`
	Activities []temporalActivity  `json:"activities" yaml:"activities"`
}

type temporalActivity struct {
	Name         string `json:"name" yaml:"name"`
	Type         string `json:"type" yaml:"type"`
	TaskQueue    string `json:"task_queue" yaml:"task_queue"`
	Timeout      string `json:"timeout" yaml:"timeout"`
	RetryPolicy  *struct {
		MaxAttempts int `json:"max_attempts" yaml:"max_attempts"`
	} `json:"retry_policy" yaml:"retry_policy"`
	Dependencies []string `json:"dependencies" yaml:"dependencies"`
}

func importTemporal(data []byte) (*ImportResult, error) {
	var tw temporalWorkflow
	if err := tryUnmarshal(data, &tw); err != nil {
		return nil, fmt.Errorf("parsing Temporal workflow: %w", err)
	}
	if tw.Name == "" {
		return nil, fmt.Errorf("Temporal workflow name is required")
	}

	wf := foundryWorkflow{
		Name:    tw.Name,
		Version: "1.0",
	}
	var warnings []string

	for _, act := range tw.Activities {
		stepType := mapTemporalType(act.Type)
		step := foundryStep{
			ID:           sanitizeID(act.Name),
			Type:         stepType,
			Handler:      act.TaskQueue,
			Dependencies: act.Dependencies,
			Timeout:      act.Timeout,
		}
		if act.TaskQueue != "" {
			warnings = append(warnings, fmt.Sprintf("step %q: task_queue %q mapped to handler", act.Name, act.TaskQueue))
		}
		wf.Steps = append(wf.Steps, step)
	}

	return marshalResult(wf, FormatTemporal, warnings)
}

func mapTemporalType(actType string) string {
	switch strings.ToLower(actType) {
	case "llm", "ai", "inference":
		return "inference"
	case "http", "api", "io":
		return "io"
	case "compute", "cpu", "transform":
		return "cpu"
	case "approval", "human":
		return "human_approval"
	default:
		return "cpu"
	}
}

// --- Airflow ---

type airflowDAG struct {
	DagID       string         `json:"dag_id" yaml:"dag_id"`
	Description string         `json:"description" yaml:"description"`
	Tasks       []airflowTask  `json:"tasks" yaml:"tasks"`
}

type airflowTask struct {
	TaskID       string   `json:"task_id" yaml:"task_id"`
	Operator     string   `json:"operator" yaml:"operator"`
	Upstream     []string `json:"upstream" yaml:"upstream"`
	Params       map[string]interface{} `json:"params" yaml:"params"`
	Timeout      int      `json:"timeout" yaml:"timeout"` // seconds
}

func importAirflow(data []byte) (*ImportResult, error) {
	var dag airflowDAG
	if err := tryUnmarshal(data, &dag); err != nil {
		return nil, fmt.Errorf("parsing Airflow DAG: %w", err)
	}
	if dag.DagID == "" {
		return nil, fmt.Errorf("Airflow dag_id is required")
	}

	wf := foundryWorkflow{
		Name:        dag.DagID,
		Version:     "1.0",
		Description: dag.Description,
	}
	var warnings []string

	for _, task := range dag.Tasks {
		stepType, handler := mapAirflowOperator(task.Operator)
		step := foundryStep{
			ID:           sanitizeID(task.TaskID),
			Type:         stepType,
			Handler:      handler,
			Dependencies: task.Upstream,
			Config:       task.Params,
		}
		if task.Timeout > 0 {
			step.Timeout = fmt.Sprintf("%ds", task.Timeout)
		}
		if handler == "" {
			warnings = append(warnings, fmt.Sprintf("task %q: operator %q has no direct mapping", task.TaskID, task.Operator))
		}
		wf.Steps = append(wf.Steps, step)
	}

	return marshalResult(wf, FormatAirflow, warnings)
}

func mapAirflowOperator(operator string) (stepType, handler string) {
	op := strings.ToLower(operator)
	switch {
	case strings.Contains(op, "python"):
		return "cpu", "python.execute"
	case strings.Contains(op, "http"), strings.Contains(op, "api"):
		return "io", "http.request"
	case strings.Contains(op, "bash"), strings.Contains(op, "shell"):
		return "cpu", "shell.execute"
	case strings.Contains(op, "email"), strings.Contains(op, "slack"):
		return "io", "notify.send"
	default:
		return "cpu", ""
	}
}

// --- Argo Workflows ---

type argoWorkflow struct {
	Metadata struct {
		Name string `json:"name" yaml:"name"`
	} `json:"metadata" yaml:"metadata"`
	Spec struct {
		Templates []argoTemplate `json:"templates" yaml:"templates"`
	} `json:"spec" yaml:"spec"`
}

type argoTemplate struct {
	Name         string   `json:"name" yaml:"name"`
	Container    *struct {
		Image   string   `json:"image" yaml:"image"`
		Command []string `json:"command" yaml:"command"`
	} `json:"container" yaml:"container"`
	Dependencies []string `json:"dependencies" yaml:"dependencies"`
}

func importArgo(data []byte) (*ImportResult, error) {
	var aw argoWorkflow
	if err := tryUnmarshal(data, &aw); err != nil {
		return nil, fmt.Errorf("parsing Argo workflow: %w", err)
	}
	if aw.Metadata.Name == "" {
		return nil, fmt.Errorf("Argo workflow name is required")
	}

	wf := foundryWorkflow{
		Name:    aw.Metadata.Name,
		Version: "1.0",
	}
	var warnings []string

	for _, tmpl := range aw.Spec.Templates {
		step := foundryStep{
			ID:           sanitizeID(tmpl.Name),
			Type:         "cpu",
			Dependencies: tmpl.Dependencies,
		}
		if tmpl.Container != nil {
			step.Config = map[string]interface{}{
				"image": tmpl.Container.Image,
			}
			if len(tmpl.Container.Command) > 0 {
				step.Config["command"] = strings.Join(tmpl.Container.Command, " ")
			}
			warnings = append(warnings, fmt.Sprintf("template %q: container image %q requires custom handler", tmpl.Name, tmpl.Container.Image))
		}
		wf.Steps = append(wf.Steps, step)
	}

	return marshalResult(wf, FormatArgo, warnings)
}

// --- GitHub Actions ---

type githubWorkflow struct {
	Name string                    `json:"name" yaml:"name"`
	Jobs map[string]githubJob      `json:"jobs" yaml:"jobs"`
}

type githubJob struct {
	Name   string       `json:"name" yaml:"name"`
	Needs  interface{}  `json:"needs" yaml:"needs"` // string or []string
	Steps  []githubStep `json:"steps" yaml:"steps"`
}

type githubStep struct {
	Name string `json:"name" yaml:"name"`
	Uses string `json:"uses" yaml:"uses"`
	Run  string `json:"run" yaml:"run"`
}

func importGitHubActions(data []byte) (*ImportResult, error) {
	var gw githubWorkflow
	if err := tryUnmarshal(data, &gw); err != nil {
		return nil, fmt.Errorf("parsing GitHub Actions workflow: %w", err)
	}
	if gw.Name == "" {
		return nil, fmt.Errorf("GitHub Actions workflow name is required")
	}

	wf := foundryWorkflow{
		Name:    gw.Name,
		Version: "1.0",
	}
	var warnings []string

	for jobID, job := range gw.Jobs {
		deps := parseNeeds(job.Needs)
		step := foundryStep{
			ID:           sanitizeID(jobID),
			Type:         "cpu",
			Dependencies: deps,
		}
		if len(job.Steps) > 0 {
			stepNames := make([]string, 0, len(job.Steps))
			for _, s := range job.Steps {
				if s.Name != "" {
					stepNames = append(stepNames, s.Name)
				}
			}
			step.Config = map[string]interface{}{
				"sub_steps": stepNames,
			}
		}
		warnings = append(warnings, fmt.Sprintf("job %q: GitHub Actions jobs mapped to single Foundry steps", jobID))
		wf.Steps = append(wf.Steps, step)
	}

	return marshalResult(wf, FormatGitHubActions, warnings)
}

func parseNeeds(needs interface{}) []string {
	if needs == nil {
		return nil
	}
	switch v := needs.(type) {
	case string:
		return []string{v}
	case []interface{}:
		result := make([]string, 0, len(v))
		for _, item := range v {
			if s, ok := item.(string); ok {
				result = append(result, s)
			}
		}
		return result
	}
	return nil
}

// --- Helpers ---

func sanitizeID(id string) string {
	id = strings.ToLower(id)
	id = strings.ReplaceAll(id, " ", "_")
	id = strings.ReplaceAll(id, "-", "_")
	return id
}

func tryUnmarshal(data []byte, target interface{}) error {
	// Try YAML first (superset of JSON)
	if err := yaml.Unmarshal(data, target); err == nil {
		return nil
	}
	// Try JSON
	if err := json.Unmarshal(data, target); err != nil {
		return fmt.Errorf("failed to parse as YAML or JSON: %w", err)
	}
	return nil
}

func marshalResult(wf foundryWorkflow, source SourceFormat, warnings []string) (*ImportResult, error) {
	out, err := yaml.Marshal(&wf)
	if err != nil {
		return nil, fmt.Errorf("marshaling Foundry workflow: %w", err)
	}
	return &ImportResult{
		FoundryYAML: string(out),
		Warnings:    warnings,
		StepCount:   len(wf.Steps),
		Source:      string(source),
	}, nil
}

// SupportedFormats returns all supported import formats.
func SupportedFormats() []SourceFormat {
	return []SourceFormat{FormatTemporal, FormatAirflow, FormatArgo, FormatGitHubActions}
}
