// Package approval - Human-in-the-Loop collaboration with review queue APIs,
// SLA timers, escalation chains, quiet hours, and notification integrations.
package approval

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
)

// SLAConfig defines service-level agreement for approval response times.
type SLAConfig struct {
	WarningThreshold  time.Duration `json:"warning_threshold"`
	CriticalThreshold time.Duration `json:"critical_threshold"`
	AutoEscalateAfter time.Duration `json:"auto_escalate_after"`
	AutoRejectAfter   time.Duration `json:"auto_reject_after"`
}

// DefaultSLAConfig returns default SLA settings.
func DefaultSLAConfig() SLAConfig {
	return SLAConfig{
		WarningThreshold:  15 * time.Minute,
		CriticalThreshold: 1 * time.Hour,
		AutoEscalateAfter: 2 * time.Hour,
		AutoRejectAfter:   24 * time.Hour,
	}
}

// QuietHoursConfig defines when notifications should be suppressed.
type QuietHoursConfig struct {
	Enabled   bool   `json:"enabled"`
	StartHour int    `json:"start_hour"` // 0-23
	EndHour   int    `json:"end_hour"`   // 0-23
	Timezone  string `json:"timezone"`
	Weekends  bool   `json:"weekends"` // suppress on weekends
}

// EscalationChain defines the escalation path for approval requests.
type EscalationChain struct {
	ID    string           `json:"id"`
	Name  string           `json:"name"`
	Steps []EscalationStep `json:"steps"`
}

// EscalationStep is one level in the escalation chain.
type EscalationStep struct {
	Level      int           `json:"level"`
	Assignees  []string      `json:"assignees"`
	Timeout    time.Duration `json:"timeout"`
	NotifyVia  []string      `json:"notify_via"` // slack, teams, email, webhook
}

// ReviewQueueItem enriches an ApprovalRequest with SLA and context data.
type ReviewQueueItem struct {
	Request       *ApprovalRequest       `json:"request"`
	SLAStatus     string                 `json:"sla_status"` // ok, warning, critical, breached
	TimeRemaining time.Duration          `json:"time_remaining"`
	StepHistory   []StepHistoryEntry     `json:"step_history"`
	Context       map[string]interface{} `json:"context,omitempty"`
	Priority      int                    `json:"priority"`
}

// StepHistoryEntry records a step execution in the workflow for context.
type StepHistoryEntry struct {
	StepID    string          `json:"step_id"`
	StepName  string          `json:"step_name"`
	StepType  string          `json:"step_type"`
	Status    string          `json:"status"`
	Output    json.RawMessage `json:"output,omitempty"`
	CostUSD   float64         `json:"cost_usd"`
	Duration  time.Duration   `json:"duration"`
	Timestamp time.Time       `json:"timestamp"`
}

// ReviewQueue provides an enhanced approval queue with SLA tracking.
type ReviewQueue struct {
	mu              sync.RWMutex
	queue           *ApprovalQueue
	slaConfig       SLAConfig
	quietHours      QuietHoursConfig
	escalationChains map[string]*EscalationChain // chainID → chain
	stepHistory     map[string][]StepHistoryEntry // executionID → history
	priorities      map[string]int               // requestID → priority
	comments        map[string][]ReviewComment    // requestID → comments
	logger          *slog.Logger
}

// ReviewComment is a comment on a review request.
type ReviewComment struct {
	ID         string    `json:"id"`
	RequestID  string    `json:"request_id"`
	AuthorID   string    `json:"author_id"`
	Content    string    `json:"content"`
	CreatedAt  time.Time `json:"created_at"`
}

// NewReviewQueue creates an enhanced review queue.
func NewReviewQueue(baseQueue *ApprovalQueue, sla SLAConfig, logger *slog.Logger) *ReviewQueue {
	return &ReviewQueue{
		queue:            baseQueue,
		slaConfig:        sla,
		escalationChains: make(map[string]*EscalationChain),
		stepHistory:      make(map[string][]StepHistoryEntry),
		priorities:       make(map[string]int),
		comments:         make(map[string][]ReviewComment),
		logger:           logger,
	}
}

// SetQuietHours configures quiet hours for notification suppression.
func (rq *ReviewQueue) SetQuietHours(config QuietHoursConfig) {
	rq.mu.Lock()
	defer rq.mu.Unlock()
	rq.quietHours = config
}

// AddEscalationChain adds an escalation chain.
func (rq *ReviewQueue) AddEscalationChain(chain *EscalationChain) error {
	if chain.Name == "" {
		return fmt.Errorf("escalation chain name is required")
	}
	if len(chain.Steps) == 0 {
		return fmt.Errorf("escalation chain must have at least one step")
	}
	if chain.ID == "" {
		chain.ID = uuid.New().String()
	}

	rq.mu.Lock()
	defer rq.mu.Unlock()
	rq.escalationChains[chain.ID] = chain
	return nil
}

// RecordStepHistory records execution step history for context in reviews.
func (rq *ReviewQueue) RecordStepHistory(executionID string, entry StepHistoryEntry) {
	rq.mu.Lock()
	defer rq.mu.Unlock()
	rq.stepHistory[executionID] = append(rq.stepHistory[executionID], entry)
}

// SetPriority sets the priority for a request (higher = more urgent).
func (rq *ReviewQueue) SetPriority(requestID string, priority int) {
	rq.mu.Lock()
	defer rq.mu.Unlock()
	rq.priorities[requestID] = priority
}

// AddComment adds a comment to a review request.
func (rq *ReviewQueue) AddComment(requestID, authorID, content string) (*ReviewComment, error) {
	if content == "" {
		return nil, fmt.Errorf("comment content is required")
	}
	comment := &ReviewComment{
		ID:        uuid.New().String(),
		RequestID: requestID,
		AuthorID:  authorID,
		Content:   content,
		CreatedAt: time.Now().UTC(),
	}

	rq.mu.Lock()
	defer rq.mu.Unlock()
	rq.comments[requestID] = append(rq.comments[requestID], *comment)
	return comment, nil
}

// GetComments returns comments for a request.
func (rq *ReviewQueue) GetComments(requestID string) []ReviewComment {
	rq.mu.RLock()
	defer rq.mu.RUnlock()
	comments := rq.comments[requestID]
	result := make([]ReviewComment, len(comments))
	copy(result, comments)
	return result
}

// ListPendingReviews returns enriched review queue items sorted by priority/urgency.
func (rq *ReviewQueue) ListPendingReviews(ctx context.Context) []ReviewQueueItem {
	pending := rq.queue.ListPending(ctx)

	rq.mu.RLock()
	defer rq.mu.RUnlock()

	items := make([]ReviewQueueItem, 0, len(pending))
	now := time.Now()

	for _, req := range pending {
		elapsed := now.Sub(req.CreatedAt)
		slaStatus := rq.computeSLAStatus(elapsed)
		timeRemaining := rq.slaConfig.AutoRejectAfter - elapsed
		if timeRemaining < 0 {
			timeRemaining = 0
		}

		priority := rq.priorities[req.ID]
		if slaStatus == "critical" {
			priority += 100
		} else if slaStatus == "warning" {
			priority += 50
		}

		item := ReviewQueueItem{
			Request:       req,
			SLAStatus:     slaStatus,
			TimeRemaining: timeRemaining,
			StepHistory:   rq.stepHistory[req.ExecutionID],
			Priority:      priority,
		}
		items = append(items, item)
	}

	sort.Slice(items, func(i, j int) bool {
		return items[i].Priority > items[j].Priority
	})

	return items
}

func (rq *ReviewQueue) computeSLAStatus(elapsed time.Duration) string {
	if elapsed >= rq.slaConfig.AutoRejectAfter {
		return "breached"
	}
	if elapsed >= rq.slaConfig.CriticalThreshold {
		return "critical"
	}
	if elapsed >= rq.slaConfig.WarningThreshold {
		return "warning"
	}
	return "ok"
}

// ProcessEscalations checks SLA timers and auto-escalates overdue requests.
func (rq *ReviewQueue) ProcessEscalations(ctx context.Context) int {
	pending := rq.queue.ListPending(ctx)
	now := time.Now()
	count := 0

	for _, req := range pending {
		elapsed := now.Sub(req.CreatedAt)

		if elapsed >= rq.slaConfig.AutoRejectAfter {
			if err := rq.queue.Decide(ctx, &ApprovalDecision{
				RequestID:  req.ID,
				ReviewerID: "system",
				Action:     ActionReject,
				Comment:    "Auto-rejected: SLA breached",
			}); err != nil {
				rq.logger.Warn("failed to auto-reject request", slog.String("request_id", req.ID), slog.String("error", err.Error()))
			}
			count++
			continue
		}

		if elapsed >= rq.slaConfig.AutoEscalateAfter && req.Status == StatusPending {
			if err := rq.queue.Decide(ctx, &ApprovalDecision{
				RequestID:  req.ID,
				ReviewerID: "system",
				Action:     ActionEscalate,
				Comment:    "Auto-escalated: SLA threshold exceeded",
			}); err != nil {
				rq.logger.Warn("failed to auto-escalate request", slog.String("request_id", req.ID), slog.String("error", err.Error()))
			}
			count++
		}
	}

	return count
}

// IsQuietHours checks if current time falls within quiet hours.
func (rq *ReviewQueue) IsQuietHours() bool {
	rq.mu.RLock()
	config := rq.quietHours
	rq.mu.RUnlock()

	if !config.Enabled {
		return false
	}

	loc := time.UTC
	if config.Timezone != "" {
		if l, err := time.LoadLocation(config.Timezone); err == nil {
			loc = l
		}
	}

	now := time.Now().In(loc)

	if config.Weekends && (now.Weekday() == time.Saturday || now.Weekday() == time.Sunday) {
		return true
	}

	hour := now.Hour()
	if config.StartHour < config.EndHour {
		return hour >= config.StartHour && hour < config.EndHour
	}
	// Wraps midnight
	return hour >= config.StartHour || hour < config.EndHour
}

// StartSLAMonitor starts a background goroutine that checks SLA timers.
func (rq *ReviewQueue) StartSLAMonitor(ctx context.Context, interval time.Duration) {
	if interval <= 0 {
		interval = 1 * time.Minute
	}
	go func() {
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				expired := rq.queue.ExpireStale(ctx)
				escalated := rq.ProcessEscalations(ctx)
				if expired+escalated > 0 {
					rq.logger.Info("SLA monitor processed",
						slog.Int("expired", expired),
						slog.Int("escalated", escalated))
				}
			}
		}
	}()
}

// TeamsNotifier sends notifications to Microsoft Teams.
type TeamsNotifier struct {
	webhookURL string
	client     *http.Client
	logger     *slog.Logger
}

// NewTeamsNotifier creates a Teams notification sender.
func NewTeamsNotifier(webhookURL string, logger *slog.Logger) *TeamsNotifier {
	return &TeamsNotifier{
		webhookURL: webhookURL,
		client:     &http.Client{Timeout: 10 * time.Second},
		logger:     logger,
	}
}

// Notify sends a notification to Teams.
func (tn *TeamsNotifier) Notify(ctx context.Context, req *ApprovalRequest, eventType string) error {
	if tn.webhookURL == "" {
		return nil
	}

	emoji := "🔔"
	switch eventType {
	case "approve":
		emoji = "✅"
	case "reject":
		emoji = "❌"
	case "escalate":
		emoji = "⬆️"
	}

	card := map[string]interface{}{
		"@type":    "MessageCard",
		"summary":  fmt.Sprintf("Foundry Approval: %s", eventType),
		"title":    fmt.Sprintf("%s Foundry Approval %s", emoji, eventType),
		"text":     fmt.Sprintf("**Step:** %s\n**Execution:** %s\n**Cost:** $%.4f", req.StepID, req.ExecutionID, req.CostSoFar),
	}

	data, _ := json.Marshal(card)
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, tn.webhookURL, strings.NewReader(string(data)))
	if err != nil {
		return fmt.Errorf("creating teams request: %w", err)
	}
	httpReq.Header.Set("Content-Type", "application/json")

	resp, err := tn.client.Do(httpReq)
	if err != nil {
		return fmt.Errorf("sending teams notification: %w", err)
	}
	defer resp.Body.Close()
	return nil
}

// EmailNotifier sends email notifications via SMTP.
type EmailNotifier struct {
	smtpHost string
	from     string
	logger   *slog.Logger
}

// NewEmailNotifier creates an email notification sender.
func NewEmailNotifier(smtpHost, from string, logger *slog.Logger) *EmailNotifier {
	return &EmailNotifier{
		smtpHost: smtpHost,
		from:     from,
		logger:   logger,
	}
}

// Notify sends an email notification (placeholder - would use net/smtp in production).
func (en *EmailNotifier) Notify(_ context.Context, req *ApprovalRequest, to []string, eventType string) error {
	if en.smtpHost == "" {
		return nil
	}

	en.logger.Info("email notification sent",
		slog.String("event", eventType),
		slog.String("request_id", req.ID),
		slog.Int("recipients", len(to)))
	return nil
}
