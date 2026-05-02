// Package replay provides execution replay, time-travel debugging,
// and re-run from failed step capabilities.
package replay

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/google/uuid"
)

// Snapshot captures the complete state of an execution at a moment in time.
type Snapshot struct {
	ID          string         `json:"id"`
	ExecutionID string         `json:"execution_id"`
	WorkflowID  string         `json:"workflow_id"`
	StepID      string         `json:"step_id"`
	Phase       string         `json:"phase"` // before_step, after_step
	StepInput   json.RawMessage `json:"step_input,omitempty"`
	StepOutput  json.RawMessage `json:"step_output,omitempty"`
	StepCost    float64        `json:"step_cost"`
	StepStatus  string         `json:"step_status"`
	TotalCost   float64        `json:"total_cost"`
	Timestamp   time.Time      `json:"timestamp"`
	Metadata    map[string]string `json:"metadata,omitempty"`
}

// Timeline represents the ordered sequence of snapshots for an execution.
type Timeline struct {
	ExecutionID string     `json:"execution_id"`
	WorkflowID  string     `json:"workflow_id"`
	Snapshots   []Snapshot `json:"snapshots"`
	TotalCost   float64    `json:"total_cost"`
	Duration    time.Duration `json:"duration"`
	Status      string     `json:"status"`
}

// CostBreakdown shows per-step cost analysis.
type CostBreakdown struct {
	ExecutionID string          `json:"execution_id"`
	TotalCost   float64         `json:"total_cost"`
	Steps       []StepCostEntry `json:"steps"`
}

// StepCostEntry represents cost info for a single step.
type StepCostEntry struct {
	StepID   string  `json:"step_id"`
	StepName string  `json:"step_name,omitempty"`
	Cost     float64 `json:"cost"`
	Percent  float64 `json:"percent"` // percentage of total cost
}

// RerunRequest specifies a re-run from a specific step.
type RerunRequest struct {
	ExecutionID string `json:"execution_id"`
	FromStepID  string `json:"from_step_id"`
}

// RetentionPolicy configures how long snapshots are retained.
type RetentionPolicy struct {
	MaxAge      time.Duration `json:"max_age"` // e.g., 7*24h, 30*24h, 90*24h
	MaxPerExec  int           `json:"max_per_exec"`
}

// DefaultRetentionPolicy returns a 30-day retention policy.
func DefaultRetentionPolicy() RetentionPolicy {
	return RetentionPolicy{
		MaxAge:     30 * 24 * time.Hour,
		MaxPerExec: 1000,
	}
}

// Store defines persistence for execution snapshots.
type Store interface {
	SaveSnapshot(ctx context.Context, s *Snapshot) error
	GetTimeline(ctx context.Context, executionID string) ([]Snapshot, error)
	GetSnapshot(ctx context.Context, id string) (*Snapshot, error)
	DeleteExpired(ctx context.Context, before time.Time) (int, error)
}

// Engine manages execution snapshots and replay operations.
type Engine struct {
	store     Store
	retention RetentionPolicy
	logger    *slog.Logger
}

// NewEngine creates a replay engine.
func NewEngine(store Store, policy RetentionPolicy, logger *slog.Logger) *Engine {
	return &Engine{
		store:     store,
		retention: policy,
		logger:    logger,
	}
}

// RecordSnapshot captures a snapshot of step execution state.
func (e *Engine) RecordSnapshot(ctx context.Context, executionID, workflowID, stepID, phase string, input, output []byte, stepCost, totalCost float64, status string) error {
	s := &Snapshot{
		ID:          uuid.New().String(),
		ExecutionID: executionID,
		WorkflowID:  workflowID,
		StepID:      stepID,
		Phase:       phase,
		StepInput:   input,
		StepOutput:  output,
		StepCost:    stepCost,
		TotalCost:   totalCost,
		StepStatus:  status,
		Timestamp:   time.Now().UTC(),
	}

	if err := e.store.SaveSnapshot(ctx, s); err != nil {
		return fmt.Errorf("saving snapshot: %w", err)
	}

	e.logger.Debug("snapshot recorded",
		slog.String("execution_id", executionID),
		slog.String("step_id", stepID),
		slog.String("phase", phase))

	return nil
}

// GetTimeline returns the complete execution timeline.
func (e *Engine) GetTimeline(ctx context.Context, executionID string) (*Timeline, error) {
	snapshots, err := e.store.GetTimeline(ctx, executionID)
	if err != nil {
		return nil, fmt.Errorf("loading timeline: %w", err)
	}

	if len(snapshots) == 0 {
		return &Timeline{ExecutionID: executionID}, nil
	}

	timeline := &Timeline{
		ExecutionID: executionID,
		WorkflowID:  snapshots[0].WorkflowID,
		Snapshots:   snapshots,
	}

	// Calculate duration and final state
	first := snapshots[0].Timestamp
	last := snapshots[len(snapshots)-1].Timestamp
	timeline.Duration = last.Sub(first)
	timeline.TotalCost = snapshots[len(snapshots)-1].TotalCost
	timeline.Status = snapshots[len(snapshots)-1].StepStatus

	return timeline, nil
}

// GetCostBreakdown returns per-step cost analysis.
func (e *Engine) GetCostBreakdown(ctx context.Context, executionID string) (*CostBreakdown, error) {
	snapshots, err := e.store.GetTimeline(ctx, executionID)
	if err != nil {
		return nil, fmt.Errorf("loading snapshots: %w", err)
	}

	breakdown := &CostBreakdown{
		ExecutionID: executionID,
	}

	stepCosts := make(map[string]float64)
	for _, s := range snapshots {
		if s.Phase == "after_step" && s.StepCost > 0 {
			stepCosts[s.StepID] = s.StepCost
			breakdown.TotalCost += s.StepCost
		}
	}

	for stepID, cost := range stepCosts {
		pct := 0.0
		if breakdown.TotalCost > 0 {
			pct = (cost / breakdown.TotalCost) * 100
		}
		breakdown.Steps = append(breakdown.Steps, StepCostEntry{
			StepID:  stepID,
			Cost:    cost,
			Percent: pct,
		})
	}

	return breakdown, nil
}

// CleanupExpired removes snapshots older than the retention policy.
func (e *Engine) CleanupExpired(ctx context.Context) (int, error) {
	cutoff := time.Now().Add(-e.retention.MaxAge)
	deleted, err := e.store.DeleteExpired(ctx, cutoff)
	if err != nil {
		return 0, fmt.Errorf("deleting expired snapshots: %w", err)
	}
	if deleted > 0 {
		e.logger.Info("cleaned up expired snapshots",
			slog.Int("deleted", deleted))
	}
	return deleted, nil
}

// InMemorySnapshotStore implements Store for testing/development.
type InMemorySnapshotStore struct {
	mu        sync.RWMutex
	snapshots map[string][]*Snapshot // executionID → snapshots
	byID      map[string]*Snapshot
}

// NewInMemorySnapshotStore creates an in-memory snapshot store.
func NewInMemorySnapshotStore() *InMemorySnapshotStore {
	return &InMemorySnapshotStore{
		snapshots: make(map[string][]*Snapshot),
		byID:      make(map[string]*Snapshot),
	}
}

func (s *InMemorySnapshotStore) SaveSnapshot(_ context.Context, snap *Snapshot) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.snapshots[snap.ExecutionID] = append(s.snapshots[snap.ExecutionID], snap)
	s.byID[snap.ID] = snap
	return nil
}

func (s *InMemorySnapshotStore) GetTimeline(_ context.Context, executionID string) ([]Snapshot, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	snaps := s.snapshots[executionID]
	result := make([]Snapshot, len(snaps))
	for i, snap := range snaps {
		result[i] = *snap
	}
	return result, nil
}

func (s *InMemorySnapshotStore) GetSnapshot(_ context.Context, id string) (*Snapshot, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	snap, ok := s.byID[id]
	if !ok {
		return nil, fmt.Errorf("snapshot %s not found", id)
	}
	return snap, nil
}

func (s *InMemorySnapshotStore) DeleteExpired(_ context.Context, before time.Time) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	deleted := 0
	for execID, snaps := range s.snapshots {
		var kept []*Snapshot
		for _, snap := range snaps {
			if snap.Timestamp.Before(before) {
				delete(s.byID, snap.ID)
				deleted++
			} else {
				kept = append(kept, snap)
			}
		}
		if len(kept) == 0 {
			delete(s.snapshots, execID)
		} else {
			s.snapshots[execID] = kept
		}
	}
	return deleted, nil
}
