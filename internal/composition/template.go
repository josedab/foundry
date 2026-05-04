package composition

import (
	"context"
	"fmt"
	"log/slog"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/foundry-ai/foundry/internal/model"
	"github.com/google/uuid"
	"gopkg.in/yaml.v3"
)

// TemplateParam defines a typed parameter for a workflow template.
type TemplateParam struct {
	Name        string           `json:"name" yaml:"name"`
	Type        string           `json:"type" yaml:"type"` // string, number, boolean, json, array
	Description string           `json:"description,omitempty" yaml:"description,omitempty"`
	Default     interface{}      `json:"default,omitempty" yaml:"default,omitempty"`
	Required    bool             `json:"required" yaml:"required"`
	Validation  *ParamValidation `json:"validation,omitempty" yaml:"validation,omitempty"`
}

// ParamValidation holds optional validation rules for a template parameter.
type ParamValidation struct {
	MinValue *float64 `json:"min_value,omitempty" yaml:"min_value,omitempty"`
	MaxValue *float64 `json:"max_value,omitempty" yaml:"max_value,omitempty"`
	Pattern  string   `json:"pattern,omitempty" yaml:"pattern,omitempty"`
	Enum     []string `json:"enum,omitempty" yaml:"enum,omitempty"`
}

// WorkflowTemplate is a parameterized workflow template that can be
// instantiated with parameters and optionally extends a base template.
type WorkflowTemplate struct {
	ID          string                 `json:"id" yaml:"id"`
	Name        string                 `json:"name" yaml:"name"`
	Version     string                 `json:"version" yaml:"version"`
	Description string                 `json:"description,omitempty" yaml:"description,omitempty"`
	Params      []TemplateParam        `json:"params,omitempty" yaml:"params,omitempty"`
	Extends     string                 `json:"extends,omitempty" yaml:"extends,omitempty"`
	Steps       []model.Step           `json:"steps" yaml:"steps"`
	Defaults    map[string]interface{} `json:"defaults,omitempty" yaml:"defaults,omitempty"`
	CreatedAt   time.Time              `json:"created_at"`
	UpdatedAt   time.Time              `json:"updated_at"`
}

// TemplateInstance is a resolved template instance with concrete parameter values.
type TemplateInstance struct {
	ID           string                 `json:"id"`
	TemplateID   string                 `json:"template_id"`
	TemplateName string                 `json:"template_name"`
	Version      string                 `json:"version"`
	Params       map[string]interface{} `json:"params"`
	Workflow     *model.Workflow        `json:"workflow"`
	CreatedAt    time.Time              `json:"created_at"`
}

// StepLibraryEntry is a reusable step definition stored in a step library.
type StepLibraryEntry struct {
	ID          string     `json:"id" yaml:"id"`
	Name        string     `json:"name" yaml:"name"`
	Description string     `json:"description,omitempty" yaml:"description,omitempty"`
	Tags        []string   `json:"tags,omitempty" yaml:"tags,omitempty"`
	Step        model.Step `json:"step" yaml:"step"`
	CreatedAt   time.Time  `json:"created_at"`
}

// StepLibrary is a thread-safe registry for reusable step definitions.
type StepLibrary struct {
	mu      sync.RWMutex
	entries map[string]*StepLibraryEntry // id → entry
	byName  map[string]*StepLibraryEntry // name → entry
}

// NewStepLibrary creates a new step library.
func NewStepLibrary() *StepLibrary {
	sl := &StepLibrary{
		entries: make(map[string]*StepLibraryEntry),
		byName:  make(map[string]*StepLibraryEntry),
	}
	sl.registerBuiltins()
	return sl
}

// registerBuiltins populates the library with common reusable step patterns.
func (sl *StepLibrary) registerBuiltins() {
	builtins := []StepLibraryEntry{
		{Name: "llm-chat", Description: "OpenAI chat completion", Tags: []string{"inference", "llm"},
			Step: model.Step{ID: "llm-chat", Type: model.StepTypeInference, Handler: "openai.chat",
				Config: map[string]interface{}{"model": "gpt-4o-mini", "temperature": 0.7, "max_tokens": 1024}}},
		{Name: "http-request", Description: "Make an HTTP request", Tags: []string{"io", "http"},
			Step: model.Step{ID: "http-request", Type: model.StepTypeIO, Handler: "http.request",
				Config: map[string]interface{}{"method": "GET"}}},
		{Name: "data-transform", Description: "Transform data with a JSONPath expression", Tags: []string{"cpu", "data"},
			Step: model.Step{ID: "data-transform", Type: model.StepTypeCPU, Handler: "data.transform"}},
		{Name: "notify-slack", Description: "Send a Slack notification", Tags: []string{"io", "notification"},
			Step: model.Step{ID: "notify-slack", Type: model.StepTypeIO, Handler: "notify.send",
				Config: map[string]interface{}{"channel": "slack"}}},
		{Name: "human-approval", Description: "Request human approval before proceeding", Tags: []string{"approval"},
			Step: model.Step{ID: "human-approval", Type: model.StepTypeHumanApproval, Handler: "approval.gate"}},
		{Name: "eval-quality", Description: "Evaluate LLM output quality", Tags: []string{"eval", "quality"},
			Step: model.Step{ID: "eval-quality", Type: model.StepTypeEval, Handler: "eval.quality",
				Config: map[string]interface{}{"metrics": []interface{}{"bleu", "rouge"}}}},
	}
	for i := range builtins {
		_ = sl.Register(&builtins[i])
	}
}

// Register adds a step definition to the library.
func (sl *StepLibrary) Register(entry *StepLibraryEntry) error {
	if entry.Name == "" {
		return fmt.Errorf("step library entry name is required")
	}

	sl.mu.Lock()
	defer sl.mu.Unlock()

	if entry.ID == "" {
		entry.ID = uuid.New().String()
	}
	entry.CreatedAt = time.Now().UTC()

	sl.entries[entry.ID] = entry
	sl.byName[entry.Name] = entry
	return nil
}

// Get retrieves a step definition by name.
func (sl *StepLibrary) Get(name string) (*StepLibraryEntry, error) {
	sl.mu.RLock()
	defer sl.mu.RUnlock()

	entry, ok := sl.byName[name]
	if !ok {
		return nil, fmt.Errorf("step library entry %q not found", name)
	}
	return entry, nil
}

// List returns all entries in the library, optionally filtered by tags.
func (sl *StepLibrary) List(tags []string) []*StepLibraryEntry {
	sl.mu.RLock()
	defer sl.mu.RUnlock()

	var result []*StepLibraryEntry
	for _, entry := range sl.entries {
		if len(tags) > 0 && !hasAnyTag(entry.Tags, tags) {
			continue
		}
		result = append(result, entry)
	}
	return result
}

// Delete removes a step definition from the library.
func (sl *StepLibrary) Delete(name string) error {
	sl.mu.Lock()
	defer sl.mu.Unlock()

	entry, ok := sl.byName[name]
	if !ok {
		return fmt.Errorf("step library entry %q not found", name)
	}
	delete(sl.entries, entry.ID)
	delete(sl.byName, name)
	return nil
}

// ExtendsResolver resolves extends directives to compose a base workflow
// template with overrides from a derived template.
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

// TemplateEngine resolves all composition directives (extends, uses, params)
// in a workflow template and produces a concrete workflow.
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
	Name        string             `yaml:"name"`
	Type        string             `yaml:"type"`
	Description string             `yaml:"description,omitempty"`
	Default     interface{}        `yaml:"default,omitempty"`
	Required    bool               `yaml:"required,omitempty"`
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

// resolveParams validates and resolves parameter values by applying defaults
// and checking required params.
func resolveParams(paramDefs []TemplateParam, defaults map[string]interface{}, provided map[string]interface{}) (map[string]interface{}, error) {
	resolved := make(map[string]interface{})

	// Apply defaults first
	for k, v := range defaults {
		resolved[k] = v
	}

	// Apply param-level defaults
	for _, p := range paramDefs {
		if p.Default != nil {
			if _, ok := resolved[p.Name]; !ok {
				resolved[p.Name] = p.Default
			}
		}
	}

	// Apply provided values (override defaults)
	for k, v := range provided {
		resolved[k] = v
	}

	// Validate required params are present
	for _, p := range paramDefs {
		if p.Required {
			if _, ok := resolved[p.Name]; !ok {
				return nil, fmt.Errorf("required parameter %q is missing", p.Name)
			}
		}
	}

	// Validate param values
	for _, p := range paramDefs {
		val, ok := resolved[p.Name]
		if !ok || p.Validation == nil {
			continue
		}
		if err := validateParamValue(p.Name, val, p.Validation); err != nil {
			return nil, err
		}
	}

	return resolved, nil
}

// validateParamValue checks a parameter value against its validation rules.
func validateParamValue(name string, value interface{}, v *ParamValidation) error {
	if len(v.Enum) > 0 {
		strVal := fmt.Sprintf("%v", value)
		found := false
		for _, e := range v.Enum {
			if e == strVal {
				found = true
				break
			}
		}
		if !found {
			return fmt.Errorf("parameter %q value %q not in allowed values %v", name, strVal, v.Enum)
		}
	}

	if v.Pattern != "" {
		strVal := fmt.Sprintf("%v", value)
		matched, err := regexp.MatchString(v.Pattern, strVal)
		if err != nil {
			return fmt.Errorf("invalid validation pattern for %q: %w", name, err)
		}
		if !matched {
			return fmt.Errorf("parameter %q value %q does not match pattern %q", name, strVal, v.Pattern)
		}
	}

	if v.MinValue != nil || v.MaxValue != nil {
		numVal, ok := toFloat64(value)
		if !ok {
			return fmt.Errorf("parameter %q must be numeric for min/max validation", name)
		}
		if v.MinValue != nil && numVal < *v.MinValue {
			return fmt.Errorf("parameter %q value %v is below minimum %v", name, numVal, *v.MinValue)
		}
		if v.MaxValue != nil && numVal > *v.MaxValue {
			return fmt.Errorf("parameter %q value %v exceeds maximum %v", name, numVal, *v.MaxValue)
		}
	}

	return nil
}

// toFloat64 converts a numeric value to float64.
func toFloat64(v interface{}) (float64, bool) {
	switch n := v.(type) {
	case float64:
		return n, true
	case float32:
		return float64(n), true
	case int:
		return float64(n), true
	case int64:
		return float64(n), true
	default:
		return 0, false
	}
}

// paramRefPattern matches ${param_name} references in strings.
var paramRefPattern = regexp.MustCompile(`\$\{([a-zA-Z_][a-zA-Z0-9_]*)\}`)

// substituteParams replaces ${param} references in a config map with resolved values.
func substituteParams(config map[string]interface{}, params map[string]interface{}) map[string]interface{} {
	if config == nil {
		return nil
	}
	result := make(map[string]interface{}, len(config))
	for k, v := range config {
		result[k] = substituteValue(v, params)
	}
	return result
}

// substituteValue recursively substitutes parameter references in a value.
func substituteValue(v interface{}, params map[string]interface{}) interface{} {
	switch val := v.(type) {
	case string:
		return paramRefPattern.ReplaceAllStringFunc(val, func(match string) string {
			name := paramRefPattern.FindStringSubmatch(match)[1]
			if pv, ok := params[name]; ok {
				return fmt.Sprintf("%v", pv)
			}
			return match
		})
	case map[string]interface{}:
		return substituteParams(val, params)
	case []interface{}:
		result := make([]interface{}, len(val))
		for i, item := range val {
			result[i] = substituteValue(item, params)
		}
		return result
	default:
		return v
	}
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
