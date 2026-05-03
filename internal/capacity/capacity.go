// Package capacity implements adaptive capacity management with time-series
// metrics, workload prediction, anomaly detection, provider health scoring,
// and auto-scaling of worker pools.
package capacity

import (
	"context"
	"fmt"
	"log/slog"
	"math"
	"sync"
	"time"
)

// MetricType classifies collected metrics.
type MetricType string

const (
	MetricQueueDepth      MetricType = "queue_depth"
	MetricWorkerUtil      MetricType = "worker_utilization"
	MetricLatency         MetricType = "latency_ms"
	MetricThroughput      MetricType = "throughput_rps"
	MetricErrorRate       MetricType = "error_rate"
	MetricProviderLatency MetricType = "provider_latency_ms"
	MetricProviderErrors  MetricType = "provider_error_rate"
)

// DataPoint represents a single time-series data point.
type DataPoint struct {
	Timestamp time.Time  `json:"timestamp"`
	Value     float64    `json:"value"`
	Labels    map[string]string `json:"labels,omitempty"`
}

// TimeSeries stores a named time-series of data points.
type TimeSeries struct {
	Name       string      `json:"name"`
	MetricType MetricType  `json:"metric_type"`
	Points     []DataPoint `json:"points"`
	MaxAge     time.Duration `json:"-"`
}

// Add appends a data point and evicts expired ones.
func (ts *TimeSeries) Add(value float64, labels map[string]string) {
	ts.Points = append(ts.Points, DataPoint{
		Timestamp: time.Now().UTC(),
		Value:     value,
		Labels:    labels,
	})
	ts.evict()
}

func (ts *TimeSeries) evict() {
	if ts.MaxAge <= 0 {
		return
	}
	cutoff := time.Now().Add(-ts.MaxAge)
	i := 0
	for ; i < len(ts.Points); i++ {
		if !ts.Points[i].Timestamp.Before(cutoff) {
			break
		}
	}
	if i > 0 {
		ts.Points = ts.Points[i:]
	}
}

// Average returns the average value over the time series.
func (ts *TimeSeries) Average() float64 {
	if len(ts.Points) == 0 {
		return 0
	}
	sum := 0.0
	for _, p := range ts.Points {
		sum += p.Value
	}
	return sum / float64(len(ts.Points))
}

// Last returns the most recent data point value.
func (ts *TimeSeries) Last() float64 {
	if len(ts.Points) == 0 {
		return 0
	}
	return ts.Points[len(ts.Points)-1].Value
}

// Trend returns the linear trend (positive = increasing).
func (ts *TimeSeries) Trend() float64 {
	n := len(ts.Points)
	if n < 2 {
		return 0
	}
	// Simple linear regression slope
	var sumX, sumY, sumXY, sumX2 float64
	for i, p := range ts.Points {
		x := float64(i)
		sumX += x
		sumY += p.Value
		sumXY += x * p.Value
		sumX2 += x * x
	}
	nf := float64(n)
	denom := nf*sumX2 - sumX*sumX
	if denom == 0 {
		return 0
	}
	return (nf*sumXY - sumX*sumY) / denom
}

// ProviderHealth tracks the health status of an LLM provider.
type ProviderHealth struct {
	Provider      string    `json:"provider"`
	HealthScore   float64   `json:"health_score"` // 0.0 - 1.0
	AvgLatencyMs  float64   `json:"avg_latency_ms"`
	ErrorRate     float64   `json:"error_rate"`
	Available     bool      `json:"available"`
	LastChecked   time.Time `json:"last_checked"`
	Capacity      int       `json:"capacity"` // estimated concurrent request capacity
	CurrentLoad   int       `json:"current_load"`
}

// ScalingDecision represents an auto-scaling action.
type ScalingDecision struct {
	PoolName    string    `json:"pool_name"`
	CurrentSize int       `json:"current_size"`
	TargetSize  int       `json:"target_size"`
	Reason      string    `json:"reason"`
	Confidence  float64   `json:"confidence"`
	Timestamp   time.Time `json:"timestamp"`
}

// WorkloadForecast predicts future workload.
type WorkloadForecast struct {
	PoolName       string    `json:"pool_name"`
	CurrentLoad    float64   `json:"current_load"`
	PredictedLoad  float64   `json:"predicted_load"`
	PredictionTime time.Time `json:"prediction_time"`
	Confidence     float64   `json:"confidence"`
	Trend          string    `json:"trend"` // increasing, decreasing, stable
}

// AnomalyDetection flags unusual patterns.
type AnomalyDetection struct {
	MetricName string    `json:"metric_name"`
	Value      float64   `json:"value"`
	Expected   float64   `json:"expected"`
	Deviation  float64   `json:"deviation"`
	Severity   string    `json:"severity"` // low, medium, high
	Timestamp  time.Time `json:"timestamp"`
}

// ScalingPolicy configures auto-scaling behavior.
type ScalingPolicy struct {
	MinWorkers       int     `json:"min_workers"`
	MaxWorkers       int     `json:"max_workers"`
	TargetUtilization float64 `json:"target_utilization"` // 0.0 - 1.0
	ScaleUpThreshold  float64 `json:"scale_up_threshold"`
	ScaleDownThreshold float64 `json:"scale_down_threshold"`
	CooldownPeriod   time.Duration `json:"cooldown_period"`
	ScaleUpStep      int     `json:"scale_up_step"`
	ScaleDownStep    int     `json:"scale_down_step"`
}

// DefaultScalingPolicy returns conservative auto-scaling defaults.
func DefaultScalingPolicy() ScalingPolicy {
	return ScalingPolicy{
		MinWorkers:         1,
		MaxWorkers:         20,
		TargetUtilization:  0.7,
		ScaleUpThreshold:   0.8,
		ScaleDownThreshold: 0.3,
		CooldownPeriod:     2 * time.Minute,
		ScaleUpStep:        2,
		ScaleDownStep:      1,
	}
}

// Manager orchestrates adaptive capacity management.
type Manager struct {
	mu              sync.RWMutex
	metrics         map[string]*TimeSeries // key → time series
	providerHealth  map[string]*ProviderHealth
	policies        map[string]*ScalingPolicy // pool → policy
	decisions       []ScalingDecision
	anomalies       []AnomalyDetection
	lastScaleAction map[string]time.Time // pool → last action time
	logger          *slog.Logger
}

// NewManager creates a new capacity manager.
func NewManager(logger *slog.Logger) *Manager {
	return &Manager{
		metrics:         make(map[string]*TimeSeries),
		providerHealth:  make(map[string]*ProviderHealth),
		policies:        make(map[string]*ScalingPolicy),
		lastScaleAction: make(map[string]time.Time),
		logger:          logger,
	}
}

// RecordMetric records a metric data point.
func (m *Manager) RecordMetric(name string, metricType MetricType, value float64, labels map[string]string) {
	m.mu.Lock()
	defer m.mu.Unlock()

	ts, ok := m.metrics[name]
	if !ok {
		ts = &TimeSeries{
			Name:       name,
			MetricType: metricType,
			MaxAge:     1 * time.Hour,
		}
		m.metrics[name] = ts
	}
	ts.Add(value, labels)
}

// SetScalingPolicy sets the auto-scaling policy for a worker pool.
func (m *Manager) SetScalingPolicy(poolName string, policy ScalingPolicy) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.policies[poolName] = &policy
}

// UpdateProviderHealth updates the health status of a provider.
func (m *Manager) UpdateProviderHealth(provider string, latencyMs float64, errorRate float64, available bool) {
	m.mu.Lock()
	defer m.mu.Unlock()

	health := m.providerHealth[provider]
	if health == nil {
		health = &ProviderHealth{Provider: provider, Capacity: 10}
		m.providerHealth[provider] = health
	}

	health.AvgLatencyMs = latencyMs
	health.ErrorRate = errorRate
	health.Available = available
	health.LastChecked = time.Now().UTC()

	// Health score: 1.0 = perfect, 0.0 = dead
	if !available {
		health.HealthScore = 0
	} else {
		latencyPenalty := math.Min(latencyMs/10000.0, 0.5) // penalize >10s latency
		errorPenalty := errorRate * 2.0                     // double penalty for errors
		health.HealthScore = math.Max(0, 1.0-latencyPenalty-errorPenalty)
	}
}

// GetProviderHealth returns health info for all providers.
func (m *Manager) GetProviderHealth() map[string]*ProviderHealth {
	m.mu.RLock()
	defer m.mu.RUnlock()
	result := make(map[string]*ProviderHealth, len(m.providerHealth))
	for k, v := range m.providerHealth {
		copy := *v
		result[k] = &copy
	}
	return result
}

// BestProvider returns the healthiest available provider.
func (m *Manager) BestProvider() string {
	m.mu.RLock()
	defer m.mu.RUnlock()

	var best string
	bestScore := -1.0
	for name, health := range m.providerHealth {
		if health.Available && health.HealthScore > bestScore {
			best = name
			bestScore = health.HealthScore
		}
	}
	return best
}

// EvaluateScaling determines if any pools need scaling adjustments.
func (m *Manager) EvaluateScaling(poolSizes map[string]int, queueDepths map[string]int) []ScalingDecision {
	m.mu.Lock()
	defer m.mu.Unlock()

	var decisions []ScalingDecision
	now := time.Now()

	for poolName, currentSize := range poolSizes {
		policy, ok := m.policies[poolName]
		if !ok {
			continue
		}

		// Check cooldown
		if lastAction, ok := m.lastScaleAction[poolName]; ok {
			if now.Sub(lastAction) < policy.CooldownPeriod {
				continue
			}
		}

		queueDepth := queueDepths[poolName]
		utilization := 0.0
		if currentSize > 0 {
			utilization = float64(queueDepth) / float64(currentSize)
		}

		var decision *ScalingDecision

		// Scale up check
		if utilization > policy.ScaleUpThreshold && currentSize < policy.MaxWorkers {
			target := min(currentSize+policy.ScaleUpStep, policy.MaxWorkers)
			decision = &ScalingDecision{
				PoolName:    poolName,
				CurrentSize: currentSize,
				TargetSize:  target,
				Reason:      fmt.Sprintf("utilization %.1f%% exceeds threshold %.1f%%", utilization*100, policy.ScaleUpThreshold*100),
				Confidence:  0.8,
				Timestamp:   now,
			}
		}

		// Scale down check
		if utilization < policy.ScaleDownThreshold && currentSize > policy.MinWorkers {
			target := max(currentSize-policy.ScaleDownStep, policy.MinWorkers)
			decision = &ScalingDecision{
				PoolName:    poolName,
				CurrentSize: currentSize,
				TargetSize:  target,
				Reason:      fmt.Sprintf("utilization %.1f%% below threshold %.1f%%", utilization*100, policy.ScaleDownThreshold*100),
				Confidence:  0.7,
				Timestamp:   now,
			}
		}

		if decision != nil {
			decisions = append(decisions, *decision)
			m.lastScaleAction[poolName] = now
		}
	}

	m.decisions = append(m.decisions, decisions...)
	// Keep last 1000 decisions
	if len(m.decisions) > 1000 {
		m.decisions = m.decisions[len(m.decisions)-1000:]
	}

	return decisions
}

// ForecastWorkload predicts future workload for a pool.
func (m *Manager) ForecastWorkload(poolName string) *WorkloadForecast {
	m.mu.RLock()
	defer m.mu.RUnlock()

	key := "queue_depth:" + poolName
	ts, ok := m.metrics[key]
	if !ok || len(ts.Points) < 5 {
		return &WorkloadForecast{
			PoolName:    poolName,
			Confidence:  0.1,
			Trend:       "unknown",
		}
	}

	current := ts.Last()
	trend := ts.Trend()

	// Simple linear extrapolation for next 5 minutes
	predicted := current + trend*5.0
	if predicted < 0 {
		predicted = 0
	}

	trendLabel := "stable"
	if trend > 0.1 {
		trendLabel = "increasing"
	} else if trend < -0.1 {
		trendLabel = "decreasing"
	}

	confidence := math.Min(float64(len(ts.Points))/50.0, 0.9)

	return &WorkloadForecast{
		PoolName:       poolName,
		CurrentLoad:    current,
		PredictedLoad:  predicted,
		PredictionTime: time.Now().Add(5 * time.Minute),
		Confidence:     confidence,
		Trend:          trendLabel,
	}
}

// DetectAnomalies checks recent metrics for anomalous patterns.
func (m *Manager) DetectAnomalies() []AnomalyDetection {
	m.mu.Lock()
	defer m.mu.Unlock()

	var anomalies []AnomalyDetection

	for name, ts := range m.metrics {
		if len(ts.Points) < 10 {
			continue
		}

		avg := ts.Average()
		last := ts.Last()

		// Calculate standard deviation
		var sumSqDiff float64
		for _, p := range ts.Points {
			diff := p.Value - avg
			sumSqDiff += diff * diff
		}
		stdDev := math.Sqrt(sumSqDiff / float64(len(ts.Points)))

		if stdDev == 0 {
			continue
		}

		deviation := math.Abs(last-avg) / stdDev

		if deviation > 2.0 {
			severity := "low"
			if deviation > 3.0 {
				severity = "medium"
			}
			if deviation > 4.0 {
				severity = "high"
			}

			anomaly := AnomalyDetection{
				MetricName: name,
				Value:      last,
				Expected:   avg,
				Deviation:  deviation,
				Severity:   severity,
				Timestamp:  time.Now().UTC(),
			}
			anomalies = append(anomalies, anomaly)
		}
	}

	m.anomalies = append(m.anomalies, anomalies...)
	if len(m.anomalies) > 500 {
		m.anomalies = m.anomalies[len(m.anomalies)-500:]
	}

	return anomalies
}

// GetRecentAnomalies returns recent anomaly detections.
func (m *Manager) GetRecentAnomalies(limit int) []AnomalyDetection {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if limit <= 0 || limit > len(m.anomalies) {
		limit = len(m.anomalies)
	}
	start := len(m.anomalies) - limit
	result := make([]AnomalyDetection, limit)
	copy(result, m.anomalies[start:])
	return result
}

// GetScalingHistory returns recent scaling decisions.
func (m *Manager) GetScalingHistory(limit int) []ScalingDecision {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if limit <= 0 || limit > len(m.decisions) {
		limit = len(m.decisions)
	}
	start := len(m.decisions) - limit
	result := make([]ScalingDecision, limit)
	copy(result, m.decisions[start:])
	return result
}

// StartMetricsCollection begins periodic metrics collection from pool stats.
func (m *Manager) StartMetricsCollection(ctx context.Context, getPoolStats func() map[string]PoolStat, interval time.Duration) {
	go func() {
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				stats := getPoolStats()
				for name, stat := range stats {
					m.RecordMetric("queue_depth:"+name, MetricQueueDepth, float64(stat.QueueLen), map[string]string{"pool": name})
					m.RecordMetric("pool_size:"+name, MetricWorkerUtil, float64(stat.Size), map[string]string{"pool": name})
				}
				m.DetectAnomalies()
			}
		}
	}()
}

// PoolStat represents basic worker pool statistics.
type PoolStat struct {
	Size     int
	QueueLen int
	QueueCap int
}
