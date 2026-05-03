// Package events provides an in-memory pub/sub event bus for real-time
// workflow execution event streaming via SSE.
package events

import (
	"encoding/json"
	"sync"
	"time"
)

// EventType classifies execution events.
type EventType string

const (
	EventStepStarted   EventType = "step.started"
	EventStepCompleted EventType = "step.completed"
	EventStepFailed    EventType = "step.failed"
	EventStepSuspended EventType = "step.suspended"
	EventExecStarted   EventType = "execution.started"
	EventExecCompleted EventType = "execution.completed"
	EventExecFailed    EventType = "execution.failed"
	EventExecSuspended EventType = "execution.suspended"
	EventExecCancelled EventType = "execution.cancelled"
	EventCostUpdate    EventType = "cost.update"
	EventStreamChunk   EventType = "stream.chunk"
	EventStreamStart   EventType = "stream.start"
	EventStreamEnd     EventType = "stream.end"
)

// Event represents a workflow execution event.
type Event struct {
	ID          string          `json:"id"`
	Type        EventType       `json:"type"`
	ExecutionID string          `json:"execution_id"`
	StepID      string          `json:"step_id,omitempty"`
	Data        json.RawMessage `json:"data,omitempty"`
	CostUSD     float64         `json:"cost_usd,omitempty"`
	Timestamp   time.Time       `json:"timestamp"`
}

// Bus is an in-memory pub/sub event bus with per-execution channels.
type Bus struct {
	mu             sync.RWMutex
	subscribers    map[string][]chan Event // executionID → list of subscriber channels
	globalSubs     []chan Event            // subscribers to all events
	closedChans    map[chan Event]struct{} // tracks already-closed channels
	bufferSize     int
	maxSubscribers int // max subscribers per execution ID
}

// DefaultMaxSubscribers is the default maximum number of subscribers per execution ID.
const DefaultMaxSubscribers = 100

// NewBus creates a new event bus.
func NewBus(bufferSize int) *Bus {
	if bufferSize <= 0 {
		bufferSize = 256
	}
	return &Bus{
		subscribers:    make(map[string][]chan Event),
		closedChans:    make(map[chan Event]struct{}),
		bufferSize:     bufferSize,
		maxSubscribers: DefaultMaxSubscribers,
	}
}

// Publish sends an event to all subscribers for the given execution and global subscribers.
func (b *Bus) Publish(event Event) {
	if event.Timestamp.IsZero() {
		event.Timestamp = time.Now().UTC()
	}

	b.mu.RLock()
	defer b.mu.RUnlock()

	// Per-execution subscribers
	if subs, ok := b.subscribers[event.ExecutionID]; ok {
		for _, ch := range subs {
			select {
			case ch <- event:
			default:
				// Drop event if subscriber is too slow
			}
		}
	}

	// Global subscribers
	for _, ch := range b.globalSubs {
		select {
		case ch <- event:
		default:
		}
	}
}

// Subscribe returns a channel that receives events for the given execution.
// Call Unsubscribe when done to clean up.
// Returns nil if the maximum subscriber limit has been reached.
func (b *Bus) Subscribe(executionID string) chan Event {
	b.mu.Lock()
	defer b.mu.Unlock()
	if len(b.subscribers[executionID]) >= b.maxSubscribers {
		return nil
	}
	ch := make(chan Event, b.bufferSize)
	b.subscribers[executionID] = append(b.subscribers[executionID], ch)
	return ch
}

// SubscribeAll returns a channel that receives all events.
func (b *Bus) SubscribeAll() chan Event {
	b.mu.Lock()
	defer b.mu.Unlock()
	ch := make(chan Event, b.bufferSize)
	b.globalSubs = append(b.globalSubs, ch)
	return ch
}

// safeClose closes a channel only if it hasn't been closed already.
// Must be called while holding b.mu.
func (b *Bus) safeClose(ch chan Event) {
	if _, closed := b.closedChans[ch]; closed {
		return
	}
	close(ch)
	b.closedChans[ch] = struct{}{}
}

// Unsubscribe removes a channel from the subscriber list.
func (b *Bus) Unsubscribe(executionID string, ch chan Event) {
	b.mu.Lock()
	defer b.mu.Unlock()
	subs := b.subscribers[executionID]
	for i, sub := range subs {
		if sub == ch {
			b.subscribers[executionID] = append(subs[:i], subs[i+1:]...)
			b.safeClose(ch)
			return
		}
	}
}

// UnsubscribeAll removes a global subscriber channel.
func (b *Bus) UnsubscribeAll(ch chan Event) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for i, sub := range b.globalSubs {
		if sub == ch {
			b.globalSubs = append(b.globalSubs[:i], b.globalSubs[i+1:]...)
			b.safeClose(ch)
			return
		}
	}
}

// Cleanup removes all subscribers for an execution.
func (b *Bus) Cleanup(executionID string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if subs, ok := b.subscribers[executionID]; ok {
		for _, ch := range subs {
			b.safeClose(ch)
		}
		delete(b.subscribers, executionID)
	}
}
