// Package collaboration provides real-time multi-user collaboration features
// for workflow editing including presence tracking, shared debugging, and
// annotation threads.
package collaboration

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/google/uuid"
)

// User represents a collaborating user.
type User struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Email     string `json:"email,omitempty"`
	AvatarURL string `json:"avatar_url,omitempty"`
	Color     string `json:"color"`
}

// CursorPosition tracks a user's cursor in the workflow editor.
type CursorPosition struct {
	UserID    string    `json:"user_id"`
	X         float64   `json:"x"`
	Y         float64   `json:"y"`
	NodeID    string    `json:"node_id,omitempty"`
	UpdatedAt time.Time `json:"updated_at"`
}

// PresenceInfo tracks a user's presence in a session.
type PresenceInfo struct {
	User      User           `json:"user"`
	Cursor    CursorPosition `json:"cursor"`
	SessionID string         `json:"session_id"`
	Status    string         `json:"status"` // active, idle, editing
	JoinedAt  time.Time      `json:"joined_at"`
	LastSeen  time.Time      `json:"last_seen"`
}

// EditLock represents a lock on a workflow for editing.
type EditLock struct {
	SessionID  string    `json:"session_id"`
	UserID     string    `json:"user_id"`
	LockType   string    `json:"lock_type"` // exclusive, shared
	AcquiredAt time.Time `json:"acquired_at"`
	ExpiresAt  time.Time `json:"expires_at"`
}

// Breakpoint represents a shared debugging breakpoint.
type Breakpoint struct {
	ID        string    `json:"id"`
	SessionID string    `json:"session_id"`
	StepID    string    `json:"step_id"`
	Condition string    `json:"condition,omitempty"`
	Enabled   bool      `json:"enabled"`
	CreatedBy string    `json:"created_by"`
	CreatedAt time.Time `json:"created_at"`
}

// VariableInspection represents a shared variable inspection view.
type VariableInspection struct {
	StepID      string          `json:"step_id"`
	Variables   json.RawMessage `json:"variables"`
	InspectedBy string         `json:"inspected_by"`
	Timestamp   time.Time      `json:"timestamp"`
}

// Annotation represents a comment/note on a workflow step.
type Annotation struct {
	ID         string       `json:"id"`
	SessionID  string       `json:"session_id"`
	StepID     string       `json:"step_id"`
	AuthorID   string       `json:"author_id"`
	AuthorName string       `json:"author_name"`
	Content    string       `json:"content"`
	ThreadID   string       `json:"thread_id,omitempty"`
	Resolved   bool         `json:"resolved"`
	CreatedAt  time.Time    `json:"created_at"`
	UpdatedAt  time.Time    `json:"updated_at"`
	Replies    []Annotation `json:"replies,omitempty"`
}

// CollabEvent represents a real-time collaboration event.
type CollabEvent struct {
	Type      string      `json:"type"`
	SessionID string      `json:"session_id"`
	UserID    string      `json:"user_id"`
	Payload   interface{} `json:"payload"`
	Timestamp time.Time   `json:"timestamp"`
}

// Session manages a collaborative editing session.
type Session struct {
	mu          sync.RWMutex
	ID          string                         `json:"id"`
	WorkflowID  string                         `json:"workflow_id"`
	Presence    map[string]*PresenceInfo       `json:"presence"`
	Lock        *EditLock                      `json:"lock,omitempty"`
	Breakpoints map[string]*Breakpoint         `json:"breakpoints"`
	Annotations map[string]*Annotation         `json:"annotations"`
	Inspections map[string]*VariableInspection `json:"inspections"`
	subscribers []chan CollabEvent
	CreatedAt   time.Time `json:"created_at"`
}

// SessionManager manages collaborative sessions.
type SessionManager struct {
	mu         sync.RWMutex
	sessions   map[string]*Session
	logger     *slog.Logger
	userColors []string
}

// NewSessionManager creates a new session manager.
func NewSessionManager(logger *slog.Logger) *SessionManager {
	return &SessionManager{
		sessions: make(map[string]*Session),
		logger:   logger,
		userColors: []string{
			"#3b82f6", "#ef4444", "#10b981", "#f59e0b",
			"#8b5cf6", "#ec4899", "#14b8a6", "#f97316",
		},
	}
}

// CreateSession creates a new collaborative session for a workflow.
func (sm *SessionManager) CreateSession(workflowID string) *Session {
	sm.mu.Lock()
	defer sm.mu.Unlock()

	session := &Session{
		ID:          uuid.New().String(),
		WorkflowID:  workflowID,
		Presence:    make(map[string]*PresenceInfo),
		Breakpoints: make(map[string]*Breakpoint),
		Annotations: make(map[string]*Annotation),
		Inspections: make(map[string]*VariableInspection),
		CreatedAt:   time.Now().UTC(),
	}
	sm.sessions[session.ID] = session
	return session
}

// GetSession retrieves a session by ID.
func (sm *SessionManager) GetSession(sessionID string) (*Session, error) {
	sm.mu.RLock()
	defer sm.mu.RUnlock()
	session, ok := sm.sessions[sessionID]
	if !ok {
		return nil, fmt.Errorf("session %s not found", sessionID)
	}
	return session, nil
}

// JoinSession adds a user to a collaborative session.
func (sm *SessionManager) JoinSession(sessionID string, user User) error {
	session, err := sm.GetSession(sessionID)
	if err != nil {
		return err
	}
	session.mu.Lock()
	defer session.mu.Unlock()

	if user.Color == "" {
		colorIdx := len(session.Presence) % len(sm.userColors)
		user.Color = sm.userColors[colorIdx]
	}

	session.Presence[user.ID] = &PresenceInfo{
		User: user, SessionID: sessionID,
		Status: "active", JoinedAt: time.Now().UTC(), LastSeen: time.Now().UTC(),
	}

	session.broadcast(CollabEvent{
		Type: "presence_join", SessionID: sessionID,
		UserID: user.ID, Payload: user, Timestamp: time.Now().UTC(),
	})
	return nil
}

// LeaveSession removes a user from a session.
func (sm *SessionManager) LeaveSession(sessionID, userID string) {
	session, err := sm.GetSession(sessionID)
	if err != nil {
		return
	}
	session.mu.Lock()
	defer session.mu.Unlock()
	delete(session.Presence, userID)
	if session.Lock != nil && session.Lock.UserID == userID {
		session.Lock = nil
	}
	session.broadcast(CollabEvent{
		Type: "presence_leave", SessionID: sessionID,
		UserID: userID, Timestamp: time.Now().UTC(),
	})
}

// UpdateCursor updates a user's cursor position.
func (s *Session) UpdateCursor(userID string, x, y float64, nodeID string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if p, ok := s.Presence[userID]; ok {
		p.Cursor = CursorPosition{UserID: userID, X: x, Y: y, NodeID: nodeID, UpdatedAt: time.Now().UTC()}
		p.LastSeen = time.Now().UTC()
		p.Status = "active"
		s.broadcast(CollabEvent{
			Type: "cursor_move", SessionID: s.ID,
			UserID: userID, Payload: p.Cursor, Timestamp: time.Now().UTC(),
		})
	}
}

// AcquireLock attempts to lock the session for editing.
func (s *Session) AcquireLock(userID string, duration time.Duration) (*EditLock, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now().UTC()
	if s.Lock != nil && s.Lock.ExpiresAt.After(now) && s.Lock.UserID != userID {
		return nil, fmt.Errorf("session locked by user %s", s.Lock.UserID)
	}
	s.Lock = &EditLock{
		SessionID: s.ID, UserID: userID, LockType: "exclusive",
		AcquiredAt: now, ExpiresAt: now.Add(duration),
	}
	return s.Lock, nil
}

// ReleaseLock releases the editing lock.
func (s *Session) ReleaseLock(userID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.Lock == nil {
		return nil
	}
	if s.Lock.UserID != userID {
		return fmt.Errorf("lock held by different user")
	}
	s.Lock = nil
	return nil
}

// AddBreakpoint adds a shared breakpoint.
func (s *Session) AddBreakpoint(stepID, condition, createdBy string) *Breakpoint {
	s.mu.Lock()
	defer s.mu.Unlock()
	bp := &Breakpoint{
		ID: uuid.New().String(), SessionID: s.ID, StepID: stepID,
		Condition: condition, Enabled: true, CreatedBy: createdBy,
		CreatedAt: time.Now().UTC(),
	}
	s.Breakpoints[bp.ID] = bp
	s.broadcast(CollabEvent{
		Type: "breakpoint_add", SessionID: s.ID,
		UserID: createdBy, Payload: bp, Timestamp: time.Now().UTC(),
	})
	return bp
}

// RemoveBreakpoint removes a breakpoint.
func (s *Session) RemoveBreakpoint(bpID string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.Breakpoints, bpID)
}

// ShareInspection shares variable inspection results.
func (s *Session) ShareInspection(stepID, userID string, variables json.RawMessage) {
	s.mu.Lock()
	defer s.mu.Unlock()
	inspection := &VariableInspection{
		StepID: stepID, Variables: variables,
		InspectedBy: userID, Timestamp: time.Now().UTC(),
	}
	s.Inspections[stepID] = inspection
	s.broadcast(CollabEvent{
		Type: "variable_inspection", SessionID: s.ID,
		UserID: userID, Payload: inspection, Timestamp: time.Now().UTC(),
	})
}

// AddAnnotation adds a comment/annotation to a step.
func (s *Session) AddAnnotation(stepID, authorID, authorName, content, threadID string) *Annotation {
	s.mu.Lock()
	defer s.mu.Unlock()
	ann := &Annotation{
		ID: uuid.New().String(), SessionID: s.ID, StepID: stepID,
		AuthorID: authorID, AuthorName: authorName, Content: content,
		ThreadID: threadID, CreatedAt: time.Now().UTC(), UpdatedAt: time.Now().UTC(),
	}
	if threadID != "" {
		if parent, ok := s.Annotations[threadID]; ok {
			parent.Replies = append(parent.Replies, *ann)
			parent.UpdatedAt = time.Now().UTC()
		}
	} else {
		s.Annotations[ann.ID] = ann
	}
	s.broadcast(CollabEvent{
		Type: "annotation_add", SessionID: s.ID,
		UserID: authorID, Payload: ann, Timestamp: time.Now().UTC(),
	})
	return ann
}

// ResolveAnnotation marks an annotation thread as resolved.
func (s *Session) ResolveAnnotation(annID string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if ann, ok := s.Annotations[annID]; ok {
		ann.Resolved = true
		ann.UpdatedAt = time.Now().UTC()
	}
}

// GetAnnotations returns all annotations for a step.
func (s *Session) GetAnnotations(stepID string) []Annotation {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var results []Annotation
	for _, ann := range s.Annotations {
		if stepID == "" || ann.StepID == stepID {
			results = append(results, *ann)
		}
	}
	return results
}

// Subscribe registers a channel for real-time events.
func (s *Session) Subscribe() chan CollabEvent {
	s.mu.Lock()
	defer s.mu.Unlock()
	ch := make(chan CollabEvent, 100)
	s.subscribers = append(s.subscribers, ch)
	return ch
}

// Unsubscribe removes a subscriber channel.
func (s *Session) Unsubscribe(ch chan CollabEvent) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i, sub := range s.subscribers {
		if sub == ch {
			s.subscribers = append(s.subscribers[:i], s.subscribers[i+1:]...)
			close(ch)
			return
		}
	}
}

func (s *Session) broadcast(event CollabEvent) {
	for _, ch := range s.subscribers {
		select {
		case ch <- event:
		default:
		}
	}
}

// CleanupIdleUsers removes users who haven't been seen recently.
func (s *Session) CleanupIdleUsers(timeout time.Duration) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	for userID, p := range s.Presence {
		if now.Sub(p.LastSeen) > timeout {
			delete(s.Presence, userID)
			if s.Lock != nil && s.Lock.UserID == userID {
				s.Lock = nil
			}
		}
	}
}

// CollabAPIHandler provides HTTP handlers for collaboration features.
type CollabAPIHandler struct {
	manager *SessionManager
	logger  *slog.Logger
}

// NewCollabAPIHandler creates collaboration API handlers.
func NewCollabAPIHandler(manager *SessionManager, logger *slog.Logger) *CollabAPIHandler {
	return &CollabAPIHandler{manager: manager, logger: logger}
}

// HandleCreateSession creates a new collaborative session.
func (h *CollabAPIHandler) HandleCreateSession(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	var req struct {
		WorkflowID string `json:"workflow_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeCollabJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid request"})
		return
	}
	session := h.manager.CreateSession(req.WorkflowID)
	writeCollabJSON(w, http.StatusCreated, session)
}

// HandleJoinSession adds a user to a session.
func (h *CollabAPIHandler) HandleJoinSession(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	var req struct {
		SessionID string `json:"session_id"`
		User      User   `json:"user"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeCollabJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid request"})
		return
	}
	if err := h.manager.JoinSession(req.SessionID, req.User); err != nil {
		writeCollabJSON(w, http.StatusNotFound, map[string]string{"error": "session not found"})
		return
	}
	writeCollabJSON(w, http.StatusOK, map[string]bool{"success": true})
}

// HandleGetPresence returns current presence information.
func (h *CollabAPIHandler) HandleGetPresence(w http.ResponseWriter, r *http.Request) {
	sessionID := r.URL.Query().Get("session_id")
	session, err := h.manager.GetSession(sessionID)
	if err != nil {
		writeCollabJSON(w, http.StatusNotFound, map[string]string{"error": "session not found"})
		return
	}
	session.mu.RLock()
	defer session.mu.RUnlock()
	writeCollabJSON(w, http.StatusOK, session.Presence)
}

// HandleStreamEvents provides SSE stream of collaboration events.
func (h *CollabAPIHandler) HandleStreamEvents(w http.ResponseWriter, r *http.Request) {
	sessionID := r.URL.Query().Get("session_id")
	session, err := h.manager.GetSession(sessionID)
	if err != nil {
		http.Error(w, "session not found", http.StatusNotFound)
		return
	}
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming not supported", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")

	ch := session.Subscribe()
	defer session.Unsubscribe(ch)

	ctx := r.Context()
	for {
		select {
		case <-ctx.Done():
			return
		case event, ok := <-ch:
			if !ok {
				return
			}
			data, _ := json.Marshal(event)
			fmt.Fprintf(w, "event: %s\ndata: %s\n\n", event.Type, string(data))
			flusher.Flush()
		}
	}
}

func writeCollabJSON(w http.ResponseWriter, code int, v interface{}) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(v) //nolint:errcheck
}

// Silence unused import
var _ = context.Background
