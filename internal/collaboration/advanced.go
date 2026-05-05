package collaboration

import (
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
)

// ApprovalStatus tracks the state of a workflow change approval.
type ApprovalStatus string

const (
	ApprovalPending  ApprovalStatus = "pending"
	ApprovalApproved ApprovalStatus = "approved"
	ApprovalRejected ApprovalStatus = "rejected"
)

// ApprovalRequest represents a request to approve a workflow change.
type ApprovalRequest struct {
	ID            string         `json:"id"`
	SessionID     string         `json:"session_id"`
	WorkflowID    string         `json:"workflow_id"`
	RequestedBy   string         `json:"requested_by"`
	Description   string         `json:"description"`
	Changes       json.RawMessage `json:"changes"`
	Status        ApprovalStatus `json:"status"`
	ReviewedBy    string         `json:"reviewed_by,omitempty"`
	ReviewComment string         `json:"review_comment,omitempty"`
	CreatedAt     time.Time      `json:"created_at"`
	ReviewedAt    *time.Time     `json:"reviewed_at,omitempty"`
}

// VersionDiff represents the difference between two workflow versions.
type VersionDiff struct {
	WorkflowID     string     `json:"workflow_id"`
	FromVersion    string     `json:"from_version"`
	ToVersion      string     `json:"to_version"`
	StepsAdded     []string   `json:"steps_added,omitempty"`
	StepsRemoved   []string   `json:"steps_removed,omitempty"`
	StepsModified  []StepDiff `json:"steps_modified,omitempty"`
	ConfigChanges  []string   `json:"config_changes,omitempty"`
	CostImpact     float64    `json:"cost_impact_usd,omitempty"`
	GeneratedAt    time.Time  `json:"generated_at"`
}

// StepDiff describes changes to a single step.
type StepDiff struct {
	StepID   string   `json:"step_id"`
	Fields   []string `json:"changed_fields"`
	Summary  string   `json:"summary"`
}

// CursorTracker provides efficient SSE-based multi-user cursor tracking.
type CursorTracker struct {
	mu        sync.RWMutex
	positions map[string]map[string]*TrackedCursor // sessionID -> userID -> cursor
}

// TrackedCursor stores cursor state with throttling metadata.
type TrackedCursor struct {
	UserID     string    `json:"user_id"`
	UserName   string    `json:"user_name"`
	Color      string    `json:"color"`
	X          float64   `json:"x"`
	Y          float64   `json:"y"`
	NodeID     string    `json:"node_id,omitempty"`
	Selection  string    `json:"selection,omitempty"`
	UpdatedAt  time.Time `json:"updated_at"`
}

// NewCursorTracker creates a new cursor tracker.
func NewCursorTracker() *CursorTracker {
	return &CursorTracker{
		positions: make(map[string]map[string]*TrackedCursor),
	}
}

// UpdatePosition updates a user's cursor position.
func (ct *CursorTracker) UpdatePosition(sessionID, userID, userName, color string, x, y float64, nodeID, selection string) {
	ct.mu.Lock()
	defer ct.mu.Unlock()

	if ct.positions[sessionID] == nil {
		ct.positions[sessionID] = make(map[string]*TrackedCursor)
	}
	ct.positions[sessionID][userID] = &TrackedCursor{
		UserID:    userID,
		UserName:  userName,
		Color:     color,
		X:         x,
		Y:         y,
		NodeID:    nodeID,
		Selection: selection,
		UpdatedAt: time.Now().UTC(),
	}
}

// GetPositions returns all cursor positions for a session.
func (ct *CursorTracker) GetPositions(sessionID string) []*TrackedCursor {
	ct.mu.RLock()
	defer ct.mu.RUnlock()

	cursors := ct.positions[sessionID]
	result := make([]*TrackedCursor, 0, len(cursors))
	for _, c := range cursors {
		result = append(result, c)
	}
	return result
}

// RemoveUser removes a user's cursor from tracking.
func (ct *CursorTracker) RemoveUser(sessionID, userID string) {
	ct.mu.Lock()
	defer ct.mu.Unlock()
	if cursors, ok := ct.positions[sessionID]; ok {
		delete(cursors, userID)
	}
}

// CleanupStale removes cursors that haven't been updated within the threshold.
func (ct *CursorTracker) CleanupStale(threshold time.Duration) int {
	ct.mu.Lock()
	defer ct.mu.Unlock()

	cutoff := time.Now().Add(-threshold)
	removed := 0
	for sessionID, cursors := range ct.positions {
		for userID, cursor := range cursors {
			if cursor.UpdatedAt.Before(cutoff) {
				delete(cursors, userID)
				removed++
			}
		}
		if len(cursors) == 0 {
			delete(ct.positions, sessionID)
		}
	}
	return removed
}

// ApprovalManager manages approval workflows.
type ApprovalManager struct {
	mu        sync.RWMutex
	requests  map[string]*ApprovalRequest // id -> request
	bySession map[string][]string         // sessionID -> request IDs
}

// NewApprovalManager creates a new approval manager.
func NewApprovalManager() *ApprovalManager {
	return &ApprovalManager{
		requests:  make(map[string]*ApprovalRequest),
		bySession: make(map[string][]string),
	}
}

// CreateRequest creates a new approval request.
func (am *ApprovalManager) CreateRequest(sessionID, workflowID, requestedBy, description string, changes json.RawMessage) (*ApprovalRequest, error) {
	if sessionID == "" || requestedBy == "" {
		return nil, fmt.Errorf("session_id and requested_by are required")
	}

	am.mu.Lock()
	defer am.mu.Unlock()

	req := &ApprovalRequest{
		ID:          uuid.New().String(),
		SessionID:   sessionID,
		WorkflowID:  workflowID,
		RequestedBy: requestedBy,
		Description: description,
		Changes:     changes,
		Status:      ApprovalPending,
		CreatedAt:   time.Now().UTC(),
	}

	am.requests[req.ID] = req
	am.bySession[sessionID] = append(am.bySession[sessionID], req.ID)
	return req, nil
}

// ReviewRequest approves or rejects a request.
func (am *ApprovalManager) ReviewRequest(requestID, reviewerID, comment string, approve bool) error {
	am.mu.Lock()
	defer am.mu.Unlock()

	req, ok := am.requests[requestID]
	if !ok {
		return fmt.Errorf("request %s not found", requestID)
	}
	if req.Status != ApprovalPending {
		return fmt.Errorf("request already reviewed")
	}
	if req.RequestedBy == reviewerID {
		return fmt.Errorf("cannot review own request")
	}

	now := time.Now().UTC()
	req.ReviewedBy = reviewerID
	req.ReviewComment = comment
	req.ReviewedAt = &now

	if approve {
		req.Status = ApprovalApproved
	} else {
		req.Status = ApprovalRejected
	}

	return nil
}

// GetPendingRequests returns all pending approval requests for a session.
func (am *ApprovalManager) GetPendingRequests(sessionID string) []*ApprovalRequest {
	am.mu.RLock()
	defer am.mu.RUnlock()

	var result []*ApprovalRequest
	for _, reqID := range am.bySession[sessionID] {
		if req, ok := am.requests[reqID]; ok && req.Status == ApprovalPending {
			result = append(result, req)
		}
	}
	return result
}

// GetRequest retrieves a request by ID.
func (am *ApprovalManager) GetRequest(requestID string) (*ApprovalRequest, error) {
	am.mu.RLock()
	defer am.mu.RUnlock()
	req, ok := am.requests[requestID]
	if !ok {
		return nil, fmt.Errorf("request %s not found", requestID)
	}
	return req, nil
}

// DiffWorkflowVersions generates a diff between two workflow version snapshots.
func DiffWorkflowVersions(workflowID, fromVersion, toVersion string, fromSteps, toSteps map[string]map[string]interface{}) *VersionDiff {
	diff := &VersionDiff{
		WorkflowID:  workflowID,
		FromVersion: fromVersion,
		ToVersion:   toVersion,
		GeneratedAt: time.Now().UTC(),
	}

	// Find added and removed steps
	for id := range toSteps {
		if _, exists := fromSteps[id]; !exists {
			diff.StepsAdded = append(diff.StepsAdded, id)
		}
	}
	for id := range fromSteps {
		if _, exists := toSteps[id]; !exists {
			diff.StepsRemoved = append(diff.StepsRemoved, id)
		}
	}

	// Find modified steps
	for id, fromStep := range fromSteps {
		toStep, exists := toSteps[id]
		if !exists {
			continue
		}

		var changedFields []string
		allFields := make(map[string]bool)
		for k := range fromStep {
			allFields[k] = true
		}
		for k := range toStep {
			allFields[k] = true
		}

		for field := range allFields {
			fromVal := fmt.Sprintf("%v", fromStep[field])
			toVal := fmt.Sprintf("%v", toStep[field])
			if fromVal != toVal {
				changedFields = append(changedFields, field)
			}
		}

		if len(changedFields) > 0 {
			diff.StepsModified = append(diff.StepsModified, StepDiff{
				StepID:  id,
				Fields:  changedFields,
				Summary: fmt.Sprintf("Changed: %s", strings.Join(changedFields, ", ")),
			})
		}
	}

	return diff
}

// FormatDiff formats a version diff for display.
func FormatDiff(diff *VersionDiff) string {
	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("Workflow %s: %s → %s\n", diff.WorkflowID, diff.FromVersion, diff.ToVersion))

	if len(diff.StepsAdded) > 0 {
		sb.WriteString(fmt.Sprintf("  + Added steps: %s\n", strings.Join(diff.StepsAdded, ", ")))
	}
	if len(diff.StepsRemoved) > 0 {
		sb.WriteString(fmt.Sprintf("  - Removed steps: %s\n", strings.Join(diff.StepsRemoved, ", ")))
	}
	for _, mod := range diff.StepsModified {
		sb.WriteString(fmt.Sprintf("  ~ Modified %s: %s\n", mod.StepID, mod.Summary))
	}
	if len(diff.ConfigChanges) > 0 {
		sb.WriteString(fmt.Sprintf("  Config changes: %s\n", strings.Join(diff.ConfigChanges, ", ")))
	}

	return sb.String()
}
