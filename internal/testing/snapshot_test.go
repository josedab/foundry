package testing

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// --- SnapshotManager Tests ---

func TestSnapshotManager_Check_FirstRun(t *testing.T) {
	dir := t.TempDir()
	sm := NewSnapshotManager(dir)

	output := []byte(`{"result": "hello"}`)
	result, err := sm.Check("test-wf", "step-1", output)
	if err != nil {
		t.Fatal(err)
	}
	if result.Status != "created" {
		t.Errorf("expected created, got %s", result.Status)
	}
	if result.StepID != "step-1" {
		t.Errorf("expected step-1, got %s", result.StepID)
	}

	// File should exist
	snapFile := filepath.Join(dir, "test-wf_step-1.snap.json")
	if _, err := os.Stat(snapFile); os.IsNotExist(err) {
		t.Error("expected snapshot file to be created")
	}
}

func TestSnapshotManager_Check_MatchingSnapshot(t *testing.T) {
	dir := t.TempDir()
	sm := NewSnapshotManager(dir)

	output := []byte(`{"key": "value"}`)
	// First run creates
	_, _ = sm.Check("wf", "s1", output)
	// Second run matches
	result, err := sm.Check("wf", "s1", output)
	if err != nil {
		t.Fatal(err)
	}
	if result.Status != "matched" {
		t.Errorf("expected matched, got %s", result.Status)
	}
}

func TestSnapshotManager_Check_Mismatch(t *testing.T) {
	dir := t.TempDir()
	sm := NewSnapshotManager(dir)

	_, _ = sm.Check("wf", "s1", []byte(`{"key": "original"}`))
	result, err := sm.Check("wf", "s1", []byte(`{"key": "changed"}`))
	if err != nil {
		t.Fatal(err)
	}
	if result.Status != "mismatch" {
		t.Errorf("expected mismatch, got %s", result.Status)
	}
	if result.Message == "" {
		t.Error("expected mismatch message")
	}
}

func TestSnapshotManager_Check_UpdateMode(t *testing.T) {
	dir := t.TempDir()
	sm := NewSnapshotManager(dir)
	sm.SetUpdate(true)

	_, _ = sm.Check("wf", "s1", []byte(`{"key": "original"}`))
	result, err := sm.Check("wf", "s1", []byte(`{"key": "updated"}`))
	if err != nil {
		t.Fatal(err)
	}
	if result.Status != "updated" {
		t.Errorf("expected updated, got %s", result.Status)
	}
}

func TestSnapshotManager_Check_NestedJSON(t *testing.T) {
	dir := t.TempDir()
	sm := NewSnapshotManager(dir)

	output := []byte(`{"nested": {"a": 1, "b": [2, 3]}, "top": "val"}`)
	result, err := sm.Check("wf", "s1", output)
	if err != nil {
		t.Fatal(err)
	}
	if result.Status != "created" {
		t.Errorf("expected created, got %s", result.Status)
	}

	// Same content, different key order
	output2 := []byte(`{"top": "val", "nested": {"b": [2, 3], "a": 1}}`)
	result, err = sm.Check("wf", "s1", output2)
	if err != nil {
		t.Fatal(err)
	}
	if result.Status != "matched" {
		t.Errorf("expected matched (normalized), got %s", result.Status)
	}
}

// --- normalizeJSON Tests ---

func TestNormalizeJSON_ValidJSON(t *testing.T) {
	input := []byte(`{"b":2,"a":1}`)
	normalized := normalizeJSON(input)

	var obj map[string]interface{}
	if err := json.Unmarshal(normalized, &obj); err != nil {
		t.Fatal(err)
	}
	if obj["a"] != float64(1) || obj["b"] != float64(2) {
		t.Error("normalized JSON should preserve values")
	}
}

func TestNormalizeJSON_InvalidJSON(t *testing.T) {
	input := []byte("not json")
	normalized := normalizeJSON(input)
	if string(normalized) != "not json" {
		t.Error("non-JSON should be returned as-is")
	}
}

// --- sanitizeName Tests ---

func TestSanitizeName(t *testing.T) {
	tests := []struct {
		input, want string
	}{
		{"simple", "simple"},
		{"with/slash", "with_slash"},
		{"with space", "with_space"},
		{"with.dot", "with_dot"},
		{"multi/path.name here", "multi_path_name_here"},
	}
	for _, tt := range tests {
		got := sanitizeName(tt.input)
		if got != tt.want {
			t.Errorf("sanitizeName(%q) = %q, want %q", tt.input, got, tt.want)
		}
	}
}

// --- FormatSuiteResult Tests ---

func TestFormatSuiteResult_AllPassing(t *testing.T) {
	result := &SuiteResult{
		Name:   "My Suite",
		Total:  2,
		Passed: 2,
		Failed: 0,
		Tests: []TestCaseResult{
			{Name: "test1", Passed: true, Duration: 0.5},
			{Name: "test2", Passed: true, Duration: 1.0},
		},
	}

	output := FormatSuiteResult(result)
	if output == "" {
		t.Fatal("expected non-empty output")
	}
	if !contains(output, "My Suite") {
		t.Error("expected suite name in output")
	}
	if !contains(output, "2/2 passed") {
		t.Error("expected pass count in output")
	}
	if contains(output, "failed") {
		t.Error("should not contain failed when all pass")
	}
}

func TestFormatSuiteResult_WithFailures(t *testing.T) {
	result := &SuiteResult{
		Name:   "Failing Suite",
		Total:  2,
		Passed: 1,
		Failed: 1,
		Tests: []TestCaseResult{
			{Name: "pass", Passed: true, Duration: 0.1},
			{Name: "fail", Passed: false, Errors: []string{"assertion failed"}, Duration: 0.2},
		},
	}

	output := FormatSuiteResult(result)
	if !contains(output, "1 failed") {
		t.Error("expected failure count in output")
	}
	if !contains(output, "assertion failed") {
		t.Error("expected error message in output")
	}
}
