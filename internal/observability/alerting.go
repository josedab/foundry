// Package observability - Advanced alerting rules, heatmap data, cost analytics,
// SLA tracking, and webhook notification destinations.
package observability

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

// AlertRule defines a configurable alerting rule.
type AlertRule struct {
	ID          string        `json:"id"`
	Name        string        `json:"name"`
	Metric      string        `json:"metric"` // error_rate, cost_usd, latency_p99, queue_depth
	Condition   string        `json:"condition"` // gt, lt, gte, lte, eq
	Threshold   float64       `json:"threshold"`
	Window      time.Duration `json:"window"`
	Cooldown    time.Duration `json:"cooldown"`
	Severity    string        `json:"severity"` // info, warning, critical
	Destinations []string     `json:"destinations"` // webhook URLs
	Enabled     bool          `json:"enabled"`
	LastFired   time.Time     `json:"last_fired"`
}

// Alert represents a fired alert.
type Alert struct {
	ID        string    `json:"id"`
	RuleID    string    `json:"rule_id"`
	RuleName  string    `json:"rule_name"`
	Metric    string    `json:"metric"`
	Value     float64   `json:"value"`
	Threshold float64   `json:"threshold"`
	Severity  string    `json:"severity"`
	Message   string    `json:"message"`
	FiredAt   time.Time `json:"fired_at"`
	ResolvedAt *time.Time `json:"resolved_at,omitempty"`
}

// MetricSnapshot captures a point-in-time metric value.
type MetricSnapshot struct {
	Metric    string    `json:"metric"`
	Value     float64   `json:"value"`
	Labels    map[string]string `json:"labels,omitempty"`
	Timestamp time.Time `json:"timestamp"`
}

// HeatmapData provides execution heatmap data for visualization.
type HeatmapData struct {
	Buckets    []HeatmapBucket `json:"buckets"`
	StartTime  time.Time       `json:"start_time"`
	EndTime    time.Time       `json:"end_time"`
	Resolution string          `json:"resolution"` // minute, hour, day
}

// HeatmapBucket is one cell in the heatmap.
type HeatmapBucket struct {
	Time       time.Time `json:"time"`
	Category   string    `json:"category"`
	Count      int       `json:"count"`
	AvgLatency float64   `json:"avg_latency_ms"`
	ErrorRate  float64   `json:"error_rate"`
}

// CostAnalytics provides cost burn-down and trend data.
type CostAnalytics struct {
	TotalCostUSD    float64        `json:"total_cost_usd"`
	DailyCosts      []DailyCost    `json:"daily_costs"`
	BudgetRemaining float64        `json:"budget_remaining"`
	BurnRate        float64        `json:"burn_rate_per_day"`
	ProjectedDate   *time.Time     `json:"projected_budget_exhaustion,omitempty"`
	TopWorkflows    []WorkflowCost `json:"top_workflows"`
}

// DailyCost tracks cost for a single day.
type DailyCost struct {
	Date    time.Time `json:"date"`
	CostUSD float64   `json:"cost_usd"`
	Count   int       `json:"count"`
}

// WorkflowCost tracks cost attribution to a workflow.
type WorkflowCost struct {
	WorkflowID   string  `json:"workflow_id"`
	WorkflowName string  `json:"workflow_name"`
	TotalCostUSD float64 `json:"total_cost_usd"`
	Executions   int     `json:"executions"`
}

// LatencyPercentiles provides latency distribution data.
type LatencyPercentiles struct {
	P50  float64 `json:"p50_ms"`
	P75  float64 `json:"p75_ms"`
	P90  float64 `json:"p90_ms"`
	P95  float64 `json:"p95_ms"`
	P99  float64 `json:"p99_ms"`
	Max  float64 `json:"max_ms"`
}

// SLATracker monitors service-level agreement compliance.
type SLATracker struct {
	mu      sync.RWMutex
	targets map[string]*SLATarget // targetID → target
	records map[string][]SLARecord // targetID → records
	logger  *slog.Logger
}

// SLATarget defines an SLA objective.
type SLATarget struct {
	ID              string  `json:"id"`
	Name            string  `json:"name"`
	Metric          string  `json:"metric"` // availability, latency, error_rate
	TargetValue     float64 `json:"target_value"`
	Window          string  `json:"window"` // daily, weekly, monthly
	CurrentValue    float64 `json:"current_value"`
	Compliant       bool    `json:"compliant"`
}

// SLARecord tracks SLA compliance over time.
type SLARecord struct {
	Timestamp time.Time `json:"timestamp"`
	Value     float64   `json:"value"`
	Compliant bool      `json:"compliant"`
}

// NewSLATracker creates an SLA tracker.
func NewSLATracker(logger *slog.Logger) *SLATracker {
	return &SLATracker{
		targets: make(map[string]*SLATarget),
		records: make(map[string][]SLARecord),
		logger:  logger,
	}
}

// AddTarget adds an SLA target.
func (st *SLATracker) AddTarget(target *SLATarget) error {
	if target.Name == "" {
		return fmt.Errorf("SLA target name is required")
	}
	if target.ID == "" {
		target.ID = uuid.New().String()
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	st.targets[target.ID] = target
	return nil
}

// RecordMetric records a metric value against SLA targets.
func (st *SLATracker) RecordMetric(targetID string, value float64) {
	st.mu.Lock()
	defer st.mu.Unlock()

	target, ok := st.targets[targetID]
	if !ok {
		return
	}

	target.CurrentValue = value
	compliant := value >= target.TargetValue
	if target.Metric == "error_rate" || target.Metric == "latency" {
		compliant = value <= target.TargetValue
	}
	target.Compliant = compliant

	st.records[targetID] = append(st.records[targetID], SLARecord{
		Timestamp: time.Now().UTC(),
		Value:     value,
		Compliant: compliant,
	})
}

// GetTargets returns all SLA targets.
func (st *SLATracker) GetTargets() []*SLATarget {
	st.mu.RLock()
	defer st.mu.RUnlock()
	result := make([]*SLATarget, 0, len(st.targets))
	for _, t := range st.targets {
		result = append(result, t)
	}
	return result
}

// AlertManager manages alerting rules and notifications.
type AlertManager struct {
	mu      sync.RWMutex
	rules   map[string]*AlertRule
	alerts  []Alert
	metrics map[string][]MetricSnapshot // metric name → snapshots
	client  *http.Client
	logger  *slog.Logger
}

// NewAlertManager creates a new alert manager.
func NewAlertManager(logger *slog.Logger) *AlertManager {
	return &AlertManager{
		rules:   make(map[string]*AlertRule),
		metrics: make(map[string][]MetricSnapshot),
		client:  &http.Client{Timeout: 10 * time.Second},
		logger:  logger,
	}
}

// AddRule adds an alerting rule.
func (am *AlertManager) AddRule(rule *AlertRule) error {
	if rule.Name == "" {
		return fmt.Errorf("rule name is required")
	}
	if rule.ID == "" {
		rule.ID = uuid.New().String()
	}
	if rule.Window <= 0 {
		rule.Window = 5 * time.Minute
	}
	if rule.Cooldown <= 0 {
		rule.Cooldown = 15 * time.Minute
	}

	am.mu.Lock()
	defer am.mu.Unlock()
	am.rules[rule.ID] = rule
	return nil
}

// RemoveRule removes an alerting rule.
func (am *AlertManager) RemoveRule(ruleID string) {
	am.mu.Lock()
	defer am.mu.Unlock()
	delete(am.rules, ruleID)
}

// RecordMetric stores a metric snapshot for evaluation.
func (am *AlertManager) RecordMetric(snapshot MetricSnapshot) {
	am.mu.Lock()
	defer am.mu.Unlock()
	if snapshot.Timestamp.IsZero() {
		snapshot.Timestamp = time.Now().UTC()
	}
	am.metrics[snapshot.Metric] = append(am.metrics[snapshot.Metric], snapshot)

	// Prune old snapshots (keep last hour)
	cutoff := time.Now().Add(-1 * time.Hour)
	snaps := am.metrics[snapshot.Metric]
	pruned := snaps[:0]
	for _, s := range snaps {
		if s.Timestamp.After(cutoff) {
			pruned = append(pruned, s)
		}
	}
	am.metrics[snapshot.Metric] = pruned
}

// Evaluate checks all rules against current metrics and fires alerts.
func (am *AlertManager) Evaluate(ctx context.Context) []Alert {
	am.mu.Lock()
	defer am.mu.Unlock()

	now := time.Now()
	var fired []Alert

	for _, rule := range am.rules {
		if !rule.Enabled {
			continue
		}

		// Cooldown check
		if !rule.LastFired.IsZero() && now.Sub(rule.LastFired) < rule.Cooldown {
			continue
		}

		snaps := am.metrics[rule.Metric]
		if len(snaps) == 0 {
			continue
		}

		// Calculate average in window
		windowStart := now.Add(-rule.Window)
		var sum float64
		var count int
		for _, s := range snaps {
			if s.Timestamp.After(windowStart) {
				sum += s.Value
				count++
			}
		}
		if count == 0 {
			continue
		}
		avg := sum / float64(count)

		if am.checkCondition(avg, rule.Condition, rule.Threshold) {
			alert := Alert{
				ID:        uuid.New().String(),
				RuleID:    rule.ID,
				RuleName:  rule.Name,
				Metric:    rule.Metric,
				Value:     avg,
				Threshold: rule.Threshold,
				Severity:  rule.Severity,
				Message:   fmt.Sprintf("%s: %s is %.2f (threshold: %.2f)", rule.Name, rule.Metric, avg, rule.Threshold),
				FiredAt:   now,
			}
			fired = append(fired, alert)
			am.alerts = append(am.alerts, alert)
			rule.LastFired = now

			// Send to destinations
			go am.notifyDestinations(ctx, alert, rule.Destinations)
		}
	}

	return fired
}

func (am *AlertManager) checkCondition(value float64, condition string, threshold float64) bool {
	switch condition {
	case "gt":
		return value > threshold
	case "gte":
		return value >= threshold
	case "lt":
		return value < threshold
	case "lte":
		return value <= threshold
	case "eq":
		return value == threshold
	default:
		return value > threshold
	}
}

func (am *AlertManager) notifyDestinations(ctx context.Context, alert Alert, destinations []string) {
	data, _ := json.Marshal(alert)
	for _, dest := range destinations {
		if err := am.sendWebhook(ctx, dest, data); err != nil {
			am.logger.Warn("alert notification failed",
				slog.String("destination", dest),
				slog.String("error", err.Error()))
		}
	}
}

func (am *AlertManager) sendWebhook(ctx context.Context, url string, data []byte) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, strings.NewReader(string(data)))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := am.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	return nil
}

// GetAlerts returns recent alerts.
func (am *AlertManager) GetAlerts(limit int) []Alert {
	am.mu.RLock()
	defer am.mu.RUnlock()

	if limit <= 0 {
		limit = 50
	}
	start := len(am.alerts) - limit
	if start < 0 {
		start = 0
	}
	result := make([]Alert, len(am.alerts[start:]))
	copy(result, am.alerts[start:])
	return result
}

// ListRules returns all alerting rules.
func (am *AlertManager) ListRules() []*AlertRule {
	am.mu.RLock()
	defer am.mu.RUnlock()
	result := make([]*AlertRule, 0, len(am.rules))
	for _, rule := range am.rules {
		result = append(result, rule)
	}
	return result
}

// MetricsAggregator pre-aggregates metrics for high-cardinality performance.
type MetricsAggregator struct {
	mu        sync.Mutex
	hourly    map[string]map[string]float64 // metric → hour_key → aggregated value
	counts    map[string]map[string]int
}

// NewMetricsAggregator creates a new metrics aggregator.
func NewMetricsAggregator() *MetricsAggregator {
	return &MetricsAggregator{
		hourly: make(map[string]map[string]float64),
		counts: make(map[string]map[string]int),
	}
}

// Record adds a value to the aggregator.
func (ma *MetricsAggregator) Record(metric string, value float64, t time.Time) {
	ma.mu.Lock()
	defer ma.mu.Unlock()

	hourKey := t.UTC().Truncate(time.Hour).Format(time.RFC3339)

	if ma.hourly[metric] == nil {
		ma.hourly[metric] = make(map[string]float64)
		ma.counts[metric] = make(map[string]int)
	}
	ma.hourly[metric][hourKey] += value
	ma.counts[metric][hourKey]++
}

// GetHourlyAvg returns hourly averages for a metric.
func (ma *MetricsAggregator) GetHourlyAvg(metric string) map[string]float64 {
	ma.mu.Lock()
	defer ma.mu.Unlock()

	result := make(map[string]float64)
	for k, sum := range ma.hourly[metric] {
		count := ma.counts[metric][k]
		if count > 0 {
			result[k] = sum / float64(count)
		}
	}
	return result
}
