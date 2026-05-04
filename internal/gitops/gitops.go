// Package gitops provides a GitOps deployment engine that watches git
// repositories and automatically deploys workflow changes.
package gitops

import (
	"context"
	"crypto/sha256"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/google/uuid"
)

// DeploymentStrategy defines how workflow updates are rolled out.
type DeploymentStrategy string

const (
	DeploymentStrategyRolling   DeploymentStrategy = "rolling"
	DeploymentStrategyCanary    DeploymentStrategy = "canary"
	DeploymentStrategyBlueGreen DeploymentStrategy = "blue_green"
)

// RepoConfig holds configuration for a watched git repository.
type RepoConfig struct {
	URL      string         `json:"url"`
	Branch   string         `json:"branch"`
	Path     string         `json:"path"`
	Interval time.Duration  `json:"interval"`
}

// RepoState tracks the current state of a watched repository.
type RepoState struct {
	ID              string     `json:"id"`
	Config          RepoConfig `json:"config"`
	LastCommit      string     `json:"last_commit"`
	Status          string     `json:"status"`
	SyncedWorkflows []string   `json:"synced_workflows"`
	LastSyncedAt    time.Time  `json:"last_synced_at"`
	CreatedAt       time.Time  `json:"created_at"`
	UpdatedAt       time.Time  `json:"updated_at"`
}

// SyncResult describes the outcome of a repository sync operation.
type SyncResult struct {
	RepoID           string    `json:"repo_id"`
	Commit           string    `json:"commit"`
	AddedWorkflows   []string  `json:"added_workflows"`
	UpdatedWorkflows []string  `json:"updated_workflows"`
	RemovedWorkflows []string  `json:"removed_workflows"`
	SyncedAt         time.Time `json:"synced_at"`
}

// CanaryConfig holds canary rollout parameters.
type CanaryConfig struct {
	Weight   int           `json:"weight"`
	Duration time.Duration `json:"duration"`
	Metrics  []string      `json:"metrics"`
}

// CanaryDeployment tracks a canary rollout in progress.
type CanaryDeployment struct {
	ID              string             `json:"id"`
	WorkflowID      string             `json:"workflow_id"`
	Strategy        DeploymentStrategy `json:"strategy"`
	Canary          CanaryConfig       `json:"canary"`
	CurrentWeight   int                `json:"current_weight"`
	Status          string             `json:"status"`
	StartedAt       time.Time          `json:"started_at"`
	LastEvaluatedAt time.Time          `json:"last_evaluated_at"`
}

// RollbackPolicy defines conditions for automatic rollback.
type RollbackPolicy struct {
	ErrorRateThreshold   float64       `json:"error_rate_threshold"`
	LatencyThreshold     time.Duration `json:"latency_threshold"`
	EvaluationWindow     time.Duration `json:"evaluation_window"`
	MinEvaluationSamples int           `json:"min_evaluation_samples"`
}

// PRPreview manages preview environments for pull requests.
type PRPreview struct {
	RepoID       string `json:"repo_id"`
	PRNumber     int    `json:"pr_number"`
	SourceBranch string `json:"source_branch"`
}

// PreviewEnvironment represents an ephemeral environment for a PR.
type PreviewEnvironment struct {
	ID          string    `json:"id"`
	Preview     PRPreview `json:"preview"`
	Status      string    `json:"status"`
	Endpoint    string    `json:"endpoint"`
	Workflows   []string  `json:"workflows"`
	CreatedAt   time.Time `json:"created_at"`
	ExpiresAt   time.Time `json:"expires_at"`
}

// Controller is the main GitOps controller that watches git repositories
// and deploys workflows.
type Controller struct {
	mu          sync.RWMutex
	repos       map[string]*RepoState
	canaries    map[string]*CanaryDeployment
	previews    map[string]*PreviewEnvironment
	rollback    RollbackPolicy
	logger      *slog.Logger
}

// NewController creates a new GitOps controller.
func NewController(rollback RollbackPolicy, logger *slog.Logger) *Controller {
	return &Controller{
		repos:    make(map[string]*RepoState),
		canaries: make(map[string]*CanaryDeployment),
		previews: make(map[string]*PreviewEnvironment),
		rollback: rollback,
		logger:   logger,
	}
}

// StartBackgroundSync starts a background goroutine that periodically syncs
// all watched repositories and cleans up expired PR previews.
func (c *Controller) StartBackgroundSync(ctx context.Context) {
	go func() {
		ticker := time.NewTicker(30 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				c.mu.RLock()
				ids := make([]string, 0, len(c.repos))
				for id := range c.repos {
					ids = append(ids, id)
				}
				c.mu.RUnlock()

				for _, id := range ids {
					if _, err := c.SyncRepo(ctx, id); err != nil {
						c.logger.Warn("background sync failed",
							slog.String("repo_id", id),
							slog.String("error", err.Error()))
					}
				}

				c.CleanupExpiredPreviews()
			}
		}
	}()
	c.logger.Info("gitops background sync started")
}

// AddRepo registers a git repository for watching.
func (c *Controller) AddRepo(_ context.Context, config RepoConfig) (*RepoState, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	if config.URL == "" {
		return nil, fmt.Errorf("add repo: url is required")
	}
	if config.Branch == "" {
		config.Branch = "main"
	}
	if config.Interval <= 0 {
		config.Interval = 30 * time.Second
	}

	now := time.Now().UTC()
	state := &RepoState{
		ID:        uuid.New().String(),
		Config:    config,
		Status:    "pending",
		CreatedAt: now,
		UpdatedAt: now,
	}

	c.repos[state.ID] = state
	c.logger.Info("repo added",
		slog.String("repo_id", state.ID),
		slog.String("url", config.URL),
		slog.String("branch", config.Branch),
	)
	return state, nil
}

// RemoveRepo unregisters a watched repository.
func (c *Controller) RemoveRepo(_ context.Context, repoID string) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	if _, ok := c.repos[repoID]; !ok {
		return fmt.Errorf("remove repo: repo %s not found", repoID)
	}

	delete(c.repos, repoID)
	c.logger.Info("repo removed", slog.String("repo_id", repoID))
	return nil
}

// ListRepos returns all watched repositories.
func (c *Controller) ListRepos(_ context.Context) []*RepoState {
	c.mu.RLock()
	defer c.mu.RUnlock()

	repos := make([]*RepoState, 0, len(c.repos))
	for _, r := range c.repos {
		repos = append(repos, r)
	}
	return repos
}

// SyncRepo checks for changes in the repository and syncs workflows.
func (c *Controller) SyncRepo(_ context.Context, repoID string) (*SyncResult, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	state, ok := c.repos[repoID]
	if !ok {
		return nil, fmt.Errorf("sync repo: repo %s not found", repoID)
	}

	now := time.Now().UTC()
	result := &SyncResult{
		RepoID:   repoID,
		SyncedAt: now,
	}

	// Scan the configured path for YAML workflow files
	root := state.Config.Path
	if root == "" || root == "." {
		root = state.Config.URL // Use URL as filesystem path for local repos
	}

	info, err := os.Stat(root)
	if err != nil {
		state.Status = "error"
		state.UpdatedAt = now
		return nil, fmt.Errorf("sync repo: path %s not found: %w", root, err)
	}

	var files []string
	if info.IsDir() {
		entries, readErr := os.ReadDir(root)
		if readErr != nil {
			state.Status = "error"
			state.UpdatedAt = now
			return nil, fmt.Errorf("sync repo: reading directory: %w", readErr)
		}
		for _, e := range entries {
			ext := filepath.Ext(e.Name())
			if !e.IsDir() && (ext == ".yaml" || ext == ".yml") {
				files = append(files, filepath.Join(root, e.Name()))
			}
		}
	} else {
		files = []string{root}
	}

	// Hash all workflow files to detect changes
	h := sha256.New()
	for _, f := range files {
		data, readErr := os.ReadFile(f)
		if readErr != nil {
			continue
		}
		h.Write(data)
		result.AddedWorkflows = append(result.AddedWorkflows, filepath.Base(f))
	}
	commit := fmt.Sprintf("%x", h.Sum(nil))[:8]

	if commit == state.LastCommit {
		result.Commit = commit
		state.Status = "synced"
		state.LastSyncedAt = now
		state.UpdatedAt = now
		return result, nil
	}

	result.Commit = commit
	state.LastCommit = commit
	state.Status = "synced"
	state.SyncedWorkflows = result.AddedWorkflows
	state.LastSyncedAt = now
	state.UpdatedAt = now

	c.logger.Info("repo synced",
		slog.String("repo_id", repoID),
		slog.String("commit", commit),
		slog.Int("workflows", len(files)),
	)
	return result, nil
}

// StartCanary begins a canary deployment for a workflow.
func (c *Controller) StartCanary(_ context.Context, workflowID string, config CanaryConfig) (*CanaryDeployment, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	if workflowID == "" {
		return nil, fmt.Errorf("start canary: workflow_id is required")
	}
	if config.Weight <= 0 || config.Weight > 100 {
		return nil, fmt.Errorf("start canary: weight must be between 1 and 100")
	}

	now := time.Now().UTC()
	deployment := &CanaryDeployment{
		ID:              uuid.New().String(),
		WorkflowID:      workflowID,
		Strategy:        DeploymentStrategyCanary,
		Canary:          config,
		CurrentWeight:   config.Weight,
		Status:          "in_progress",
		StartedAt:       now,
		LastEvaluatedAt: now,
	}

	c.canaries[deployment.ID] = deployment
	c.logger.Info("canary started",
		slog.String("deployment_id", deployment.ID),
		slog.String("workflow_id", workflowID),
		slog.Int("weight", config.Weight),
	)
	return deployment, nil
}

// PromoteCanary promotes a canary deployment to full traffic.
func (c *Controller) PromoteCanary(_ context.Context, deploymentID string) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	deployment, ok := c.canaries[deploymentID]
	if !ok {
		return fmt.Errorf("promote canary: deployment %s not found", deploymentID)
	}
	if deployment.Status != "in_progress" {
		return fmt.Errorf("promote canary: deployment %s is not in progress", deploymentID)
	}

	deployment.CurrentWeight = 100
	deployment.Status = "promoted"
	deployment.LastEvaluatedAt = time.Now().UTC()

	c.logger.Info("canary promoted",
		slog.String("deployment_id", deploymentID),
		slog.String("workflow_id", deployment.WorkflowID),
	)
	return nil
}

// RollbackCanary rolls back a canary deployment.
func (c *Controller) RollbackCanary(_ context.Context, deploymentID string) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	deployment, ok := c.canaries[deploymentID]
	if !ok {
		return fmt.Errorf("rollback canary: deployment %s not found", deploymentID)
	}
	if deployment.Status != "in_progress" {
		return fmt.Errorf("rollback canary: deployment %s is not in progress", deploymentID)
	}

	deployment.CurrentWeight = 0
	deployment.Status = "rolled_back"
	deployment.LastEvaluatedAt = time.Now().UTC()

	c.logger.Info("canary rolled back",
		slog.String("deployment_id", deploymentID),
		slog.String("workflow_id", deployment.WorkflowID),
	)
	return nil
}

// CreatePRPreview creates an ephemeral preview environment for a pull request.
func (c *Controller) CreatePRPreview(_ context.Context, preview PRPreview) (*PreviewEnvironment, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	if preview.RepoID == "" {
		return nil, fmt.Errorf("create pr preview: repo_id is required")
	}
	if _, ok := c.repos[preview.RepoID]; !ok {
		return nil, fmt.Errorf("create pr preview: repo %s not found", preview.RepoID)
	}
	if preview.PRNumber <= 0 {
		return nil, fmt.Errorf("create pr preview: pr_number must be positive")
	}

	now := time.Now().UTC()
	env := &PreviewEnvironment{
		ID:        uuid.New().String(),
		Preview:   preview,
		Status:    "active",
		Endpoint:  fmt.Sprintf("https://preview-%d.foundry.local", preview.PRNumber),
		CreatedAt: now,
		ExpiresAt: now.Add(24 * time.Hour),
	}

	c.previews[env.ID] = env
	c.logger.Info("pr preview created",
		slog.String("preview_id", env.ID),
		slog.String("repo_id", preview.RepoID),
		slog.Int("pr_number", preview.PRNumber),
	)
	return env, nil
}

// DestroyPRPreview tears down a preview environment.
func (c *Controller) DestroyPRPreview(_ context.Context, previewID string) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	env, ok := c.previews[previewID]
	if !ok {
		return fmt.Errorf("destroy pr preview: preview %s not found", previewID)
	}

	env.Status = "destroyed"
	delete(c.previews, previewID)

	c.logger.Info("pr preview destroyed",
		slog.String("preview_id", previewID),
	)
	return nil
}

// EvaluateRollback checks whether any active canary deployments should be
// automatically rolled back based on the configured rollback policy.
func (c *Controller) EvaluateRollback(_ context.Context, deploymentID string, currentErrorRate float64, currentLatency time.Duration) (bool, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	deployment, ok := c.canaries[deploymentID]
	if !ok {
		return false, fmt.Errorf("evaluate rollback: deployment %s not found", deploymentID)
	}
	if deployment.Status != "in_progress" {
		return false, nil
	}

	shouldRollback := currentErrorRate > c.rollback.ErrorRateThreshold ||
		currentLatency > c.rollback.LatencyThreshold

	if shouldRollback {
		deployment.CurrentWeight = 0
		deployment.Status = "rolled_back"
		deployment.LastEvaluatedAt = time.Now().UTC()

		c.logger.Warn("auto-rollback triggered",
			slog.String("deployment_id", deploymentID),
			slog.String("workflow_id", deployment.WorkflowID),
			slog.Float64("error_rate", currentErrorRate),
			slog.Duration("latency", currentLatency),
		)
	} else {
		deployment.LastEvaluatedAt = time.Now().UTC()
	}

	return shouldRollback, nil
}

// CleanupExpiredPreviews removes preview environments that have passed their
// expiration time. Returns the number of previews cleaned up.
func (c *Controller) CleanupExpiredPreviews() int {
	c.mu.Lock()
	defer c.mu.Unlock()

	now := time.Now().UTC()
	cleaned := 0
	for id, env := range c.previews {
		if now.After(env.ExpiresAt) {
			env.Status = "expired"
			delete(c.previews, id)
			cleaned++
			c.logger.Info("expired preview cleaned up",
				slog.String("preview_id", id),
			)
		}
	}
	return cleaned
}
