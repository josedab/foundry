package prompt

import (
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
)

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

// PromptLinter lints prompts for common issues.
type PromptLinter struct {
	MaxLength int `json:"max_length"`
}

// LintResult contains lint warnings and suggestions for a prompt.
type LintResult struct {
	Warnings    []string `json:"warnings"`
	Suggestions []string `json:"suggestions"`
}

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
