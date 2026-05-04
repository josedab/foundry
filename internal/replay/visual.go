package replay

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"sort"
	"sync"
	"time"

	"github.com/google/uuid"
)

// DAGNodeStatus represents the visual status of a node in the DAG.
type DAGNodeStatus string

const (
	DAGNodePending   DAGNodeStatus = "pending"
	DAGNodeRunning   DAGNodeStatus = "running"
	DAGNodeCompleted DAGNodeStatus = "completed"
	DAGNodeFailed    DAGNodeStatus = "failed"
	DAGNodeSkipped   DAGNodeStatus = "skipped"
)

// DAGNode represents a single step in the visual DAG.
type DAGNode struct {
	ID         string          `json:"id"`
	StepID     string          `json:"step_id"`
	Label      string          `json:"label"`
	Status     DAGNodeStatus   `json:"status"`
	Cost       float64         `json:"cost"`
	DurationMs int64           `json:"duration_ms"`
	StartedAt  *time.Time      `json:"started_at,omitempty"`
	EndedAt    *time.Time      `json:"ended_at,omitempty"`
	Input      json.RawMessage `json:"input,omitempty"`
	Output     json.RawMessage `json:"output,omitempty"`
	X          float64         `json:"x"`
	Y          float64         `json:"y"`
	Metadata   map[string]string `json:"metadata,omitempty"`
}

// DAGEdge represents a dependency between two steps.
type DAGEdge struct {
	ID       string `json:"id"`
	SourceID string `json:"source_id"`
	TargetID string `json:"target_id"`
	Label    string `json:"label,omitempty"`
}

// DAGLayout contains the full DAG visualization data.
type DAGLayout struct {
	ExecutionID string    `json:"execution_id"`
	Nodes       []DAGNode `json:"nodes"`
	Edges       []DAGEdge `json:"edges"`
	Width       float64   `json:"width"`
	Height      float64   `json:"height"`
	CreatedAt   time.Time `json:"created_at"`
}

// StepDetail holds detailed inspection data for a single step.
type StepDetail struct {
	StepID       string                     `json:"step_id"`
	Status       DAGNodeStatus              `json:"status"`
	Input        json.RawMessage            `json:"input,omitempty"`
	Output       json.RawMessage            `json:"output,omitempty"`
	Cost         float64                    `json:"cost"`
	DurationMs   int64                      `json:"duration_ms"`
	Variables    map[string]json.RawMessage `json:"variables,omitempty"`
	Snapshots    []Snapshot                 `json:"snapshots"`
	Dependencies []string                   `json:"dependencies,omitempty"`
	Metadata     map[string]string          `json:"metadata,omitempty"`
}

// Checkpoint represents a saved execution state that can be restored.
type Checkpoint struct {
	ID          string     `json:"id"`
	ExecutionID string     `json:"execution_id"`
	StepID      string     `json:"step_id"`
	Label       string     `json:"label"`
	Snapshots   []Snapshot `json:"snapshots"`
	DebugStates []DebugState `json:"debug_states,omitempty"`
	TotalCost   float64    `json:"total_cost"`
	CreatedAt   time.Time  `json:"created_at"`
}

// CheckpointReplayResult holds the result of replaying from a checkpoint.
type CheckpointReplayResult struct {
	ID             string     `json:"id"`
	CheckpointID   string     `json:"checkpoint_id"`
	ExecutionID    string     `json:"execution_id"`
	NewExecutionID string     `json:"new_execution_id"`
	FromStepID     string     `json:"from_step_id"`
	RestoredSteps  int        `json:"restored_steps"`
	Status         string     `json:"status"`
	CreatedAt      time.Time  `json:"created_at"`
}

// ExecutionTimelineEvent represents a single event in the execution timeline.
type ExecutionTimelineEvent struct {
	Timestamp  time.Time       `json:"timestamp"`
	StepID     string          `json:"step_id"`
	Phase      string          `json:"phase"`
	Status     DAGNodeStatus   `json:"status"`
	Cost       float64         `json:"cost"`
	TotalCost  float64         `json:"total_cost"`
	ElapsedMs  int64           `json:"elapsed_ms"`
	Data       json.RawMessage `json:"data,omitempty"`
}

// ExecutionTimeline is a chronological view of all events in an execution.
type ExecutionTimeline struct {
	ExecutionID string                   `json:"execution_id"`
	Events      []ExecutionTimelineEvent `json:"events"`
	TotalCost   float64                  `json:"total_cost"`
	DurationMs  int64                    `json:"duration_ms"`
}

// StepInspector provides detailed state inspection at any point in time.
type StepInspector struct {
	mu       sync.RWMutex
	engine   *Engine
	debugger *Debugger
	logger   *slog.Logger
}

// NewStepInspector creates a new StepInspector.
func NewStepInspector(engine *Engine, debugger *Debugger, logger *slog.Logger) *StepInspector {
	return &StepInspector{
		engine:   engine,
		debugger: debugger,
		logger:   logger,
	}
}

// InspectStep returns detailed information about a specific step in an execution.
func (si *StepInspector) InspectStep(ctx context.Context, executionID, stepID string) (*StepDetail, error) {
	si.mu.RLock()
	defer si.mu.RUnlock()

	snapshots, err := si.engine.store.GetTimeline(ctx, executionID)
	if err != nil {
		return nil, fmt.Errorf("inspect step: get timeline: %w", err)
	}

	detail := &StepDetail{
		StepID:    stepID,
		Status:    DAGNodePending,
		Snapshots: make([]Snapshot, 0),
	}

	for _, snap := range snapshots {
		if snap.StepID != stepID {
			continue
		}
		detail.Snapshots = append(detail.Snapshots, snap)
		detail.Cost = snap.StepCost
		if snap.StepInput != nil {
			detail.Input = snap.StepInput
		}
		if snap.StepOutput != nil {
			detail.Output = snap.StepOutput
		}
		detail.Status = mapStepStatus(snap.StepStatus)
		if snap.Metadata != nil {
			detail.Metadata = snap.Metadata
		}
	}

	if len(detail.Snapshots) == 0 {
		return nil, fmt.Errorf("inspect step: no snapshots found for step %s", stepID)
	}

	if len(detail.Snapshots) >= 2 {
		first := detail.Snapshots[0].Timestamp
		last := detail.Snapshots[len(detail.Snapshots)-1].Timestamp
		detail.DurationMs = last.Sub(first).Milliseconds()
	}

	si.logger.Debug("inspected step", "execution_id", executionID, "step_id", stepID, "snapshot_count", len(detail.Snapshots))
	return detail, nil
}

// CheckpointManager handles creating and restoring execution checkpoints.
type CheckpointManager struct {
	mu          sync.RWMutex
	engine      *Engine
	debugger    *Debugger
	checkpoints map[string]*Checkpoint
	logger      *slog.Logger
}

// NewCheckpointManager creates a new CheckpointManager.
func NewCheckpointManager(engine *Engine, debugger *Debugger, logger *slog.Logger) *CheckpointManager {
	return &CheckpointManager{
		engine:      engine,
		debugger:    debugger,
		checkpoints: make(map[string]*Checkpoint),
		logger:      logger,
	}
}

// CreateCheckpoint saves the execution state up to and including the given step.
func (cm *CheckpointManager) CreateCheckpoint(ctx context.Context, executionID, stepID, label string) (*Checkpoint, error) {
	cm.mu.Lock()
	defer cm.mu.Unlock()

	snapshots, err := cm.engine.store.GetTimeline(ctx, executionID)
	if err != nil {
		return nil, fmt.Errorf("create checkpoint: get timeline: %w", err)
	}

	var checkpointSnapshots []Snapshot
	for _, snap := range snapshots {
		checkpointSnapshots = append(checkpointSnapshots, snap)
		if snap.StepID == stepID && snap.Phase == "after_step" {
			break
		}
	}

	if len(checkpointSnapshots) == 0 {
		return nil, fmt.Errorf("create checkpoint: no snapshots found for execution %s", executionID)
	}

	var totalCost float64
	for _, snap := range checkpointSnapshots {
		totalCost += snap.StepCost
	}

	cp := &Checkpoint{
		ID:          uuid.New().String(),
		ExecutionID: executionID,
		StepID:      stepID,
		Label:       label,
		Snapshots:   checkpointSnapshots,
		TotalCost:   totalCost,
		CreatedAt:   time.Now(),
	}

	cm.checkpoints[cp.ID] = cp
	cm.logger.Info("checkpoint created", "checkpoint_id", cp.ID, "execution_id", executionID, "step_id", stepID, "snapshot_count", len(checkpointSnapshots))
	return cp, nil
}

// GetCheckpoint retrieves a checkpoint by ID.
func (cm *CheckpointManager) GetCheckpoint(checkpointID string) (*Checkpoint, error) {
	cm.mu.RLock()
	defer cm.mu.RUnlock()

	cp, ok := cm.checkpoints[checkpointID]
	if !ok {
		return nil, fmt.Errorf("get checkpoint: checkpoint %s not found", checkpointID)
	}
	return cp, nil
}

// ListCheckpoints returns all checkpoints for an execution.
func (cm *CheckpointManager) ListCheckpoints(executionID string) []*Checkpoint {
	cm.mu.RLock()
	defer cm.mu.RUnlock()

	var result []*Checkpoint
	for _, cp := range cm.checkpoints {
		if cp.ExecutionID == executionID {
			result = append(result, cp)
		}
	}
	sort.Slice(result, func(i, j int) bool {
		return result[i].CreatedAt.Before(result[j].CreatedAt)
	})
	return result
}

// ReplayFromCheckpoint restores state from a checkpoint and creates a new execution branch.
func (cm *CheckpointManager) ReplayFromCheckpoint(ctx context.Context, checkpointID string) (*CheckpointReplayResult, error) {
	cm.mu.Lock()
	defer cm.mu.Unlock()

	cp, ok := cm.checkpoints[checkpointID]
	if !ok {
		return nil, fmt.Errorf("replay from checkpoint: checkpoint %s not found", checkpointID)
	}

	newExecID := uuid.New().String()

	for _, snap := range cp.Snapshots {
		restored := snap
		restored.ID = uuid.New().String()
		restored.ExecutionID = newExecID
		if err := cm.engine.store.SaveSnapshot(ctx, &restored); err != nil {
			return nil, fmt.Errorf("replay from checkpoint: save snapshot: %w", err)
		}
	}

	result := &CheckpointReplayResult{
		ID:             uuid.New().String(),
		CheckpointID:   checkpointID,
		ExecutionID:    cp.ExecutionID,
		NewExecutionID: newExecID,
		FromStepID:     cp.StepID,
		RestoredSteps:  len(cp.Snapshots),
		Status:         "restored",
		CreatedAt:      time.Now(),
	}

	cm.logger.Info("replayed from checkpoint",
		"checkpoint_id", checkpointID,
		"new_execution_id", newExecID,
		"restored_steps", len(cp.Snapshots),
	)
	return result, nil
}

// VisualDebugger builds visual DAG representations from execution snapshots.
type VisualDebugger struct {
	mu         sync.RWMutex
	engine     *Engine
	debugger   *Debugger
	inspector  *StepInspector
	checkpoint *CheckpointManager
	logger     *slog.Logger
}

// NewVisualDebugger creates a new VisualDebugger.
func NewVisualDebugger(engine *Engine, debugger *Debugger, logger *slog.Logger) *VisualDebugger {
	return &VisualDebugger{
		engine:     engine,
		debugger:   debugger,
		inspector:  NewStepInspector(engine, debugger, logger),
		checkpoint: NewCheckpointManager(engine, debugger, logger),
		logger:     logger,
	}
}

// Engine returns the underlying replay engine for snapshot recording.
func (vd *VisualDebugger) Engine() *Engine {
	return vd.engine
}

// BuildDAGLayout constructs a DAGLayout from the execution timeline.
func (vd *VisualDebugger) BuildDAGLayout(ctx context.Context, executionID string) (*DAGLayout, error) {
	vd.mu.RLock()
	defer vd.mu.RUnlock()

	snapshots, err := vd.engine.store.GetTimeline(ctx, executionID)
	if err != nil {
		return nil, fmt.Errorf("build dag layout: get timeline: %w", err)
	}

	if len(snapshots) == 0 {
		return nil, fmt.Errorf("build dag layout: no snapshots for execution %s", executionID)
	}

	// Group snapshots by step to build nodes.
	type stepInfo struct {
		stepID    string
		status    DAGNodeStatus
		cost      float64
		input     json.RawMessage
		output    json.RawMessage
		startedAt *time.Time
		endedAt   *time.Time
		metadata  map[string]string
		order     int
	}

	stepMap := make(map[string]*stepInfo)
	stepOrder := 0
	for _, snap := range snapshots {
		info, exists := stepMap[snap.StepID]
		if !exists {
			t := snap.Timestamp
			info = &stepInfo{
				stepID:    snap.StepID,
				startedAt: &t,
				order:     stepOrder,
			}
			stepOrder++
			stepMap[snap.StepID] = info
		}
		info.status = mapStepStatus(snap.StepStatus)
		info.cost = snap.StepCost
		if snap.StepInput != nil {
			info.input = snap.StepInput
		}
		if snap.StepOutput != nil {
			info.output = snap.StepOutput
		}
		if snap.Metadata != nil {
			info.metadata = snap.Metadata
		}
		t := snap.Timestamp
		info.endedAt = &t
	}

	// Build sorted step list for deterministic layout.
	steps := make([]*stepInfo, 0, len(stepMap))
	for _, info := range stepMap {
		steps = append(steps, info)
	}
	sort.Slice(steps, func(i, j int) bool {
		return steps[i].order < steps[j].order
	})

	const (
		nodeSpacingX = 200.0
		nodeSpacingY = 100.0
		nodesPerRow  = 4
	)

	nodes := make([]DAGNode, 0, len(steps))
	for i, info := range steps {
		var durationMs int64
		if info.startedAt != nil && info.endedAt != nil {
			durationMs = info.endedAt.Sub(*info.startedAt).Milliseconds()
		}

		col := i % nodesPerRow
		row := i / nodesPerRow

		node := DAGNode{
			ID:         uuid.New().String(),
			StepID:     info.stepID,
			Label:      info.stepID,
			Status:     info.status,
			Cost:       info.cost,
			DurationMs: durationMs,
			StartedAt:  info.startedAt,
			EndedAt:    info.endedAt,
			Input:      info.input,
			Output:     info.output,
			X:          float64(col) * nodeSpacingX,
			Y:          float64(row) * nodeSpacingY,
			Metadata:   info.metadata,
		}
		nodes = append(nodes, node)
	}

	// Build edges between consecutive steps.
	edges := make([]DAGEdge, 0)
	for i := 1; i < len(nodes); i++ {
		edge := DAGEdge{
			ID:       uuid.New().String(),
			SourceID: nodes[i-1].StepID,
			TargetID: nodes[i].StepID,
		}
		edges = append(edges, edge)
	}

	var maxX, maxY float64
	for _, n := range nodes {
		if n.X > maxX {
			maxX = n.X
		}
		if n.Y > maxY {
			maxY = n.Y
		}
	}

	layout := &DAGLayout{
		ExecutionID: executionID,
		Nodes:       nodes,
		Edges:       edges,
		Width:       maxX + nodeSpacingX,
		Height:      maxY + nodeSpacingY,
		CreatedAt:   time.Now(),
	}

	vd.logger.Debug("built DAG layout", "execution_id", executionID, "nodes", len(nodes), "edges", len(edges))
	return layout, nil
}

// InspectStep delegates to the StepInspector for detailed step inspection.
func (vd *VisualDebugger) InspectStep(ctx context.Context, executionID, stepID string) (*StepDetail, error) {
	return vd.inspector.InspectStep(ctx, executionID, stepID)
}

// CreateCheckpoint delegates to the CheckpointManager.
func (vd *VisualDebugger) CreateCheckpoint(ctx context.Context, executionID, stepID, label string) (*Checkpoint, error) {
	return vd.checkpoint.CreateCheckpoint(ctx, executionID, stepID, label)
}

// ReplayFromCheckpoint delegates to the CheckpointManager.
func (vd *VisualDebugger) ReplayFromCheckpoint(ctx context.Context, checkpointID string) (*CheckpointReplayResult, error) {
	return vd.checkpoint.ReplayFromCheckpoint(ctx, checkpointID)
}

// GetExecutionTimeline builds a chronological timeline of all events in an execution.
func (vd *VisualDebugger) GetExecutionTimeline(ctx context.Context, executionID string) (*ExecutionTimeline, error) {
	vd.mu.RLock()
	defer vd.mu.RUnlock()

	snapshots, err := vd.engine.store.GetTimeline(ctx, executionID)
	if err != nil {
		return nil, fmt.Errorf("get execution timeline: get timeline: %w", err)
	}

	if len(snapshots) == 0 {
		return nil, fmt.Errorf("get execution timeline: no snapshots for execution %s", executionID)
	}

	startTime := snapshots[0].Timestamp
	events := make([]ExecutionTimelineEvent, 0, len(snapshots))
	var totalCost float64

	for _, snap := range snapshots {
		totalCost += snap.StepCost
		event := ExecutionTimelineEvent{
			Timestamp: snap.Timestamp,
			StepID:    snap.StepID,
			Phase:     snap.Phase,
			Status:    mapStepStatus(snap.StepStatus),
			Cost:      snap.StepCost,
			TotalCost: totalCost,
			ElapsedMs: snap.Timestamp.Sub(startTime).Milliseconds(),
		}
		if snap.StepOutput != nil {
			event.Data = snap.StepOutput
		}
		events = append(events, event)
	}

	lastTime := snapshots[len(snapshots)-1].Timestamp
	timeline := &ExecutionTimeline{
		ExecutionID: executionID,
		Events:      events,
		TotalCost:   totalCost,
		DurationMs:  lastTime.Sub(startTime).Milliseconds(),
	}

	vd.logger.Debug("built execution timeline", "execution_id", executionID, "event_count", len(events))
	return timeline, nil
}

// mapStepStatus converts a snapshot step status string to a DAGNodeStatus.
func mapStepStatus(status string) DAGNodeStatus {
	switch status {
	case "completed", "success":
		return DAGNodeCompleted
	case "running", "in_progress":
		return DAGNodeRunning
	case "failed", "error":
		return DAGNodeFailed
	case "skipped":
		return DAGNodeSkipped
	default:
		return DAGNodePending
	}
}
