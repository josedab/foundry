// Package webhooks provides configurable webhook callbacks on execution events
// with async delivery, retry, HMAC signature verification, and built-in
// Slack/PagerDuty integrations.
package webhooks

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

// EventType represents webhook trigger events.
type EventType string

const (
	EventCompleted      EventType = "execution.completed"
	EventFailed         EventType = "execution.failed"
	EventBudgetExceeded EventType = "execution.budget_exceeded"
	EventSuspended      EventType = "execution.suspended"
	EventCancelled      EventType = "execution.cancelled"
	EventStepFailed     EventType = "step.failed"
)

// WebhookConfig defines a webhook endpoint configuration.
type WebhookConfig struct {
	URL       string      `yaml:"url" json:"url"`
	Events    []EventType `yaml:"events" json:"events"`
	Secret    string      `yaml:"-" json:"-"`
	Headers   map[string]string `yaml:"headers,omitempty" json:"headers,omitempty"`
	Type      string      `yaml:"type,omitempty" json:"type,omitempty"` // "slack", "pagerduty", or ""
	Channel   string      `yaml:"channel,omitempty" json:"channel,omitempty"`
}

// WebhookPayload is the data sent to webhook endpoints.
type WebhookPayload struct {
	Event       EventType              `json:"event"`
	ExecutionID string                 `json:"execution_id"`
	WorkflowID  string                 `json:"workflow_id"`
	Status      string                 `json:"status"`
	TotalCost   float64                `json:"total_cost"`
	Error       string                 `json:"error,omitempty"`
	StepID      string                 `json:"step_id,omitempty"`
	Timestamp   time.Time              `json:"timestamp"`
	Data        map[string]interface{} `json:"data,omitempty"`
}

// DeliveryRecord tracks webhook delivery attempts.
type DeliveryRecord struct {
	ID         string    `json:"id"`
	WebhookURL string    `json:"webhook_url"`
	Event      EventType `json:"event"`
	Status     string    `json:"status"` // "pending", "delivered", "failed"
	Attempts   int       `json:"attempts"`
	LastError  string    `json:"last_error,omitempty"`
	CreatedAt  time.Time `json:"created_at"`
	DeliveredAt *time.Time `json:"delivered_at,omitempty"`
}

// maxRetries is the maximum number of delivery attempts.
const maxRetries = 3

// defaultRetryIntervals returns the default backoff intervals between retries.
func defaultRetryIntervals() []time.Duration {
	return []time.Duration{1 * time.Second, 5 * time.Second, 30 * time.Second}
}

// Engine manages webhook delivery.
type Engine struct {
	mu             sync.RWMutex
	hooks          []*WebhookConfig
	client         *http.Client
	logger         *slog.Logger
	queue          chan *deliveryJob
	records        []DeliveryRecord
	retryIntervals []time.Duration
	allowLocalhost bool // for testing only
}

type deliveryJob struct {
	config  *WebhookConfig
	payload *WebhookPayload
}

// NewEngine creates a new webhook delivery engine.
func NewEngine(logger *slog.Logger) *Engine {
	return &Engine{
		hooks: make([]*WebhookConfig, 0),
		client: &http.Client{
			Timeout: 10 * time.Second,
			Transport: &http.Transport{
				MaxIdleConns:    20,
				IdleConnTimeout: 60 * time.Second,
			},
		},
		logger:         logger,
		queue:          make(chan *deliveryJob, 1000),
		retryIntervals: defaultRetryIntervals(),
	}
}

// Register adds a webhook configuration after validating the URL.
func (e *Engine) Register(config *WebhookConfig) {
	if !e.allowLocalhost {
		if err := validateWebhookURL(config.URL); err != nil {
			e.logger.Warn("webhook registration rejected: SSRF risk",
				slog.String("url", sanitizeURL(config.URL)),
				slog.String("error", err.Error()))
			return
		}
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	e.hooks = append(e.hooks, config)
	e.logger.Info("webhook registered",
		slog.String("url", sanitizeURL(config.URL)),
		slog.String("type", config.Type),
		slog.Int("events", len(config.Events)))
}

// RegisterFromWorkflow registers webhooks defined in workflow YAML config.
func (e *Engine) RegisterFromWorkflow(webhooks []WebhookConfig) {
	for i := range webhooks {
		e.Register(&webhooks[i])
	}
}

// Start begins processing the delivery queue.
func (e *Engine) Start(ctx context.Context, workers int) {
	if workers <= 0 {
		workers = 2
	}
	for i := 0; i < workers; i++ {
		go e.worker(ctx)
	}
	e.logger.Info("webhook engine started", slog.Int("workers", workers))
}

func (e *Engine) worker(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case job := <-e.queue:
			e.deliver(ctx, job)
		}
	}
}

// Emit fires a webhook event, queuing delivery to all matching endpoints.
func (e *Engine) Emit(event EventType, payload *WebhookPayload) {
	e.mu.RLock()
	defer e.mu.RUnlock()

	payload.Event = event
	if payload.Timestamp.IsZero() {
		payload.Timestamp = time.Now().UTC()
	}

	for _, hook := range e.hooks {
		if e.matchesEvent(hook, event) {
			select {
			case e.queue <- &deliveryJob{config: hook, payload: payload}:
			default:
				e.logger.Warn("webhook queue full, dropping event",
					slog.String("url", sanitizeURL(hook.URL)),
					slog.String("event", string(event)))
			}
		}
	}
}

func (e *Engine) matchesEvent(config *WebhookConfig, event EventType) bool {
	if len(config.Events) == 0 {
		return true // No filter means all events
	}
	for _, ev := range config.Events {
		if ev == event {
			return true
		}
	}
	return false
}

func (e *Engine) deliver(ctx context.Context, job *deliveryJob) {
	var lastErr error
	for attempt := 0; attempt <= maxRetries; attempt++ {
		if attempt > 0 {
			idx := attempt - 1
			if idx >= len(e.retryIntervals) {
				idx = len(e.retryIntervals) - 1
			}
			select {
			case <-ctx.Done():
				return
			case <-time.After(e.retryIntervals[idx]):
			}
		}

		err := e.sendRequest(job)
		if err == nil {
			e.logger.Debug("webhook delivered",
				slog.String("url", sanitizeURL(job.config.URL)),
				slog.String("event", string(job.payload.Event)))
			return
		}
		lastErr = err
		e.logger.Warn("webhook delivery failed",
			slog.String("url", sanitizeURL(job.config.URL)),
			slog.Int("attempt", attempt+1),
			slog.String("error", err.Error()))
	}
	e.logger.Error("webhook delivery exhausted retries",
		slog.String("url", sanitizeURL(job.config.URL)),
		slog.String("event", string(job.payload.Event)),
		slog.String("error", lastErr.Error()))
}

func (e *Engine) sendRequest(job *deliveryJob) error {
	var body []byte
	var err error

	switch job.config.Type {
	case "slack":
		body, err = e.formatSlack(job.payload)
	case "pagerduty":
		body, err = e.formatPagerDuty(job.payload)
	default:
		body, err = json.Marshal(job.payload)
	}
	if err != nil {
		return fmt.Errorf("marshaling payload: %w", err)
	}

	req, err := http.NewRequest(http.MethodPost, job.config.URL, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("creating request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "Foundry-Webhook/1.0")

	// Add custom headers (block overriding critical headers)
	protectedHeaders := map[string]bool{
		"content-type":        true,
		"user-agent":          true,
		"host":                true,
		"authorization":       true,
		"x-foundry-signature": true,
	}
	for k, v := range job.config.Headers {
		if protectedHeaders[strings.ToLower(k)] {
			continue
		}
		req.Header.Set(k, v)
	}

	// HMAC signature
	if job.config.Secret != "" {
		sig := computeHMAC(body, []byte(job.config.Secret))
		req.Header.Set("X-Foundry-Signature", "sha256="+sig)
	}

	resp, err := e.client.Do(req)
	if err != nil {
		return fmt.Errorf("sending request: %w", err)
	}
	defer resp.Body.Close()
	io.Copy(io.Discard, resp.Body) //nolint:errcheck

	if resp.StatusCode >= 400 {
		return fmt.Errorf("HTTP %d from webhook endpoint", resp.StatusCode)
	}
	return nil
}

// formatSlack formats a payload for Slack incoming webhooks.
func (e *Engine) formatSlack(payload *WebhookPayload) ([]byte, error) {
	emoji := "✅"
	color := "#36a64f"
	switch payload.Event {
	case EventFailed, EventStepFailed:
		emoji = "❌"
		color = "#ff0000"
	case EventBudgetExceeded:
		emoji = "💰"
		color = "#ff9900"
	case EventSuspended:
		emoji = "⏸"
		color = "#9b59b6"
	case EventCancelled:
		emoji = "🚫"
		color = "#95a5a6"
	}

	text := fmt.Sprintf("%s *Foundry Execution %s*\nWorkflow: `%s`\nExecution: `%s`\nCost: $%.4f",
		emoji, payload.Event, payload.WorkflowID, payload.ExecutionID, payload.TotalCost)
	if payload.Error != "" {
		text += fmt.Sprintf("\nError: %s", payload.Error)
	}

	slackMsg := map[string]interface{}{
		"attachments": []map[string]interface{}{
			{
				"color":     color,
				"text":      text,
				"footer":    "Foundry Workflow Orchestrator",
				"ts":        payload.Timestamp.Unix(),
			},
		},
	}
	return json.Marshal(slackMsg)
}

// formatPagerDuty formats a payload for PagerDuty Events API v2.
func (e *Engine) formatPagerDuty(payload *WebhookPayload) ([]byte, error) {
	severity := "info"
	action := "resolve"
	switch payload.Event {
	case EventFailed, EventStepFailed:
		severity = "error"
		action = "trigger"
	case EventBudgetExceeded:
		severity = "warning"
		action = "trigger"
	case EventSuspended:
		severity = "warning"
		action = "trigger"
	}

	pdEvent := map[string]interface{}{
		"routing_key":  payload.Data["routing_key"],
		"event_action": action,
		"payload": map[string]interface{}{
			"summary":   fmt.Sprintf("Foundry: %s for execution %s", payload.Event, payload.ExecutionID),
			"source":    "foundry",
			"severity":  severity,
			"timestamp": payload.Timestamp.Format(time.RFC3339),
			"custom_details": map[string]interface{}{
				"workflow_id":  payload.WorkflowID,
				"execution_id": payload.ExecutionID,
				"total_cost":   payload.TotalCost,
				"error":        payload.Error,
			},
		},
	}
	return json.Marshal(pdEvent)
}

// computeHMAC generates an HMAC-SHA256 signature.
func computeHMAC(message, secret []byte) string {
	mac := hmac.New(sha256.New, secret)
	mac.Write(message)
	return hex.EncodeToString(mac.Sum(nil))
}

// VerifySignature verifies the HMAC-SHA256 signature of a webhook payload.
func VerifySignature(payload []byte, signature, secret string) bool {
	expected := "sha256=" + computeHMAC(payload, []byte(secret))
	return hmac.Equal([]byte(expected), []byte(signature))
}

// validateWebhookURL rejects URLs targeting private/reserved IP ranges (SSRF protection).
func validateWebhookURL(rawURL string) error {
	u, err := url.Parse(rawURL)
	if err != nil {
		return fmt.Errorf("invalid URL: %w", err)
	}
	if u.Scheme != "https" && u.Scheme != "http" {
		return fmt.Errorf("unsupported scheme: %s", u.Scheme)
	}
	host := u.Hostname()
	if host == "" {
		return fmt.Errorf("empty hostname")
	}
	// Block well-known localhost names
	lower := strings.ToLower(host)
	if lower == "localhost" || lower == "ip6-localhost" || lower == "ip6-loopback" {
		return fmt.Errorf("localhost URLs are not allowed")
	}
	ip := net.ParseIP(host)
	if ip == nil {
		// Resolve hostname to check resolved IPs
		addrs, err := net.LookupIP(host)
		if err != nil {
			return fmt.Errorf("DNS resolution failed: %w", err)
		}
		for _, addr := range addrs {
			if isPrivateIP(addr) {
				return fmt.Errorf("resolved to private/reserved IP: %s", addr)
			}
		}
		return nil
	}
	if isPrivateIP(ip) {
		return fmt.Errorf("private/reserved IP addresses are not allowed: %s", ip)
	}
	return nil
}

// isPrivateIP returns true if the IP is in a private, loopback, or reserved range.
func isPrivateIP(ip net.IP) bool {
	return ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() ||
		ip.IsLinkLocalMulticast() || ip.IsUnspecified()
}

// sanitizeURL redacts query parameters from a URL for safe logging.
func sanitizeURL(rawURL string) string {
	u, err := url.Parse(rawURL)
	if err != nil {
		return "***"
	}
	if u.RawQuery != "" {
		u.RawQuery = "REDACTED"
	}
	if u.User != nil {
		u.User = url.User("***")
	}
	return u.String()
}
