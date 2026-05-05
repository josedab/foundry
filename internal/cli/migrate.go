package cli

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/foundry-ai/foundry/internal/importbridge"
	"github.com/foundry-ai/foundry/internal/migrate"
)

func init() {
	migrateCmd := &Command{
		Name:        "migrate",
		Description: "Migrate workflows from other systems to Foundry",
		Usage:       "<source> [options]",
		SubCommands: map[string]*Command{
			"temporal": {
				Name:        "temporal",
				Description: "Convert Temporal workflows to Foundry YAML",
				Usage:       "<path> [--output <dir>]",
				Run:         runMigrateTemporal,
			},
			"analyze": {
				Name:        "analyze",
				Description: "Analyze directory for Temporal workflow compatibility",
				Usage:       "<path>",
				Run:         runMigrateAnalyze,
			},
			"convert": {
				Name:        "convert",
				Description: "Convert workflow definitions from any supported format",
				Usage:       "--from <temporal|airflow|argo|github_actions> --source <path> [--validate]",
				Run:         runMigrateConvert,
			},
			"validate": {
				Name:        "validate",
				Description: "Validate a migrated workflow for equivalence",
				Usage:       "--from <format> --source <path> --target <foundry.yaml>",
				Run:         runMigrateValidate,
			},
		},
		Run: func(args []string) error {
			if len(args) == 0 {
				fmt.Println("Usage: foundry migrate <source> <path>")
				fmt.Println()
				fmt.Println("Sources:")
				fmt.Println("  temporal    Convert Temporal Go workflows to Foundry YAML")
				return nil
			}
			return fmt.Errorf("unknown migration source: %s", args[0])
		},
	}
	Register(migrateCmd)
}

func runMigrateTemporal(args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("usage: foundry migrate temporal <path> [--output <dir>]")
	}

	inputPath := args[0]
	outputDir, _ := ParseFlag(args[1:], "--output")
	if outputDir == "" {
		outputDir = "."
	}

	converter := migrate.NewTemporalConverter()

	info, err := os.Stat(inputPath)
	if err != nil {
		return fmt.Errorf("path not found: %w", err)
	}

	var result *migrate.ConversionResult
	if info.IsDir() {
		result, err = converter.ConvertDirectory(inputPath)
	} else {
		result, err = converter.ConvertFile(inputPath)
	}
	if err != nil {
		return fmt.Errorf("conversion failed: %w", err)
	}

	if len(result.Workflows) == 0 {
		fmt.Println("No Temporal workflows found.")
		if len(result.Warnings) > 0 {
			for _, w := range result.Warnings {
				fmt.Printf("  WARN: %s\n", w)
			}
		}
		return nil
	}

	// Write output files
	if err := os.MkdirAll(outputDir, 0o755); err != nil {
		return fmt.Errorf("creating output directory: %w", err)
	}

	for _, wf := range result.Workflows {
		outPath := filepath.Join(outputDir, wf.Name+".yaml")
		if err := os.WriteFile(outPath, []byte(wf.YAML), 0o644); err != nil {
			return fmt.Errorf("writing %s: %w", outPath, err)
		}
		fmt.Printf("✓ %s → %s\n", wf.SourceFile, outPath)
	}

	fmt.Println()
	fmt.Print(result.Stats.FormatStats())

	if len(result.Warnings) > 0 {
		fmt.Println("\nWarnings:")
		for _, w := range result.Warnings {
			fmt.Printf("  ⚠ %s\n", w)
		}
	}

	return nil
}

func runMigrateAnalyze(args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("usage: foundry migrate analyze <path>")
	}

	path := args[0]
	report, err := migrate.AnalyzeCompatibility(path, true)
	if err != nil {
		return fmt.Errorf("analysis failed: %w", err)
	}

	fmt.Printf("Compatibility Report: %s\n", report.Root)
	fmt.Printf("  Total Go files:     %d\n", report.TotalGoFiles)
	fmt.Printf("  Temporal files:     %d\n", report.TemporalFiles)
	fmt.Printf("  Compatibility score: %.1f%%\n", report.Score)
	fmt.Println()

	if len(report.SupportedPatterns) > 0 {
		fmt.Println("Supported patterns:")
		for _, p := range report.SupportedPatterns {
			fmt.Printf("  ✓ %-30s (%d occurrences)\n", p.Pattern, p.Count)
		}
	}

	if len(report.UnsupportedPatterns) > 0 {
		fmt.Println("Unsupported patterns:")
		for _, p := range report.UnsupportedPatterns {
			fmt.Printf("  ✗ %-30s (%d occurrences)\n", p.Pattern, p.Count)
		}
	}

	if len(report.Files) > 0 {
		fmt.Println()
		fmt.Println("Per-file analysis:")
		for _, f := range report.Files {
			fmt.Printf("  %-40s score: %.1f%% (supported: %d, unsupported: %d)\n",
				f.Path, f.Score, f.Supported, f.Unsupported)
		}
	}

	return nil
}

func runMigrateConvert(args []string) error {
	fromFormat, _ := ParseFlag(args, "--from")
	sourcePath, _ := ParseFlag(args, "--source")
	validateFlag := false
	for _, a := range args {
		if a == "--validate" {
			validateFlag = true
		}
	}

	if fromFormat == "" || sourcePath == "" {
		return fmt.Errorf("usage: foundry migrate convert --from <temporal|airflow|argo|github_actions> --source <path> [--validate]")
	}

	format := importbridge.SourceFormat(fromFormat)
	data, err := os.ReadFile(sourcePath)
	if err != nil {
		return fmt.Errorf("reading source: %w", err)
	}

	result, err := importbridge.MigrateWithValidation(format, data)
	if err != nil {
		return fmt.Errorf("migration failed: %w", err)
	}

	fmt.Print(importbridge.FormatMigrationReport(result))
	fmt.Println("\n--- Generated Foundry YAML ---")
	fmt.Println(result.FoundryYAML)

	if validateFlag {
		report, err := importbridge.ValidateEquivalence(format, data, result.FoundryYAML)
		if err != nil {
			fmt.Printf("\n⚠ Equivalence validation failed: %v\n", err)
		} else {
			fmt.Println("\n--- Equivalence Report ---")
			fmt.Print(importbridge.FormatEquivalenceReport(report))
		}
	}

	return nil
}

func runMigrateValidate(args []string) error {
	fromFormat, _ := ParseFlag(args, "--from")
	sourcePath, _ := ParseFlag(args, "--source")
	targetPath, _ := ParseFlag(args, "--target")

	if fromFormat == "" || sourcePath == "" || targetPath == "" {
		return fmt.Errorf("usage: foundry migrate validate --from <format> --source <path> --target <foundry.yaml>")
	}

	sourceData, err := os.ReadFile(sourcePath)
	if err != nil {
		return fmt.Errorf("reading source: %w", err)
	}

	targetData, err := os.ReadFile(targetPath)
	if err != nil {
		return fmt.Errorf("reading target: %w", err)
	}

	format := importbridge.SourceFormat(fromFormat)
	report, err := importbridge.ValidateEquivalence(format, sourceData, string(targetData))
	if err != nil {
		return fmt.Errorf("validation failed: %w", err)
	}

	fmt.Print(importbridge.FormatEquivalenceReport(report))
	return nil
}
