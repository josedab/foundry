// Package streaming provides real-time token-by-token LLM output propagation
// through the execution pipeline via Server-Sent Events.
package streaming

import (
	"encoding/json"
	"sync"
	"time"
)

// ChunkType classifies streaming chunks.
type ChunkType string

const (
	ChunkTypeToken    ChunkType = "token"
	ChunkTypeDone     ChunkType = "done"
	ChunkTypeError    ChunkType = "error"
	ChunkTypeMetadata ChunkType = "metadata"
)

// StreamChunk represents a single unit of streaming output from an LLM step.
type StreamChunk struct {
	ID           string          `json:"id"`
	ExecutionID  string          `json:"execution_id"`
	StepID       string          `json:"step_id"`
	Type         ChunkType       `json:"type"`
	Content      string          `json:"content"`
	Model        string          `json:"model,omitempty"`
	Provider     string          `json:"provider,omitempty"`
	TokenIndex   int             `json:"token_index"`
	FinishReason string          `json:"finish_reason,omitempty"`
	CostUSD      float64         `json:"cost_usd,omitempty"`
	Metadata     json.RawMessage `json:"metadata,omitempty"`
	Timestamp    time.Time       `json:"timestamp"`
}

// StreamSession tracks an active streaming session for a step execution.
type StreamSession struct {
	ID          string    `json:"id"`
	ExecutionID string    `json:"execution_id"`
	StepID      string    `json:"step_id"`
	Model       string    `json:"model"`
	Provider    string    `json:"provider"`
	TokenCount  int       `json:"token_count"`
	StartedAt   time.Time `json:"started_at"`
	Active      bool      `json:"active"`
}

// Hub manages streaming subscriptions and chunk distribution.
type Hub struct {
	mu             sync.RWMutex
	subscribers    map[string][]chan StreamChunk // executionID → subscriber channels
	stepSubs       map[string][]chan StreamChunk // executionID:stepID → subscriber channels
	sessions       map[string]*StreamSession
	closedChans    map[chan StreamChunk]struct{}
	bufferSize     int
	maxSubscribers int
}

// DefaultStreamBufferSize is the default channel buffer size for stream subscribers.
const DefaultStreamBufferSize = 512

// DefaultMaxStreamSubscribers is the maximum number of stream subscribers per execution.
const DefaultMaxStreamSubscribers = 50

// NewHub creates a new streaming hub.
func NewHub(bufferSize int) *Hub {
	if bufferSize <= 0 {
		bufferSize = DefaultStreamBufferSize
	}
	return &Hub{
		subscribers:    make(map[string][]chan StreamChunk),
		stepSubs:       make(map[string][]chan StreamChunk),
		sessions:       make(map[string]*StreamSession),
		closedChans:    make(map[chan StreamChunk]struct{}),
		bufferSize:     bufferSize,
		maxSubscribers: DefaultMaxStreamSubscribers,
	}
}

// Publish sends a stream chunk to all subscribers for the execution and step.
func (h *Hub) Publish(chunk StreamChunk) {
	if chunk.Timestamp.IsZero() {
		chunk.Timestamp = time.Now().UTC()
	}

	h.mu.RLock()
	defer h.mu.RUnlock()

	if subs, ok := h.subscribers[chunk.ExecutionID]; ok {
		for _, ch := range subs {
			select {
			case ch <- chunk:
			default:
			}
		}
	}

	stepKey := chunk.ExecutionID + ":" + chunk.StepID
	if subs, ok := h.stepSubs[stepKey]; ok {
		for _, ch := range subs {
			select {
			case ch <- chunk:
			default:
			}
		}
	}
}

// Subscribe returns a channel receiving all stream chunks for an execution.
// Returns nil if the subscriber limit has been reached.
func (h *Hub) Subscribe(executionID string) chan StreamChunk {
	h.mu.Lock()
	defer h.mu.Unlock()
	if len(h.subscribers[executionID]) >= h.maxSubscribers {
		return nil
	}
	ch := make(chan StreamChunk, h.bufferSize)
	h.subscribers[executionID] = append(h.subscribers[executionID], ch)
	return ch
}

// SubscribeStep returns a channel receiving stream chunks for a specific step.
func (h *Hub) SubscribeStep(executionID, stepID string) chan StreamChunk {
	h.mu.Lock()
	defer h.mu.Unlock()
	key := executionID + ":" + stepID
	if len(h.stepSubs[key]) >= h.maxSubscribers {
		return nil
	}
	ch := make(chan StreamChunk, h.bufferSize)
	h.stepSubs[key] = append(h.stepSubs[key], ch)
	return ch
}

func (h *Hub) safeClose(ch chan StreamChunk) {
	if _, closed := h.closedChans[ch]; closed {
		return
	}
	close(ch)
	h.closedChans[ch] = struct{}{}
}

// Unsubscribe removes a subscriber channel for an execution.
func (h *Hub) Unsubscribe(executionID string, ch chan StreamChunk) {
	h.mu.Lock()
	defer h.mu.Unlock()
	subs := h.subscribers[executionID]
	for i, sub := range subs {
		if sub == ch {
			h.subscribers[executionID] = append(subs[:i], subs[i+1:]...)
			h.safeClose(ch)
			return
		}
	}
}

// UnsubscribeStep removes a subscriber channel for a step.
func (h *Hub) UnsubscribeStep(executionID, stepID string, ch chan StreamChunk) {
	h.mu.Lock()
	defer h.mu.Unlock()
	key := executionID + ":" + stepID
	subs := h.stepSubs[key]
	for i, sub := range subs {
		if sub == ch {
			h.stepSubs[key] = append(subs[:i], subs[i+1:]...)
			h.safeClose(ch)
			return
		}
	}
}

// StartSession registers a new streaming session for a step.
func (h *Hub) StartSession(executionID, stepID, model, provider string) *StreamSession {
	h.mu.Lock()
	defer h.mu.Unlock()
	session := &StreamSession{
		ID:          executionID + ":" + stepID,
		ExecutionID: executionID,
		StepID:      stepID,
		Model:       model,
		Provider:    provider,
		StartedAt:   time.Now().UTC(),
		Active:      true,
	}
	h.sessions[session.ID] = session
	return session
}

// EndSession marks a streaming session as complete.
func (h *Hub) EndSession(executionID, stepID string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	key := executionID + ":" + stepID
	if session, ok := h.sessions[key]; ok {
		session.Active = false
	}
}

// GetSession returns the streaming session for a step.
func (h *Hub) GetSession(executionID, stepID string) *StreamSession {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return h.sessions[executionID+":"+stepID]
}

// ActiveSessions returns all active streaming sessions for an execution.
func (h *Hub) ActiveSessions(executionID string) []*StreamSession {
	h.mu.RLock()
	defer h.mu.RUnlock()
	var active []*StreamSession
	for _, session := range h.sessions {
		if session.ExecutionID == executionID && session.Active {
			active = append(active, session)
		}
	}
	return active
}

// Cleanup removes all subscribers and sessions for an execution.
func (h *Hub) Cleanup(executionID string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if subs, ok := h.subscribers[executionID]; ok {
		for _, ch := range subs {
			h.safeClose(ch)
		}
		delete(h.subscribers, executionID)
	}
	for key, subs := range h.stepSubs {
		if len(key) > len(executionID) && key[:len(executionID)+1] == executionID+":" {
			for _, ch := range subs {
				h.safeClose(ch)
			}
			delete(h.stepSubs, key)
		}
	}
	for key, session := range h.sessions {
		if session.ExecutionID == executionID {
			delete(h.sessions, key)
		}
	}
}
