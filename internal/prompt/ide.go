package prompt

import (
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
)

// IDE is the main prompt engineering IDE controller with workspace management.
type IDE struct {
	mu         sync.RWMutex
	registry   *Registry
	workspaces map[string]*Workspace // id → workspace
	hub        *CollaborationHub
	linter     *PromptLinter
}

// Workspace is a user's prompt editing workspace.
type Workspace struct {
	ID        string                    `json:"id"`
	OwnerID   string                    `json:"owner_id"`
	Name      string                    `json:"name"`
	Sessions  map[string]*PromptSession `json:"sessions"`
	CreatedAt time.Time                 `json:"created_at"`
	UpdatedAt time.Time                 `json:"updated_at"`
}

// PromptSession is an active editing session with undo/redo history.
type PromptSession struct {
	ID          string       `json:"id"`
	WorkspaceID string       `json:"workspace_id"`
	TemplateID  string       `json:"template_id,omitempty"`
	Content     string       `json:"content"`
	History     *EditHistory `json:"history"`
	CreatedAt   time.Time    `json:"created_at"`
	UpdatedAt   time.Time    `json:"updated_at"`
}

// ---------------------------------------------------------------------------
// IDE
// ---------------------------------------------------------------------------

// NewIDE creates a new prompt engineering IDE backed by the given registry.
func NewIDE(registry *Registry) *IDE {
	return &IDE{
		registry:   registry,
		workspaces: make(map[string]*Workspace),
		hub:        newCollaborationHub(),
		linter:     NewPromptLinter(),
	}
}

// CreateWorkspace creates a new editing workspace for a user.
func (ide *IDE) CreateWorkspace(ownerID, name string) (*Workspace, error) {
	if ownerID == "" {
		return nil, fmt.Errorf("owner ID is required")
	}
	if name == "" {
		return nil, fmt.Errorf("workspace name is required")
	}

	ide.mu.Lock()
	defer ide.mu.Unlock()

	now := time.Now().UTC()
	ws := &Workspace{
		ID:        uuid.New().String(),
		OwnerID:   ownerID,
		Name:      name,
		Sessions:  make(map[string]*PromptSession),
		CreatedAt: now,
		UpdatedAt: now,
	}
	ide.workspaces[ws.ID] = ws
	return ws, nil
}

// GetWorkspace retrieves a workspace by ID.
func (ide *IDE) GetWorkspace(id string) (*Workspace, error) {
	ide.mu.RLock()
	defer ide.mu.RUnlock()
	ws, ok := ide.workspaces[id]
	if !ok {
		return nil, fmt.Errorf("workspace %s not found", id)
	}
	return ws, nil
}

// ListWorkspaces returns all workspaces owned by the given user.
func (ide *IDE) ListWorkspaces(ownerID string) []*Workspace {
	ide.mu.RLock()
	defer ide.mu.RUnlock()
	var result []*Workspace
	for _, ws := range ide.workspaces {
		if ws.OwnerID == ownerID {
			result = append(result, ws)
		}
	}
	return result
}

// DeleteWorkspace removes a workspace by ID.
func (ide *IDE) DeleteWorkspace(id string) error {
	ide.mu.Lock()
	defer ide.mu.Unlock()
	if _, ok := ide.workspaces[id]; !ok {
		return fmt.Errorf("workspace %s not found", id)
	}
	delete(ide.workspaces, id)
	return nil
}

// CreateSession creates a new editing session in a workspace.
func (ide *IDE) CreateSession(workspaceID, templateID, content string) (*PromptSession, error) {
	if content == "" {
		return nil, fmt.Errorf("session content is required")
	}

	// Validate template exists before acquiring IDE lock.
	if templateID != "" {
		if _, err := ide.registry.GetTemplate(templateID); err != nil {
			return nil, fmt.Errorf("template validation: %w", err)
		}
	}

	ide.mu.Lock()
	defer ide.mu.Unlock()

	ws, ok := ide.workspaces[workspaceID]
	if !ok {
		return nil, fmt.Errorf("workspace %s not found", workspaceID)
	}

	now := time.Now().UTC()
	session := &PromptSession{
		ID:          uuid.New().String(),
		WorkspaceID: workspaceID,
		TemplateID:  templateID,
		Content:     content,
		History:     &EditHistory{Cursor: -1},
		CreatedAt:   now,
		UpdatedAt:   now,
	}
	ws.Sessions[session.ID] = session
	ws.UpdatedAt = now
	return session, nil
}

// GetSession retrieves a session from a workspace.
func (ide *IDE) GetSession(workspaceID, sessionID string) (*PromptSession, error) {
	ide.mu.RLock()
	defer ide.mu.RUnlock()

	ws, ok := ide.workspaces[workspaceID]
	if !ok {
		return nil, fmt.Errorf("workspace %s not found", workspaceID)
	}
	session, ok := ws.Sessions[sessionID]
	if !ok {
		return nil, fmt.Errorf("session %s not found in workspace %s", sessionID, workspaceID)
	}
	return session, nil
}

// ApplyEdit applies an edit to a session and records it in the undo history.
// Any redo history beyond the current cursor is discarded.
func (ide *IDE) ApplyEdit(workspaceID, sessionID, newContent string) (*EditEntry, error) {
	if newContent == "" {
		return nil, fmt.Errorf("edit content is required")
	}

	ide.mu.Lock()
	defer ide.mu.Unlock()

	ws, ok := ide.workspaces[workspaceID]
	if !ok {
		return nil, fmt.Errorf("workspace %s not found", workspaceID)
	}
	session, ok := ws.Sessions[sessionID]
	if !ok {
		return nil, fmt.Errorf("session %s not found in workspace %s", sessionID, workspaceID)
	}

	now := time.Now().UTC()
	entry := EditEntry{
		ID:        uuid.New().String(),
		Before:    session.Content,
		After:     newContent,
		CreatedAt: now,
	}

	// Truncate any redo history beyond cursor.
	if session.History.Cursor < len(session.History.Entries)-1 {
		session.History.Entries = session.History.Entries[:session.History.Cursor+1]
	}

	session.History.Entries = append(session.History.Entries, entry)
	session.History.Cursor = len(session.History.Entries) - 1
	session.Content = newContent
	session.UpdatedAt = now
	ws.UpdatedAt = now

	return &entry, nil
}

// Undo reverts the last edit in a session and returns the undone entry.
func (ide *IDE) Undo(workspaceID, sessionID string) (*EditEntry, error) {
	ide.mu.Lock()
	defer ide.mu.Unlock()

	ws, ok := ide.workspaces[workspaceID]
	if !ok {
		return nil, fmt.Errorf("workspace %s not found", workspaceID)
	}
	session, ok := ws.Sessions[sessionID]
	if !ok {
		return nil, fmt.Errorf("session %s not found in workspace %s", sessionID, workspaceID)
	}

	if session.History.Cursor < 0 {
		return nil, fmt.Errorf("nothing to undo")
	}

	entry := session.History.Entries[session.History.Cursor]
	session.Content = entry.Before
	session.History.Cursor--
	now := time.Now().UTC()
	session.UpdatedAt = now
	ws.UpdatedAt = now

	return &entry, nil
}

// Redo re-applies a previously undone edit and returns the re-applied entry.
func (ide *IDE) Redo(workspaceID, sessionID string) (*EditEntry, error) {
	ide.mu.Lock()
	defer ide.mu.Unlock()

	ws, ok := ide.workspaces[workspaceID]
	if !ok {
		return nil, fmt.Errorf("workspace %s not found", workspaceID)
	}
	session, ok := ws.Sessions[sessionID]
	if !ok {
		return nil, fmt.Errorf("session %s not found in workspace %s", sessionID, workspaceID)
	}

	if session.History.Cursor >= len(session.History.Entries)-1 {
		return nil, fmt.Errorf("nothing to redo")
	}

	session.History.Cursor++
	entry := session.History.Entries[session.History.Cursor]
	session.Content = entry.After
	now := time.Now().UTC()
	session.UpdatedAt = now
	ws.UpdatedAt = now

	return &entry, nil
}

// PreviewPrompt performs variable substitution on the prompt template and
// returns the rendered output. When a model is specified, the rendered prompt
// is what would be sent to that model. Live model inference is not performed
// here; use the /api/v1/workflows/{id}/run endpoint for actual execution.
func (ide *IDE) PreviewPrompt(req PreviewRequest) (*PreviewResult, error) {
	if req.Content == "" {
		return nil, fmt.Errorf("preview content is required")
	}

	output := req.Content
	for k, v := range req.Variables {
		output = strings.ReplaceAll(output, "{{"+k+"}}", v)
	}

	return &PreviewResult{
		SessionID:   req.SessionID,
		Output:      output,
		LatencyMs:   0,
		CostUSD:     0,
		TokensUsed:  len(strings.Fields(output)),
		Model:       req.Model,
		PreviewedAt: time.Now().UTC(),
	}, nil
}

// GetCollaborationHub returns the IDE's collaboration hub.
func (ide *IDE) GetCollaborationHub() *CollaborationHub {
	return ide.hub
}

// GetRegistry returns the prompt registry for template management.
func (ide *IDE) GetRegistry() *Registry {
	return ide.registry
}

// LintPrompt lints a prompt and returns warnings and suggestions.
func (ide *IDE) LintPrompt(content string) *LintResult {
	return ide.linter.Lint(content)
}


