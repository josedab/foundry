package checkpoint

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"testing"
)

func newTestLogger() *slog.Logger {
	return slog.Default()
}

// failingBlobStore is a BlobStore that always returns errors.
type failingBlobStore struct{}

func (f *failingBlobStore) Put(_ context.Context, _ string, _ []byte) error {
	return fmt.Errorf("blob put failed")
}
func (f *failingBlobStore) Get(_ context.Context, _ string) ([]byte, error) {
	return nil, fmt.Errorf("blob get failed")
}
func (f *failingBlobStore) Delete(_ context.Context, _ string) error {
	return fmt.Errorf("blob delete failed")
}

func TestNewManager(t *testing.T) {
	store := NewInMemoryCheckpointStore()
	blob := NewLocalBlobStore()
	m := NewManager(store, blob, newTestLogger())
	if m == nil {
		t.Fatal("NewManager returned nil")
	}
	if m.store != store {
		t.Error("store not set")
	}
	if m.blobStore != blob {
		t.Error("blobStore not set")
	}
}

func TestNewManager_NilBlobStore(t *testing.T) {
	m := NewManager(NewInMemoryCheckpointStore(), nil, newTestLogger())
	if m == nil {
		t.Fatal("NewManager returned nil")
	}
	if m.blobStore != nil {
		t.Error("expected nil blobStore")
	}
}

func TestCreateCheckpoint_BlobOffloading(t *testing.T) {
	store := NewInMemoryCheckpointStore()
	blob := NewLocalBlobStore()
	m := NewManager(store, blob, newTestLogger())
	ctx := context.Background()

	// Create output larger than 64KB
	largeOutput := make([]byte, maxInlineOutputSize+1)
	for i := range largeOutput {
		largeOutput[i] = 'A'
	}

	states := map[string]StepState{
		"step1": {StepID: "step1", Status: "completed"},
	}
	outputs := map[string][]byte{
		"step1": largeOutput,
	}

	cp, err := m.CreateCheckpoint(ctx, "exec-1", "wf-1", states, outputs, 0.5)
	if err != nil {
		t.Fatalf("CreateCheckpoint error: %v", err)
	}

	// Inline output should contain a blob reference, not the raw data
	inlined := cp.StepOutputs["step1"]
	if len(inlined) >= maxInlineOutputSize {
		t.Error("large output was not offloaded to blob storage")
	}
	if !strings.Contains(string(inlined), "_blob_ref") {
		t.Error("expected _blob_ref marker in inlined output")
	}
}

func TestCreateCheckpoint_SmallOutputInlined(t *testing.T) {
	store := NewInMemoryCheckpointStore()
	blob := NewLocalBlobStore()
	m := NewManager(store, blob, newTestLogger())
	ctx := context.Background()

	smallOutput := []byte("small output data")
	states := map[string]StepState{
		"step1": {StepID: "step1", Status: "completed"},
	}
	outputs := map[string][]byte{"step1": smallOutput}

	cp, err := m.CreateCheckpoint(ctx, "exec-1", "wf-1", states, outputs, 0.1)
	if err != nil {
		t.Fatal(err)
	}
	if string(cp.StepOutputs["step1"]) != "small output data" {
		t.Errorf("small output should be inlined, got %q", string(cp.StepOutputs["step1"]))
	}
}

func TestCreateCheckpoint_BlobPutErrorFallback(t *testing.T) {
	store := NewInMemoryCheckpointStore()
	m := NewManager(store, &failingBlobStore{}, newTestLogger())
	ctx := context.Background()

	largeOutput := make([]byte, maxInlineOutputSize+1)
	states := map[string]StepState{"step1": {StepID: "step1", Status: "completed"}}
	outputs := map[string][]byte{"step1": largeOutput}

	cp, err := m.CreateCheckpoint(ctx, "exec-1", "wf-1", states, outputs, 0.0)
	if err != nil {
		t.Fatal(err)
	}
	// Should fallback to inlining the full output
	if len(cp.StepOutputs["step1"]) != maxInlineOutputSize+1 {
		t.Error("expected fallback to inline output on blob Put error")
	}
}

func TestRecover_WithBlobRef(t *testing.T) {
	store := NewInMemoryCheckpointStore()
	blob := NewLocalBlobStore()
	m := NewManager(store, blob, newTestLogger())
	ctx := context.Background()

	// Create a checkpoint with a large output (triggers blob offload)
	largeOutput := make([]byte, maxInlineOutputSize+1)
	for i := range largeOutput {
		largeOutput[i] = 'B'
	}
	states := map[string]StepState{"step1": {StepID: "step1", Status: "completed"}}
	outputs := map[string][]byte{"step1": largeOutput}

	_, err := m.CreateCheckpoint(ctx, "exec-1", "wf-1", states, outputs, 1.0)
	if err != nil {
		t.Fatal(err)
	}

	// Recover should resolve the blob reference
	cp, err := m.Recover(ctx, "exec-1")
	if err != nil {
		t.Fatal(err)
	}
	if cp == nil {
		t.Fatal("expected checkpoint, got nil")
	}
	if len(cp.StepOutputs["step1"]) != maxInlineOutputSize+1 {
		t.Errorf("expected recovered output of size %d, got %d", maxInlineOutputSize+1, len(cp.StepOutputs["step1"]))
	}
}

func TestRecover_BlobGetError(t *testing.T) {
	store := NewInMemoryCheckpointStore()
	blob := NewLocalBlobStore()
	m := NewManager(store, blob, newTestLogger())
	ctx := context.Background()

	largeOutput := make([]byte, maxInlineOutputSize+1)
	states := map[string]StepState{"step1": {StepID: "step1", Status: "completed"}}
	outputs := map[string][]byte{"step1": largeOutput}

	_, err := m.CreateCheckpoint(ctx, "exec-1", "wf-1", states, outputs, 0.0)
	if err != nil {
		t.Fatal(err)
	}

	// Replace blob store with failing one before recover
	m.blobStore = &failingBlobStore{}

	cp, err := m.Recover(ctx, "exec-1")
	if err != nil {
		t.Fatal(err)
	}
	// Should still recover, but with the blob reference instead of data
	if cp == nil {
		t.Fatal("expected checkpoint")
	}
}

func TestRecover_NonExistent(t *testing.T) {
	store := NewInMemoryCheckpointStore()
	m := NewManager(store, nil, newTestLogger())
	ctx := context.Background()

	cp, err := m.Recover(ctx, "nonexistent")
	if err != nil {
		t.Fatal(err)
	}
	if cp != nil {
		t.Error("expected nil checkpoint for nonexistent execution")
	}
}

func TestCleanup_BlobDeletion(t *testing.T) {
	store := NewInMemoryCheckpointStore()
	blob := NewLocalBlobStore()
	m := NewManager(store, blob, newTestLogger())
	ctx := context.Background()

	largeOutput := make([]byte, maxInlineOutputSize+1)
	states := map[string]StepState{"step1": {StepID: "step1", Status: "completed"}}
	outputs := map[string][]byte{"step1": largeOutput}

	_, err := m.CreateCheckpoint(ctx, "exec-1", "wf-1", states, outputs, 0.0)
	if err != nil {
		t.Fatal(err)
	}

	err = m.Cleanup(ctx, "exec-1")
	if err != nil {
		t.Fatal(err)
	}

	// Verify checkpoint is deleted
	cp, err := store.GetLatestCheckpoint(ctx, "exec-1")
	if err != nil {
		t.Fatal(err)
	}
	if cp != nil {
		t.Error("expected nil after cleanup")
	}
}

func TestSequenceNumberManagement(t *testing.T) {
	store := NewInMemoryCheckpointStore()
	m := NewManager(store, nil, newTestLogger())
	ctx := context.Background()

	states := map[string]StepState{"s1": {StepID: "s1", Status: "running"}}

	cp1, _ := m.CreateCheckpoint(ctx, "exec-1", "wf-1", states, nil, 0.0)
	cp2, _ := m.CreateCheckpoint(ctx, "exec-1", "wf-1", states, nil, 0.0)
	cp3, _ := m.CreateCheckpoint(ctx, "exec-1", "wf-1", states, nil, 0.0)

	if cp1.SequenceNum != 1 {
		t.Errorf("cp1 seq = %d, want 1", cp1.SequenceNum)
	}
	if cp2.SequenceNum != 2 {
		t.Errorf("cp2 seq = %d, want 2", cp2.SequenceNum)
	}
	if cp3.SequenceNum != 3 {
		t.Errorf("cp3 seq = %d, want 3", cp3.SequenceNum)
	}
}

func TestConcurrentCreateCheckpoint(t *testing.T) {
	store := NewInMemoryCheckpointStore()
	m := NewManager(store, nil, newTestLogger())
	ctx := context.Background()

	states := map[string]StepState{"s1": {StepID: "s1", Status: "running"}}
	var wg sync.WaitGroup

	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := m.CreateCheckpoint(ctx, "exec-1", "wf-1", states, nil, 0.0)
			if err != nil {
				t.Errorf("concurrent CreateCheckpoint error: %v", err)
			}
		}()
	}
	wg.Wait()

	cps, _ := store.ListCheckpoints(ctx, "exec-1")
	if len(cps) != 20 {
		t.Errorf("expected 20 checkpoints, got %d", len(cps))
	}
}

func TestCleanup_ResetsSequenceNumber(t *testing.T) {
	store := NewInMemoryCheckpointStore()
	m := NewManager(store, nil, newTestLogger())
	ctx := context.Background()

	states := map[string]StepState{"s1": {StepID: "s1", Status: "running"}}
	m.CreateCheckpoint(ctx, "exec-1", "wf-1", states, nil, 0.0)
	m.Cleanup(ctx, "exec-1")

	// After cleanup, sequence should be gone from seqNums
	m.mu.Lock()
	_, exists := m.seqNums["exec-1"]
	m.mu.Unlock()
	if exists {
		t.Error("sequence number should be removed after cleanup")
	}
}
