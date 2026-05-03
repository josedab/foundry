// Package marketplace - Template submission pipeline with validation.
package marketplace

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/google/uuid"
)

// TemplatePackage is the standardized packaging format for marketplace templates.
type TemplatePackage struct {
	Manifest   Manifest          `json:"manifest" yaml:"manifest"`
	Definition string            `json:"definition" yaml:"definition"`
	Readme     string            `json:"readme,omitempty" yaml:"readme,omitempty"`
	Examples   []ExampleInput    `json:"examples,omitempty" yaml:"examples,omitempty"`
	Tests      []TemplateTest    `json:"tests,omitempty" yaml:"tests,omitempty"`
}

// ExampleInput provides sample inputs for a template.
type ExampleInput struct {
	Name        string          `json:"name" yaml:"name"`
	Description string          `json:"description" yaml:"description"`
	Input       json.RawMessage `json:"input" yaml:"input"`
}

// TemplateTest defines a validation test for a template.
type TemplateTest struct {
	Name           string          `json:"name" yaml:"name"`
	Input          json.RawMessage `json:"input" yaml:"input"`
	ExpectedOutput json.RawMessage `json:"expected_output,omitempty" yaml:"expected_output,omitempty"`
	MaxCostUSD     float64         `json:"max_cost_usd,omitempty" yaml:"max_cost_usd,omitempty"`
}

// CommunitySubmission represents a template submitted for review.
type CommunitySubmission struct {
	ID           string          `json:"id"`
	Package      TemplatePackage `json:"package"`
	SubmitterID  string          `json:"submitter_id"`
	Status       string          `json:"status"` // pending, approved, rejected
	ReviewNotes  string          `json:"review_notes,omitempty"`
	SubmittedAt  time.Time       `json:"submitted_at"`
	ReviewedAt   *time.Time      `json:"reviewed_at,omitempty"`
}

// ValidationResult captures the outcome of template validation.
type ValidationResult struct {
	Valid    bool     `json:"valid"`
	Errors   []string `json:"errors,omitempty"`
	Warnings []string `json:"warnings,omitempty"`
}

// SubmissionPipeline manages community template submissions and review.
type SubmissionPipeline struct {
	mu          sync.RWMutex
	submissions map[string]*CommunitySubmission
	registry    *Registry
	logger      *slog.Logger
}

// NewSubmissionPipeline creates a new submission pipeline.
func NewSubmissionPipeline(registry *Registry, logger *slog.Logger) *SubmissionPipeline {
	return &SubmissionPipeline{
		submissions: make(map[string]*CommunitySubmission),
		registry:    registry,
		logger:      logger,
	}
}

// Submit submits a template package for review.
func (sp *SubmissionPipeline) Submit(_ context.Context, pkg TemplatePackage, submitterID string) (*CommunitySubmission, error) {
	result := ValidatePackage(pkg)
	if !result.Valid {
		return nil, fmt.Errorf("validation failed: %v", result.Errors)
	}

	sub := &CommunitySubmission{
		ID:          uuid.New().String(),
		Package:     pkg,
		SubmitterID: submitterID,
		Status:      "pending",
		SubmittedAt: time.Now().UTC(),
	}

	sp.mu.Lock()
	sp.submissions[sub.ID] = sub
	sp.mu.Unlock()

	sp.logger.Info("submission received",
		slog.String("id", sub.ID),
		slog.String("name", pkg.Manifest.Name))
	return sub, nil
}

// ApproveSubmission approves and publishes a submission.
func (sp *SubmissionPipeline) ApproveSubmission(ctx context.Context, submissionID, notes string) error {
	sp.mu.Lock()
	sub, ok := sp.submissions[submissionID]
	if !ok {
		sp.mu.Unlock()
		return fmt.Errorf("submission %s not found", submissionID)
	}
	now := time.Now().UTC()
	sub.Status = "approved"
	sub.ReviewedAt = &now
	sub.ReviewNotes = notes
	sp.mu.Unlock()

	_, err := sp.registry.Publish(ctx, sub.Package.Manifest, sub.Package.Definition)
	return err
}

// RejectSubmission rejects a submission.
func (sp *SubmissionPipeline) RejectSubmission(_ context.Context, submissionID, notes string) error {
	sp.mu.Lock()
	defer sp.mu.Unlock()
	sub, ok := sp.submissions[submissionID]
	if !ok {
		return fmt.Errorf("submission %s not found", submissionID)
	}
	now := time.Now().UTC()
	sub.Status = "rejected"
	sub.ReviewedAt = &now
	sub.ReviewNotes = notes
	return nil
}

// ListPendingSubmissions returns pending submissions.
func (sp *SubmissionPipeline) ListPendingSubmissions() []*CommunitySubmission {
	sp.mu.RLock()
	defer sp.mu.RUnlock()
	var result []*CommunitySubmission
	for _, sub := range sp.submissions {
		if sub.Status == "pending" {
			result = append(result, sub)
		}
	}
	return result
}

// ValidatePackage checks a template package for correctness.
func ValidatePackage(pkg TemplatePackage) ValidationResult {
	result := ValidationResult{Valid: true}
	if pkg.Manifest.Name == "" {
		result.Errors = append(result.Errors, "name is required")
		result.Valid = false
	}
	if pkg.Definition == "" {
		result.Errors = append(result.Errors, "workflow definition is required")
		result.Valid = false
	}
	if pkg.Manifest.Version == "" {
		result.Warnings = append(result.Warnings, "version not specified")
	}
	if pkg.Manifest.Description == "" {
		result.Warnings = append(result.Warnings, "description recommended")
	}
	return result
}

// MoreBuiltinTemplates returns additional pre-built templates.
func MoreBuiltinTemplates() []Template {
	return []Template{
		{ID: "builtin-customer-support", Name: "customer-support-triage", Version: "1.0.0", Category: CategoryAI, Author: "foundry", Tags: []string{"support", "triage"}, Description: "AI-powered customer support ticket triage"},
		{ID: "builtin-code-review", Name: "ai-code-review", Version: "1.0.0", Category: CategoryDevOps, Author: "foundry", Tags: []string{"code-review", "devops"}, Description: "Automated AI code review pipeline"},
		{ID: "builtin-data-extraction", Name: "document-data-extraction", Version: "1.0.0", Category: CategoryDataPipeline, Author: "foundry", Tags: []string{"extraction", "data"}, Description: "Extract structured data from documents using LLM"},
		{ID: "builtin-content-gen", Name: "content-generation-pipeline", Version: "1.0.0", Category: CategoryContentGen, Author: "foundry", Tags: []string{"content", "generation"}, Description: "Multi-step content generation with research, drafting, and editing"},
	}
}
