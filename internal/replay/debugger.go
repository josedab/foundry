// Package replay - Real-time debugging with breakpoints, time-travel replay,
// state inspection, collaborative sessions, and delta compression.
package replay

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/google/uuid"
)

// Breakpoint defines a debugging breakpoint on a step.
type Breakpoint struct {
	ID           string                 `json:"id"`
	StepID       string                 `json:"step_id"`
	Type         string                 `json:"type"` // step_entry, step_exit, conditional
	Condition    *BreakpointCondition   `json:"condition,omitempty"`
	Enabled      bool                   `json:"enabled"`
	HitCount     int                    `json:"hit_count"`
	CreatedAt    time.Time              `json:"created_at"`
}

// BreakpointCondition defines when a conditional breakpoint triggers.
type BreakpointCondition struct {
	Type      string  `json:"type"` // cost_exceeds, duration_exceeds, output_contains
	CostLimit float64 `json:"cost_limit,omitempty"`
	DurationMs int64  `json:"duration_ms,omitempty"`
	Pattern   string  `json:"pattern,omitempty"`
}

// DebugState captures the full state at a breakpoint hit.
type DebugState struct {
	ID            string                 `json:"id"`
	ExecutionID   string                 `json:"execution_id"`
	StepID        string                 `json:"step_id"`
	BreakpointID  string                 `json:"breakpoint_id"`
	Variables     map[string]json.RawMessage `json:"variables"`
	StepInput     json.RawMessage        `json:"step_input,omitempty"`
	StepOutput    json.RawMessage        `json:"step_output,omitempty"`
	TotalCost     float64                `json:"total_cost"`
	ElapsedMs     int64                  `json:"elapsed_ms"`
	StepStatuses  map[string]string      `json:"step_statuses"`
	Timestamp     time.Time              `json:"timestamp"`
}

// StateDiff represents the difference between two debug states.
type StateDiff struct {
	FromStateID string                    `json:"from_state_id"`
	ToStateID   string                    `json:"to_state_id"`
	Changes     map[string]VariableChange `json:"changes"`
	CostDelta   float64                   `json:"cost_delta"`
	TimeDelta   int64                     `json:"time_delta_ms"`
}

// VariableChange tracks a single variable change between states.
type VariableChange struct {
	Key      string          `json:"key"`
	OldValue json.RawMessage `json:"old_value,omitempty"`
	NewValue json.RawMessage `json:"new_value"`
	Type     string          `json:"type"` // added, modified, removed
}

// CollaborativeSession enables shared debugging via URL.
type CollaborativeSession struct {
	ID           string              `json:"id"`
	ExecutionID  string              `json:"execution_id"`
	ShareToken   string              `json:"share_token"`
	CreatedBy    string              `json:"created_by"`
	Participants []SessionParticipant `json:"participants"`
	Annotations  []Annotation        `json:"annotations"`
	States       []DebugState        `json:"states"`
	Active       bool                `json:"active"`
	CreatedAt    time.Time           `json:"created_at"`
	ExpiresAt    time.Time           `json:"expires_at"`
}

// SessionParticipant tracks a participant in a collaborative session.
type SessionParticipant struct {
	UserID   string    `json:"user_id"`
	Name     string    `json:"name"`
	Cursor   string    `json:"cursor,omitempty"` // current step being viewed
	JoinedAt time.Time `json:"joined_at"`
}

// Annotation is a user comment on a specific state in the debug session.
type Annotation struct {
	ID        string    `json:"id"`
	UserID    string    `json:"user_id"`
	StateID   string    `json:"state_id"`
	StepID    string    `json:"step_id"`
	Content   string    `json:"content"`
	CreatedAt time.Time `json:"created_at"`
}

// TimeTravelScrubber provides scrubber UI data for walking through execution history.
type TimeTravelScrubber struct {
	ExecutionID string         `json:"execution_id"`
	TotalSteps  int            `json:"total_steps"`
	CurrentIdx  int            `json:"current_index"`
	States      []ScrubberMark `json:"states"`
}

// ScrubberMark is a point on the time-travel scrubber timeline.
type ScrubberMark struct {
	Index     int       `json:"index"`
	StepID    string    `json:"step_id"`
	StepName  string    `json:"step_name"`
	Phase     string    `json:"phase"`
	Status    string    `json:"status"`
	CostUSD   float64   `json:"cost_usd"`
	Timestamp time.Time `json:"timestamp"`
}

// Debugger manages breakpoints, state inspection, and collaborative sessions.
type Debugger struct {
	mu          sync.RWMutex
	breakpoints map[string]map[string]*Breakpoint // executionID → stepID → breakpoint
	states      map[string][]DebugState           // executionID → states
	sessions    map[string]*CollaborativeSession   // sessionID → session
	byToken     map[string]string                  // shareToken → sessionID
	logger      *slog.Logger
}

// NewDebugger creates a new debugger.
func NewDebugger(logger *slog.Logger) *Debugger {
	return &Debugger{
		breakpoints: make(map[string]map[string]*Breakpoint),
		states:      make(map[string][]DebugState),
		sessions:    make(map[string]*CollaborativeSession),
		byToken:     make(map[string]string),
		logger:      logger,
	}
}

// SetBreakpoint sets a breakpoint on a step in an execution.
func (d *Debugger) SetBreakpoint(executionID string, bp *Breakpoint) error {
	if bp.StepID == "" {
		return fmt.Errorf("step_id is required")
	}
	if bp.ID == "" {
		bp.ID = uuid.New().String()
	}
	if bp.Type == "" {
		bp.Type = "step_entry"
	}
	bp.Enabled = true
	bp.CreatedAt = time.Now().UTC()

	d.mu.Lock()
	defer d.mu.Unlock()

	if d.breakpoints[executionID] == nil {
		d.breakpoints[executionID] = make(map[string]*Breakpoint)
	}
	d.breakpoints[executionID][bp.StepID] = bp
	return nil
}

// RemoveBreakpoint removes a breakpoint.
func (d *Debugger) RemoveBreakpoint(executionID, stepID string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if bps, ok := d.breakpoints[executionID]; ok {
		delete(bps, stepID)
	}
}

// ListBreakpoints returns all breakpoints for an execution.
func (d *Debugger) ListBreakpoints(executionID string) []*Breakpoint {
	d.mu.RLock()
	defer d.mu.RUnlock()
	var result []*Breakpoint
	for _, bp := range d.breakpoints[executionID] {
		result = append(result, bp)
	}
	return result
}

// CheckBreakpoint checks if a breakpoint should trigger.
func (d *Debugger) CheckBreakpoint(executionID, stepID string, cost float64, durationMs int64) (*Breakpoint, bool) {
	d.mu.Lock()
	defer d.mu.Unlock()

	bps, ok := d.breakpoints[executionID]
	if !ok {
		return nil, false
	}

	bp, ok := bps[stepID]
	if !ok || !bp.Enabled {
		return nil, false
	}

	if bp.Condition != nil {
		switch bp.Condition.Type {
		case "cost_exceeds":
			if cost < bp.Condition.CostLimit {
				return nil, false
			}
		case "duration_exceeds":
			if durationMs < bp.Condition.DurationMs {
				return nil, false
			}
		}
	}

	bp.HitCount++
	return bp, true
}

// CaptureState captures the current debug state.
func (d *Debugger) CaptureState(state DebugState) {
	if state.ID == "" {
		state.ID = uuid.New().String()
	}
	if state.Timestamp.IsZero() {
		state.Timestamp = time.Now().UTC()
	}

	d.mu.Lock()
	defer d.mu.Unlock()
	d.states[state.ExecutionID] = append(d.states[state.ExecutionID], state)
}

// GetStates returns all captured states for an execution.
func (d *Debugger) GetStates(executionID string) []DebugState {
	d.mu.RLock()
	defer d.mu.RUnlock()
	states := d.states[executionID]
	result := make([]DebugState, len(states))
	copy(result, states)
	return result
}

// ComputeDiff computes the difference between two states.
func (d *Debugger) ComputeDiff(executionID string, fromIdx, toIdx int) (*StateDiff, error) {
	d.mu.RLock()
	defer d.mu.RUnlock()

	states := d.states[executionID]
	if fromIdx < 0 || fromIdx >= len(states) || toIdx < 0 || toIdx >= len(states) {
		return nil, fmt.Errorf("invalid state indices")
	}

	from := states[fromIdx]
	to := states[toIdx]

	diff := &StateDiff{
		FromStateID: from.ID,
		ToStateID:   to.ID,
		Changes:     make(map[string]VariableChange),
		CostDelta:   to.TotalCost - from.TotalCost,
		TimeDelta:   to.ElapsedMs - from.ElapsedMs,
	}

	// Detect added/modified variables
	for key, newVal := range to.Variables {
		if oldVal, exists := from.Variables[key]; exists {
			if string(oldVal) != string(newVal) {
				diff.Changes[key] = VariableChange{
					Key: key, OldValue: oldVal, NewValue: newVal, Type: "modified",
				}
			}
		} else {
			diff.Changes[key] = VariableChange{
				Key: key, NewValue: newVal, Type: "added",
			}
		}
	}

	// Detect removed variables
	for key, oldVal := range from.Variables {
		if _, exists := to.Variables[key]; !exists {
			diff.Changes[key] = VariableChange{
				Key: key, OldValue: oldVal, Type: "removed",
			}
		}
	}

	return diff, nil
}

// BuildScrubber generates time-travel scrubber data from snapshots.
func (d *Debugger) BuildScrubber(executionID string) *TimeTravelScrubber {
	d.mu.RLock()
	defer d.mu.RUnlock()

	states := d.states[executionID]
	scrubber := &TimeTravelScrubber{
		ExecutionID: executionID,
		TotalSteps:  len(states),
		States:      make([]ScrubberMark, len(states)),
	}

	for i, s := range states {
		scrubber.States[i] = ScrubberMark{
			Index:     i,
			StepID:    s.StepID,
			Phase:     "captured",
			CostUSD:   s.TotalCost,
			Timestamp: s.Timestamp,
		}
	}

	return scrubber
}

// CreateCollaborativeSession creates a shareable debug session.
func (d *Debugger) CreateCollaborativeSession(executionID, userID string, ttl time.Duration) (*CollaborativeSession, error) {
	if ttl <= 0 {
		ttl = 24 * time.Hour
	}

	session := &CollaborativeSession{
		ID:          uuid.New().String(),
		ExecutionID: executionID,
		ShareToken:  uuid.New().String(),
		CreatedBy:   userID,
		Participants: []SessionParticipant{
			{UserID: userID, Name: userID, JoinedAt: time.Now().UTC()},
		},
		Active:    true,
		CreatedAt: time.Now().UTC(),
		ExpiresAt: time.Now().Add(ttl),
	}

	d.mu.Lock()
	// Copy states to session
	if states, ok := d.states[executionID]; ok {
		session.States = make([]DebugState, len(states))
		copy(session.States, states)
	}
	d.sessions[session.ID] = session
	d.byToken[session.ShareToken] = session.ID
	d.mu.Unlock()

	d.logger.Info("collaborative session created",
		slog.String("session_id", session.ID),
		slog.String("execution_id", executionID))
	return session, nil
}

// JoinSession joins a collaborative session via share token.
func (d *Debugger) JoinSession(shareToken, userID, name string) (*CollaborativeSession, error) {
	d.mu.Lock()
	defer d.mu.Unlock()

	sessionID, ok := d.byToken[shareToken]
	if !ok {
		return nil, fmt.Errorf("invalid share token")
	}
	session := d.sessions[sessionID]
	if session == nil || !session.Active {
		return nil, fmt.Errorf("session is no longer active")
	}
	if time.Now().After(session.ExpiresAt) {
		session.Active = false
		return nil, fmt.Errorf("session has expired")
	}

	session.Participants = append(session.Participants, SessionParticipant{
		UserID: userID, Name: name, JoinedAt: time.Now().UTC(),
	})

	return session, nil
}

// AddAnnotation adds an annotation to a debug session.
func (d *Debugger) AddAnnotation(sessionID, userID, stateID, stepID, content string) (*Annotation, error) {
	d.mu.Lock()
	defer d.mu.Unlock()

	session, ok := d.sessions[sessionID]
	if !ok {
		return nil, fmt.Errorf("session %s not found", sessionID)
	}

	annotation := Annotation{
		ID:        uuid.New().String(),
		UserID:    userID,
		StateID:   stateID,
		StepID:    stepID,
		Content:   content,
		CreatedAt: time.Now().UTC(),
	}
	session.Annotations = append(session.Annotations, annotation)
	return &annotation, nil
}

// GetSession returns a collaborative session.
func (d *Debugger) GetSession(sessionID string) (*CollaborativeSession, error) {
	d.mu.RLock()
	defer d.mu.RUnlock()
	session, ok := d.sessions[sessionID]
	if !ok {
		return nil, fmt.Errorf("session %s not found", sessionID)
	}
	return session, nil
}

// UpdateCursor updates a participant's cursor position.
func (d *Debugger) UpdateCursor(sessionID, userID, stepID string) error {
	d.mu.Lock()
	defer d.mu.Unlock()

	session, ok := d.sessions[sessionID]
	if !ok {
		return fmt.Errorf("session %s not found", sessionID)
	}

	for i, p := range session.Participants {
		if p.UserID == userID {
			session.Participants[i].Cursor = stepID
			return nil
		}
	}
	return fmt.Errorf("participant %s not found", userID)
}

// DeltaCompressor compresses state snapshots using delta encoding.
type DeltaCompressor struct {
	mu       sync.Mutex
	baseline map[string]*DebugState // executionID → baseline state
}

// NewDeltaCompressor creates a new delta compressor.
func NewDeltaCompressor() *DeltaCompressor {
	return &DeltaCompressor{
		baseline: make(map[string]*DebugState),
	}
}

// Compress computes a delta from baseline and returns only changed fields.
func (dc *DeltaCompressor) Compress(state DebugState) (json.RawMessage, error) {
	dc.mu.Lock()
	defer dc.mu.Unlock()

	baseline, exists := dc.baseline[state.ExecutionID]
	if !exists {
		dc.baseline[state.ExecutionID] = &state
		return json.Marshal(state)
	}

	delta := map[string]interface{}{
		"id":           state.ID,
		"execution_id": state.ExecutionID,
		"step_id":      state.StepID,
		"timestamp":    state.Timestamp,
		"type":         "delta",
	}

	if state.TotalCost != baseline.TotalCost {
		delta["total_cost"] = state.TotalCost
	}
	if state.ElapsedMs != baseline.ElapsedMs {
		delta["elapsed_ms"] = state.ElapsedMs
	}

	changedVars := make(map[string]json.RawMessage)
	for k, v := range state.Variables {
		if bv, ok := baseline.Variables[k]; !ok || string(bv) != string(v) {
			changedVars[k] = v
		}
	}
	if len(changedVars) > 0 {
		delta["variables"] = changedVars
	}

	dc.baseline[state.ExecutionID] = &state
	return json.Marshal(delta)
}

// InstrumentationConfig controls opt-in instrumentation.
type InstrumentationConfig struct {
	CaptureInputs  bool `json:"capture_inputs"`
	CaptureOutputs bool `json:"capture_outputs"`
	CaptureVars    bool `json:"capture_variables"`
	MaxStateSize   int  `json:"max_state_size_bytes"`
	SampleRate     float64 `json:"sample_rate"` // 0-1
}

// DefaultInstrumentationConfig returns sensible defaults.
func DefaultInstrumentationConfig() InstrumentationConfig {
	return InstrumentationConfig{
		CaptureInputs:  true,
		CaptureOutputs: true,
		CaptureVars:    true,
		MaxStateSize:   65536,
		SampleRate:     1.0,
	}
}
