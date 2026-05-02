// Package prompt provides a prompt registry with versioning and A/B testing
// capabilities for systematic prompt management and optimization.
package prompt

import (
	"crypto/rand"
	"fmt"
	"math/big"
	"sync"
	"time"

	"github.com/google/uuid"
)

// Template represents a versioned prompt template.
type Template struct {
	ID        string            `json:"id"`
	Name      string            `json:"name"`
	Version   int               `json:"version"`
	Content   string            `json:"content"`
	Metadata  map[string]string `json:"metadata,omitempty"`
	IsActive  bool              `json:"is_active"`
	CreatedAt time.Time         `json:"created_at"`
	UpdatedAt time.Time         `json:"updated_at"`
}

// Experiment represents an A/B test between prompt variants.
type Experiment struct {
	ID          string    `json:"id"`
	Name        string    `json:"name"`
	Description string    `json:"description,omitempty"`
	Status      string    `json:"status"` // draft, running, completed, cancelled
	Variants    []Variant `json:"variants"`
	StartedAt   time.Time `json:"started_at,omitempty"`
	EndedAt     time.Time `json:"ended_at,omitempty"`
	CreatedAt   time.Time `json:"created_at"`
}

// Variant is a single arm in an A/B experiment.
type Variant struct {
	ID         string  `json:"id"`
	Name       string  `json:"name"`
	TemplateID string  `json:"template_id"`
	Weight     float64 `json:"weight"` // 0.0–1.0
}

// ExperimentResult records the outcome of a single invocation within an experiment.
type ExperimentResult struct {
	ExperimentID string    `json:"experiment_id"`
	VariantID    string    `json:"variant_id"`
	TemplateID   string    `json:"template_id"`
	Success      bool      `json:"success"`
	LatencyMs    float64   `json:"latency_ms"`
	CostUSD      float64   `json:"cost_usd"`
	Score        float64   `json:"score"` // user-defined quality score
	RecordedAt   time.Time `json:"recorded_at"`
}

// VariantStats aggregates results for a variant.
type VariantStats struct {
	VariantID   string  `json:"variant_id"`
	Invocations int     `json:"invocations"`
	Successes   int     `json:"successes"`
	SuccessRate float64 `json:"success_rate"`
	AvgLatency  float64 `json:"avg_latency_ms"`
	AvgCost     float64 `json:"avg_cost_usd"`
	AvgScore    float64 `json:"avg_score"`
}

// Registry manages prompt templates with versioning and A/B testing.
type Registry struct {
	mu          sync.RWMutex
	templates   map[string]*Template            // id → template
	byName      map[string][]*Template          // name → versions (sorted)
	experiments map[string]*Experiment           // id → experiment
	results     map[string][]ExperimentResult    // experiment_id → results
}

// NewRegistry creates a new prompt registry.
func NewRegistry() *Registry {
	return &Registry{
		templates:   make(map[string]*Template),
		byName:      make(map[string][]*Template),
		experiments: make(map[string]*Experiment),
		results:     make(map[string][]ExperimentResult),
	}
}

// RegisterTemplate stores a new prompt template version.
func (r *Registry) RegisterTemplate(name, content string, metadata map[string]string) (*Template, error) {
	if name == "" {
		return nil, fmt.Errorf("template name is required")
	}
	if content == "" {
		return nil, fmt.Errorf("template content is required")
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	version := len(r.byName[name]) + 1
	now := time.Now().UTC()
	t := &Template{
		ID:        uuid.New().String(),
		Name:      name,
		Version:   version,
		Content:   content,
		Metadata:  metadata,
		IsActive:  true,
		CreatedAt: now,
		UpdatedAt: now,
	}

	// Deactivate previous versions
	for _, prev := range r.byName[name] {
		prev.IsActive = false
		prev.UpdatedAt = now
	}

	r.templates[t.ID] = t
	r.byName[name] = append(r.byName[name], t)
	return t, nil
}

// GetTemplate retrieves a template by ID.
func (r *Registry) GetTemplate(id string) (*Template, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	t, ok := r.templates[id]
	if !ok {
		return nil, fmt.Errorf("template %s not found", id)
	}
	return t, nil
}

// GetActiveTemplate returns the active (latest) version for a template name.
func (r *Registry) GetActiveTemplate(name string) (*Template, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	versions := r.byName[name]
	if len(versions) == 0 {
		return nil, fmt.Errorf("template %q not found", name)
	}
	for i := len(versions) - 1; i >= 0; i-- {
		if versions[i].IsActive {
			return versions[i], nil
		}
	}
	return nil, fmt.Errorf("no active version for template %q", name)
}

// ListTemplateVersions returns all versions of a named template.
func (r *Registry) ListTemplateVersions(name string) []*Template {
	r.mu.RLock()
	defer r.mu.RUnlock()
	result := make([]*Template, len(r.byName[name]))
	copy(result, r.byName[name])
	return result
}

// ListTemplates returns all unique template names.
func (r *Registry) ListTemplates() []string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	names := make([]string, 0, len(r.byName))
	for name := range r.byName {
		names = append(names, name)
	}
	return names
}

// CreateExperiment creates a new A/B test experiment.
func (r *Registry) CreateExperiment(name, description string, variants []Variant) (*Experiment, error) {
	if name == "" {
		return nil, fmt.Errorf("experiment name is required")
	}
	if len(variants) < 2 {
		return nil, fmt.Errorf("at least 2 variants required for an experiment")
	}

	totalWeight := 0.0
	for i := range variants {
		if variants[i].ID == "" {
			variants[i].ID = uuid.New().String()
		}
		if variants[i].Weight <= 0 || variants[i].Weight > 1 {
			return nil, fmt.Errorf("variant weight must be between 0 and 1")
		}
		totalWeight += variants[i].Weight
	}
	if totalWeight < 0.99 || totalWeight > 1.01 {
		return nil, fmt.Errorf("variant weights must sum to 1.0 (got %f)", totalWeight)
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	// Validate template IDs exist
	for _, v := range variants {
		if _, ok := r.templates[v.TemplateID]; !ok {
			return nil, fmt.Errorf("template %s not found for variant %s", v.TemplateID, v.Name)
		}
	}

	exp := &Experiment{
		ID:          uuid.New().String(),
		Name:        name,
		Description: description,
		Status:      "draft",
		Variants:    variants,
		CreatedAt:   time.Now().UTC(),
	}
	r.experiments[exp.ID] = exp
	return exp, nil
}

// StartExperiment transitions an experiment to running.
func (r *Registry) StartExperiment(id string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	exp, ok := r.experiments[id]
	if !ok {
		return fmt.Errorf("experiment %s not found", id)
	}
	if exp.Status != "draft" {
		return fmt.Errorf("experiment must be in draft status to start (current: %s)", exp.Status)
	}
	exp.Status = "running"
	exp.StartedAt = time.Now().UTC()
	return nil
}

// CompleteExperiment ends an experiment.
func (r *Registry) CompleteExperiment(id string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	exp, ok := r.experiments[id]
	if !ok {
		return fmt.Errorf("experiment %s not found", id)
	}
	if exp.Status != "running" {
		return fmt.Errorf("experiment must be running to complete (current: %s)", exp.Status)
	}
	exp.Status = "completed"
	exp.EndedAt = time.Now().UTC()
	return nil
}

// SelectVariant selects a variant based on weighted random assignment.
func (r *Registry) SelectVariant(experimentID string) (*Variant, *Template, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()

	exp, ok := r.experiments[experimentID]
	if !ok {
		return nil, nil, fmt.Errorf("experiment %s not found", experimentID)
	}
	if exp.Status != "running" {
		return nil, nil, fmt.Errorf("experiment %s is not running (status: %s)", experimentID, exp.Status)
	}

	rn, err := rand.Int(rand.Reader, big.NewInt(10000))
	if err != nil {
		return nil, nil, fmt.Errorf("generating random number: %w", err)
	}
	roll := float64(rn.Int64()) / 10000.0

	cumulative := 0.0
	for i := range exp.Variants {
		cumulative += exp.Variants[i].Weight
		if roll < cumulative {
			t, ok := r.templates[exp.Variants[i].TemplateID]
			if !ok {
				return nil, nil, fmt.Errorf("template %s not found", exp.Variants[i].TemplateID)
			}
			return &exp.Variants[i], t, nil
		}
	}

	// Fallback to last variant
	last := &exp.Variants[len(exp.Variants)-1]
	t := r.templates[last.TemplateID]
	return last, t, nil
}

// RecordResult records an experiment result.
func (r *Registry) RecordResult(result ExperimentResult) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	if _, ok := r.experiments[result.ExperimentID]; !ok {
		return fmt.Errorf("experiment %s not found", result.ExperimentID)
	}
	result.RecordedAt = time.Now().UTC()
	r.results[result.ExperimentID] = append(r.results[result.ExperimentID], result)
	return nil
}

// GetExperimentStats returns aggregated stats for each variant.
func (r *Registry) GetExperimentStats(experimentID string) ([]VariantStats, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()

	exp, ok := r.experiments[experimentID]
	if !ok {
		return nil, fmt.Errorf("experiment %s not found", experimentID)
	}

	statsMap := make(map[string]*VariantStats)
	for _, v := range exp.Variants {
		statsMap[v.ID] = &VariantStats{VariantID: v.ID}
	}

	for _, result := range r.results[experimentID] {
		s, ok := statsMap[result.VariantID]
		if !ok {
			continue
		}
		s.Invocations++
		if result.Success {
			s.Successes++
		}
		s.AvgLatency += result.LatencyMs
		s.AvgCost += result.CostUSD
		s.AvgScore += result.Score
	}

	stats := make([]VariantStats, 0, len(statsMap))
	for _, s := range statsMap {
		if s.Invocations > 0 {
			s.SuccessRate = float64(s.Successes) / float64(s.Invocations)
			s.AvgLatency /= float64(s.Invocations)
			s.AvgCost /= float64(s.Invocations)
			s.AvgScore /= float64(s.Invocations)
		}
		stats = append(stats, *s)
	}
	return stats, nil
}

// GetExperiment returns an experiment by ID.
func (r *Registry) GetExperiment(id string) (*Experiment, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	exp, ok := r.experiments[id]
	if !ok {
		return nil, fmt.Errorf("experiment %s not found", id)
	}
	return exp, nil
}

// ListExperiments returns all experiments.
func (r *Registry) ListExperiments() []*Experiment {
	r.mu.RLock()
	defer r.mu.RUnlock()
	result := make([]*Experiment, 0, len(r.experiments))
	for _, exp := range r.experiments {
		result = append(result, exp)
	}
	return result
}
