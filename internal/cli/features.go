package cli

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"strings"

	"github.com/foundry-ai/foundry/internal/composition"
	"github.com/foundry-ai/foundry/internal/eval"
	"github.com/foundry-ai/foundry/internal/gitops"
	"github.com/foundry-ai/foundry/internal/prompt"
	"gopkg.in/yaml.v3"
)

func init() {
	Register(&Command{
		Name:        "benchmark",
		Description: "Run model benchmark against a dataset",
		Usage:       "<dataset.yaml> --models <model1,model2,...>",
		Run:         runBenchmark,
	})
	Register(&Command{
		Name:        "template",
		Description: "Manage workflow templates",
		Usage:       "<subcommand>",
		SubCommands: map[string]*Command{
			"resolve": {
				Name:        "resolve",
				Description: "Resolve a workflow template with parameters",
				Usage:       "<name> [--param key=value ...]",
				Run:         runTemplateResolve,
			},
		},
	})
	Register(&Command{
		Name:        "prompt",
		Description: "Prompt engineering tools",
		Usage:       "<subcommand>",
		SubCommands: map[string]*Command{
			"lint": {
				Name:        "lint",
				Description: "Lint a prompt file",
				Usage:       "<file.txt>",
				Run:         runPromptLint,
			},
		},
	})
	Register(&Command{
		Name:        "gitops",
		Description: "GitOps workflow management",
		Usage:       "<subcommand>",
		SubCommands: map[string]*Command{
			"add": {
				Name:        "add",
				Description: "Add a repository to watch",
				Usage:       "<repo-url> [--branch <branch>] [--path <path>]",
				Run:         runGitopsAdd,
			},
		},
	})
}

func runBenchmark(args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("usage: foundry benchmark <dataset.yaml> --models <model1,model2,...>")
	}

	file := args[0]
	modelsStr, _ := ParseFlag(args[1:], "--models")
	if modelsStr == "" {
		return fmt.Errorf("usage: foundry benchmark <dataset.yaml> --models <model1,model2,...>")
	}

	models := strings.Split(modelsStr, ",")

	data, err := os.ReadFile(file)
	if err != nil {
		return fmt.Errorf("reading dataset: %w", err)
	}

	loader := eval.NewDatasetLoader()
	dataset, err := loader.LoadFromBytes(data)
	if err != nil {
		return fmt.Errorf("parsing dataset: %w", err)
	}

	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelWarn}))
	bench := eval.NewBenchmark(nil, logger)

	config := &eval.BenchmarkConfig{
		Dataset: dataset.Entries,
		Models:  models,
	}

	ctx := context.Background()
	result, err := bench.Run(ctx, config)
	if err != nil {
		return fmt.Errorf("benchmark failed: %w", err)
	}

	fmt.Printf("Benchmark: %s\n", result.ID)
	fmt.Printf("Duration:  %s\n", result.Duration)
	fmt.Println()

	fmt.Println("Rankings:")
	for i, model := range result.Rankings {
		fmt.Printf("  %d. %s\n", i+1, model)
	}
	fmt.Println()

	fmt.Println("Scores:")
	for _, score := range result.Scores {
		fmt.Printf("  %-20s overall: %.2f  latency: %.2fs  cost: $%.4f\n",
			score.Model, score.OverallScore, score.AvgLatency, score.AvgCost)
	}

	if result.Pareto != nil && len(result.Pareto.Frontier) > 0 {
		fmt.Println()
		fmt.Println("Pareto Frontier:")
		for _, p := range result.Pareto.Frontier {
			fmt.Printf("  %-20s quality: %.2f  cost: $%.4f  latency: %.2fs\n",
				p.Model, p.Quality, p.Cost, p.Latency)
		}
	}

	return nil
}

func runTemplateResolve(args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("usage: foundry template resolve <name> [--param key=value ...]")
	}

	name := args[0]
	params := make(map[string]interface{})

	for _, a := range args[1:] {
		if a == "--param" {
			continue
		}
		if strings.Contains(a, "=") {
			parts := strings.SplitN(a, "=", 2)
			params[parts[0]] = parts[1]
		}
	}

	// Also parse --param flags
	remaining := args[1:]
	for {
		val, rest := ParseFlag(remaining, "--param")
		if val == "" {
			break
		}
		if parts := strings.SplitN(val, "=", 2); len(parts) == 2 {
			params[parts[0]] = parts[1]
		}
		remaining = rest
	}

	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelWarn}))
	store := composition.NewInMemoryComponentStore()
	registry := composition.NewRegistry(store, logger)
	engine := composition.NewTemplateEngine(registry, logger)

	ctx := context.Background()
	instance, err := engine.Instantiate(ctx, name, params)
	if err != nil {
		return fmt.Errorf("resolving template: %w", err)
	}

	out, err := yaml.Marshal(instance.Workflow)
	if err != nil {
		return fmt.Errorf("marshaling result: %w", err)
	}

	fmt.Println(string(out))
	return nil
}

func runPromptLint(args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("usage: foundry prompt lint <file.txt>")
	}

	file := args[0]
	data, err := os.ReadFile(file)
	if err != nil {
		return fmt.Errorf("reading prompt file: %w", err)
	}

	registry := prompt.NewRegistry()
	ide := prompt.NewIDE(registry)
	result := ide.LintPrompt(string(data))

	if len(result.Warnings) == 0 && len(result.Suggestions) == 0 {
		fmt.Println("✓ No issues found.")
		return nil
	}

	for _, w := range result.Warnings {
		fmt.Printf("  WARN: %s\n", w)
	}
	for _, s := range result.Suggestions {
		fmt.Printf("  SUGGESTION: %s\n", s)
	}
	return nil
}

func runGitopsAdd(args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("usage: foundry gitops add <repo-url> [--branch <branch>] [--path <path>]")
	}

	repoURL := args[0]
	branch, remaining := ParseFlag(args[1:], "--branch")
	if branch == "" {
		branch = "main"
	}
	pathVal, _ := ParseFlag(remaining, "--path")
	if pathVal == "" {
		pathVal = "."
	}

	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelWarn}))
	controller := gitops.NewController(gitops.RollbackPolicy{}, logger)

	ctx := context.Background()
	state, err := controller.AddRepo(ctx, gitops.RepoConfig{
		URL:    repoURL,
		Branch: branch,
		Path:   pathVal,
	})
	if err != nil {
		return fmt.Errorf("adding repository: %w", err)
	}

	fmt.Printf("✓ Added repository: %s\n", repoURL)
	fmt.Printf("  ID:     %s\n", state.ID)
	fmt.Printf("  Branch: %s\n", branch)
	fmt.Printf("  Path:   %s\n", pathVal)
	return nil
}
