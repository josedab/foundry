package gitops

import (
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func newTestController(t *testing.T) *Controller {
	t.Helper()
	logger := slog.Default()
	policy := RollbackPolicy{
		ErrorRateThreshold:   0.05,
		LatencyThreshold:     2 * time.Second,
		EvaluationWindow:     5 * time.Minute,
		MinEvaluationSamples: 100,
	}
	return NewController(policy, logger)
}

func addTestRepo(t *testing.T, c *Controller) *RepoState {
	t.Helper()
	repo, err := c.AddRepo(context.Background(), RepoConfig{
		URL:      "https://github.com/example/workflows.git",
		Branch:   "main",
		Path:     "workflows/",
		Interval: 30 * time.Second,
	})
	if err != nil {
		t.Fatalf("AddRepo() unexpected error: %v", err)
	}
	return repo
}

func TestAddRepo(t *testing.T) {
	tests := []struct {
		name    string
		config  RepoConfig
		wantErr bool
	}{
		{
			name: "valid config",
			config: RepoConfig{
				URL:    "https://github.com/example/repo.git",
				Branch: "main",
				Path:   "workflows/",
			},
			wantErr: false,
		},
		{
			name: "defaults applied",
			config: RepoConfig{
				URL: "https://github.com/example/repo.git",
			},
			wantErr: false,
		},
		{
			name:    "empty url",
			config:  RepoConfig{},
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := newTestController(t)
			repo, err := c.AddRepo(context.Background(), tt.config)
			if (err != nil) != tt.wantErr {
				t.Errorf("AddRepo() error = %v, wantErr %v", err, tt.wantErr)
				return
			}
			if !tt.wantErr {
				if repo.ID == "" {
					t.Error("AddRepo() returned empty ID")
				}
				if repo.Status != "pending" {
					t.Errorf("AddRepo() status = %s, want pending", repo.Status)
				}
			}
		})
	}
}

func TestAddRepoDefaults(t *testing.T) {
	c := newTestController(t)
	repo, err := c.AddRepo(context.Background(), RepoConfig{
		URL: "https://github.com/example/repo.git",
	})
	if err != nil {
		t.Fatalf("AddRepo() unexpected error: %v", err)
	}
	if repo.Config.Branch != "main" {
		t.Errorf("expected default branch main, got %s", repo.Config.Branch)
	}
	if repo.Config.Interval != 30*time.Second {
		t.Errorf("expected default interval 30s, got %v", repo.Config.Interval)
	}
}

func TestRemoveRepo(t *testing.T) {
	c := newTestController(t)
	repo := addTestRepo(t, c)

	if err := c.RemoveRepo(context.Background(), repo.ID); err != nil {
		t.Fatalf("RemoveRepo() unexpected error: %v", err)
	}

	repos := c.ListRepos(context.Background())
	if len(repos) != 0 {
		t.Errorf("ListRepos() after remove = %d repos, want 0", len(repos))
	}
}

func TestRemoveRepoNotFound(t *testing.T) {
	c := newTestController(t)
	err := c.RemoveRepo(context.Background(), "nonexistent")
	if err == nil {
		t.Error("RemoveRepo() expected error for nonexistent repo")
	}
}

func TestListRepos(t *testing.T) {
	c := newTestController(t)

	repos := c.ListRepos(context.Background())
	if len(repos) != 0 {
		t.Errorf("ListRepos() empty controller = %d, want 0", len(repos))
	}

	addTestRepo(t, c)
	addTestRepo(t, c)

	repos = c.ListRepos(context.Background())
	if len(repos) != 2 {
		t.Errorf("ListRepos() = %d, want 2", len(repos))
	}
}

func TestSyncRepo(t *testing.T) {
	c := newTestController(t)

	// Create a temp directory with workflow YAML files
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "workflow1.yaml"), []byte("name: test\nversion: \"1.0\"\nsteps: []"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "workflow2.yml"), []byte("name: test2\nversion: \"1.0\"\nsteps: []"), 0o644); err != nil {
		t.Fatal(err)
	}

	repo, err := c.AddRepo(context.Background(), RepoConfig{
		URL:      dir,
		Branch:   "main",
		Interval: 30 * time.Second,
	})
	if err != nil {
		t.Fatalf("AddRepo() unexpected error: %v", err)
	}

	result, err := c.SyncRepo(context.Background(), repo.ID)
	if err != nil {
		t.Fatalf("SyncRepo() unexpected error: %v", err)
	}
	if result.RepoID != repo.ID {
		t.Errorf("SyncRepo() repo_id = %s, want %s", result.RepoID, repo.ID)
	}
	if result.Commit == "" {
		t.Error("SyncRepo() returned empty commit")
	}
	if len(result.AddedWorkflows) != 2 {
		t.Errorf("SyncRepo() added %d workflows, want 2", len(result.AddedWorkflows))
	}

	// Verify state was updated.
	repos := c.ListRepos(context.Background())
	for _, r := range repos {
		if r.ID == repo.ID {
			if r.Status != "synced" {
				t.Errorf("repo status after sync = %s, want synced", r.Status)
			}
			if r.LastCommit == "" {
				t.Error("repo last_commit not set after sync")
			}
		}
	}
}

func TestSyncRepoNotFound(t *testing.T) {
	c := newTestController(t)
	_, err := c.SyncRepo(context.Background(), "nonexistent")
	if err == nil {
		t.Error("SyncRepo() expected error for nonexistent repo")
	}
}

func TestStartCanary(t *testing.T) {
	tests := []struct {
		name       string
		workflowID string
		config     CanaryConfig
		wantErr    bool
	}{
		{
			name:       "valid canary",
			workflowID: "wf-1",
			config:     CanaryConfig{Weight: 10, Duration: 5 * time.Minute, Metrics: []string{"error_rate"}},
			wantErr:    false,
		},
		{
			name:       "empty workflow id",
			workflowID: "",
			config:     CanaryConfig{Weight: 10},
			wantErr:    true,
		},
		{
			name:       "invalid weight zero",
			workflowID: "wf-1",
			config:     CanaryConfig{Weight: 0},
			wantErr:    true,
		},
		{
			name:       "invalid weight over 100",
			workflowID: "wf-1",
			config:     CanaryConfig{Weight: 101},
			wantErr:    true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := newTestController(t)
			deployment, err := c.StartCanary(context.Background(), tt.workflowID, tt.config)
			if (err != nil) != tt.wantErr {
				t.Errorf("StartCanary() error = %v, wantErr %v", err, tt.wantErr)
				return
			}
			if !tt.wantErr {
				if deployment.ID == "" {
					t.Error("StartCanary() returned empty ID")
				}
				if deployment.Status != "in_progress" {
					t.Errorf("StartCanary() status = %s, want in_progress", deployment.Status)
				}
				if deployment.CurrentWeight != tt.config.Weight {
					t.Errorf("StartCanary() weight = %d, want %d", deployment.CurrentWeight, tt.config.Weight)
				}
			}
		})
	}
}

func TestPromoteCanary(t *testing.T) {
	c := newTestController(t)
	deployment, err := c.StartCanary(context.Background(), "wf-1", CanaryConfig{Weight: 10, Duration: 5 * time.Minute})
	if err != nil {
		t.Fatalf("StartCanary() unexpected error: %v", err)
	}

	if err := c.PromoteCanary(context.Background(), deployment.ID); err != nil {
		t.Fatalf("PromoteCanary() unexpected error: %v", err)
	}

	c.mu.RLock()
	d := c.canaries[deployment.ID]
	c.mu.RUnlock()

	if d.Status != "promoted" {
		t.Errorf("status after promote = %s, want promoted", d.Status)
	}
	if d.CurrentWeight != 100 {
		t.Errorf("weight after promote = %d, want 100", d.CurrentWeight)
	}
}

func TestPromoteCanaryNotFound(t *testing.T) {
	c := newTestController(t)
	err := c.PromoteCanary(context.Background(), "nonexistent")
	if err == nil {
		t.Error("PromoteCanary() expected error for nonexistent deployment")
	}
}

func TestPromoteCanaryNotInProgress(t *testing.T) {
	c := newTestController(t)
	deployment, _ := c.StartCanary(context.Background(), "wf-1", CanaryConfig{Weight: 10, Duration: 5 * time.Minute})
	_ = c.PromoteCanary(context.Background(), deployment.ID)

	err := c.PromoteCanary(context.Background(), deployment.ID)
	if err == nil {
		t.Error("PromoteCanary() expected error for already-promoted deployment")
	}
}

func TestRollbackCanary(t *testing.T) {
	c := newTestController(t)
	deployment, err := c.StartCanary(context.Background(), "wf-1", CanaryConfig{Weight: 10, Duration: 5 * time.Minute})
	if err != nil {
		t.Fatalf("StartCanary() unexpected error: %v", err)
	}

	if err := c.RollbackCanary(context.Background(), deployment.ID); err != nil {
		t.Fatalf("RollbackCanary() unexpected error: %v", err)
	}

	c.mu.RLock()
	d := c.canaries[deployment.ID]
	c.mu.RUnlock()

	if d.Status != "rolled_back" {
		t.Errorf("status after rollback = %s, want rolled_back", d.Status)
	}
	if d.CurrentWeight != 0 {
		t.Errorf("weight after rollback = %d, want 0", d.CurrentWeight)
	}
}

func TestRollbackCanaryNotFound(t *testing.T) {
	c := newTestController(t)
	err := c.RollbackCanary(context.Background(), "nonexistent")
	if err == nil {
		t.Error("RollbackCanary() expected error for nonexistent deployment")
	}
}

func TestRollbackCanaryNotInProgress(t *testing.T) {
	c := newTestController(t)
	deployment, _ := c.StartCanary(context.Background(), "wf-1", CanaryConfig{Weight: 10, Duration: 5 * time.Minute})
	_ = c.RollbackCanary(context.Background(), deployment.ID)

	err := c.RollbackCanary(context.Background(), deployment.ID)
	if err == nil {
		t.Error("RollbackCanary() expected error for already rolled-back deployment")
	}
}

func TestCreatePRPreview(t *testing.T) {
	c := newTestController(t)
	repo := addTestRepo(t, c)

	env, err := c.CreatePRPreview(context.Background(), PRPreview{
		RepoID:       repo.ID,
		PRNumber:     42,
		SourceBranch: "feature/new-workflow",
	})
	if err != nil {
		t.Fatalf("CreatePRPreview() unexpected error: %v", err)
	}
	if env.ID == "" {
		t.Error("CreatePRPreview() returned empty ID")
	}
	if env.Status != "active" {
		t.Errorf("CreatePRPreview() status = %s, want active", env.Status)
	}
	if env.Endpoint == "" {
		t.Error("CreatePRPreview() returned empty endpoint")
	}
}

func TestCreatePRPreviewErrors(t *testing.T) {
	c := newTestController(t)
	repo := addTestRepo(t, c)

	tests := []struct {
		name    string
		preview PRPreview
	}{
		{
			name:    "empty repo_id",
			preview: PRPreview{PRNumber: 1},
		},
		{
			name:    "repo not found",
			preview: PRPreview{RepoID: "nonexistent", PRNumber: 1},
		},
		{
			name:    "invalid pr number",
			preview: PRPreview{RepoID: repo.ID, PRNumber: 0},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := c.CreatePRPreview(context.Background(), tt.preview)
			if err == nil {
				t.Error("CreatePRPreview() expected error")
			}
		})
	}
}

func TestDestroyPRPreview(t *testing.T) {
	c := newTestController(t)
	repo := addTestRepo(t, c)

	env, err := c.CreatePRPreview(context.Background(), PRPreview{
		RepoID:       repo.ID,
		PRNumber:     42,
		SourceBranch: "feature/test",
	})
	if err != nil {
		t.Fatalf("CreatePRPreview() unexpected error: %v", err)
	}

	if err := c.DestroyPRPreview(context.Background(), env.ID); err != nil {
		t.Fatalf("DestroyPRPreview() unexpected error: %v", err)
	}

	// Verify preview is gone.
	c.mu.RLock()
	_, exists := c.previews[env.ID]
	c.mu.RUnlock()
	if exists {
		t.Error("preview still exists after destroy")
	}
}

func TestDestroyPRPreviewNotFound(t *testing.T) {
	c := newTestController(t)
	err := c.DestroyPRPreview(context.Background(), "nonexistent")
	if err == nil {
		t.Error("DestroyPRPreview() expected error for nonexistent preview")
	}
}

func TestEvaluateRollbackTriggered(t *testing.T) {
	c := newTestController(t)
	deployment, err := c.StartCanary(context.Background(), "wf-1", CanaryConfig{Weight: 10, Duration: 5 * time.Minute})
	if err != nil {
		t.Fatalf("StartCanary() unexpected error: %v", err)
	}

	// Error rate exceeds threshold.
	rolled, err := c.EvaluateRollback(context.Background(), deployment.ID, 0.10, 500*time.Millisecond)
	if err != nil {
		t.Fatalf("EvaluateRollback() unexpected error: %v", err)
	}
	if !rolled {
		t.Error("EvaluateRollback() expected rollback due to high error rate")
	}

	c.mu.RLock()
	d := c.canaries[deployment.ID]
	c.mu.RUnlock()
	if d.Status != "rolled_back" {
		t.Errorf("status after auto-rollback = %s, want rolled_back", d.Status)
	}
}

func TestEvaluateRollbackLatencyTriggered(t *testing.T) {
	c := newTestController(t)
	deployment, err := c.StartCanary(context.Background(), "wf-1", CanaryConfig{Weight: 10, Duration: 5 * time.Minute})
	if err != nil {
		t.Fatalf("StartCanary() unexpected error: %v", err)
	}

	// Latency exceeds threshold.
	rolled, err := c.EvaluateRollback(context.Background(), deployment.ID, 0.01, 5*time.Second)
	if err != nil {
		t.Fatalf("EvaluateRollback() unexpected error: %v", err)
	}
	if !rolled {
		t.Error("EvaluateRollback() expected rollback due to high latency")
	}
}

func TestEvaluateRollbackNotTriggered(t *testing.T) {
	c := newTestController(t)
	deployment, err := c.StartCanary(context.Background(), "wf-1", CanaryConfig{Weight: 10, Duration: 5 * time.Minute})
	if err != nil {
		t.Fatalf("StartCanary() unexpected error: %v", err)
	}

	rolled, err := c.EvaluateRollback(context.Background(), deployment.ID, 0.01, 500*time.Millisecond)
	if err != nil {
		t.Fatalf("EvaluateRollback() unexpected error: %v", err)
	}
	if rolled {
		t.Error("EvaluateRollback() did not expect rollback")
	}

	c.mu.RLock()
	d := c.canaries[deployment.ID]
	c.mu.RUnlock()
	if d.Status != "in_progress" {
		t.Errorf("status should remain in_progress, got %s", d.Status)
	}
}

func TestEvaluateRollbackNotFound(t *testing.T) {
	c := newTestController(t)
	_, err := c.EvaluateRollback(context.Background(), "nonexistent", 0.01, 500*time.Millisecond)
	if err == nil {
		t.Error("EvaluateRollback() expected error for nonexistent deployment")
	}
}

func TestEvaluateRollbackNotInProgress(t *testing.T) {
	c := newTestController(t)
	deployment, _ := c.StartCanary(context.Background(), "wf-1", CanaryConfig{Weight: 10, Duration: 5 * time.Minute})
	_ = c.PromoteCanary(context.Background(), deployment.ID)

	rolled, err := c.EvaluateRollback(context.Background(), deployment.ID, 0.10, 5*time.Second)
	if err != nil {
		t.Fatalf("EvaluateRollback() unexpected error: %v", err)
	}
	if rolled {
		t.Error("EvaluateRollback() should not rollback a promoted deployment")
	}
}
