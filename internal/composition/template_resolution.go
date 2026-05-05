package composition

import (
	"fmt"
	"log/slog"
	"sync"

	"github.com/foundry-ai/foundry/internal/model"
)

// ExtendsResolver resolves extends directives to compose a base workflow
// template with overrides from a derived template. Resolution is recursive:
// if a base template also extends another template, the full chain is resolved.
// Steps with matching IDs are overridden; new steps are appended. Params and
// defaults are merged with derived values taking precedence.
type ExtendsResolver struct {
	mu        sync.RWMutex
	templates map[string]*WorkflowTemplate // name → template
	logger    *slog.Logger
}

// NewExtendsResolver creates a new extends resolver.
func NewExtendsResolver(logger *slog.Logger) *ExtendsResolver {
	return &ExtendsResolver{
		templates: make(map[string]*WorkflowTemplate),
		logger:    logger,
	}
}

// RegisterTemplate registers a template that can be used as a base.
func (er *ExtendsResolver) RegisterTemplate(tmpl *WorkflowTemplate) error {
	if tmpl.Name == "" {
		return fmt.Errorf("template name is required")
	}

	er.mu.Lock()
	defer er.mu.Unlock()

	er.templates[tmpl.Name] = tmpl
	return nil
}

// GetTemplate retrieves a registered template by name.
func (er *ExtendsResolver) GetTemplate(name string) (*WorkflowTemplate, error) {
	er.mu.RLock()
	defer er.mu.RUnlock()

	tmpl, ok := er.templates[name]
	if !ok {
		return nil, fmt.Errorf("base template %q not found", name)
	}
	return tmpl, nil
}

// Resolve merges a derived template with its base template.
// Steps from the base are included; override steps with matching IDs replace
// base steps, and new steps are appended. Params are merged with the derived
// template's params taking precedence.
func (er *ExtendsResolver) Resolve(derived *WorkflowTemplate) (*WorkflowTemplate, error) {
	if derived.Extends == "" {
		return derived, nil
	}

	er.mu.RLock()
	base, ok := er.templates[derived.Extends]
	er.mu.RUnlock()

	if !ok {
		return nil, fmt.Errorf("base template %q not found", derived.Extends)
	}

	// Recursively resolve if the base also extends another template
	resolvedBase, err := er.Resolve(base)
	if err != nil {
		return nil, fmt.Errorf("resolving base template %q: %w", base.Name, err)
	}

	merged := &WorkflowTemplate{
		ID:          derived.ID,
		Name:        derived.Name,
		Version:     derived.Version,
		Description: derived.Description,
		CreatedAt:   derived.CreatedAt,
		UpdatedAt:   derived.UpdatedAt,
	}

	if merged.Description == "" {
		merged.Description = resolvedBase.Description
	}

	// Merge params: base first, derived overrides
	merged.Params = mergeParams(resolvedBase.Params, derived.Params)

	// Merge defaults: base first, derived overrides
	merged.Defaults = make(map[string]interface{})
	for k, v := range resolvedBase.Defaults {
		merged.Defaults[k] = v
	}
	for k, v := range derived.Defaults {
		merged.Defaults[k] = v
	}

	// Merge steps: base steps, then override or append derived steps
	merged.Steps = mergeSteps(resolvedBase.Steps, derived.Steps)

	er.logger.Info("resolved extends",
		slog.String("derived", derived.Name),
		slog.String("base", derived.Extends),
		slog.Int("steps", len(merged.Steps)))

	return merged, nil
}

// mergeParams merges base and derived parameter lists; derived params with the
// same name override base params.
func mergeParams(base, derived []TemplateParam) []TemplateParam {
	seen := make(map[string]int)
	var result []TemplateParam

	for _, p := range base {
		seen[p.Name] = len(result)
		result = append(result, p)
	}
	for _, p := range derived {
		if idx, ok := seen[p.Name]; ok {
			result[idx] = p
		} else {
			result = append(result, p)
		}
	}
	return result
}

// mergeSteps merges base and derived steps; derived steps with matching IDs
// replace base steps, new steps are appended.
func mergeSteps(base, derived []model.Step) []model.Step {
	seen := make(map[string]int)
	result := make([]model.Step, len(base))
	copy(result, base)

	for i, s := range result {
		seen[s.ID] = i
	}
	for _, s := range derived {
		if idx, ok := seen[s.ID]; ok {
			result[idx] = s
		} else {
			result = append(result, s)
		}
	}
	return result
}
