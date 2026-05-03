package cli

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"github.com/foundry-ai/foundry/internal/parser"
	foundrytesting "github.com/foundry-ai/foundry/internal/testing"
	"gopkg.in/yaml.v3"
)

func init() {
	Register(&Command{
		Name:        "init",
		Description: "Initialize a new Foundry project",
		Usage:       "[directory]",
		Run:         runInit,
	})
	Register(&Command{
		Name:        "validate",
		Description: "Validate workflow YAML files",
		Usage:       "<file.yaml> [file2.yaml ...]",
		Run:         runValidate,
	})
	Register(&Command{
		Name:        "run",
		Description: "Execute a workflow locally",
		Usage:       "<file.yaml> [--input <json>]",
		Run:         runWorkflow,
	})
	Register(&Command{
		Name:        "cost",
		Description: "Estimate workflow execution cost",
		Usage:       "<file.yaml>",
		Run:         runCost,
	})
	Register(&Command{
		Name:        "logs",
		Description: "View execution logs",
		Usage:       "[--execution-id <id>] [--follow]",
		Run:         runLogs,
	})
	Register(&Command{
		Name:        "deploy",
		Description: "Deploy a workflow to a Foundry server",
		Usage:       "<file.yaml> [--server <url>]",
		Run:         runDeploy,
	})
	Register(&Command{
		Name:        "serve",
		Description: "Start the Foundry server",
		Usage:       "[--port <port>]",
		Run:         nil, // handled by main.go
	})
}

func runInit(args []string) error {
	dir := "."
	if len(args) > 0 && !isFlag(args[0]) {
		dir = args[0]
	}

	absDir, err := filepath.Abs(dir)
	if err != nil {
		return fmt.Errorf("resolving directory: %w", err)
	}

	if err := os.MkdirAll(absDir, 0o755); err != nil {
		return fmt.Errorf("creating directory: %w", err)
	}

	// Create foundry.yaml project file
	projectFile := filepath.Join(absDir, "foundry.yaml")
	if _, err := os.Stat(projectFile); err == nil {
		return fmt.Errorf("foundry.yaml already exists in %s", absDir)
	}

	project := map[string]interface{}{
		"project":     filepath.Base(absDir),
		"version":     "1.0",
		"description": "A Foundry AI workflow project",
		"workflows":   []string{"workflows/*.yaml"},
	}

	data, err := yaml.Marshal(project)
	if err != nil {
		return fmt.Errorf("marshaling project config: %w", err)
	}
	if err := os.WriteFile(projectFile, data, 0o644); err != nil {
		return fmt.Errorf("writing foundry.yaml: %w", err)
	}

	// Create workflows directory with example
	wfDir := filepath.Join(absDir, "workflows")
	if err := os.MkdirAll(wfDir, 0o755); err != nil {
		return fmt.Errorf("creating workflows directory: %w", err)
	}

	exampleWf := `# Example Foundry workflow
name: hello-world
version: "1.0"
description: A simple greeting workflow

cost_budget: 1.00

steps:
  - id: greet
    name: Generate Greeting
    type: inference
    handler: openai.chat
    config:
      model: gpt-4o-mini
      system_prompt: "You are a friendly assistant."
      temperature: 0.7
      max_tokens: 256
    cost_model:
      estimated_cost_usd: 0.01
      max_cost_usd: 0.10
    timeout: 30s
    retry_policy:
      max_attempts: 2
      initial_interval: 1s
      max_interval: 5s
      backoff_factor: 2.0
`
	examplePath := filepath.Join(wfDir, "hello-world.yaml")
	if err := os.WriteFile(examplePath, []byte(exampleWf), 0o644); err != nil {
		return fmt.Errorf("writing example workflow: %w", err)
	}

	// Create tests directory
	testDir := filepath.Join(absDir, "tests")
	if err := os.MkdirAll(testDir, 0o755); err != nil {
		return fmt.Errorf("creating tests directory: %w", err)
	}

	fmt.Printf("✓ Initialized Foundry project in %s\n", absDir)
	fmt.Println("  Created:")
	fmt.Println("    foundry.yaml          — project configuration")
	fmt.Println("    workflows/hello-world.yaml — example workflow")
	fmt.Println("    tests/                — workflow test directory")
	fmt.Println()
	fmt.Println("  Next steps:")
	fmt.Println("    foundry validate workflows/hello-world.yaml")
	fmt.Println("    foundry test workflows/")
	return nil
}

func runValidate(args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("usage: foundry validate <file.yaml> [file2.yaml ...]")
	}

	hasErrors := false
	for _, path := range args {
		if isFlag(path) {
			continue
		}
		files, err := resolveFiles(path)
		if err != nil {
			fmt.Fprintf(os.Stderr, "✗ %s: %v\n", path, err)
			hasErrors = true
			continue
		}

		for _, f := range files {
			result := foundrytesting.LintFile(f)
			if result.Valid {
				fmt.Printf("✓ %s\n", f)
			} else {
				fmt.Printf("✗ %s\n", f)
				hasErrors = true
			}
			for _, e := range result.Errors {
				fmt.Printf("  ERROR: %s\n", e)
			}
			for _, w := range result.Warnings {
				fmt.Printf("  WARN:  %s\n", w)
			}
			for _, info := range result.Info {
				fmt.Printf("  INFO:  %s\n", info)
			}
		}
	}

	if hasErrors {
		return fmt.Errorf("validation failed")
	}
	return nil
}

func runWorkflow(args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("usage: foundry run <file.yaml> [--input <json>]")
	}

	file := args[0]
	inputJSON, _ := ParseFlag(args[1:], "--input")

	wf, err := parser.ParseFile(file)
	if err != nil {
		return fmt.Errorf("parsing workflow: %w", err)
	}

	// Use the test runner for local execution with mock handlers
	runner := foundrytesting.NewRunner(nil)

	if inputJSON != "" {
		// Validate input is valid JSON
		var v interface{}
		if err := json.Unmarshal([]byte(inputJSON), &v); err != nil {
			return fmt.Errorf("invalid input JSON: %w", err)
		}
	}

	result, err := runner.Run(wf)
	if err != nil {
		return fmt.Errorf("execution failed: %w", err)
	}

	fmt.Print(foundrytesting.FormatResult(result))

	if !result.Passed {
		return fmt.Errorf("workflow execution failed")
	}
	return nil
}

func runCost(args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("usage: foundry cost <file.yaml>")
	}

	file := args[0]
	wf, err := parser.ParseFile(file)
	if err != nil {
		return fmt.Errorf("parsing workflow: %w", err)
	}

	fmt.Printf("Cost Estimate: %s (v%s)\n", wf.Name, wf.Version)
	fmt.Println(repeat("─", 50))

	var totalEstimated, totalMax float64
	for _, step := range wf.Steps {
		if step.CostModel != nil {
			fmt.Printf("  %-20s est: $%.4f  max: $%.4f\n",
				step.ID, step.CostModel.EstimatedCostUSD, step.CostModel.MaxCostUSD)
			totalEstimated += step.CostModel.EstimatedCostUSD
			totalMax += step.CostModel.MaxCostUSD
		} else {
			fmt.Printf("  %-20s (no cost model)\n", step.ID)
		}
	}

	fmt.Println(repeat("─", 50))
	fmt.Printf("  %-20s est: $%.4f  max: $%.4f\n", "TOTAL", totalEstimated, totalMax)
	if wf.CostBudget > 0 {
		fmt.Printf("  %-20s $%.4f\n", "Budget", wf.CostBudget)
		if totalEstimated > wf.CostBudget {
			fmt.Println("  ⚠ Estimated cost exceeds budget!")
		}
	}
	return nil
}

func runLogs(args []string) error {
	server := "http://localhost:8080"
	execID, _ := ParseFlag(args, "--execution-id")
	s, rest := ParseFlag(args, "--server")
	if s != "" {
		server = s
	}
	_ = rest

	if execID == "" {
		return fmt.Errorf("usage: foundry logs --execution-id <id> [--server <url>]")
	}

	fmt.Printf("Fetching logs from %s for execution %s...\n", server, execID)
	fmt.Println("(Connect to a running Foundry server to view execution logs)")
	return nil
}

func runDeploy(args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("usage: foundry deploy <file.yaml> [--server <url>]")
	}

	file := args[0]
	server := "http://localhost:8080"
	s, _ := ParseFlag(args[1:], "--server")
	if s != "" {
		server = s
	}

	// Validate first
	wf, err := parser.ParseFile(file)
	if err != nil {
		return fmt.Errorf("validation failed: %w", err)
	}

	fmt.Printf("Deploying %s (v%s) to %s...\n", wf.Name, wf.Version, server)
	fmt.Println("(Connect to a running Foundry server to deploy workflows)")
	return nil
}

func isFlag(s string) bool {
	return len(s) > 0 && s[0] == '-'
}

func resolveFiles(path string) ([]string, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}

	if !info.IsDir() {
		return []string{path}, nil
	}

	entries, err := os.ReadDir(path)
	if err != nil {
		return nil, err
	}

	var files []string
	for _, e := range entries {
		if !e.IsDir() && (filepath.Ext(e.Name()) == ".yaml" || filepath.Ext(e.Name()) == ".yml") {
			files = append(files, filepath.Join(path, e.Name()))
		}
	}
	if len(files) == 0 {
		return nil, fmt.Errorf("no YAML files found in %s", path)
	}
	return files, nil
}

func repeat(s string, n int) string {
	result := ""
	for i := 0; i < n; i++ {
		result += s
	}
	return result
}
