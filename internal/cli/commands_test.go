package cli

import (
	"os"
	"path/filepath"
	"testing"
)

func TestRunInit_NewProject(t *testing.T) {
	dir := t.TempDir()
	projectDir := filepath.Join(dir, "my-project")

	err := runInit([]string{projectDir})
	if err != nil {
		t.Fatalf("runInit failed: %v", err)
	}

	// Check foundry.yaml was created
	if _, err := os.Stat(filepath.Join(projectDir, "foundry.yaml")); err != nil {
		t.Error("expected foundry.yaml to exist")
	}
	// Check workflows directory
	if _, err := os.Stat(filepath.Join(projectDir, "workflows", "hello-world.yaml")); err != nil {
		t.Error("expected example workflow to exist")
	}
	// Check tests directory
	if _, err := os.Stat(filepath.Join(projectDir, "tests")); err != nil {
		t.Error("expected tests directory to exist")
	}
}

func TestRunInit_AlreadyExists(t *testing.T) {
	dir := t.TempDir()

	// First init
	if err := runInit([]string{dir}); err != nil {
		t.Fatalf("first init: %v", err)
	}
	// Second init should fail
	err := runInit([]string{dir})
	if err == nil {
		t.Error("expected error for existing project")
	}
}

func TestRunInit_DefaultDir(t *testing.T) {
	dir := t.TempDir()
	origDir, _ := os.Getwd()
	os.Chdir(dir)
	defer os.Chdir(origDir)

	err := runInit([]string{})
	if err != nil {
		t.Fatalf("runInit default dir: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "foundry.yaml")); err != nil {
		t.Error("expected foundry.yaml in current dir")
	}
}

func TestRunValidate_NoArgs(t *testing.T) {
	err := runValidate([]string{})
	if err == nil {
		t.Error("expected error for no args")
	}
}

func TestRunValidate_ValidFile(t *testing.T) {
	dir := t.TempDir()
	wfFile := filepath.Join(dir, "test.yaml")
	os.WriteFile(wfFile, []byte(`name: test-wf
version: "1.0"
steps:
  - id: step1
    type: inference
    handler: openai.chat
`), 0o644)

	err := runValidate([]string{wfFile})
	if err != nil {
		t.Fatalf("runValidate: %v", err)
	}
}

func TestRunValidate_InvalidFile(t *testing.T) {
	dir := t.TempDir()
	wfFile := filepath.Join(dir, "bad.yaml")
	os.WriteFile(wfFile, []byte(`not a valid workflow`), 0o644)

	err := runValidate([]string{wfFile})
	if err == nil {
		t.Error("expected validation error for invalid workflow")
	}
}

func TestRunValidate_NonexistentFile(t *testing.T) {
	err := runValidate([]string{"/nonexistent/file.yaml"})
	if err == nil {
		t.Error("expected error for nonexistent file")
	}
}

func TestRunValidate_Directory(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "wf1.yaml"), []byte(`name: wf1
version: "1.0"
steps:
  - id: s1
    type: inference
    handler: openai.chat
`), 0o644)

	err := runValidate([]string{dir})
	if err != nil {
		t.Fatalf("runValidate dir: %v", err)
	}
}

func TestRunWorkflow_NoArgs(t *testing.T) {
	err := runWorkflow([]string{})
	if err == nil {
		t.Error("expected error for no args")
	}
}

func TestRunWorkflow_ValidFile(t *testing.T) {
	dir := t.TempDir()
	wfFile := filepath.Join(dir, "run.yaml")
	os.WriteFile(wfFile, []byte(`name: run-test
version: "1.0"
steps:
  - id: step1
    type: cpu
    handler: data.transform
`), 0o644)

	err := runWorkflow([]string{wfFile})
	if err != nil {
		t.Fatalf("runWorkflow: %v", err)
	}
}

func TestRunWorkflow_InvalidInputJSON(t *testing.T) {
	dir := t.TempDir()
	wfFile := filepath.Join(dir, "run.yaml")
	os.WriteFile(wfFile, []byte(`name: run-test
version: "1.0"
steps:
  - id: step1
    type: cpu
    handler: data.transform
`), 0o644)

	err := runWorkflow([]string{wfFile, "--input", "not-json"})
	if err == nil {
		t.Error("expected error for invalid JSON input")
	}
}

func TestRunWorkflow_NonexistentFile(t *testing.T) {
	err := runWorkflow([]string{"/nonexistent/file.yaml"})
	if err == nil {
		t.Error("expected error for nonexistent file")
	}
}

func TestRunCost_NoArgs(t *testing.T) {
	err := runCost([]string{})
	if err == nil {
		t.Error("expected error for no args")
	}
}

func TestRunCost_ValidFile(t *testing.T) {
	dir := t.TempDir()
	wfFile := filepath.Join(dir, "cost.yaml")
	os.WriteFile(wfFile, []byte(`name: cost-test
version: "1.0"
cost_budget: 1.0
steps:
  - id: step1
    type: inference
    handler: openai.chat
    cost_model:
      estimated_cost_usd: 0.01
      max_cost_usd: 0.10
`), 0o644)

	err := runCost([]string{wfFile})
	if err != nil {
		t.Fatalf("runCost: %v", err)
	}
}

func TestRunCost_NonexistentFile(t *testing.T) {
	err := runCost([]string{"/nonexistent/file.yaml"})
	if err == nil {
		t.Error("expected error for nonexistent file")
	}
}

func TestRunLogs_NoExecutionID(t *testing.T) {
	err := runLogs([]string{})
	if err == nil {
		t.Error("expected error when no execution-id provided")
	}
}

func TestRunLogs_WithExecutionID(t *testing.T) {
	err := runLogs([]string{"--execution-id", "exec-123"})
	if err != nil {
		t.Fatalf("runLogs: %v", err)
	}
}

func TestRunDeploy_NoArgs(t *testing.T) {
	err := runDeploy([]string{})
	if err == nil {
		t.Error("expected error for no args")
	}
}

func TestRunDeploy_ValidFile(t *testing.T) {
	dir := t.TempDir()
	wfFile := filepath.Join(dir, "deploy.yaml")
	os.WriteFile(wfFile, []byte(`name: deploy-test
version: "1.0"
steps:
  - id: step1
    type: inference
    handler: openai.chat
`), 0o644)

	err := runDeploy([]string{wfFile})
	if err != nil {
		t.Fatalf("runDeploy: %v", err)
	}
}

func TestRunDeploy_NonexistentFile(t *testing.T) {
	err := runDeploy([]string{"/nonexistent/file.yaml"})
	if err == nil {
		t.Error("expected error for nonexistent file")
	}
}

func TestRunDeploy_WithServer(t *testing.T) {
	dir := t.TempDir()
	wfFile := filepath.Join(dir, "deploy.yaml")
	os.WriteFile(wfFile, []byte(`name: deploy-test
version: "1.0"
steps:
  - id: step1
    type: inference
    handler: openai.chat
`), 0o644)

	err := runDeploy([]string{wfFile, "--server", "http://custom:9090"})
	if err != nil {
		t.Fatalf("runDeploy with server: %v", err)
	}
}

func TestRunBenchmark_NoArgs(t *testing.T) {
	err := runBenchmark([]string{})
	if err == nil {
		t.Error("expected error for no args")
	}
}

func TestRunBenchmark_NoModels(t *testing.T) {
	err := runBenchmark([]string{"dataset.yaml"})
	if err == nil {
		t.Error("expected error when --models not provided")
	}
}

func TestRunBenchmark_NonexistentFile(t *testing.T) {
	err := runBenchmark([]string{"/nonexistent/dataset.yaml", "--models", "gpt-4"})
	if err == nil {
		t.Error("expected error for nonexistent dataset file")
	}
}

func TestRunTemplateResolve_NoArgs(t *testing.T) {
	err := runTemplateResolve([]string{})
	if err == nil {
		t.Error("expected error for no args")
	}
}

func TestRunPromptLint_NoArgs(t *testing.T) {
	err := runPromptLint([]string{})
	if err == nil {
		t.Error("expected error for no args")
	}
}

func TestRunPromptLint_ValidFile(t *testing.T) {
	dir := t.TempDir()
	promptFile := filepath.Join(dir, "prompt.txt")
	os.WriteFile(promptFile, []byte("You are a helpful assistant. Please summarize the following text and provide key insights."), 0o644)

	err := runPromptLint([]string{promptFile})
	if err != nil {
		t.Fatalf("runPromptLint: %v", err)
	}
}

func TestRunPromptLint_NonexistentFile(t *testing.T) {
	err := runPromptLint([]string{"/nonexistent/prompt.txt"})
	if err == nil {
		t.Error("expected error for nonexistent file")
	}
}

func TestRunGitopsAdd_NoArgs(t *testing.T) {
	err := runGitopsAdd([]string{})
	if err == nil {
		t.Error("expected error for no args")
	}
}

func TestRunGitopsAdd_ValidRepo(t *testing.T) {
	err := runGitopsAdd([]string{"https://github.com/test/repo"})
	if err != nil {
		t.Fatalf("runGitopsAdd: %v", err)
	}
}

func TestRunGitopsAdd_WithBranchAndPath(t *testing.T) {
	err := runGitopsAdd([]string{"https://github.com/test/repo", "--branch", "develop", "--path", "workflows/"})
	if err != nil {
		t.Fatalf("runGitopsAdd with flags: %v", err)
	}
}
