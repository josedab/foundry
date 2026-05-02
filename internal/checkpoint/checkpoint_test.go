package checkpoint

import (
	"context"
	"log/slog"
	"os"
	"testing"
)

func TestCheckpointManager(t *testing.T) {
	cpStore := NewInMemoryCheckpointStore()
	blobStore := NewLocalBlobStore()
	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))

	manager := &Manager{
		store:     cpStore,
		blobStore: blobStore,
		seqNums:   make(map[string]int64),
		logger:    logger,
	}

	ctx := context.Background()
	execID := "test-exec-1"
	wfID := "test-wf-1"

	stepStates := map[string]StepState{
		"step1": {StepID: "step1", Status: "completed", Attempt: 1, ActualCost: 0.05},
		"step2": {StepID: "step2", Status: "running", Attempt: 1},
	}
	stepOutputs := map[string][]byte{
		"step1": []byte(`{"result": "hello"}`),
	}

	// Create checkpoint
	cp, err := manager.CreateCheckpoint(ctx, execID, wfID, stepStates, stepOutputs, 0.05)
	if err != nil {
		t.Fatalf("CreateCheckpoint failed: %v", err)
	}
	if cp.SequenceNum != 1 {
		t.Errorf("expected sequence 1, got %d", cp.SequenceNum)
	}

	// Create another
	stepStates["step2"] = StepState{StepID: "step2", Status: "completed", Attempt: 1, ActualCost: 0.10}
	cp2, err := manager.CreateCheckpoint(ctx, execID, wfID, stepStates, stepOutputs, 0.15)
	if err != nil {
		t.Fatalf("second CreateCheckpoint failed: %v", err)
	}
	if cp2.SequenceNum != 2 {
		t.Errorf("expected sequence 2, got %d", cp2.SequenceNum)
	}

	// Recover
	recovered, err := manager.Recover(ctx, execID)
	if err != nil {
		t.Fatalf("Recover failed: %v", err)
	}
	if recovered == nil {
		t.Fatal("expected non-nil checkpoint")
	}
	if recovered.SequenceNum != 2 {
		t.Errorf("expected recovered sequence 2, got %d", recovered.SequenceNum)
	}
	if len(recovered.StepStates) != 2 {
		t.Errorf("expected 2 step states, got %d", len(recovered.StepStates))
	}

	// Recover non-existent
	noCheckpoint, err := manager.Recover(ctx, "non-existent")
	if err != nil {
		t.Fatalf("Recover for non-existent failed: %v", err)
	}
	if noCheckpoint != nil {
		t.Error("expected nil checkpoint for non-existent execution")
	}

	// Cleanup
	if err := manager.Cleanup(ctx, execID); err != nil {
		t.Fatalf("Cleanup failed: %v", err)
	}
	cleaned, _ := manager.Recover(ctx, execID)
	if cleaned != nil {
		t.Error("expected nil after cleanup")
	}
}

func TestLocalBlobStore(t *testing.T) {
	ctx := context.Background()
	store := NewLocalBlobStore()

	data := []byte("large output data here")
	if err := store.Put(ctx, "test/key", data); err != nil {
		t.Fatalf("Put failed: %v", err)
	}

	got, err := store.Get(ctx, "test/key")
	if err != nil {
		t.Fatalf("Get failed: %v", err)
	}
	if string(got) != string(data) {
		t.Errorf("expected %q, got %q", data, got)
	}

	if err := store.Delete(ctx, "test/key"); err != nil {
		t.Fatalf("Delete failed: %v", err)
	}

	_, err = store.Get(ctx, "test/key")
	if err == nil {
		t.Error("expected error after delete")
	}
}
