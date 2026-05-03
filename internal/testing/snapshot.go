package testing

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// SnapshotManager handles snapshot testing for workflow outputs.
type SnapshotManager struct {
	dir     string
	updated bool
}

// NewSnapshotManager creates a snapshot manager using the given directory.
func NewSnapshotManager(dir string) *SnapshotManager {
	return &SnapshotManager{dir: dir}
}

// SetUpdate enables snapshot update mode.
func (sm *SnapshotManager) SetUpdate(update bool) {
	sm.updated = update
}

// SnapshotResult records whether a snapshot matched, was created, or updated.
type SnapshotResult struct {
	StepID  string `json:"step_id"`
	Status  string `json:"status"` // matched, created, updated, mismatch
	Message string `json:"message,omitempty"`
}

// Check compares output against a stored snapshot. Creates or updates if needed.
func (sm *SnapshotManager) Check(workflowName, stepID string, output []byte) (*SnapshotResult, error) {
	if err := os.MkdirAll(sm.dir, 0o755); err != nil {
		return nil, fmt.Errorf("creating snapshot directory: %w", err)
	}

	filename := fmt.Sprintf("%s_%s.snap.json", sanitizeName(workflowName), sanitizeName(stepID))
	snapPath := filepath.Join(sm.dir, filename)

	// Normalize output for comparison
	normalized := normalizeJSON(output)

	existing, err := os.ReadFile(snapPath)
	if os.IsNotExist(err) {
		// Create new snapshot
		if err := os.WriteFile(snapPath, normalized, 0o644); err != nil {
			return nil, fmt.Errorf("writing snapshot: %w", err)
		}
		return &SnapshotResult{
			StepID:  stepID,
			Status:  "created",
			Message: fmt.Sprintf("snapshot created: %s", snapPath),
		}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("reading snapshot: %w", err)
	}

	// Compare
	existingHash := hash(existing)
	newHash := hash(normalized)

	if existingHash == newHash {
		return &SnapshotResult{
			StepID: stepID,
			Status: "matched",
		}, nil
	}

	if sm.updated {
		if err := os.WriteFile(snapPath, normalized, 0o644); err != nil {
			return nil, fmt.Errorf("updating snapshot: %w", err)
		}
		return &SnapshotResult{
			StepID:  stepID,
			Status:  "updated",
			Message: fmt.Sprintf("snapshot updated: %s", snapPath),
		}, nil
	}

	return &SnapshotResult{
		StepID:  stepID,
		Status:  "mismatch",
		Message: fmt.Sprintf("snapshot mismatch for step %s\nExpected: %s\nActual:   %s", stepID, string(existing), string(normalized)),
	}, nil
}

func normalizeJSON(data []byte) []byte {
	var obj interface{}
	if err := json.Unmarshal(data, &obj); err != nil {
		return data
	}
	normalized, err := json.MarshalIndent(obj, "", "  ")
	if err != nil {
		return data
	}
	return normalized
}

func hash(data []byte) string {
	h := sha256.Sum256(data)
	return fmt.Sprintf("%x", h)
}

func sanitizeName(name string) string {
	name = strings.ReplaceAll(name, "/", "_")
	name = strings.ReplaceAll(name, " ", "_")
	name = strings.ReplaceAll(name, ".", "_")
	return name
}
