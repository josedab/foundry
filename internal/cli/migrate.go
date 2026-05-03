package cli

import (
	"fmt"
	"os"
	"path/filepath"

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
