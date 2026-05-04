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

// EditHistory tracks prompt edits for version control with undo/redo support.
type EditHistory struct {
	Entries []EditEntry `json:"entries"`
	Cursor  int         `json:"cursor"` // current position; -1 when empty or fully undone
}

// EditEntry is a single edit with before/after content.
type EditEntry struct {
	ID        string    `json:"id"`
	Before    string    `json:"before"`
	After     string    `json:"after"`
	CreatedAt time.Time `json:"created_at"`
}

// PreviewRequest is a request to preview a prompt against a live model.
type PreviewRequest struct {
	SessionID string            `json:"session_id"`
	Content   string            `json:"content"`
	Model     string            `json:"model"`
	Variables map[string]string `json:"variables,omitempty"`
}

// PreviewResult is the result from a live model preview with latency/cost/tokens.
type PreviewResult struct {
	SessionID   string    `json:"session_id"`
	Output      string    `json:"output"`
	LatencyMs   float64   `json:"latency_ms"`
	CostUSD     float64   `json:"cost_usd"`
	TokensUsed  int       `json:"tokens_used"`
	Model       string    `json:"model"`
	PreviewedAt time.Time `json:"previewed_at"`
}

// DiffView represents a diff between two prompt versions.
type DiffView struct {
	Before string     `json:"before"`
	After  string     `json:"after"`
	Lines  []DiffLine `json:"lines"`
}

// DiffLine is a single line in a diff view.
type DiffLine struct {
	Type    string `json:"type"` // "equal", "add", "delete"
	Content string `json:"content"`
}

// CollaborationHub manages real-time collaboration for team editing.
type CollaborationHub struct {
	mu       sync.RWMutex
	sessions map[string]*collabSession // sessionID → collab state
}

// collabSession is the internal state of a collaboration session.
type collabSession struct {
	SessionID     string
	Collaborators map[string]*Collaborator
	Comments      []*Comment
}

// Collaborator is a user in a collaborative session.
type Collaborator struct {
	ID       string    `json:"id"`
	Name     string    `json:"name"`
	Role     string    `json:"role"` // "owner", "editor", "viewer"
	JoinedAt time.Time `json:"joined_at"`
}

// Comment is an inline comment on prompt text.
type Comment struct {
	ID        string    `json:"id"`
	AuthorID  string    `json:"author_id"`
	Content   string    `json:"content"`
	Position  int       `json:"position"` // character offset in prompt
	Resolved  bool      `json:"resolved"`
	CreatedAt time.Time `json:"created_at"`
}

// PromptLinter lints prompts for common issues.
type PromptLinter struct {
	MaxLength int `json:"max_length"`
}

// LintResult contains lint warnings and suggestions for a prompt.
type LintResult struct {
	Warnings    []string `json:"warnings"`
	Suggestions []string `json:"suggestions"`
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

// ---------------------------------------------------------------------------
// DiffView
// ---------------------------------------------------------------------------

// ComputeDiff computes a line-based diff between two prompt versions using LCS.
func ComputeDiff(before, after string) *DiffView {
	beforeLines := strings.Split(before, "\n")
	afterLines := strings.Split(after, "\n")

	diff := &DiffView{
		Before: before,
		After:  after,
	}

	m, n := len(beforeLines), len(afterLines)
	lcs := make([][]int, m+1)
	for i := range lcs {
		lcs[i] = make([]int, n+1)
	}
	for i := 1; i <= m; i++ {
		for j := 1; j <= n; j++ {
			if beforeLines[i-1] == afterLines[j-1] {
				lcs[i][j] = lcs[i-1][j-1] + 1
			} else if lcs[i-1][j] >= lcs[i][j-1] {
				lcs[i][j] = lcs[i-1][j]
			} else {
				lcs[i][j] = lcs[i][j-1]
			}
		}
	}

	// Backtrack to produce diff lines.
	var lines []DiffLine
	i, j := m, n
	for i > 0 || j > 0 {
		if i > 0 && j > 0 && beforeLines[i-1] == afterLines[j-1] {
			lines = append(lines, DiffLine{Type: "equal", Content: beforeLines[i-1]})
			i--
			j--
		} else if j > 0 && (i == 0 || lcs[i][j-1] >= lcs[i-1][j]) {
			lines = append(lines, DiffLine{Type: "add", Content: afterLines[j-1]})
			j--
		} else {
			lines = append(lines, DiffLine{Type: "delete", Content: beforeLines[i-1]})
			i--
		}
	}

	// Reverse to forward order.
	for left, right := 0, len(lines)-1; left < right; left, right = left+1, right-1 {
		lines[left], lines[right] = lines[right], lines[left]
	}

	diff.Lines = lines
	return diff
}

// ---------------------------------------------------------------------------
// CollaborationHub
// ---------------------------------------------------------------------------

// newCollaborationHub creates a new collaboration hub.
func newCollaborationHub() *CollaborationHub {
	return &CollaborationHub{
		sessions: make(map[string]*collabSession),
	}
}

// CreateSession creates a new collaboration session for a prompt session.
func (hub *CollaborationHub) CreateSession(sessionID string) error {
	if sessionID == "" {
		return fmt.Errorf("session ID is required")
	}

	hub.mu.Lock()
	defer hub.mu.Unlock()

	if _, ok := hub.sessions[sessionID]; ok {
		return fmt.Errorf("collaboration session %s already exists", sessionID)
	}

	hub.sessions[sessionID] = &collabSession{
		SessionID:     sessionID,
		Collaborators: make(map[string]*Collaborator),
	}
	return nil
}

// JoinSession adds a collaborator to a session.
func (hub *CollaborationHub) JoinSession(sessionID, name, role string) (*Collaborator, error) {
	if name == "" {
		return nil, fmt.Errorf("collaborator name is required")
	}
	if role != "owner" && role != "editor" && role != "viewer" {
		return nil, fmt.Errorf("invalid role %q: must be owner, editor, or viewer", role)
	}

	hub.mu.Lock()
	defer hub.mu.Unlock()

	cs, ok := hub.sessions[sessionID]
	if !ok {
		return nil, fmt.Errorf("collaboration session %s not found", sessionID)
	}

	collab := &Collaborator{
		ID:       uuid.New().String(),
		Name:     name,
		Role:     role,
		JoinedAt: time.Now().UTC(),
	}
	cs.Collaborators[collab.ID] = collab
	return collab, nil
}

// LeaveSession removes a collaborator from a session.
func (hub *CollaborationHub) LeaveSession(sessionID, collaboratorID string) error {
	hub.mu.Lock()
	defer hub.mu.Unlock()

	cs, ok := hub.sessions[sessionID]
	if !ok {
		return fmt.Errorf("collaboration session %s not found", sessionID)
	}
	if _, ok := cs.Collaborators[collaboratorID]; !ok {
		return fmt.Errorf("collaborator %s not found in session %s", collaboratorID, sessionID)
	}
	delete(cs.Collaborators, collaboratorID)
	return nil
}

// AddComment adds an inline comment to a collaboration session.
func (hub *CollaborationHub) AddComment(sessionID, authorID, content string, position int) (*Comment, error) {
	if content == "" {
		return nil, fmt.Errorf("comment content is required")
	}
	if position < 0 {
		return nil, fmt.Errorf("comment position must be non-negative")
	}

	hub.mu.Lock()
	defer hub.mu.Unlock()

	cs, ok := hub.sessions[sessionID]
	if !ok {
		return nil, fmt.Errorf("collaboration session %s not found", sessionID)
	}

	comment := &Comment{
		ID:        uuid.New().String(),
		AuthorID:  authorID,
		Content:   content,
		Position:  position,
		CreatedAt: time.Now().UTC(),
	}
	cs.Comments = append(cs.Comments, comment)
	return comment, nil
}

// ResolveComment marks a comment as resolved.
func (hub *CollaborationHub) ResolveComment(sessionID, commentID string) error {
	hub.mu.Lock()
	defer hub.mu.Unlock()

	cs, ok := hub.sessions[sessionID]
	if !ok {
		return fmt.Errorf("collaboration session %s not found", sessionID)
	}

	for _, c := range cs.Comments {
		if c.ID == commentID {
			c.Resolved = true
			return nil
		}
	}
	return fmt.Errorf("comment %s not found in session %s", commentID, sessionID)
}

// ListCollaborators returns all collaborators in a session.
func (hub *CollaborationHub) ListCollaborators(sessionID string) ([]*Collaborator, error) {
	hub.mu.RLock()
	defer hub.mu.RUnlock()

	cs, ok := hub.sessions[sessionID]
	if !ok {
		return nil, fmt.Errorf("collaboration session %s not found", sessionID)
	}

	result := make([]*Collaborator, 0, len(cs.Collaborators))
	for _, c := range cs.Collaborators {
		result = append(result, c)
	}
	return result, nil
}

// ListComments returns all comments in a session.
func (hub *CollaborationHub) ListComments(sessionID string) ([]*Comment, error) {
	hub.mu.RLock()
	defer hub.mu.RUnlock()

	cs, ok := hub.sessions[sessionID]
	if !ok {
		return nil, fmt.Errorf("collaboration session %s not found", sessionID)
	}

	result := make([]*Comment, len(cs.Comments))
	copy(result, cs.Comments)
	return result, nil
}

// ---------------------------------------------------------------------------
// PromptLinter
// ---------------------------------------------------------------------------

// NewPromptLinter creates a linter with default settings.
func NewPromptLinter() *PromptLinter {
	return &PromptLinter{MaxLength: 10000}
}

// Lint checks a prompt for common issues and returns warnings and suggestions.
func (l *PromptLinter) Lint(content string) *LintResult {
	result := &LintResult{
		Warnings:    []string{},
		Suggestions: []string{},
	}

	if content == "" {
		result.Warnings = append(result.Warnings, "prompt is empty")
		return result
	}

	// Too long.
	if len(content) > l.MaxLength {
		result.Warnings = append(result.Warnings,
			fmt.Sprintf("prompt exceeds maximum length of %d characters (current: %d)", l.MaxLength, len(content)))
	}

	// Very short.
	wordCount := len(strings.Fields(content))
	if wordCount < 5 {
		result.Warnings = append(result.Warnings, "prompt is very short; consider adding more detail")
	}

	lower := strings.ToLower(content)

	// Unclear instructions.
	if !strings.Contains(lower, "you") && !strings.Contains(lower, "please") &&
		!strings.Contains(lower, "must") && !strings.Contains(lower, "should") {
		result.Suggestions = append(result.Suggestions,
			"consider adding clear instructions (e.g., 'You should...', 'Please...')")
	}

	// Missing examples.
	if !strings.Contains(lower, "example") && !strings.Contains(lower, "e.g.") &&
		!strings.Contains(lower, "for instance") {
		result.Suggestions = append(result.Suggestions,
			"consider adding examples to clarify expected behavior")
	}

	// Missing role/context.
	if !strings.Contains(lower, "role") && !strings.Contains(lower, "act as") &&
		!strings.Contains(lower, "you are") {
		result.Suggestions = append(result.Suggestions,
			"consider defining a role or context (e.g., 'You are a helpful assistant')")
	}

	return result
}
