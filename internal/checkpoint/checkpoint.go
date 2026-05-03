// Package checkpoint provides durable execution state checkpointing
// for O(1) crash recovery.
package checkpoint

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/google/uuid"
)

// Checkpoint captures the complete execution state at a point in time.
type Checkpoint struct {
	ID           string                `json:"id"`
	ExecutionID  string                `json:"execution_id"`
	WorkflowID   string                `json:"workflow_id"`
	StepStates   map[string]StepState  `json:"step_states"`
	StepOutputs  map[string][]byte     `json:"step_outputs,omitempty"`
	TotalCost    float64               `json:"total_cost"`
	Metadata     map[string]string     `json:"metadata,omitempty"`
	SequenceNum  int64                 `json:"sequence_num"`
	CreatedAt    time.Time             `json:"created_at"`
}

// StepState captures the state of a single step at checkpoint time.
type StepState struct {
	StepID       string  `json:"step_id"`
	Status       string  `json:"status"`
	Attempt      int     `json:"attempt"`
	ActualCost   float64 `json:"actual_cost"`
	ErrorMessage string  `json:"error_message,omitempty"`
}

// Store defines the persistence interface for checkpoints.
type Store interface {
	// CreateCheckpoint persists a new checkpoint. Returns an error if the
	// checkpoint ID already exists.
	CreateCheckpoint(ctx context.Context, cp *Checkpoint) error
	// GetLatestCheckpoint retrieves the most recent checkpoint for an execution.
	GetLatestCheckpoint(ctx context.Context, executionID string) (*Checkpoint, error)
	// ListCheckpoints returns all checkpoints for an execution ordered by sequence.
	ListCheckpoints(ctx context.Context, executionID string) ([]*Checkpoint, error)
	// DeleteCheckpoints removes all checkpoints for an execution.
	DeleteCheckpoints(ctx context.Context, executionID string) error
}

// Manager orchestrates checkpoint creation and crash recovery.
type Manager struct {
	store      Store
	blobStore  BlobStore
	mu         sync.Mutex
	seqNums    map[string]int64 // executionID → last sequence number
	logger     *slog.Logger
}

// BlobStore offloads large step outputs to external storage.
type BlobStore interface {
	// Put stores data and returns a reference key.
	Put(ctx context.Context, key string, data []byte) error
	// Get retrieves data by key.
	Get(ctx context.Context, key string) ([]byte, error)
	// Delete removes data by key.
	Delete(ctx context.Context, key string) error
}

// maxInlineOutputSize is the threshold above which outputs are offloaded to blob storage.
const maxInlineOutputSize = 64 * 1024 // 64KB

// NewManager creates a checkpoint manager.
func NewManager(store Store, blobStore BlobStore, logger *slog.Logger) *Manager {
	return &Manager{
		store:     store,
		blobStore: blobStore,
		seqNums:   make(map[string]int64),
		logger:    logger,
	}
}

// CreateCheckpoint captures the current execution state as a checkpoint.
func (m *Manager) CreateCheckpoint(ctx context.Context, executionID, workflowID string, stepStates map[string]StepState, stepOutputs map[string][]byte, totalCost float64) (*Checkpoint, error) {
	m.mu.Lock()
	m.seqNums[executionID]++
	seq := m.seqNums[executionID]
	m.mu.Unlock()

	// Offload large outputs to blob storage
	inlineOutputs := make(map[string][]byte)
	for stepID, output := range stepOutputs {
		if len(output) > maxInlineOutputSize && m.blobStore != nil {
			blobKey := fmt.Sprintf("checkpoints/%s/%s/%d", executionID, stepID, seq)
			if err := m.blobStore.Put(ctx, blobKey, output); err != nil {
				m.logger.Warn("failed to offload output to blob storage, inlining",
					slog.String("step_id", stepID), slog.String("error", err.Error()))
				inlineOutputs[stepID] = output
			} else {
				// Store a reference marker
				ref := map[string]string{"_blob_ref": blobKey}
				refBytes, err := json.Marshal(ref)
				if err != nil {
					m.logger.Warn("failed to marshal blob reference, inlining output",
						slog.String("step_id", stepID), slog.String("error", err.Error()))
					inlineOutputs[stepID] = output
				} else {
					inlineOutputs[stepID] = refBytes
				}
			}
		} else {
			inlineOutputs[stepID] = output
		}
	}

	cp := &Checkpoint{
		ID:          uuid.New().String(),
		ExecutionID: executionID,
		WorkflowID:  workflowID,
		StepStates:  stepStates,
		StepOutputs: inlineOutputs,
		TotalCost:   totalCost,
		SequenceNum: seq,
		CreatedAt:   time.Now().UTC(),
	}

	if err := m.store.CreateCheckpoint(ctx, cp); err != nil {
		return nil, fmt.Errorf("persisting checkpoint: %w", err)
	}

	m.logger.Debug("checkpoint created",
		slog.String("execution_id", executionID),
		slog.Int64("sequence", seq))

	return cp, nil
}

// Recover restores execution state from the latest checkpoint.
// Returns nil if no checkpoint exists (clean start).
func (m *Manager) Recover(ctx context.Context, executionID string) (*Checkpoint, error) {
	cp, err := m.store.GetLatestCheckpoint(ctx, executionID)
	if err != nil {
		return nil, fmt.Errorf("loading checkpoint: %w", err)
	}
	if cp == nil {
		return nil, nil
	}

	// Resolve blob references in outputs
	if m.blobStore != nil {
		for stepID, output := range cp.StepOutputs {
			var ref map[string]string
			if err := json.Unmarshal(output, &ref); err == nil {
				if blobKey, ok := ref["_blob_ref"]; ok {
					data, err := m.blobStore.Get(ctx, blobKey)
					if err != nil {
						m.logger.Warn("failed to load blob output, using reference",
							slog.String("step_id", stepID), slog.String("error", err.Error()))
						continue
					}
					cp.StepOutputs[stepID] = data
				}
			}
		}
	}

	m.mu.Lock()
	m.seqNums[executionID] = cp.SequenceNum
	m.mu.Unlock()

	m.logger.Info("recovered from checkpoint",
		slog.String("execution_id", executionID),
		slog.Int64("sequence", cp.SequenceNum),
		slog.Int("steps_recovered", len(cp.StepStates)))

	return cp, nil
}

// Cleanup removes all checkpoints for a completed execution.
func (m *Manager) Cleanup(ctx context.Context, executionID string) error {
	// Clean up blob storage first
	if m.blobStore != nil {
		checkpoints, err := m.store.ListCheckpoints(ctx, executionID)
		if err == nil {
			for _, cp := range checkpoints {
				for _, output := range cp.StepOutputs {
					var ref map[string]string
					if err := json.Unmarshal(output, &ref); err == nil {
						if blobKey, ok := ref["_blob_ref"]; ok {
							if delErr := m.blobStore.Delete(ctx, blobKey); delErr != nil {
								m.logger.Error("failed to delete blob during checkpoint cleanup",
									slog.String("blob_key", blobKey),
									slog.String("execution_id", executionID),
									slog.String("error", delErr.Error()))
							}
						}
					}
				}
			}
		}
	}

	if err := m.store.DeleteCheckpoints(ctx, executionID); err != nil {
		return fmt.Errorf("deleting checkpoints: %w", err)
	}

	m.mu.Lock()
	delete(m.seqNums, executionID)
	m.mu.Unlock()

	return nil
}

// LocalBlobStore implements BlobStore using the local filesystem.
type LocalBlobStore struct {
	mu   sync.RWMutex
	data map[string][]byte
}

// NewLocalBlobStore creates an in-memory blob store (suitable for dev/testing).
func NewLocalBlobStore() *LocalBlobStore {
	return &LocalBlobStore{
		data: make(map[string][]byte),
	}
}

func (s *LocalBlobStore) Put(_ context.Context, key string, data []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	cp := make([]byte, len(data))
	copy(cp, data)
	s.data[key] = cp
	return nil
}

func (s *LocalBlobStore) Get(_ context.Context, key string) ([]byte, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	data, ok := s.data[key]
	if !ok {
		return nil, fmt.Errorf("blob %s not found", key)
	}
	return data, nil
}

func (s *LocalBlobStore) Delete(_ context.Context, key string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.data, key)
	return nil
}

// InMemoryCheckpointStore implements Store using in-memory storage.
type InMemoryCheckpointStore struct {
	mu          sync.RWMutex
	checkpoints map[string][]*Checkpoint // executionID → checkpoints
}

// NewInMemoryCheckpointStore creates an in-memory checkpoint store.
func NewInMemoryCheckpointStore() *InMemoryCheckpointStore {
	return &InMemoryCheckpointStore{
		checkpoints: make(map[string][]*Checkpoint),
	}
}

func (s *InMemoryCheckpointStore) CreateCheckpoint(_ context.Context, cp *Checkpoint) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.checkpoints[cp.ExecutionID] = append(s.checkpoints[cp.ExecutionID], cp)
	return nil
}

func (s *InMemoryCheckpointStore) GetLatestCheckpoint(_ context.Context, executionID string) (*Checkpoint, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	cps := s.checkpoints[executionID]
	if len(cps) == 0 {
		return nil, nil
	}
	return cps[len(cps)-1], nil
}

func (s *InMemoryCheckpointStore) ListCheckpoints(_ context.Context, executionID string) ([]*Checkpoint, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.checkpoints[executionID], nil
}

func (s *InMemoryCheckpointStore) DeleteCheckpoints(_ context.Context, executionID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.checkpoints, executionID)
	return nil
}
