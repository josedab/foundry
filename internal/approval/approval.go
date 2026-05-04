// Package approval provides the human-in-the-loop collaboration system with
// approval queues, webhook notifications, and audit trails for human review gates.
package approval

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
)

// Action represents the possible actions a reviewer can take.
type Action string

const (
	ActionApprove  Action = "approve"
	ActionReject   Action = "reject"
	ActionEdit     Action = "edit"
	ActionEscalate Action = "escalate"
)

// ApprovalStatus tracks the state of an approval request.
type ApprovalStatus string

const (
	StatusPending   ApprovalStatus = "pending"
	StatusApproved  ApprovalStatus = "approved"
	StatusRejected  ApprovalStatus = "rejected"
	StatusEdited    ApprovalStatus = "edited"
	StatusEscalated ApprovalStatus = "escalated"
	StatusExpired   ApprovalStatus = "expired"
)

// ApprovalRequest represents a pending human review gate.
type ApprovalRequest struct {
	ID           string                 `json:"id"`
	ExecutionID  string                 `json:"execution_id"`
	WorkflowID   string                 `json:"workflow_id"`
	StepID       string                 `json:"step_id"`
	Status       ApprovalStatus         `json:"status"`
	Title        string                 `json:"title"`
	Description  string                 `json:"description"`
	Input        json.RawMessage        `json:"input,omitempty"`
	LLMReasoning string                 `json:"llm_reasoning,omitempty"`
	CostSoFar    float64                `json:"cost_so_far"`
	Metadata     map[string]interface{} `json:"metadata,omitempty"`
	AssignedTo   []string               `json:"assigned_to,omitempty"`
	ExpiresAt    *time.Time             `json:"expires_at,omitempty"`
	CreatedAt    time.Time              `json:"created_at"`
	UpdatedAt    time.Time              `json:"updated_at"`
}

// ApprovalDecision records a reviewer's decision.
type ApprovalDecision struct {
	ID         string          `json:"id"`
	RequestID  string          `json:"request_id"`
	ReviewerID string          `json:"reviewer_id"`
	Action     Action          `json:"action"`
	Comment    string          `json:"comment,omitempty"`
	EditedData json.RawMessage `json:"edited_data,omitempty"`
	Timestamp  time.Time       `json:"timestamp"`
}

// AuditEntry records an event in the audit trail.
type AuditEntry struct {
	ID          string    `json:"id"`
	RequestID   string    `json:"request_id"`
	ReviewerID  string    `json:"reviewer_id"`
	Action      string    `json:"action"`
	Comment     string    `json:"comment,omitempty"`
	OldStatus   string    `json:"old_status"`
	NewStatus   string    `json:"new_status"`
	Timestamp   time.Time `json:"timestamp"`
}

// NotificationConfig configures webhook notifications for approval events.
type NotificationConfig struct {
	SlackWebhookURL  string `json:"slack_webhook_url,omitempty"`
	TeamsWebhookURL  string `json:"teams_webhook_url,omitempty"`
	EmailSMTPHost    string `json:"email_smtp_host,omitempty"`
	EmailFrom        string `json:"email_from,omitempty"`
	WebhookURL       string `json:"webhook_url,omitempty"`
}

// ApprovalQueue manages pending human review gates.
type ApprovalQueue struct {
	mu            sync.RWMutex
	requests      map[string]*ApprovalRequest  // id → request
	audit         map[string][]AuditEntry      // requestID → entries
	notifications *NotificationConfig
	webhookClient *http.Client
	logger        *slog.Logger
}

// maxApprovalRequests caps the in-memory request store to prevent unbounded growth.
const maxApprovalRequests = 10000

// NewApprovalQueue creates a new approval queue.
func NewApprovalQueue(notifications *NotificationConfig, logger *slog.Logger) *ApprovalQueue {
	if notifications == nil {
		notifications = &NotificationConfig{}
	}
	return &ApprovalQueue{
		requests:      make(map[string]*ApprovalRequest),
		audit:         make(map[string][]AuditEntry),
		notifications: notifications,
		webhookClient: &http.Client{Timeout: 10 * time.Second},
		logger:        logger,
	}
}

// Submit creates a new approval request.
func (q *ApprovalQueue) Submit(ctx context.Context, req *ApprovalRequest) error {
	q.mu.Lock()
	defer q.mu.Unlock()

	if req.ID == "" {
		req.ID = uuid.New().String()
	}
	if req.Status == "" {
		req.Status = StatusPending
	}
	req.CreatedAt = time.Now().UTC()
	req.UpdatedAt = req.CreatedAt

	q.requests[req.ID] = req

	// Evict oldest completed requests if over capacity
	if len(q.requests) > maxApprovalRequests {
		q.evictCompleted()
	}

	q.addAudit(req.ID, "", "created", "", string(StatusPending), "Approval request created")

	q.logger.Info("approval request submitted",
		slog.String("request_id", req.ID),
		slog.String("execution_id", req.ExecutionID),
		slog.String("step_id", req.StepID))

	go func() {
		notifyCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		q.sendNotification(notifyCtx, req, "new_request")
	}()

	return nil
}

// ListPending returns all pending approval requests.
func (q *ApprovalQueue) ListPending(_ context.Context) []*ApprovalRequest {
	q.mu.RLock()
	defer q.mu.RUnlock()

	var result []*ApprovalRequest
	for _, req := range q.requests {
		if req.Status == StatusPending {
			// Check expiration
			if req.ExpiresAt != nil && time.Now().After(*req.ExpiresAt) {
				continue
			}
			result = append(result, req)
		}
	}
	return result
}

// GetRequest retrieves an approval request by ID.
func (q *ApprovalQueue) GetRequest(_ context.Context, id string) (*ApprovalRequest, error) {
	q.mu.RLock()
	defer q.mu.RUnlock()

	req, ok := q.requests[id]
	if !ok {
		return nil, fmt.Errorf("approval request %s not found", id)
	}
	return req, nil
}

// Decide records a reviewer's decision on an approval request.
func (q *ApprovalQueue) Decide(ctx context.Context, decision *ApprovalDecision) error {
	q.mu.Lock()
	defer q.mu.Unlock()

	req, ok := q.requests[decision.RequestID]
	if !ok {
		return fmt.Errorf("approval request %s not found", decision.RequestID)
	}

	if req.Status != StatusPending {
		return fmt.Errorf("request %s is not pending (status: %s)", decision.RequestID, req.Status)
	}

	if decision.ReviewerID == "" {
		return fmt.Errorf("reviewer_id is required")
	}

	oldStatus := string(req.Status)

	switch decision.Action {
	case ActionApprove:
		req.Status = StatusApproved
	case ActionReject:
		req.Status = StatusRejected
	case ActionEdit:
		req.Status = StatusEdited
	case ActionEscalate:
		req.Status = StatusEscalated
	default:
		return fmt.Errorf("invalid action: %s", decision.Action)
	}

	decision.ID = uuid.New().String()
	decision.Timestamp = time.Now().UTC()
	req.UpdatedAt = decision.Timestamp

	q.addAudit(req.ID, decision.ReviewerID, string(decision.Action), oldStatus, string(req.Status), decision.Comment)

	q.logger.Info("approval decision recorded",
		slog.String("request_id", req.ID),
		slog.String("action", string(decision.Action)),
		slog.String("reviewer", decision.ReviewerID))

	go func() {
		notifyCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		defer cancel()
		q.sendNotification(notifyCtx, req, string(decision.Action))
	}()

	return nil
}

// GetAuditTrail returns the audit trail for a request.
func (q *ApprovalQueue) GetAuditTrail(_ context.Context, requestID string) []AuditEntry {
	q.mu.RLock()
	defer q.mu.RUnlock()
	entries := q.audit[requestID]
	result := make([]AuditEntry, len(entries))
	copy(result, entries)
	return result
}

// ExpireStale marks expired requests.
func (q *ApprovalQueue) ExpireStale(_ context.Context) int {
	q.mu.Lock()
	defer q.mu.Unlock()

	now := time.Now()
	count := 0
	for _, req := range q.requests {
		if req.Status == StatusPending && req.ExpiresAt != nil && now.After(*req.ExpiresAt) {
			oldStatus := string(req.Status)
			req.Status = StatusExpired
			req.UpdatedAt = now
			q.addAudit(req.ID, "system", "expired", oldStatus, string(StatusExpired), "Request expired")
			count++
		}
	}
	return count
}

func (q *ApprovalQueue) addAudit(requestID, reviewerID, action, oldStatus, newStatus, comment string) {
	entry := AuditEntry{
		ID:         uuid.New().String(),
		RequestID:  requestID,
		ReviewerID: reviewerID,
		Action:     action,
		Comment:    comment,
		OldStatus:  oldStatus,
		NewStatus:  newStatus,
		Timestamp:  time.Now().UTC(),
	}
	q.audit[requestID] = append(q.audit[requestID], entry)
}

// evictCompleted removes the oldest non-pending requests to free memory. Caller must hold mu.
func (q *ApprovalQueue) evictCompleted() {
	for id, req := range q.requests {
		if req.Status != StatusPending {
			delete(q.requests, id)
			delete(q.audit, id)
			if len(q.requests) <= maxApprovalRequests {
				return
			}
		}
	}
}

func (q *ApprovalQueue) sendNotification(ctx context.Context, req *ApprovalRequest, eventType string) {
	if q.notifications.SlackWebhookURL != "" {
		q.sendSlackNotification(ctx, req, eventType)
	}
	if q.notifications.WebhookURL != "" {
		q.sendWebhookNotification(ctx, req, eventType)
	}
}

func (q *ApprovalQueue) sendSlackNotification(ctx context.Context, req *ApprovalRequest, eventType string) {
	emoji := "🔔"
	switch eventType {
	case "approve":
		emoji = "✅"
	case "reject":
		emoji = "❌"
	case "escalate":
		emoji = "⬆️"
	}

	payload := map[string]interface{}{
		"text": fmt.Sprintf("%s *Foundry Approval %s*\nStep: %s | Execution: %s\nCost so far: $%.4f",
			emoji, strings.ToUpper(eventType), req.StepID, req.ExecutionID, req.CostSoFar),
	}

	data, err := json.Marshal(payload)
	if err != nil {
		q.logger.Warn("failed to marshal slack notification payload", slog.String("error", err.Error()))
		return
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, q.notifications.SlackWebhookURL, strings.NewReader(string(data)))
	if err != nil {
		q.logger.Warn("slack notification request creation failed", slog.String("error", err.Error()))
		return
	}
	httpReq.Header.Set("Content-Type", "application/json")
	resp, err := q.webhookClient.Do(httpReq)
	if err != nil {
		q.logger.Warn("slack notification failed", slog.String("error", err.Error()))
		return
	}
	defer resp.Body.Close()
}

func (q *ApprovalQueue) sendWebhookNotification(ctx context.Context, req *ApprovalRequest, eventType string) {
	payload := map[string]interface{}{
		"event":        eventType,
		"request_id":   req.ID,
		"execution_id": req.ExecutionID,
		"step_id":      req.StepID,
		"status":       req.Status,
		"timestamp":    time.Now().UTC(),
	}

	data, err := json.Marshal(payload)
	if err != nil {
		q.logger.Warn("failed to marshal webhook notification payload", slog.String("error", err.Error()))
		return
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, q.notifications.WebhookURL, strings.NewReader(string(data)))
	if err != nil {
		q.logger.Warn("webhook notification request creation failed", slog.String("error", err.Error()))
		return
	}
	httpReq.Header.Set("Content-Type", "application/json")
	resp, err := q.webhookClient.Do(httpReq)
	if err != nil {
		q.logger.Warn("webhook notification failed", slog.String("error", err.Error()))
		return
	}
	defer resp.Body.Close()
}

// Stats returns queue statistics.
func (q *ApprovalQueue) Stats(_ context.Context) map[string]int {
	q.mu.RLock()
	defer q.mu.RUnlock()

	stats := map[string]int{
		"total":     len(q.requests),
		"pending":   0,
		"approved":  0,
		"rejected":  0,
		"escalated": 0,
		"expired":   0,
	}

	for _, req := range q.requests {
		switch req.Status {
		case StatusPending:
			stats["pending"]++
		case StatusApproved:
			stats["approved"]++
		case StatusRejected:
			stats["rejected"]++
		case StatusEscalated:
			stats["escalated"]++
		case StatusExpired:
			stats["expired"]++
		}
	}

	return stats
}
