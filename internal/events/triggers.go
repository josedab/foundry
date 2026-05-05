package events

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/google/uuid"
)

// TriggerType classifies the source of a workflow trigger.
type TriggerType string

const (
	TriggerWebhook  TriggerType = "webhook"
	TriggerQueue    TriggerType = "queue"
	TriggerSchedule TriggerType = "schedule"
	TriggerEventType TriggerType = "event"
)

// TriggerStatus represents the processing status of a trigger event.
type TriggerStatus string

const (
	TriggerStatusPending   TriggerStatus = "pending"
	TriggerStatusProcessed TriggerStatus = "processed"
	TriggerStatusFailed    TriggerStatus = "failed"
	TriggerStatusDLQ       TriggerStatus = "dlq"
)

// BatchConfig configures event batching for a trigger.
type BatchConfig struct {
	MaxSize int           `json:"max_size"`
	MaxWait time.Duration `json:"max_wait"`
	Enabled bool          `json:"enabled"`
}

// DeadLetterConfig configures dead letter queue behavior for failed triggers.
type DeadLetterConfig struct {
	MaxRetries int           `json:"max_retries"`
	RetryDelay time.Duration `json:"retry_delay"`
	DLQTopic   string        `json:"dlq_topic"`
}

// TriggerConfig defines a trigger that can start a workflow execution.
type TriggerConfig struct {
	Source              TriggerType      `json:"source"`
	WorkflowID          string           `json:"workflow_id"`
	Filter              string           `json:"filter,omitempty"` // JSONPath filter
	BatchConfig         *BatchConfig     `json:"batch_config,omitempty"`
	DeduplicationWindow time.Duration    `json:"deduplication_window,omitempty"`
	DeadLetter          *DeadLetterConfig `json:"dead_letter,omitempty"`
}

// Trigger is a registered trigger with its configuration and metadata.
type Trigger struct {
	ID        string        `json:"id"`
	Config    TriggerConfig `json:"config"`
	Active    bool          `json:"active"`
	CreatedAt time.Time     `json:"created_at"`
}

// TriggerEvent records a trigger occurrence.
type TriggerEvent struct {
	ID        string          `json:"id"`
	TriggerID string          `json:"trigger_id"`
	Source    string          `json:"source"`
	Payload   json.RawMessage `json:"payload"`
	Status    TriggerStatus   `json:"status"`
	Attempts  int             `json:"attempts"`
	Error     string          `json:"error,omitempty"`
	CreatedAt time.Time       `json:"created_at"`
}

// TriggerStats holds aggregate statistics for triggers.
type TriggerStats struct {
	TotalEvents    int     `json:"total_events"`
	SuccessCount   int     `json:"success_count"`
	FailCount      int     `json:"fail_count"`
	DLQCount       int     `json:"dlq_count"`
	SuccessRate    float64 `json:"success_rate"`
	AvgAttempts    float64 `json:"avg_attempts"`
}

const maxTriggerEventLog = 10000

// TriggerManager manages triggers for workflow execution.
type TriggerManager struct {
	mu          sync.RWMutex
	triggers    map[string]*Trigger
	events      []TriggerEvent
	dedup       map[string]time.Time // content hash → last seen
	batchQueues map[string][]json.RawMessage
	batchTimers map[string]*time.Timer
	onExecute   func(ctx context.Context, workflowID string, input json.RawMessage) error
	logger      *slog.Logger
	stopCh      chan struct{}
}

// NewTriggerManager creates a new TriggerManager.
func NewTriggerManager(logger *slog.Logger) *TriggerManager {
	return &TriggerManager{
		triggers:    make(map[string]*Trigger),
		events:      make([]TriggerEvent, 0),
		dedup:       make(map[string]time.Time),
		batchQueues: make(map[string][]json.RawMessage),
		batchTimers: make(map[string]*time.Timer),
		logger:      logger,
		stopCh:      make(chan struct{}),
	}
}

// SetExecutionCallback sets the callback invoked when a trigger fires a workflow.
func (tm *TriggerManager) SetExecutionCallback(fn func(ctx context.Context, workflowID string, input json.RawMessage) error) {
	tm.mu.Lock()
	defer tm.mu.Unlock()
	tm.onExecute = fn
}

// RegisterTrigger registers a new trigger configuration.
func (tm *TriggerManager) RegisterTrigger(config TriggerConfig) (*Trigger, error) {
	if config.WorkflowID == "" {
		return nil, fmt.Errorf("registering trigger: workflow_id is required")
	}
	if config.Source == "" {
		return nil, fmt.Errorf("registering trigger: source is required")
	}

	t := &Trigger{
		ID:        uuid.New().String(),
		Config:    config,
		Active:    true,
		CreatedAt: time.Now().UTC(),
	}

	tm.mu.Lock()
	tm.triggers[t.ID] = t
	tm.mu.Unlock()

	tm.logger.Info("trigger registered",
		slog.String("id", t.ID),
		slog.String("source", string(config.Source)),
		slog.String("workflow_id", config.WorkflowID))
	return t, nil
}

// ListTriggers returns all registered triggers.
func (tm *TriggerManager) ListTriggers() []*Trigger {
	tm.mu.RLock()
	defer tm.mu.RUnlock()

	result := make([]*Trigger, 0, len(tm.triggers))
	for _, t := range tm.triggers {
		result = append(result, t)
	}
	return result
}

// GetTrigger returns a trigger by ID.
func (tm *TriggerManager) GetTrigger(id string) (*Trigger, error) {
	tm.mu.RLock()
	defer tm.mu.RUnlock()

	t, ok := tm.triggers[id]
	if !ok {
		return nil, fmt.Errorf("trigger %s not found", id)
	}
	return t, nil
}

// RemoveTrigger removes a trigger by ID.
func (tm *TriggerManager) RemoveTrigger(id string) error {
	tm.mu.Lock()
	defer tm.mu.Unlock()

	if _, ok := tm.triggers[id]; !ok {
		return fmt.Errorf("removing trigger: trigger %s not found", id)
	}

	if timer, ok := tm.batchTimers[id]; ok {
		timer.Stop()
		delete(tm.batchTimers, id)
	}
	delete(tm.batchQueues, id)
	delete(tm.triggers, id)

	tm.logger.Info("trigger removed", slog.String("id", id))
	return nil
}

// ProcessEvent processes an incoming event, matching it against registered triggers.
func (tm *TriggerManager) ProcessEvent(source string, payload json.RawMessage, headers map[string]string) (*TriggerEvent, error) {
	tm.mu.RLock()
	var matched *Trigger
	for _, t := range tm.triggers {
		if !t.Active {
			continue
		}
		if string(t.Config.Source) == source {
			matched = t
			break
		}
	}
	if matched == nil {
		tm.mu.RUnlock()
		return nil, fmt.Errorf("processing event: no active trigger for source %q", source)
	}
	// Snapshot the config and ID under the read lock to avoid races
	// with concurrent RemoveTrigger calls.
	triggerCopy := *matched
	tm.mu.RUnlock()

	// Apply filter if configured
	if triggerCopy.Config.Filter != "" {
		if !tm.matchFilter(payload, triggerCopy.Config.Filter) {
			return nil, fmt.Errorf("processing event: payload does not match filter %q", triggerCopy.Config.Filter)
		}
	}

	// Deduplication check
	if triggerCopy.Config.DeduplicationWindow > 0 {
		hash := tm.contentHash(payload)
		tm.mu.Lock()
		if lastSeen, ok := tm.dedup[hash]; ok {
			if time.Since(lastSeen) < triggerCopy.Config.DeduplicationWindow {
				tm.mu.Unlock()
				return nil, fmt.Errorf("processing event: duplicate event within deduplication window")
			}
		}
		tm.dedup[hash] = time.Now()
		tm.mu.Unlock()
	}

	// Batching
	if triggerCopy.Config.BatchConfig != nil && triggerCopy.Config.BatchConfig.Enabled {
		return tm.addToBatch(&triggerCopy, payload)
	}

	return tm.executeTriggered(&triggerCopy, payload)
}

// addToBatch adds a payload to the batch queue for the trigger.
func (tm *TriggerManager) addToBatch(trigger *Trigger, payload json.RawMessage) (*TriggerEvent, error) {
	tm.mu.Lock()
	defer tm.mu.Unlock()

	tm.batchQueues[trigger.ID] = append(tm.batchQueues[trigger.ID], payload)

	if len(tm.batchQueues[trigger.ID]) >= trigger.Config.BatchConfig.MaxSize {
		return tm.flushBatchLocked(trigger)
	}

	// Start timer if not already running
	if _, ok := tm.batchTimers[trigger.ID]; !ok {
		triggerID := trigger.ID
		tm.batchTimers[trigger.ID] = time.AfterFunc(trigger.Config.BatchConfig.MaxWait, func() {
			tm.mu.Lock()
			defer tm.mu.Unlock()
			t, ok := tm.triggers[triggerID]
			if !ok {
				return
			}
			if _, err := tm.flushBatchLocked(t); err != nil {
				tm.logger.Warn("failed to flush batch", slog.String("trigger_id", triggerID), slog.String("error", err.Error()))
			}
		})
	}

	evt := &TriggerEvent{
		ID:        uuid.New().String(),
		TriggerID: trigger.ID,
		Source:    string(trigger.Config.Source),
		Payload:   payload,
		Status:    TriggerStatusPending,
		CreatedAt: time.Now().UTC(),
	}
	tm.recordEventLocked(evt)
	return evt, nil
}

// flushBatchLocked flushes the batch queue for a trigger. Must be called with mu held.
func (tm *TriggerManager) flushBatchLocked(trigger *Trigger) (*TriggerEvent, error) {
	items := tm.batchQueues[trigger.ID]
	delete(tm.batchQueues, trigger.ID)
	if timer, ok := tm.batchTimers[trigger.ID]; ok {
		timer.Stop()
		delete(tm.batchTimers, trigger.ID)
	}

	if len(items) == 0 {
		return nil, nil
	}

	batchPayload, err := json.Marshal(items)
	if err != nil {
		return nil, fmt.Errorf("flushing batch: %w", err)
	}

	exec := tm.onExecute
	evt := &TriggerEvent{
		ID:        uuid.New().String(),
		TriggerID: trigger.ID,
		Source:    string(trigger.Config.Source),
		Payload:   batchPayload,
		Status:    TriggerStatusProcessed,
		Attempts:  1,
		CreatedAt: time.Now().UTC(),
	}

	if exec != nil {
		if err := exec(context.Background(), trigger.Config.WorkflowID, batchPayload); err != nil {
			evt.Status = TriggerStatusFailed
			evt.Error = err.Error()
			tm.handleFailureLocked(trigger, evt)
		}
	}

	tm.recordEventLocked(evt)
	return evt, nil
}

// executeTriggered executes a matched trigger immediately.
func (tm *TriggerManager) executeTriggered(trigger *Trigger, payload json.RawMessage) (*TriggerEvent, error) {
	tm.mu.RLock()
	exec := tm.onExecute
	tm.mu.RUnlock()

	evt := &TriggerEvent{
		ID:        uuid.New().String(),
		TriggerID: trigger.ID,
		Source:    string(trigger.Config.Source),
		Payload:   payload,
		Status:    TriggerStatusProcessed,
		Attempts:  1,
		CreatedAt: time.Now().UTC(),
	}

	if exec != nil {
		if err := exec(context.Background(), trigger.Config.WorkflowID, payload); err != nil {
			evt.Status = TriggerStatusFailed
			evt.Error = err.Error()
			tm.mu.Lock()
			tm.handleFailureLocked(trigger, evt)
			tm.mu.Unlock()
		}
	}

	tm.mu.Lock()
	tm.recordEventLocked(evt)
	tm.mu.Unlock()

	return evt, nil
}

// handleFailureLocked handles a failed trigger event with dead letter queue logic. Must hold mu.
func (tm *TriggerManager) handleFailureLocked(trigger *Trigger, evt *TriggerEvent) {
	dlc := trigger.Config.DeadLetter
	if dlc == nil {
		return
	}
	if evt.Attempts >= dlc.MaxRetries {
		evt.Status = TriggerStatusDLQ
		tm.logger.Warn("trigger event moved to DLQ",
			slog.String("event_id", evt.ID),
			slog.String("trigger_id", trigger.ID),
			slog.Int("attempts", evt.Attempts))
	}
}

// matchFilter applies a simple JSONPath-like key filter on the payload.
func (tm *TriggerManager) matchFilter(payload json.RawMessage, filter string) bool {
	var data map[string]json.RawMessage
	if err := json.Unmarshal(payload, &data); err != nil {
		return false
	}
	_, ok := data[filter]
	return ok
}

// contentHash returns a SHA-256 hash of the payload for deduplication.
func (tm *TriggerManager) contentHash(payload json.RawMessage) string {
	h := sha256.Sum256(payload)
	return hex.EncodeToString(h[:])
}

// recordEventLocked appends an event to the log. Must hold mu.
func (tm *TriggerManager) recordEventLocked(evt *TriggerEvent) {
	if len(tm.events) >= maxTriggerEventLog {
		tm.events = tm.events[1:]
	}
	tm.events = append(tm.events, *evt)
}

// GetEvents returns the trigger event history.
func (tm *TriggerManager) GetEvents() []TriggerEvent {
	tm.mu.RLock()
	defer tm.mu.RUnlock()
	result := make([]TriggerEvent, len(tm.events))
	copy(result, tm.events)
	return result
}

// GetEventsByTrigger returns events filtered by trigger ID.
func (tm *TriggerManager) GetEventsByTrigger(triggerID string) []TriggerEvent {
	tm.mu.RLock()
	defer tm.mu.RUnlock()

	var result []TriggerEvent
	for _, e := range tm.events {
		if e.TriggerID == triggerID {
			result = append(result, e)
		}
	}
	return result
}

// GetDLQEvents returns all events in dead letter queue status.
func (tm *TriggerManager) GetDLQEvents() []TriggerEvent {
	tm.mu.RLock()
	defer tm.mu.RUnlock()

	var result []TriggerEvent
	for _, e := range tm.events {
		if e.Status == TriggerStatusDLQ {
			result = append(result, e)
		}
	}
	return result
}

// RetryDLQEvent retries a dead letter queue event by ID.
func (tm *TriggerManager) RetryDLQEvent(eventID string) (*TriggerEvent, error) {
	tm.mu.Lock()
	defer tm.mu.Unlock()

	for i, e := range tm.events {
		if e.ID == eventID && e.Status == TriggerStatusDLQ {
			trigger, ok := tm.triggers[e.TriggerID]
			if !ok {
				return nil, fmt.Errorf("retrying DLQ event: trigger %s not found", e.TriggerID)
			}

			e.Attempts++
			exec := tm.onExecute
			if exec != nil {
				if err := exec(context.Background(), trigger.Config.WorkflowID, e.Payload); err != nil {
					e.Error = err.Error()
					tm.handleFailureLocked(trigger, &e)
				} else {
					e.Status = TriggerStatusProcessed
					e.Error = ""
				}
			}
			tm.events[i] = e
			return &e, nil
		}
	}
	return nil, fmt.Errorf("retrying DLQ event: event %s not found in DLQ", eventID)
}

// GetStats returns aggregate trigger statistics.
func (tm *TriggerManager) GetStats() TriggerStats {
	tm.mu.RLock()
	defer tm.mu.RUnlock()

	stats := TriggerStats{}
	totalAttempts := 0
	for _, e := range tm.events {
		stats.TotalEvents++
		totalAttempts += e.Attempts
		switch e.Status {
		case TriggerStatusProcessed:
			stats.SuccessCount++
		case TriggerStatusFailed:
			stats.FailCount++
		case TriggerStatusDLQ:
			stats.DLQCount++
		}
	}
	if stats.TotalEvents > 0 {
		stats.SuccessRate = float64(stats.SuccessCount) / float64(stats.TotalEvents)
		stats.AvgAttempts = float64(totalAttempts) / float64(stats.TotalEvents)
	}
	return stats
}

// Stop cleans up background resources.
func (tm *TriggerManager) Stop() {
	tm.mu.Lock()
	defer tm.mu.Unlock()
	for id, timer := range tm.batchTimers {
		timer.Stop()
		delete(tm.batchTimers, id)
	}
}
