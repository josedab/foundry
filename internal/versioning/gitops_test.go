package versioning

import (
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/foundry-ai/foundry/internal/model"
)

func gitopsTestLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

func setupGitOpsManager(t *testing.T) (*GitOpsManager, *VersionStore) {
	t.Helper()
	logger := gitopsTestLogger()
	vs := NewVersionStore(logger)

	// Store two versions
	_ = vs.Store(&model.Workflow{
		ID: "wf-v1", Name: "my-wf", Version: "1.0",
		Steps: []model.Step{
			{ID: "s1", Name: "Step 1", Type: model.StepTypeInference, Handler: "openai.chat"},
			{ID: "s2", Name: "Step 2", Type: model.StepTypeIO, Handler: "http.get"},
		},
		CostBudget: 1.0,
	})
	_ = vs.Store(&model.Workflow{
		ID: "wf-v2", Name: "my-wf", Version: "2.0",
		Steps: []model.Step{
			{ID: "s1", Name: "Step 1", Type: model.StepTypeInference, Handler: "anthropic.chat"}, // modified
			{ID: "s3", Name: "Step 3", Type: model.StepTypeCPU, Handler: "custom.process"},       // added
		},
		CostBudget: 2.0,
	})

	config := GitOpsConfig{
		Repository: "org/repo",
		Branch:     "main",
		Environments: []EnvironmentStage{
			{Name: "production", Branch: "main", AutoDeploy: true},
			{Name: "staging", Branch: "staging", AutoDeploy: false},
		},
	}

	gm := NewGitOpsManager(vs, config, logger)
	return gm, vs
}

func TestDiffVersions(t *testing.T) {
	gm, _ := setupGitOpsManager(t)

	diff, err := gm.DiffVersions("my-wf", "1.0", "2.0")
	if err != nil {
		t.Fatal(err)
	}

	if diff.OldVersion != "1.0" || diff.NewVersion != "2.0" {
		t.Errorf("unexpected versions: %s → %s", diff.OldVersion, diff.NewVersion)
	}

	// s3 is added in v2
	if len(diff.AddedSteps) != 1 || diff.AddedSteps[0] != "s3" {
		t.Errorf("expected s3 added, got %v", diff.AddedSteps)
	}

	// s2 is removed in v2
	if len(diff.RemovedSteps) != 1 || diff.RemovedSteps[0] != "s2" {
		t.Errorf("expected s2 removed, got %v", diff.RemovedSteps)
	}

	// s1 handler changed
	if len(diff.ModifiedSteps) != 1 || diff.ModifiedSteps[0] != "s1" {
		t.Errorf("expected s1 modified, got %v", diff.ModifiedSteps)
	}

	// Cost budget changed
	if len(diff.ConfigChanges) != 1 {
		t.Errorf("expected 1 config change, got %d", len(diff.ConfigChanges))
	}

	if diff.Hash == "" {
		t.Error("expected non-empty hash")
	}
	if diff.Summary == "" || diff.Summary == "No changes" {
		t.Errorf("expected change summary, got %q", diff.Summary)
	}
}

func TestDiffVersions_Identical(t *testing.T) {
	gm, _ := setupGitOpsManager(t)

	diff, err := gm.DiffVersions("my-wf", "1.0", "1.0")
	if err != nil {
		t.Fatal(err)
	}
	if diff.Summary != "No changes" {
		t.Errorf("expected no changes, got %q", diff.Summary)
	}
}

func TestDiffVersions_NotFound(t *testing.T) {
	gm, _ := setupGitOpsManager(t)

	_, err := gm.DiffVersions("my-wf", "1.0", "99.0")
	if err == nil {
		t.Error("expected error for nonexistent version")
	}
}

func TestStartCanaryDeployment(t *testing.T) {
	gm, _ := setupGitOpsManager(t)

	canary, err := gm.StartCanaryDeployment("my-wf", "1.0", "2.0", 0.1, AutoRollbackConfig{})
	if err != nil {
		t.Fatal(err)
	}
	if canary.Status != "active" {
		t.Errorf("expected active, got %s", canary.Status)
	}
	if canary.TrafficWeight != 0.1 {
		t.Errorf("expected weight 0.1, got %f", canary.TrafficWeight)
	}
	if canary.OldWorkflowID != "wf-v1" || canary.NewWorkflowID != "wf-v2" {
		t.Errorf("unexpected workflow IDs: %s, %s", canary.OldWorkflowID, canary.NewWorkflowID)
	}

	// Verify active canary
	active := gm.GetActiveCanary("my-wf")
	if active == nil {
		t.Fatal("expected active canary")
	}
}

func TestStartCanaryDeployment_InvalidWeight(t *testing.T) {
	gm, _ := setupGitOpsManager(t)

	_, err := gm.StartCanaryDeployment("my-wf", "1.0", "2.0", 0, AutoRollbackConfig{})
	if err == nil {
		t.Error("expected error for zero weight")
	}

	_, err = gm.StartCanaryDeployment("my-wf", "1.0", "2.0", 1.5, AutoRollbackConfig{})
	if err == nil {
		t.Error("expected error for weight > 1")
	}
}

func TestStartCanaryDeployment_VersionNotFound(t *testing.T) {
	gm, _ := setupGitOpsManager(t)

	_, err := gm.StartCanaryDeployment("my-wf", "1.0", "99.0", 0.1, AutoRollbackConfig{})
	if err == nil {
		t.Error("expected error for nonexistent version")
	}
}

func TestEvaluateCanary_Healthy(t *testing.T) {
	gm, vs := setupGitOpsManager(t)

	_, _ = gm.StartCanaryDeployment("my-wf", "1.0", "2.0", 0.1, AutoRollbackConfig{
		Enabled:            true,
		ErrorRateThreshold: 0.5,
		MinSamples:         5,
	})

	// Record good metrics
	for i := 0; i < 10; i++ {
		vs.RecordExecution("wf-v2", true, 0.01, time.Millisecond)
	}

	status, err := gm.EvaluateCanary("my-wf")
	if err != nil {
		t.Fatal(err)
	}
	if status != "healthy" {
		t.Errorf("expected healthy, got %s", status)
	}
}

func TestEvaluateCanary_InsufficientData(t *testing.T) {
	gm, _ := setupGitOpsManager(t)

	_, _ = gm.StartCanaryDeployment("my-wf", "1.0", "2.0", 0.1, AutoRollbackConfig{
		Enabled:    true,
		MinSamples: 100,
	})

	status, err := gm.EvaluateCanary("my-wf")
	if err != nil {
		t.Fatal(err)
	}
	if status != "insufficient_data" {
		t.Errorf("expected insufficient_data, got %s", status)
	}
}

func TestEvaluateCanary_RollbackOnErrorRate(t *testing.T) {
	gm, vs := setupGitOpsManager(t)

	_, _ = gm.StartCanaryDeployment("my-wf", "1.0", "2.0", 0.1, AutoRollbackConfig{
		Enabled:            true,
		ErrorRateThreshold: 0.1,
		MinSamples:         5,
	})

	// Record bad metrics
	for i := 0; i < 10; i++ {
		vs.RecordExecution("wf-v2", false, 0.01, time.Millisecond)
	}

	status, err := gm.EvaluateCanary("my-wf")
	if err != nil {
		t.Fatal(err)
	}
	if status != "rolled_back" {
		t.Errorf("expected rolled_back, got %s", status)
	}
}

func TestEvaluateCanary_RollbackOnLatency(t *testing.T) {
	gm, vs := setupGitOpsManager(t)

	_, _ = gm.StartCanaryDeployment("my-wf", "1.0", "2.0", 0.1, AutoRollbackConfig{
		Enabled:          true,
		LatencyThreshold: 10, // 10ms max
		MinSamples:       5,
	})

	// Record high-latency executions
	for i := 0; i < 10; i++ {
		vs.RecordExecution("wf-v2", true, 0.01, 100*time.Millisecond)
	}

	status, err := gm.EvaluateCanary("my-wf")
	if err != nil {
		t.Fatal(err)
	}
	if status != "rolled_back" {
		t.Errorf("expected rolled_back, got %s", status)
	}
}

func TestEvaluateCanary_NoCanary(t *testing.T) {
	gm, _ := setupGitOpsManager(t)
	_, err := gm.EvaluateCanary("nonexistent")
	if err == nil {
		t.Error("expected error for no canary")
	}
}

func TestEvaluateCanary_Monitoring(t *testing.T) {
	gm, vs := setupGitOpsManager(t)

	_, _ = gm.StartCanaryDeployment("my-wf", "1.0", "2.0", 0.1, AutoRollbackConfig{
		Enabled: false, // Rollback disabled
	})

	vs.RecordExecution("wf-v2", true, 0.01, time.Millisecond)

	status, err := gm.EvaluateCanary("my-wf")
	if err != nil {
		t.Fatal(err)
	}
	if status != "monitoring" {
		t.Errorf("expected monitoring, got %s", status)
	}
}

func TestPromoteCanary(t *testing.T) {
	gm, _ := setupGitOpsManager(t)

	_, _ = gm.StartCanaryDeployment("my-wf", "1.0", "2.0", 0.1, AutoRollbackConfig{})

	if err := gm.PromoteCanary("my-wf"); err != nil {
		t.Fatal(err)
	}

	// Canary should be removed
	if gm.GetActiveCanary("my-wf") != nil {
		t.Error("expected no active canary after promotion")
	}
}

func TestPromoteCanary_NoCanary(t *testing.T) {
	gm, _ := setupGitOpsManager(t)
	if err := gm.PromoteCanary("nonexistent"); err == nil {
		t.Error("expected error for no canary")
	}
}

func TestProcessWebhook_AutoDeploy(t *testing.T) {
	gm, _ := setupGitOpsManager(t)

	err := gm.ProcessWebhook(WebhookEvent{
		Type:       "push",
		Repository: "org/repo",
		Branch:     "main",
		Commit:     "abc12345def67890",
		Author:     "dev",
		Message:    "fix: update workflow",
		Timestamp:  time.Now(),
	})
	if err != nil {
		t.Fatal(err)
	}

	// Check deploy history
	history := gm.GetDeployHistory("org/repo")
	if len(history) != 1 {
		t.Fatalf("expected 1 deploy record, got %d", len(history))
	}
	if history[0].Environment != "production" {
		t.Errorf("expected production, got %s", history[0].Environment)
	}
	if history[0].Trigger != "webhook" {
		t.Errorf("expected webhook trigger, got %s", history[0].Trigger)
	}
}

func TestProcessWebhook_NoAutoDeploy(t *testing.T) {
	gm, _ := setupGitOpsManager(t)

	_ = gm.ProcessWebhook(WebhookEvent{
		Type:       "push",
		Repository: "org/repo",
		Branch:     "staging", // AutoDeploy is false for staging
		Commit:     "abc12345",
		Timestamp:  time.Now(),
	})

	history := gm.GetDeployHistory("org/repo")
	if len(history) != 0 {
		t.Errorf("expected 0 deploy records for non-auto-deploy branch, got %d", len(history))
	}
}

func TestGetDeployHistory_Empty(t *testing.T) {
	gm, _ := setupGitOpsManager(t)
	history := gm.GetDeployHistory("nonexistent")
	if len(history) != 0 {
		t.Errorf("expected empty history, got %d", len(history))
	}
}
