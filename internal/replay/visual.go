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

// Debugger returns the underlying debugger for breakpoints and state inspection.
func (vd *VisualDebugger) Debugger() *Debugger {
	return vd.debugger
}

// CheckpointMgr returns the underlying checkpoint manager.
func (vd *VisualDebugger) CheckpointMgr() *CheckpointManager {
	return vd.checkpoint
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


