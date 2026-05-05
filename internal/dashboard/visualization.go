package dashboard

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"sort"
	"sync"
	"time"

	"github.com/google/uuid"
)

// AlertSeverity defines the severity of a dashboard alert.
type AlertSeverity string

const (
	AlertInfo     AlertSeverity = "info"
	AlertWarning  AlertSeverity = "warning"
	AlertCritical AlertSeverity = "critical"
)

// AlertStatus tracks whether an alert is active or resolved.
type AlertStatus string

const (
	AlertActive   AlertStatus = "active"
	AlertResolved AlertStatus = "resolved"
	AlertMuted    AlertStatus = "muted"
)

// AlertRule defines conditions for triggering alerts.
type AlertRule struct {
	ID          string        `json:"id"`
	Name        string        `json:"name"`
	Type        string        `json:"type"` // cost_spike, error_rate, latency_degradation
	Threshold   float64       `json:"threshold"`
	Window      time.Duration `json:"window"`
	Severity    AlertSeverity `json:"severity"`
	Enabled     bool          `json:"enabled"`
	WorkflowID  string        `json:"workflow_id,omitempty"`
	StepID      string        `json:"step_id,omitempty"`
}

// Alert represents a triggered alert.
type Alert struct {
	ID          string        `json:"id"`
	RuleID      string        `json:"rule_id"`
	RuleName    string        `json:"rule_name"`
	Severity    AlertSeverity `json:"severity"`
	Status      AlertStatus   `json:"status"`
	Message     string        `json:"message"`
	Value       float64       `json:"value"`
	Threshold   float64       `json:"threshold"`
	WorkflowID  string        `json:"workflow_id,omitempty"`
	StepID      string        `json:"step_id,omitempty"`
	TriggeredAt time.Time     `json:"triggered_at"`
	ResolvedAt  *time.Time    `json:"resolved_at,omitempty"`
}

// LatencyHeatmapEntry represents latency data for a step at a time bucket.
type LatencyHeatmapEntry struct {
	StepID     string  `json:"step_id"`
	TimeBucket string  `json:"time_bucket"` // ISO 8601 truncated to hour
	P50Ms      float64 `json:"p50_ms"`
	P95Ms      float64 `json:"p95_ms"`
	P99Ms      float64 `json:"p99_ms"`
	Count      int     `json:"count"`
}

// ModelUsageEntry represents usage data for a specific model.
type ModelUsageEntry struct {
	Model       string  `json:"model"`
	Provider    string  `json:"provider"`
	Invocations int     `json:"invocations"`
	TotalCost   float64 `json:"total_cost_usd"`
	AvgLatency  float64 `json:"avg_latency_ms"`
	ErrorRate   float64 `json:"error_rate"`
	TokensUsed  int64   `json:"tokens_used"`
}

// ExecutionTimeline represents execution progress over time.
type ExecutionTimeline struct {
	ExecutionID string              `json:"execution_id"`
	WorkflowID  string              `json:"workflow_id"`
	Steps       []StepTimelineEntry `json:"steps"`
	TotalCost   float64             `json:"total_cost_usd"`
	StartedAt   time.Time           `json:"started_at"`
	CompletedAt *time.Time          `json:"completed_at,omitempty"`
}

// StepTimelineEntry represents a step in the timeline view.
type StepTimelineEntry struct {
	StepID     string     `json:"step_id"`
	Name       string     `json:"name"`
	Status     string     `json:"status"`
	DurationMs float64    `json:"duration_ms"`
	CostUSD    float64    `json:"cost_usd"`
	StartedAt  *time.Time `json:"started_at,omitempty"`
	EndedAt    *time.Time `json:"ended_at,omitempty"`
}

// AlertManager manages alert rules and triggered alerts.
type AlertManager struct {
	mu      sync.RWMutex
	rules   map[string]*AlertRule
	alerts  []*Alert
	hub     *MonitoringHub
	logger  *slog.Logger
}

// NewAlertManager creates a new alert manager.
func NewAlertManager(hub *MonitoringHub, logger *slog.Logger) *AlertManager {
	return &AlertManager{
		rules:  make(map[string]*AlertRule),
		hub:    hub,
		logger: logger,
	}
}

// AddRule adds an alert rule.
func (am *AlertManager) AddRule(rule AlertRule) {
	am.mu.Lock()
	defer am.mu.Unlock()

	if rule.ID == "" {
		rule.ID = uuid.New().String()
	}
	am.rules[rule.ID] = &rule
}

// RemoveRule removes an alert rule.
func (am *AlertManager) RemoveRule(ruleID string) {
	am.mu.Lock()
	defer am.mu.Unlock()
	delete(am.rules, ruleID)
}

// ListRules returns all alert rules.
func (am *AlertManager) ListRules() []*AlertRule {
	am.mu.RLock()
	defer am.mu.RUnlock()

	result := make([]*AlertRule, 0, len(am.rules))
	for _, r := range am.rules {
		result = append(result, r)
	}
	return result
}

// TriggerAlert creates a new alert from a rule match.
func (am *AlertManager) TriggerAlert(rule *AlertRule, value float64, message string) *Alert {
	am.mu.Lock()
	defer am.mu.Unlock()

	alert := &Alert{
		ID:          uuid.New().String(),
		RuleID:      rule.ID,
		RuleName:    rule.Name,
		Severity:    rule.Severity,
		Status:      AlertActive,
		Message:     message,
		Value:       value,
		Threshold:   rule.Threshold,
		WorkflowID:  rule.WorkflowID,
		StepID:      rule.StepID,
		TriggeredAt: time.Now().UTC(),
	}

	am.alerts = append(am.alerts, alert)

	// Broadcast alert event via SSE
	if am.hub != nil {
		am.hub.Broadcast(ExecutionEvent{
			Type:      "alert",
			Timestamp: alert.TriggeredAt,
			Data:      alert,
		})
	}

	am.logger.Warn("alert triggered",
		slog.String("rule", rule.Name),
		slog.String("severity", string(rule.Severity)),
		slog.Float64("value", value))

	return alert
}

// ResolveAlert marks an alert as resolved.
func (am *AlertManager) ResolveAlert(alertID string) error {
	am.mu.Lock()
	defer am.mu.Unlock()

	for _, a := range am.alerts {
		if a.ID == alertID {
			now := time.Now().UTC()
			a.Status = AlertResolved
			a.ResolvedAt = &now
			return nil
		}
	}
	return fmt.Errorf("alert %s not found", alertID)
}

// GetActiveAlerts returns all active alerts.
func (am *AlertManager) GetActiveAlerts() []*Alert {
	am.mu.RLock()
	defer am.mu.RUnlock()

	var active []*Alert
	for _, a := range am.alerts {
		if a.Status == AlertActive {
			active = append(active, a)
		}
	}
	return active
}

// GetAlertHistory returns all alerts sorted by time.
func (am *AlertManager) GetAlertHistory(limit int) []*Alert {
	am.mu.RLock()
	defer am.mu.RUnlock()

	result := make([]*Alert, len(am.alerts))
	copy(result, am.alerts)

	sort.Slice(result, func(i, j int) bool {
		return result[i].TriggeredAt.After(result[j].TriggeredAt)
	})

	if limit > 0 && len(result) > limit {
		result = result[:limit]
	}
	return result
}

// CheckCostSpike evaluates if a cost value exceeds the rule threshold.
func (am *AlertManager) CheckCostSpike(workflowID string, currentCost, avgCost float64) {
	am.mu.RLock()
	rules := make([]*AlertRule, 0)
	for _, r := range am.rules {
		if r.Type == "cost_spike" && r.Enabled {
			if r.WorkflowID == "" || r.WorkflowID == workflowID {
				rules = append(rules, r)
			}
		}
	}
	am.mu.RUnlock()

	for _, rule := range rules {
		ratio := currentCost / avgCost
		if avgCost > 0 && ratio > rule.Threshold {
			am.TriggerAlert(rule, currentCost,
				fmt.Sprintf("Cost spike: $%.4f is %.1fx average ($%.4f) for workflow %s",
					currentCost, ratio, avgCost, workflowID))
		}
	}
}

// CheckErrorRate evaluates if the error rate exceeds the threshold.
func (am *AlertManager) CheckErrorRate(workflowID string, errorRate float64) {
	am.mu.RLock()
	rules := make([]*AlertRule, 0)
	for _, r := range am.rules {
		if r.Type == "error_rate" && r.Enabled {
			if r.WorkflowID == "" || r.WorkflowID == workflowID {
				rules = append(rules, r)
			}
		}
	}
	am.mu.RUnlock()

	for _, rule := range rules {
		if errorRate > rule.Threshold {
			am.TriggerAlert(rule, errorRate,
				fmt.Sprintf("Error rate %.1f%% exceeds threshold %.1f%% for workflow %s",
					errorRate*100, rule.Threshold*100, workflowID))
		}
	}
}

// VisualizationService provides data for dashboard charts.
type VisualizationService struct {
	costTracker *CostTracker
	mu          sync.RWMutex
	latencyData []latencyRecord
	modelData   []modelRecord
}

type latencyRecord struct {
	StepID    string
	LatencyMs float64
	Timestamp time.Time
}

type modelRecord struct {
	Model      string
	Provider   string
	CostUSD    float64
	LatencyMs  float64
	Tokens     int64
	IsError    bool
	Timestamp  time.Time
}

// NewVisualizationService creates a new visualization service.
func NewVisualizationService(costTracker *CostTracker) *VisualizationService {
	return &VisualizationService{
		costTracker: costTracker,
	}
}

// RecordLatency records step latency for heatmap visualization.
func (vs *VisualizationService) RecordLatency(stepID string, latencyMs float64) {
	vs.mu.Lock()
	defer vs.mu.Unlock()
	vs.latencyData = append(vs.latencyData, latencyRecord{
		StepID:    stepID,
		LatencyMs: latencyMs,
		Timestamp: time.Now().UTC(),
	})
}

// RecordModelUsage records model usage data.
func (vs *VisualizationService) RecordModelUsage(model, provider string, costUSD, latencyMs float64, tokens int64, isError bool) {
	vs.mu.Lock()
	defer vs.mu.Unlock()
	vs.modelData = append(vs.modelData, modelRecord{
		Model:     model,
		Provider:  provider,
		CostUSD:   costUSD,
		LatencyMs: latencyMs,
		Tokens:    tokens,
		IsError:   isError,
		Timestamp: time.Now().UTC(),
	})
}

// GetLatencyHeatmap returns latency data bucketed by step and time.
func (vs *VisualizationService) GetLatencyHeatmap(hours int) []LatencyHeatmapEntry {
	vs.mu.RLock()
	defer vs.mu.RUnlock()

	if hours <= 0 {
		hours = 24
	}
	cutoff := time.Now().Add(-time.Duration(hours) * time.Hour)

	// Group by step+hour
	type bucketKey struct {
		StepID string
		Hour   string
	}
	buckets := make(map[bucketKey][]float64)

	for _, r := range vs.latencyData {
		if r.Timestamp.Before(cutoff) {
			continue
		}
		key := bucketKey{StepID: r.StepID, Hour: r.Timestamp.Truncate(time.Hour).Format(time.RFC3339)}
		buckets[key] = append(buckets[key], r.LatencyMs)
	}

	var entries []LatencyHeatmapEntry
	for key, latencies := range buckets {
		sort.Float64s(latencies)
		entries = append(entries, LatencyHeatmapEntry{
			StepID:     key.StepID,
			TimeBucket: key.Hour,
			P50Ms:      percentileVal(latencies, 50),
			P95Ms:      percentileVal(latencies, 95),
			P99Ms:      percentileVal(latencies, 99),
			Count:      len(latencies),
		})
	}

	return entries
}

// GetModelUsage returns aggregated model usage data.
func (vs *VisualizationService) GetModelUsage() []ModelUsageEntry {
	vs.mu.RLock()
	defer vs.mu.RUnlock()

	usage := make(map[string]*ModelUsageEntry)
	for _, r := range vs.modelData {
		key := r.Model + ":" + r.Provider
		entry, ok := usage[key]
		if !ok {
			entry = &ModelUsageEntry{Model: r.Model, Provider: r.Provider}
			usage[key] = entry
		}
		entry.Invocations++
		entry.TotalCost += r.CostUSD
		entry.AvgLatency = ((entry.AvgLatency * float64(entry.Invocations-1)) + r.LatencyMs) / float64(entry.Invocations)
		entry.TokensUsed += r.Tokens
		if r.IsError {
			entry.ErrorRate = float64(int(entry.ErrorRate*float64(entry.Invocations-1))+1) / float64(entry.Invocations)
		}
	}

	result := make([]ModelUsageEntry, 0, len(usage))
	for _, e := range usage {
		result = append(result, *e)
	}
	sort.Slice(result, func(i, j int) bool {
		return result[i].TotalCost > result[j].TotalCost
	})
	return result
}

// HandleAlerts returns active alerts.
func (am *AlertManager) HandleAlerts(w http.ResponseWriter, r *http.Request) {
	alerts := am.GetActiveAlerts()
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(alerts) //nolint:errcheck
}

// HandleAlertHistory returns alert history.
func (am *AlertManager) HandleAlertHistory(w http.ResponseWriter, r *http.Request) {
	alerts := am.GetAlertHistory(50)
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(alerts) //nolint:errcheck
}

func percentileVal(sorted []float64, p float64) float64 {
	if len(sorted) == 0 {
		return 0
	}
	idx := int(p / 100.0 * float64(len(sorted)-1))
	if idx >= len(sorted) {
		idx = len(sorted) - 1
	}
	return sorted[idx]
}
