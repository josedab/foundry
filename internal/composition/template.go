package composition

import (
"fmt"
"log/slog"
"sync"
"time"

"github.com/foundry-ai/foundry/internal/model"
"github.com/google/uuid"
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
// MinValue and MaxValue apply to numeric parameters, Pattern is a regex for strings,
// and Enum restricts the value to one of the listed options.
type ParamValidation struct {
MinValue *float64 `json:"min_value,omitempty" yaml:"min_value,omitempty"`
MaxValue *float64 `json:"max_value,omitempty" yaml:"max_value,omitempty"`
Pattern  string   `json:"pattern,omitempty" yaml:"pattern,omitempty"`
Enum     []string `json:"enum,omitempty" yaml:"enum,omitempty"`
}

// WorkflowTemplate is a parameterized workflow template that can be
// instantiated with parameters and optionally extends a base template.
//
// Template inheritance is controlled by the Extends field: when set, the
// template inherits steps, params, and defaults from the named base template.
// The [ExtendsResolver] recursively merges the chain, with derived values
// taking precedence over base values.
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
// It is produced by [TemplateEngine.Instantiate] after resolving extends chains,
// applying parameter defaults, and substituting parameter references in step configs.
type TemplateInstance struct {
ID           string                 `json:"id"`
TemplateID   string                 `json:"template_id"`
TemplateName string                 `json:"template_name"`
Version      string                 `json:"version"`
Params       map[string]interface{} `json:"params"`
Workflow     *model.Workflow        `json:"workflow"`
CreatedAt    time.Time              `json:"created_at"`
}

// StepLibraryEntry is a reusable step definition stored in a [StepLibrary].
// Steps reference library entries via the "uses" field with a "lib:" prefix
// (e.g., "lib:llm-chat"), and the entry's Step definition is merged into
// the referencing step at instantiation time.
type StepLibraryEntry struct {
ID          string     `json:"id" yaml:"id"`
Name        string     `json:"name" yaml:"name"`
Description string     `json:"description,omitempty" yaml:"description,omitempty"`
Tags        []string   `json:"tags,omitempty" yaml:"tags,omitempty"`
Step        model.Step `json:"step" yaml:"step"`
CreatedAt   time.Time  `json:"created_at"`
}

// StepLibrary is a thread-safe registry for reusable step definitions.
// It is pre-populated with built-in entries (llm-chat, http-request,
// data-transform, notify-slack, human-approval, eval-quality) and supports
// custom entries via [StepLibrary.Register].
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
if err := sl.Register(&builtins[i]); err != nil {
slog.Warn("failed to register builtin step", slog.String("name", builtins[i].Name), slog.String("error", err.Error()))
}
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
