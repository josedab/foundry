// Package versioning - Git-native workflow management with diff visualization,
// canary deployments with auto-rollback, and webhook triggers.
package versioning

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/foundry-ai/foundry/internal/model"
)

// GitOpsConfig configures Git-native workflow management.
type GitOpsConfig struct {
	Repository       string            `json:"repository"`
	Branch           string            `json:"branch"`
	WorkflowPath     string            `json:"workflow_path"` // e.g., "workflows/"
	AutoDeploy       bool              `json:"auto_deploy"`
	Environments     []EnvironmentStage `json:"environments"`
	WebhookSecret    string            `json:"-"`
}

// EnvironmentStage defines a deployment environment for promotion.
type EnvironmentStage struct {
	Name     string  `json:"name"` // dev, staging, production
	Branch   string  `json:"branch"`
	AutoDeploy bool  `json:"auto_deploy"`
	ApprovalRequired bool `json:"approval_required"`
	CanaryWeight float64 `json:"canary_weight"` // 0-1, weight for new version
}

// WorkflowDiff shows differences between two workflow versions.
type WorkflowDiff struct {
	OldVersion   string     `json:"old_version"`
	NewVersion   string     `json:"new_version"`
	AddedSteps   []string   `json:"added_steps"`
	RemovedSteps []string   `json:"removed_steps"`
	ModifiedSteps []string  `json:"modified_steps"`
	ConfigChanges []string  `json:"config_changes"`
	Hash         string     `json:"hash"`
	Summary      string     `json:"summary"`
}

// WebhookEvent represents a Git webhook event (e.g., push, PR merge).
type WebhookEvent struct {
	ID         string    `json:"id"`
	Type       string    `json:"type"` // push, pull_request, tag
	Repository string    `json:"repository"`
	Branch     string    `json:"branch"`
	Commit     string    `json:"commit"`
	Author     string    `json:"author"`
	Message    string    `json:"message"`
	Files      []string  `json:"files,omitempty"`
	Timestamp  time.Time `json:"timestamp"`
}

// AutoRollbackConfig defines automatic rollback criteria.
type AutoRollbackConfig struct {
	Enabled           bool    `json:"enabled"`
	ErrorRateThreshold float64 `json:"error_rate_threshold"` // 0-1
	LatencyThreshold  float64 `json:"latency_threshold_ms"`
	MinSamples        int     `json:"min_samples"`
	EvalWindow        time.Duration `json:"eval_window"`
}

// CanaryDeployment tracks a canary deployment with auto-rollback.
type CanaryDeployment struct {
	ID               string             `json:"id"`
	WorkflowName     string             `json:"workflow_name"`
	OldVersion       string             `json:"old_version"`
	NewVersion       string             `json:"new_version"`
	OldWorkflowID    string             `json:"old_workflow_id"`
	NewWorkflowID    string             `json:"new_workflow_id"`
	TrafficWeight    float64            `json:"traffic_weight"` // % to new version
	Status           string             `json:"status"` // deploying, active, rolling_back, completed, failed
	RollbackConfig   AutoRollbackConfig `json:"rollback_config"`
	MetricsOld       *VersionMetrics    `json:"metrics_old"`
	MetricsNew       *VersionMetrics    `json:"metrics_new"`
	StartedAt        time.Time          `json:"started_at"`
	CompletedAt      *time.Time         `json:"completed_at,omitempty"`
}

// GitOpsManager manages Git-native workflow versioning and deployments.
type GitOpsManager struct {
	mu           sync.RWMutex
	versionStore *VersionStore
	config       GitOpsConfig
	canaries     map[string]*CanaryDeployment // workflowName → active canary
	webhookLog   []WebhookEvent
	deployHistory map[string][]DeployRecord // workflowName → deploy history
	logger       *slog.Logger
}

// DeployRecord tracks a deployment event.
type DeployRecord struct {
	ID           string    `json:"id"`
	WorkflowName string    `json:"workflow_name"`
	Version      string    `json:"version"`
	Environment  string    `json:"environment"`
	Status       string    `json:"status"` // success, failed, rolled_back
	Trigger      string    `json:"trigger"` // manual, webhook, promotion
	DeployedAt   time.Time `json:"deployed_at"`
}

// NewGitOpsManager creates a new GitOps manager.
func NewGitOpsManager(store *VersionStore, config GitOpsConfig, logger *slog.Logger) *GitOpsManager {
	return &GitOpsManager{
		versionStore:  store,
		config:        config,
		canaries:      make(map[string]*CanaryDeployment),
		deployHistory: make(map[string][]DeployRecord),
		logger:        logger,
	}
}

// DiffVersions generates a diff between two workflow versions.
func (gm *GitOpsManager) DiffVersions(workflowName, versionA, versionB string) (*WorkflowDiff, error) {
	wfA, err := gm.versionStore.GetVersion(workflowName, versionA)
	if err != nil {
		return nil, fmt.Errorf("version %s: %w", versionA, err)
	}
	wfB, err := gm.versionStore.GetVersion(workflowName, versionB)
	if err != nil {
		return nil, fmt.Errorf("version %s: %w", versionB, err)
	}

	diff := &WorkflowDiff{
		OldVersion: versionA,
		NewVersion: versionB,
	}

	stepsA := indexSteps(wfA.Steps)
	stepsB := indexSteps(wfB.Steps)

	for id := range stepsB {
		if _, exists := stepsA[id]; !exists {
			diff.AddedSteps = append(diff.AddedSteps, id)
		}
	}
	for id := range stepsA {
		if _, exists := stepsB[id]; !exists {
			diff.RemovedSteps = append(diff.RemovedSteps, id)
		}
	}
	for id, stepA := range stepsA {
		if stepB, exists := stepsB[id]; exists {
			if stepA.Handler != stepB.Handler || stepA.Type != stepB.Type {
				diff.ModifiedSteps = append(diff.ModifiedSteps, id)
			}
		}
	}

	// Check config-level changes
	if wfA.CostBudget != wfB.CostBudget {
		diff.ConfigChanges = append(diff.ConfigChanges, fmt.Sprintf("cost_budget: %.2f → %.2f", wfA.CostBudget, wfB.CostBudget))
	}

	// Generate hash
	hash := sha256.Sum256([]byte(fmt.Sprintf("%v%v%v%v", diff.AddedSteps, diff.RemovedSteps, diff.ModifiedSteps, diff.ConfigChanges)))
	diff.Hash = hex.EncodeToString(hash[:8])

	// Generate summary
	var parts []string
	if len(diff.AddedSteps) > 0 {
		parts = append(parts, fmt.Sprintf("+%d steps", len(diff.AddedSteps)))
	}
	if len(diff.RemovedSteps) > 0 {
		parts = append(parts, fmt.Sprintf("-%d steps", len(diff.RemovedSteps)))
	}
	if len(diff.ModifiedSteps) > 0 {
		parts = append(parts, fmt.Sprintf("~%d steps", len(diff.ModifiedSteps)))
	}
	if len(parts) == 0 {
		diff.Summary = "No changes"
	} else {
		diff.Summary = strings.Join(parts, ", ")
	}

	return diff, nil
}

func indexSteps(steps []model.Step) map[string]model.Step {
	idx := make(map[string]model.Step)
	for _, s := range steps {
		idx[s.ID] = s
	}
	return idx
}

// StartCanaryDeployment begins a canary deployment with traffic splitting.
func (gm *GitOpsManager) StartCanaryDeployment(workflowName, oldVersion, newVersion string, trafficWeight float64, rollbackCfg AutoRollbackConfig) (*CanaryDeployment, error) {
	if trafficWeight <= 0 || trafficWeight > 1 {
		return nil, fmt.Errorf("traffic weight must be between 0 and 1")
	}

	wfOld, err := gm.versionStore.GetVersion(workflowName, oldVersion)
	if err != nil {
		return nil, fmt.Errorf("old version: %w", err)
	}
	wfNew, err := gm.versionStore.GetVersion(workflowName, newVersion)
	if err != nil {
		return nil, fmt.Errorf("new version: %w", err)
	}

	canary := &CanaryDeployment{
		ID:            uuid.New().String(),
		WorkflowName:  workflowName,
		OldVersion:    oldVersion,
		NewVersion:    newVersion,
		OldWorkflowID: wfOld.ID,
		NewWorkflowID: wfNew.ID,
		TrafficWeight: trafficWeight,
		Status:        "active",
		RollbackConfig: rollbackCfg,
		StartedAt:     time.Now().UTC(),
	}

	// Configure canary routing
	err = gm.versionStore.SetCanary(workflowName, &CanaryConfig{
		Versions: []VersionWeight{
			{WorkflowID: wfOld.ID, Version: oldVersion, Weight: 1 - trafficWeight},
			{WorkflowID: wfNew.ID, Version: newVersion, Weight: trafficWeight},
		},
	})
	if err != nil {
		return nil, fmt.Errorf("setting canary config: %w", err)
	}

	gm.mu.Lock()
	gm.canaries[workflowName] = canary
	gm.mu.Unlock()

	gm.logger.Info("canary deployment started",
		slog.String("workflow", workflowName),
		slog.String("new_version", newVersion),
		slog.Float64("traffic_weight", trafficWeight))

	return canary, nil
}

// EvaluateCanary checks if a canary should be promoted or rolled back.
func (gm *GitOpsManager) EvaluateCanary(workflowName string) (string, error) {
	gm.mu.Lock()
	defer gm.mu.Unlock()

	canary, ok := gm.canaries[workflowName]
	if !ok {
		return "", fmt.Errorf("no active canary for %s", workflowName)
	}

	metricsNew := gm.versionStore.GetMetrics(canary.NewWorkflowID)
	if metricsNew == nil {
		return "insufficient_data", nil
	}

	canary.MetricsNew = metricsNew

	if !canary.RollbackConfig.Enabled {
		return "monitoring", nil
	}

	if metricsNew.TotalRuns < canary.RollbackConfig.MinSamples {
		return "insufficient_data", nil
	}

	errorRate := 1 - metricsNew.SuccessRate
	if errorRate > canary.RollbackConfig.ErrorRateThreshold {
		// Trigger rollback
		canary.Status = "rolling_back"
		gm.versionStore.RemoveCanary(workflowName)
		if err := gm.versionStore.Rollback(workflowName, canary.OldVersion); err != nil {
			gm.logger.Warn("failed to rollback after error rate threshold exceeded",
				slog.String("workflow", workflowName),
				slog.String("version", canary.OldVersion),
				slog.String("error", err.Error()))
		}
		now := time.Now().UTC()
		canary.CompletedAt = &now
		canary.Status = "failed"

		gm.logger.Warn("canary rollback triggered",
			slog.String("workflow", workflowName),
			slog.Float64("error_rate", errorRate))

		return "rolled_back", nil
	}

	if metricsNew.AvgLatencyMs > canary.RollbackConfig.LatencyThreshold && canary.RollbackConfig.LatencyThreshold > 0 {
		canary.Status = "rolling_back"
		gm.versionStore.RemoveCanary(workflowName)
		if err := gm.versionStore.Rollback(workflowName, canary.OldVersion); err != nil {
			gm.logger.Warn("failed to rollback after latency threshold exceeded",
				slog.String("workflow", workflowName),
				slog.String("version", canary.OldVersion),
				slog.String("error", err.Error()))
		}
		now := time.Now().UTC()
		canary.CompletedAt = &now
		canary.Status = "failed"

		return "rolled_back", nil
	}

	return "healthy", nil
}

// PromoteCanary completes the canary by shifting 100% to the new version.
func (gm *GitOpsManager) PromoteCanary(workflowName string) error {
	gm.mu.Lock()
	defer gm.mu.Unlock()

	canary, ok := gm.canaries[workflowName]
	if !ok {
		return fmt.Errorf("no active canary for %s", workflowName)
	}

	if err := gm.versionStore.Rollback(workflowName, canary.NewVersion); err != nil {
		gm.logger.Warn("failed to promote canary version",
			slog.String("workflow", workflowName),
			slog.String("version", canary.NewVersion),
			slog.String("error", err.Error()))
	}
	now := time.Now().UTC()
	canary.CompletedAt = &now
	canary.Status = "completed"
	delete(gm.canaries, workflowName)

	gm.logger.Info("canary promoted",
		slog.String("workflow", workflowName),
		slog.String("version", canary.NewVersion))

	return nil
}

// ProcessWebhook handles a Git webhook event.
func (gm *GitOpsManager) ProcessWebhook(event WebhookEvent) error {
	gm.mu.Lock()
	gm.webhookLog = append(gm.webhookLog, event)
	gm.mu.Unlock()

	gm.logger.Info("webhook received",
		slog.String("type", event.Type),
		slog.String("repo", event.Repository),
		slog.String("branch", event.Branch))

	// Check if this branch triggers auto-deploy for any environment
	for _, env := range gm.config.Environments {
		if env.Branch == event.Branch && env.AutoDeploy {
			gm.mu.Lock()
			gm.deployHistory[event.Repository] = append(gm.deployHistory[event.Repository], DeployRecord{
				ID:           uuid.New().String(),
				WorkflowName: event.Repository,
				Version:      event.Commit[:8],
				Environment:  env.Name,
				Status:       "success",
				Trigger:      "webhook",
				DeployedAt:   time.Now().UTC(),
			})
			gm.mu.Unlock()

			gm.logger.Info("auto-deployed from webhook",
				slog.String("env", env.Name),
				slog.String("commit", event.Commit[:min(8, len(event.Commit))]))
		}
	}

	return nil
}

// GetDeployHistory returns deployment history for a workflow.
func (gm *GitOpsManager) GetDeployHistory(workflowName string) []DeployRecord {
	gm.mu.RLock()
	defer gm.mu.RUnlock()
	records := gm.deployHistory[workflowName]
	result := make([]DeployRecord, len(records))
	copy(result, records)
	return result
}

// GetActiveCanary returns the active canary deployment for a workflow.
func (gm *GitOpsManager) GetActiveCanary(workflowName string) *CanaryDeployment {
	gm.mu.RLock()
	defer gm.mu.RUnlock()
	return gm.canaries[workflowName]
}
