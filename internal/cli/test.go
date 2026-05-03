package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	foundrytesting "github.com/foundry-ai/foundry/internal/testing"
)

func init() {
	Register(&Command{
		Name:        "test",
		Description: "Run workflow tests with mock handlers",
		Usage:       "<file.yaml|dir> [--junit <output.xml>] [--snapshot] [--update-snapshots]",
		Run:         runTest,
	})
}

func runTest(args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("usage: foundry test <file.yaml|dir> [--junit <output.xml>] [--snapshot] [--update-snapshots]")
	}

	junitOutput, args := ParseFlag(args, "--junit")
	useSnapshots := HasFlag(args, "--snapshot")
	updateSnapshots := HasFlag(args, "--update-snapshots")
	if updateSnapshots {
		useSnapshots = true
	}

	// Filter out flags from args
	var paths []string
	for _, a := range args {
		if !strings.HasPrefix(a, "--") {
			paths = append(paths, a)
		}
	}

	if len(paths) == 0 {
		return fmt.Errorf("no test files specified")
	}

	// Collect all YAML files
	var files []string
	for _, p := range paths {
		resolved, err := resolveFiles(p)
		if err != nil {
			return fmt.Errorf("resolving %s: %w", p, err)
		}
		files = append(files, resolved...)
	}

	if len(files) == 0 {
		return fmt.Errorf("no workflow YAML files found")
	}

	runner := foundrytesting.NewRunner(nil)
	var snapMgr *foundrytesting.SnapshotManager
	if useSnapshots {
		snapDir := filepath.Join(".", "__snapshots__")
		snapMgr = foundrytesting.NewSnapshotManager(snapDir)
		snapMgr.SetUpdate(updateSnapshots)
	}

	var results []*foundrytesting.TestResult
	passed := 0
	failed := 0

	fmt.Println("Running workflow tests...")
	fmt.Println()

	for _, f := range files {
		result, err := runner.RunFile(f)
		if err != nil {
			fmt.Fprintf(os.Stderr, "✗ %s: %v\n", f, err)
			failed++
			continue
		}

		// Run snapshot checks if enabled
		if snapMgr != nil && result.Passed {
			for _, sr := range result.StepResults {
				if sr.Output != nil {
					snapResult, err := snapMgr.Check(result.WorkflowName, sr.StepID, sr.Output)
					if err != nil {
						result.Warnings = append(result.Warnings, fmt.Sprintf("snapshot error: %v", err))
						continue
					}
					switch snapResult.Status {
					case "mismatch":
						result.Passed = false
						result.Errors = append(result.Errors, snapResult.Message)
					case "created":
						result.Warnings = append(result.Warnings, snapResult.Message)
					case "updated":
						result.Warnings = append(result.Warnings, snapResult.Message)
					}
				}
			}
		}

		fmt.Print(foundrytesting.FormatResult(result))
		results = append(results, result)

		if result.Passed {
			passed++
		} else {
			failed++
		}
	}

	fmt.Println()
	fmt.Printf("Results: %d passed, %d failed, %d total\n", passed, failed, passed+failed)

	// Write JUnit XML if requested
	if junitOutput != "" {
		xml := foundrytesting.FormatJUnit(results)
		if err := os.WriteFile(junitOutput, []byte(xml), 0o644); err != nil {
			return fmt.Errorf("writing JUnit output: %w", err)
		}
		fmt.Printf("JUnit report written to: %s\n", junitOutput)
	}

	if failed > 0 {
		return fmt.Errorf("%d test(s) failed", failed)
	}
	return nil
}
