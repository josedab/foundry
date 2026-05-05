package composition

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/foundry-ai/foundry/internal/model"
	"github.com/google/uuid"
	"gopkg.in/yaml.v3"
)

// TemplateEngine resolves all composition directives (extends, uses, params)
// in a workflow template and produces a concrete [model.Workflow]. It
// coordinates the [ExtendsResolver] for template inheritance, the [StepLibrary]
// for reusable step definitions, and the component [Registry] for inline
// composition. Call [TemplateEngine.Instantiate] to produce a [TemplateInstance].
type TemplateEngine struct {
	mu          sync.RWMutex
	templates   map[string]*WorkflowTemplate
	stepLibrary *StepLibrary
	resolver    *ExtendsResolver
	registry    *Registry
	logger      *slog.Logger
}

// NewTemplateEngine creates a new template engine.
func NewTemplateEngine(registry *Registry, logger *slog.Logger) *TemplateEngine {
	stepLib := NewStepLibrary()
	return &TemplateEngine{
		templates:   make(map[string]*WorkflowTemplate),
		stepLibrary: stepLib,
		resolver:    NewExtendsResolver(logger),
		registry:    registry,
		logger:      logger,
	}
}

// StepLibrary returns the engine's step library.
func (te *TemplateEngine) StepLibrary() *StepLibrary {
	return te.stepLibrary
}

// RegisterTemplate registers a workflow template.
func (te *TemplateEngine) RegisterTemplate(tmpl *WorkflowTemplate) error {
	if tmpl.Name == "" {
		return fmt.Errorf("template name is required")
	}
	if len(tmpl.Steps) == 0 && tmpl.Extends == "" {
		return fmt.Errorf("template must have steps or extend a base template")
	}

	te.mu.Lock()
	defer te.mu.Unlock()

	if tmpl.ID == "" {
		tmpl.ID = uuid.New().String()
	}
	now := time.Now().UTC()
	tmpl.CreatedAt = now
	tmpl.UpdatedAt = now

	te.templates[tmpl.Name] = tmpl

	if err := te.resolver.RegisterTemplate(tmpl); err != nil {
		return fmt.Errorf("registering template for extends: %w", err)
	}

	te.logger.Info("template registered",
		slog.String("name", tmpl.Name),
		slog.String("version", tmpl.Version))

	return nil
}

// GetTemplate retrieves a registered template by name.
func (te *TemplateEngine) GetTemplate(name string) (*WorkflowTemplate, error) {
	te.mu.RLock()
	defer te.mu.RUnlock()

	tmpl, ok := te.templates[name]
	if !ok {
		return nil, fmt.Errorf("template %q not found", name)
	}
	return tmpl, nil
}

// Instantiate resolves a template with the given parameters and produces
// a concrete workflow. It resolves extends directives, validates and applies
// parameters, substitutes parameter references in step configs, and resolves
// uses directives through the component registry.
func (te *TemplateEngine) Instantiate(ctx context.Context, templateName string, params map[string]interface{}) (*TemplateInstance, error) {
	te.mu.RLock()
	tmpl, ok := te.templates[templateName]
	te.mu.RUnlock()

	if !ok {
		return nil, fmt.Errorf("template %q not found", templateName)
	}

	// 1. Resolve extends chain
	resolved, err := te.resolver.Resolve(tmpl)
	if err != nil {
		return nil, fmt.Errorf("resolving extends for %q: %w", templateName, err)
	}

	// 2. Resolve parameters (apply defaults, validate)
	resolvedParams, err := resolveParams(resolved.Params, resolved.Defaults, params)
	if err != nil {
		return nil, fmt.Errorf("resolving params for %q: %w", templateName, err)
	}

	// 3. Build workflow with substituted steps
	wf := &model.Workflow{
		ID:          uuid.New().String(),
		Name:        resolved.Name,
		Version:     resolved.Version,
		Description: resolved.Description,
		CreatedAt:   time.Now().UTC(),
		UpdatedAt:   time.Now().UTC(),
	}

	for _, step := range resolved.Steps {
		s := step
		s.Config = substituteParams(s.Config, resolvedParams)
		// Resolve step library references in Uses field
		if strings.HasPrefix(s.Uses, "lib:") {
			libName := strings.TrimPrefix(s.Uses, "lib:")
			entry, err := te.stepLibrary.Get(libName)
			if err != nil {
				return nil, fmt.Errorf("resolving step library ref %q: %w", libName, err)
			}
			s = applyLibraryStep(s, entry.Step)
		}
		wf.Steps = append(wf.Steps, s)
	}

	// 4. Resolve component uses directives via registry
	if te.registry != nil {
		var refs []ComponentRef
		for _, step := range wf.Steps {
			if step.Uses != "" && !strings.HasPrefix(step.Uses, "lib:") {
				refs = append(refs, ComponentRef{
					Name:    parseUsesName(step.Uses),
					Version: parseUsesVersion(step.Uses),
				})
			}
		}
		if len(refs) > 0 {
			wf, _, err = te.registry.Inline(ctx, wf, refs)
			if err != nil {
				return nil, fmt.Errorf("inlining components for %q: %w", templateName, err)
			}
		}
	}

	instance := &TemplateInstance{
		ID:           uuid.New().String(),
		TemplateID:   resolved.ID,
		TemplateName: resolved.Name,
		Version:      resolved.Version,
		Params:       resolvedParams,
		Workflow:     wf,
		CreatedAt:    time.Now().UTC(),
	}

	te.logger.Info("template instantiated",
		slog.String("template", templateName),
		slog.String("instance_id", instance.ID))

	return instance, nil
}

// ParseWorkflowTemplate parses a YAML workflow template definition.
func ParseWorkflowTemplate(data []byte) (*WorkflowTemplate, error) {
	var raw rawWorkflowTemplate
	if err := yaml.Unmarshal(data, &raw); err != nil {
		return nil, fmt.Errorf("parsing template YAML: %w", err)
	}

	if raw.Name == "" {
		return nil, fmt.Errorf("template name is required")
	}
	if len(raw.Steps) == 0 && raw.Extends == "" {
		return nil, fmt.Errorf("template must have steps or extend a base template")
	}

	tmpl := &WorkflowTemplate{
		Name:        raw.Name,
		Version:     raw.Version,
		Description: raw.Description,
		Extends:     raw.Extends,
		Defaults:    raw.Defaults,
	}

	for _, rp := range raw.Params {
		param := TemplateParam{
			Name:        rp.Name,
			Type:        rp.Type,
			Description: rp.Description,
			Default:     rp.Default,
			Required:    rp.Required,
		}
		if rp.Validation != nil {
			param.Validation = &ParamValidation{
				MinValue: rp.Validation.MinValue,
				MaxValue: rp.Validation.MaxValue,
				Pattern:  rp.Validation.Pattern,
				Enum:     rp.Validation.Enum,
			}
		}
		tmpl.Params = append(tmpl.Params, param)
	}

	for _, rs := range raw.Steps {
		step := model.Step{
			ID:      rs.ID,
			Name:    rs.Name,
			Type:    model.StepType(rs.Type),
			Handler: rs.Handler,
			Uses:    rs.Uses,
			Config:  rs.Config,
		}
		if rs.Dependencies != nil {
			step.Dependencies = rs.Dependencies
		}
		tmpl.Steps = append(tmpl.Steps, step)
	}

	return tmpl, nil
}

// rawWorkflowTemplate is the YAML-friendly representation.
type rawWorkflowTemplate struct {
	Name        string                 `yaml:"name"`
	Version     string                 `yaml:"version"`
	Description string                 `yaml:"description,omitempty"`
	Extends     string                 `yaml:"extends,omitempty"`
	Params      []rawTemplateParam     `yaml:"params,omitempty"`
	Steps       []rawTemplateStep      `yaml:"steps,omitempty"`
	Defaults    map[string]interface{} `yaml:"defaults,omitempty"`
}

type rawTemplateParam struct {
	Name        string              `yaml:"name"`
	Type        string              `yaml:"type"`
	Description string              `yaml:"description,omitempty"`
	Default     interface{}         `yaml:"default,omitempty"`
	Required    bool                `yaml:"required,omitempty"`
	Validation  *rawParamValidation `yaml:"validation,omitempty"`
}

type rawParamValidation struct {
	MinValue *float64 `yaml:"min_value,omitempty"`
	MaxValue *float64 `yaml:"max_value,omitempty"`
	Pattern  string   `yaml:"pattern,omitempty"`
	Enum     []string `yaml:"enum,omitempty"`
}

type rawTemplateStep struct {
	ID           string                 `yaml:"id"`
	Name         string                 `yaml:"name"`
	Type         string                 `yaml:"type"`
	Handler      string                 `yaml:"handler,omitempty"`
	Uses         string                 `yaml:"uses,omitempty"`
	Dependencies []string               `yaml:"dependencies,omitempty"`
	Config       map[string]interface{} `yaml:"config,omitempty"`
}

// applyLibraryStep merges a library step into the referencing step,
// preserving the referencing step's ID, Name, and Dependencies.
func applyLibraryStep(ref model.Step, lib model.Step) model.Step {
	result := lib
	result.ID = ref.ID
	result.Name = ref.Name
	if len(ref.Dependencies) > 0 {
		result.Dependencies = ref.Dependencies
	}
	// Merge configs: library defaults, ref overrides
	if result.Config == nil {
		result.Config = make(map[string]interface{})
	}
	for k, v := range ref.Config {
		result.Config[k] = v
	}
	result.Uses = ""
	return result
}

// parseUsesName extracts the component name from a "name@version" reference.
func parseUsesName(uses string) string {
	if idx := strings.Index(uses, "@"); idx >= 0 {
		return uses[:idx]
	}
	return uses
}

// parseUsesVersion extracts the version from a "name@version" reference.
func parseUsesVersion(uses string) string {
	if idx := strings.Index(uses, "@"); idx >= 0 {
		return uses[idx+1:]
	}
	return ""
}
