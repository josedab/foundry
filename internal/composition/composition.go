// Package composition provides reusable, parameterized workflow fragments
// (components) that can be composed like functions. Components have typed
// inputs/outputs, version constraints, and can be resolved and inlined
// at parse time.
package composition

import (
	"context"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/foundry-ai/foundry/internal/model"
	"github.com/google/uuid"
	"gopkg.in/yaml.v3"
)

// Component is a reusable workflow fragment with typed inputs/outputs.
type Component struct {
	ID          string                 `json:"id" yaml:"id"`
	Name        string                 `json:"name" yaml:"name"`
	Version     string                 `json:"version" yaml:"version"`
	Description string                 `json:"description,omitempty" yaml:"description,omitempty"`
	Author      string                 `json:"author,omitempty" yaml:"author,omitempty"`
	Tags        []string               `json:"tags,omitempty" yaml:"tags,omitempty"`
	Inputs      []ComponentPort        `json:"inputs" yaml:"inputs"`
	Outputs     []ComponentPort        `json:"outputs" yaml:"outputs"`
	Steps       []model.Step           `json:"steps" yaml:"steps"`
	Defaults    map[string]interface{} `json:"defaults,omitempty" yaml:"defaults,omitempty"`
	Constraints *VersionConstraints    `json:"constraints,omitempty" yaml:"constraints,omitempty"`
	CreatedAt   time.Time              `json:"created_at"`
	UpdatedAt   time.Time              `json:"updated_at"`
	Published   bool                   `json:"published"`
	Downloads   int                    `json:"downloads"`
}

// ComponentPort defines a typed input or output for a component.
type ComponentPort struct {
	Name        string `json:"name" yaml:"name"`
	Type        string `json:"type" yaml:"type"` // string, number, boolean, json, array
	Description string `json:"description,omitempty" yaml:"description,omitempty"`
	Required    bool   `json:"required" yaml:"required"`
	Default     interface{} `json:"default,omitempty" yaml:"default,omitempty"`
}

// VersionConstraints specifies compatibility requirements.
type VersionConstraints struct {
	MinFoundryVersion string   `json:"min_foundry_version,omitempty" yaml:"min_foundry_version,omitempty"`
	RequiredProviders []string `json:"required_providers,omitempty" yaml:"required_providers,omitempty"`
}

// ComponentRef is a reference to a component in a workflow's imports section.
type ComponentRef struct {
	Name      string            `json:"name" yaml:"name"`
	Version   string            `json:"version,omitempty" yaml:"version,omitempty"`
	Alias     string            `json:"alias,omitempty" yaml:"alias,omitempty"`
	InputMap  map[string]string `json:"input_map,omitempty" yaml:"input_map,omitempty"`
	OutputMap map[string]string `json:"output_map,omitempty" yaml:"output_map,omitempty"`
}

// ComponentInstance represents a resolved component in a workflow.
type ComponentInstance struct {
	RefName       string     `json:"ref_name"`
	ComponentID   string     `json:"component_id"`
	ComponentName string     `json:"component_name"`
	Version       string     `json:"version"`
	StepPrefix    string     `json:"step_prefix"`
	Steps         []model.Step `json:"steps"`
}

// Store persists components for the marketplace.
type Store interface {
	SaveComponent(ctx context.Context, c *Component) error
	GetComponent(ctx context.Context, name, version string) (*Component, error)
	GetComponentByID(ctx context.Context, id string) (*Component, error)
	ListComponents(ctx context.Context, query string, tags []string, limit, offset int) ([]*Component, error)
	DeleteComponent(ctx context.Context, id string) error
	IncrementDownloads(ctx context.Context, id string) error
}

// Registry manages component registration, resolution, and inlining.
type Registry struct {
	mu     sync.RWMutex
	store  Store
	logger *slog.Logger
}

// NewRegistry creates a new component registry.
func NewRegistry(store Store, logger *slog.Logger) *Registry {
	return &Registry{
		store:  store,
		logger: logger,
	}
}

// Publish registers a new component in the registry.
func (r *Registry) Publish(ctx context.Context, definition []byte) (*Component, error) {
	comp, err := ParseComponent(definition)
	if err != nil {
		return nil, fmt.Errorf("parsing component: %w", err)
	}

	if comp.ID == "" {
		comp.ID = uuid.New().String()
	}
	now := time.Now().UTC()
	comp.CreatedAt = now
	comp.UpdatedAt = now
	comp.Published = true

	if err := r.store.SaveComponent(ctx, comp); err != nil {
		return nil, fmt.Errorf("saving component: %w", err)
	}

	r.logger.Info("component published",
		slog.String("name", comp.Name),
		slog.String("version", comp.Version))

	return comp, nil
}

// Resolve resolves a component reference to a concrete component.
func (r *Registry) Resolve(ctx context.Context, ref ComponentRef) (*Component, error) {
	version := ref.Version
	if version == "" {
		version = "latest"
	}

	comp, err := r.store.GetComponent(ctx, ref.Name, version)
	if err != nil {
		return nil, fmt.Errorf("component %s@%s not found: %w", ref.Name, version, err)
	}

	if err := r.store.IncrementDownloads(ctx, comp.ID); err != nil {
		r.logger.Warn("failed to increment downloads", slog.String("component_id", comp.ID), slog.String("error", err.Error()))
	}
	return comp, nil
}

// Inline resolves all component references and inlines their steps into a workflow.
func (r *Registry) Inline(ctx context.Context, wf *model.Workflow, refs []ComponentRef) (*model.Workflow, []ComponentInstance, error) {
	var instances []ComponentInstance

	for _, ref := range refs {
		comp, err := r.Resolve(ctx, ref)
		if err != nil {
			return nil, nil, fmt.Errorf("resolving component %q: %w", ref.Name, err)
		}

		prefix := ref.Alias
		if prefix == "" {
			prefix = ref.Name
		}

		instance := ComponentInstance{
			RefName:       ref.Name,
			ComponentID:   comp.ID,
			ComponentName: comp.Name,
			Version:       comp.Version,
			StepPrefix:    prefix,
		}

		// Inline steps with prefixed IDs to avoid collisions
		for _, step := range comp.Steps {
			inlined := step
			inlined.ID = prefix + "." + step.ID
			inlined.Name = prefix + ": " + step.Name

			// Prefix dependencies
			prefixedDeps := make([]string, len(step.Dependencies))
			for i, dep := range step.Dependencies {
				prefixedDeps[i] = prefix + "." + dep
			}
			inlined.Dependencies = prefixedDeps

			instance.Steps = append(instance.Steps, inlined)
			wf.Steps = append(wf.Steps, inlined)
		}

		instances = append(instances, instance)
	}

	return wf, instances, nil
}

// Search searches for components by query string and tags.
func (r *Registry) Search(ctx context.Context, query string, tags []string, limit, offset int) ([]*Component, error) {
	if limit <= 0 {
		limit = 20
	}
	return r.store.ListComponents(ctx, query, tags, limit, offset)
}

// ParseComponent parses a YAML component definition.
func ParseComponent(data []byte) (*Component, error) {
	var raw rawComponent
	if err := yaml.Unmarshal(data, &raw); err != nil {
		return nil, fmt.Errorf("parsing component YAML: %w", err)
	}

	if raw.Name == "" {
		return nil, fmt.Errorf("component name is required")
	}
	if len(raw.Steps) == 0 {
		return nil, fmt.Errorf("component must have at least one step")
	}

	comp := &Component{
		Name:        raw.Name,
		Version:     raw.Version,
		Description: raw.Description,
		Author:      raw.Author,
		Tags:        raw.Tags,
		Defaults:    raw.Defaults,
	}

	for _, p := range raw.Inputs {
		comp.Inputs = append(comp.Inputs, ComponentPort{
			Name:        p.Name,
			Type:        p.Type,
			Description: p.Description,
			Required:    p.Required,
			Default:     p.Default,
		})
	}

	for _, p := range raw.Outputs {
		comp.Outputs = append(comp.Outputs, ComponentPort{
			Name:        p.Name,
			Type:        p.Type,
			Description: p.Description,
		})
	}

	for _, rs := range raw.Steps {
		step := model.Step{
			ID:      rs.ID,
			Name:    rs.Name,
			Type:    model.StepType(rs.Type),
			Handler: rs.Handler,
			Config:  rs.Config,
		}
		if rs.Dependencies != nil {
			step.Dependencies = rs.Dependencies
		}
		comp.Steps = append(comp.Steps, step)
	}

	if raw.Constraints != nil {
		comp.Constraints = &VersionConstraints{
			MinFoundryVersion: raw.Constraints.MinFoundryVersion,
			RequiredProviders: raw.Constraints.RequiredProviders,
		}
	}

	return comp, nil
}

// rawComponent is the YAML-friendly representation.
type rawComponent struct {
	Name        string                 `yaml:"name"`
	Version     string                 `yaml:"version"`
	Description string                 `yaml:"description,omitempty"`
	Author      string                 `yaml:"author,omitempty"`
	Tags        []string               `yaml:"tags,omitempty"`
	Inputs      []rawPort              `yaml:"inputs,omitempty"`
	Outputs     []rawPort              `yaml:"outputs,omitempty"`
	Steps       []rawComponentStep     `yaml:"steps"`
	Defaults    map[string]interface{} `yaml:"defaults,omitempty"`
	Constraints *rawConstraints        `yaml:"constraints,omitempty"`
}

type rawPort struct {
	Name        string      `yaml:"name"`
	Type        string      `yaml:"type"`
	Description string      `yaml:"description,omitempty"`
	Required    bool        `yaml:"required,omitempty"`
	Default     interface{} `yaml:"default,omitempty"`
}

type rawComponentStep struct {
	ID           string                 `yaml:"id"`
	Name         string                 `yaml:"name"`
	Type         string                 `yaml:"type"`
	Handler      string                 `yaml:"handler"`
	Dependencies []string               `yaml:"dependencies,omitempty"`
	Config       map[string]interface{} `yaml:"config,omitempty"`
}

type rawConstraints struct {
	MinFoundryVersion string   `yaml:"min_foundry_version,omitempty"`
	RequiredProviders []string `yaml:"required_providers,omitempty"`
}

// InMemoryComponentStore provides an in-memory component store for development.
type InMemoryComponentStore struct {
	mu         sync.RWMutex
	components map[string]*Component // id → component
	byName     map[string]map[string]*Component // name → version → component
}

// NewInMemoryComponentStore creates a new in-memory component store.
func NewInMemoryComponentStore() *InMemoryComponentStore {
	return &InMemoryComponentStore{
		components: make(map[string]*Component),
		byName:     make(map[string]map[string]*Component),
	}
}

func (s *InMemoryComponentStore) SaveComponent(_ context.Context, c *Component) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.components[c.ID] = c
	if s.byName[c.Name] == nil {
		s.byName[c.Name] = make(map[string]*Component)
	}
	s.byName[c.Name][c.Version] = c
	return nil
}

func (s *InMemoryComponentStore) GetComponent(_ context.Context, name, version string) (*Component, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	versions, ok := s.byName[name]
	if !ok {
		return nil, fmt.Errorf("component %q not found", name)
	}
	if version == "latest" {
		// Return any version (in production, would return latest semver)
		for _, c := range versions {
			return c, nil
		}
	}
	c, ok := versions[version]
	if !ok {
		return nil, fmt.Errorf("component %s@%s not found", name, version)
	}
	return c, nil
}

func (s *InMemoryComponentStore) GetComponentByID(_ context.Context, id string) (*Component, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	c, ok := s.components[id]
	if !ok {
		return nil, fmt.Errorf("component %q not found", id)
	}
	return c, nil
}

func (s *InMemoryComponentStore) ListComponents(_ context.Context, query string, tags []string, limit, offset int) ([]*Component, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	var result []*Component
	for _, c := range s.components {
		if !c.Published {
			continue
		}
		// Simple query matching on name/description
		if query != "" {
			if !contains(c.Name, query) && !contains(c.Description, query) {
				continue
			}
		}
		// Tag filtering
		if len(tags) > 0 && !hasAnyTag(c.Tags, tags) {
			continue
		}
		result = append(result, c)
	}

	// Apply pagination
	if offset >= len(result) {
		return nil, nil
	}
	result = result[offset:]
	if limit > 0 && limit < len(result) {
		result = result[:limit]
	}

	return result, nil
}

func (s *InMemoryComponentStore) DeleteComponent(_ context.Context, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	c, ok := s.components[id]
	if !ok {
		return fmt.Errorf("component %q not found", id)
	}
	delete(s.components, id)
	if versions, ok := s.byName[c.Name]; ok {
		delete(versions, c.Version)
		if len(versions) == 0 {
			delete(s.byName, c.Name)
		}
	}
	return nil
}

func (s *InMemoryComponentStore) IncrementDownloads(_ context.Context, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if c, ok := s.components[id]; ok {
		c.Downloads++
	}
	return nil
}

func contains(s, substr string) bool {
	return len(s) >= len(substr) && (s == substr || len(substr) == 0 ||
		(len(s) > 0 && len(substr) > 0 && searchString(s, substr)))
}

func searchString(s, substr string) bool {
	for i := 0; i <= len(s)-len(substr); i++ {
		if s[i:i+len(substr)] == substr {
			return true
		}
	}
	return false
}

func hasAnyTag(tags, search []string) bool {
	tagSet := make(map[string]bool)
	for _, t := range tags {
		tagSet[t] = true
	}
	for _, s := range search {
		if tagSet[s] {
			return true
		}
	}
	return false
}
