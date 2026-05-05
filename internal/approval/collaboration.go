package approval

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"sort"
	"strings"
	"time"
)

// SLAPolicy defines SLA timers and escalation rules.
type SLAPolicy struct {
	ResponseTimeout time.Duration      `json:"response_timeout" yaml:"response_timeout"`
	EscalationChain []EscalationLevel  `json:"escalation_chain" yaml:"escalation_chain"`
	ReminderPolicy  ReminderPolicy     `json:"reminder_policy" yaml:"reminder_policy"`
}

// EscalationLevel defines an escalation target and timing.
type EscalationLevel struct {
	After      time.Duration `json:"after" yaml:"after"`
	NotifyTo   []string      `json:"notify_to" yaml:"notify_to"`
	Channel    string        `json:"channel" yaml:"channel"` // slack, email, webhook
	Message    string        `json:"message,omitempty" yaml:"message,omitempty"`
}

// ReminderPolicy defines how often reminders are sent.
type ReminderPolicy struct {
	Enabled      bool          `json:"enabled" yaml:"enabled"`
	Interval     time.Duration `json:"interval" yaml:"interval"`
	MaxReminders int           `json:"max_reminders" yaml:"max_reminders"`
}

// StructuredFeedback captures detailed reviewer feedback.
type StructuredFeedback struct {
	RequestID     string            `json:"request_id"`
	ReviewerID    string            `json:"reviewer_id"`
	Action        Action            `json:"action"`
	Comment       string            `json:"comment"`
	Rating        int               `json:"rating,omitempty"`       // 1-5
	Confidence    float64           `json:"confidence,omitempty"`   // 0.0-1.0
	Tags          []string          `json:"tags,omitempty"`
	Corrections   map[string]string `json:"corrections,omitempty"` // field → corrected value
	TimeSpentSecs int               `json:"time_spent_secs,omitempty"`
	Timestamp     time.Time         `json:"timestamp"`
}

// BulkAction represents an action applied to multiple requests.
type BulkAction struct {
	RequestIDs []string `json:"request_ids"`
	Action     Action   `json:"action"`
	ReviewerID string   `json:"reviewer_id"`
	Comment    string   `json:"comment,omitempty"`
}

// BulkResult is the result of a bulk action.
type BulkResult struct {
	Succeeded []string `json:"succeeded"`
	Failed    []BulkError `json:"failed,omitempty"`
}

// BulkError describes a failed bulk action on a single request.
type BulkError struct {
	RequestID string `json:"request_id"`
	Error     string `json:"error"`
}

// QueueFilter defines filters for the approval queue UI.
type QueueFilter struct {
	Status     string `json:"status,omitempty"`
	StepID     string `json:"step_id,omitempty"`
	AssignedTo string `json:"assigned_to,omitempty"`
	SortBy     string `json:"sort_by,omitempty"` // created_at, expires_at, cost
	SortOrder  string `json:"sort_order,omitempty"` // asc, desc
	Limit      int    `json:"limit,omitempty"`
	Offset     int    `json:"offset,omitempty"`
}

// QueueItem is an enriched approval request for the UI.
type QueueItem struct {
	*ApprovalRequest
	SLAStatus      string  `json:"sla_status"`      // on_time, warning, breached
	TimeRemaining  string  `json:"time_remaining"`
	RemindersSent  int     `json:"reminders_sent"`
	EscalationLevel int    `json:"escalation_level"`
}

// CollaborationManager extends ApprovalQueue with collaboration features.
type CollaborationManager struct {
	queue     *ApprovalQueue
	sla       SLAPolicy
	feedback  []StructuredFeedback
	reminders map[string]int // requestID → reminders sent
	logger    *slog.Logger
}

// NewCollaborationManager creates a collaboration manager.
func NewCollaborationManager(queue *ApprovalQueue, sla SLAPolicy, logger *slog.Logger) *CollaborationManager {
	return &CollaborationManager{
		queue:     queue,
		sla:       sla,
		reminders: make(map[string]int),
		logger:    logger,
	}
}

// ListFiltered returns approval requests matching the filter.
func (cm *CollaborationManager) ListFiltered(ctx context.Context, filter QueueFilter) []QueueItem {
	cm.queue.mu.RLock()
	defer cm.queue.mu.RUnlock()

	var items []QueueItem
	now := time.Now()

	for _, req := range cm.queue.requests {
		// Apply filters
		if filter.Status != "" && string(req.Status) != filter.Status {
			continue
		}
		if filter.StepID != "" && req.StepID != filter.StepID {
			continue
		}
		if filter.AssignedTo != "" {
			assigned := false
			for _, a := range req.AssignedTo {
				if a == filter.AssignedTo {
					assigned = true
					break
				}
			}
			if !assigned {
				continue
			}
		}

		item := QueueItem{ApprovalRequest: req}

		// Calculate SLA status
		if req.ExpiresAt != nil {
			remaining := req.ExpiresAt.Sub(now)
			if remaining <= 0 {
				item.SLAStatus = "breached"
				item.TimeRemaining = "expired"
			} else if remaining < cm.sla.ResponseTimeout/4 {
				item.SLAStatus = "warning"
				item.TimeRemaining = remaining.Round(time.Second).String()
			} else {
				item.SLAStatus = "on_time"
				item.TimeRemaining = remaining.Round(time.Second).String()
			}
		} else {
			item.SLAStatus = "no_sla"
			item.TimeRemaining = "∞"
		}

		item.RemindersSent = cm.reminders[req.ID]
		items = append(items, item)
	}

	// Sort
	switch filter.SortBy {
	case "expires_at":
		sort.Slice(items, func(i, j int) bool {
			if items[i].ExpiresAt == nil {
				return false
			}
			if items[j].ExpiresAt == nil {
				return true
			}
			return items[i].ExpiresAt.Before(*items[j].ExpiresAt)
		})
	case "cost":
		sort.Slice(items, func(i, j int) bool {
			return items[i].CostSoFar > items[j].CostSoFar
		})
	default:
		sort.Slice(items, func(i, j int) bool {
			return items[i].CreatedAt.After(items[j].CreatedAt)
		})
	}

	if filter.SortOrder == "asc" {
		for i, j := 0, len(items)-1; i < j; i, j = i+1, j-1 {
			items[i], items[j] = items[j], items[i]
		}
	}

	// Pagination
	if filter.Offset > 0 && filter.Offset < len(items) {
		items = items[filter.Offset:]
	}
	if filter.Limit > 0 && filter.Limit < len(items) {
		items = items[:filter.Limit]
	}

	return items
}

// BulkDecide applies an action to multiple requests.
func (cm *CollaborationManager) BulkDecide(ctx context.Context, bulk BulkAction) BulkResult {
	result := BulkResult{}
	for _, reqID := range bulk.RequestIDs {
		decision := &ApprovalDecision{
			RequestID:  reqID,
			ReviewerID: bulk.ReviewerID,
			Action:     bulk.Action,
			Comment:    bulk.Comment,
		}
		if err := cm.queue.Decide(ctx, decision); err != nil {
			result.Failed = append(result.Failed, BulkError{RequestID: reqID, Error: err.Error()})
		} else {
			result.Succeeded = append(result.Succeeded, reqID)
		}
	}
	return result
}

// SubmitFeedback records structured feedback from a reviewer.
func (cm *CollaborationManager) SubmitFeedback(feedback StructuredFeedback) {
	feedback.Timestamp = time.Now().UTC()
	cm.feedback = append(cm.feedback, feedback)
}

// GetFeedbackStats returns aggregated feedback statistics.
func (cm *CollaborationManager) GetFeedbackStats() map[string]interface{} {
	stats := map[string]interface{}{
		"total_feedback":   len(cm.feedback),
		"avg_rating":       0.0,
		"avg_confidence":   0.0,
		"avg_time_spent":   0.0,
		"action_breakdown": map[string]int{},
	}

	if len(cm.feedback) == 0 {
		return stats
	}

	var totalRating, totalConf, totalTime float64
	actionBreakdown := make(map[string]int)
	ratingCount := 0
	for _, f := range cm.feedback {
		if f.Rating > 0 {
			totalRating += float64(f.Rating)
			ratingCount++
		}
		totalConf += f.Confidence
		totalTime += float64(f.TimeSpentSecs)
		actionBreakdown[string(f.Action)]++
	}

	n := float64(len(cm.feedback))
	if ratingCount > 0 {
		stats["avg_rating"] = totalRating / float64(ratingCount)
	}
	stats["avg_confidence"] = totalConf / n
	stats["avg_time_spent"] = totalTime / n
	stats["action_breakdown"] = actionBreakdown

	return stats
}

// ProcessEscalations checks and triggers escalation chain.
func (cm *CollaborationManager) ProcessEscalations(ctx context.Context) int {
	if len(cm.sla.EscalationChain) == 0 {
		return 0
	}

	pending := cm.queue.ListPending(ctx)
	escalated := 0
	now := time.Now()

	for _, req := range pending {
		age := now.Sub(req.CreatedAt)
		for _, level := range cm.sla.EscalationChain {
			if age > level.After {
				cm.logger.Info("escalating approval request",
					slog.String("request_id", req.ID),
					slog.Duration("age", age),
					slog.String("notify_to", strings.Join(level.NotifyTo, ",")))
				escalated++
				break
			}
		}
	}
	return escalated
}

// CollaborationAPIHandler provides HTTP handlers for the HITL collaboration UI.
type CollaborationAPIHandler struct {
	cm     *CollaborationManager
	logger *slog.Logger
}

// NewCollaborationAPIHandler creates collaboration API handlers.
func NewCollaborationAPIHandler(cm *CollaborationManager, logger *slog.Logger) *CollaborationAPIHandler {
	return &CollaborationAPIHandler{cm: cm, logger: logger}
}

// HandleListQueue returns filtered approval queue items.
func (h *CollaborationAPIHandler) HandleListQueue(w http.ResponseWriter, r *http.Request) {
	sortBy := r.URL.Query().Get("sort_by")
	switch sortBy {
	case "", "created_at", "expires_at", "cost":
	default:
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid sort_by value"})
		return
	}
	sortOrder := r.URL.Query().Get("sort_order")
	switch sortOrder {
	case "", "asc", "desc":
	default:
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid sort_order value"})
		return
	}
	filter := QueueFilter{
		Status:     r.URL.Query().Get("status"),
		StepID:     r.URL.Query().Get("step_id"),
		AssignedTo: r.URL.Query().Get("assigned_to"),
		SortBy:     sortBy,
		SortOrder:  sortOrder,
	}
	items := h.cm.ListFiltered(r.Context(), filter)
	writeJSON(w, http.StatusOK, items)
}

// HandleBulkAction processes bulk approve/reject/escalate.
func (h *CollaborationAPIHandler) HandleBulkAction(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	var bulk BulkAction
	if err := json.NewDecoder(r.Body).Decode(&bulk); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid request"})
		return
	}
	if len(bulk.RequestIDs) == 0 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "request_ids required"})
		return
	}
	result := h.cm.BulkDecide(r.Context(), bulk)
	writeJSON(w, http.StatusOK, result)
}

// HandleSubmitFeedback records structured feedback.
func (h *CollaborationAPIHandler) HandleSubmitFeedback(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	var feedback StructuredFeedback
	if err := json.NewDecoder(r.Body).Decode(&feedback); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid request"})
		return
	}
	h.cm.SubmitFeedback(feedback)
	writeJSON(w, http.StatusOK, map[string]bool{"success": true})
}

// HandleGetStats returns queue and feedback statistics.
func (h *CollaborationAPIHandler) HandleGetStats(w http.ResponseWriter, r *http.Request) {
	queueStats := h.cm.queue.Stats(r.Context())
	feedbackStats := h.cm.GetFeedbackStats()
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"queue":    queueStats,
		"feedback": feedbackStats,
	})
}

func writeJSON(w http.ResponseWriter, code int, v interface{}) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(v) //nolint:errcheck
}

// Slack notification helper for deep links.
func formatSlackDeepLink(baseURL, requestID string) string {
	return fmt.Sprintf("%s/approvals/%s", strings.TrimRight(baseURL, "/"), requestID)
}
