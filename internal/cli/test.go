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
		Usage:       "<file.yaml|dir> [--junit <output.xml>] [--snapshot] [--update-snapshots] [--ci] [--suite <file>] [--coverage]",
		Run:         runTest,
	})
}

func runTest(args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("usage: foundry test <file.yaml|dir> [--junit <output.xml>] [--snapshot] [--update-snapshots] [--ci] [--suite <file>] [--coverage]")
	}

	junitOutput, args := ParseFlag(args, "--junit")
	suiteFile, args := ParseFlag(args, "--suite")
	useSnapshots := HasFlag(args, "--snapshot")
	updateSnapshots := HasFlag(args, "--update-snapshots")
	ciMode := HasFlag(args, "--ci")
	showCoverage := HasFlag(args, "--coverage")
	if updateSnapshots {
		useSnapshots = true
	}

	// Run test suite if --suite is specified
	if suiteFile != "" {
		return runSuiteMode(suiteFile, junitOutput, ciMode)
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

	// Show step coverage if requested
	if showCoverage {
		printCoverage(results)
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

	// Output GitHub Actions annotations if in CI mode
	if ciMode {
		printCIAnnotations(results)
	}

	if failed > 0 {
		return fmt.Errorf("%d test(s) failed", failed)
	}
	return nil
}

func runSuiteMode(suiteFile, junitOutput string, ciMode bool) error {
	fmt.Printf("Running test suite: %s\n\n", suiteFile)

	suiteResult, err := foundrytesting.RunTestSuite(suiteFile, nil)
	if err != nil {
		return fmt.Errorf("running test suite: %w", err)
	}

	fmt.Print(foundrytesting.FormatSuiteResult(suiteResult))

	suites := []*foundrytesting.SuiteResult{suiteResult}

	if junitOutput != "" {
		xml := foundrytesting.GenerateJUnitReport(suites)
		if err := os.WriteFile(junitOutput, []byte(xml), 0o644); err != nil {
			return fmt.Errorf("writing JUnit output: %w", err)
		}
		fmt.Printf("JUnit report written to: %s\n", junitOutput)
	}

	if ciMode {
		annotations := foundrytesting.GenerateGitHubAnnotations(suites)
		for _, a := range annotations {
			fmt.Println(a.String())
		}
	}

	if suiteResult.Failed > 0 {
		return fmt.Errorf("%d test(s) failed", suiteResult.Failed)
	}
	return nil
}

func printCIAnnotations(results []*foundrytesting.TestResult) {
	for _, r := range results {
		if !r.Passed {
			for _, e := range r.Errors {
				fmt.Printf("::error::[%s] %s\n", r.WorkflowName, e)
			}
		}
		for _, w := range r.Warnings {
			fmt.Printf("::warning::[%s] %s\n", r.WorkflowName, w)
		}
	}
}

func printCoverage(results []*foundrytesting.TestResult) {
	totalSteps := 0
	completedSteps := 0
	for _, r := range results {
		for _, sr := range r.StepResults {
			totalSteps++
			if sr.Status == "completed" {
				completedSteps++
			}
		}
	}
	fmt.Println()
	if totalSteps > 0 {
		pct := float64(completedSteps) / float64(totalSteps) * 100
		fmt.Printf("Step coverage: %d/%d (%.1f%%)\n", completedSteps, totalSteps, pct)
	} else {
		fmt.Println("Step coverage: no steps executed")
	}
}
