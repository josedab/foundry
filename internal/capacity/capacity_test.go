package capacity

import (
	"context"
	"log/slog"
	"testing"
	"time"
)

func newTestManager() *Manager {
	return NewManager(slog.Default())
}

// --- TimeSeries ---

func TestTimeSeriesAddAndLast(t *testing.T) {
	ts := &TimeSeries{Name: "test", MetricType: MetricQueueDepth}
	ts.Add(10.0, nil)
	ts.Add(20.0, nil)
	if got := ts.Last(); got != 20.0 {
		t.Errorf("Last() = %v, want 20.0", got)
	}
}

func TestTimeSeriesLastEmpty(t *testing.T) {
	ts := &TimeSeries{Name: "test"}
	if got := ts.Last(); got != 0 {
		t.Errorf("Last() on empty = %v, want 0", got)
	}
}

func TestTimeSeriesAverage(t *testing.T) {
	ts := &TimeSeries{Name: "test"}
	ts.Add(10.0, nil)
	ts.Add(20.0, nil)
	ts.Add(30.0, nil)
	if got := ts.Average(); got != 20.0 {
		t.Errorf("Average() = %v, want 20.0", got)
	}
}

func TestTimeSeriesAverageEmpty(t *testing.T) {
	ts := &TimeSeries{Name: "test"}
	if got := ts.Average(); got != 0 {
		t.Errorf("Average() on empty = %v, want 0", got)
	}
}

func TestTimeSeriesTrendIncreasing(t *testing.T) {
	ts := &TimeSeries{Name: "test"}
	for i := 0; i < 10; i++ {
		ts.Points = append(ts.Points, DataPoint{Value: float64(i * 10), Timestamp: time.Now()})
	}
	trend := ts.Trend()
	if trend <= 0 {
		t.Errorf("expected positive trend, got %v", trend)
	}
}

func TestTimeSeriesTrendDecreasing(t *testing.T) {
	ts := &TimeSeries{Name: "test"}
	for i := 10; i > 0; i-- {
		ts.Points = append(ts.Points, DataPoint{Value: float64(i * 10), Timestamp: time.Now()})
	}
	trend := ts.Trend()
	if trend >= 0 {
		t.Errorf("expected negative trend, got %v", trend)
	}
}

func TestTimeSeriesTrendSinglePoint(t *testing.T) {
	ts := &TimeSeries{Name: "test"}
	ts.Add(5.0, nil)
	if got := ts.Trend(); got != 0 {
		t.Errorf("Trend() with 1 point = %v, want 0", got)
	}
}

func TestTimeSeriesTrendEmpty(t *testing.T) {
	ts := &TimeSeries{Name: "test"}
	if got := ts.Trend(); got != 0 {
		t.Errorf("Trend() on empty = %v, want 0", got)
	}
}

func TestTimeSeriesTrendFlat(t *testing.T) {
	ts := &TimeSeries{Name: "test"}
	for i := 0; i < 10; i++ {
		ts.Points = append(ts.Points, DataPoint{Value: 5.0, Timestamp: time.Now()})
	}
	trend := ts.Trend()
	if trend != 0 {
		t.Errorf("expected zero trend for flat series, got %v", trend)
	}
}

func TestTimeSeriesEviction(t *testing.T) {
	ts := &TimeSeries{Name: "test", MaxAge: 50 * time.Millisecond}
	ts.Add(1.0, nil)
	time.Sleep(60 * time.Millisecond)
	ts.Add(2.0, nil) // triggers eviction
	if len(ts.Points) != 1 {
		t.Errorf("expected 1 point after eviction, got %d", len(ts.Points))
	}
	if ts.Points[0].Value != 2.0 {
		t.Errorf("expected remaining point value 2.0, got %v", ts.Points[0].Value)
	}
}

func TestTimeSeriesNoEvictionWhenMaxAgeZero(t *testing.T) {
	ts := &TimeSeries{Name: "test", MaxAge: 0}
	ts.Add(1.0, nil)
	ts.Add(2.0, nil)
	if len(ts.Points) != 2 {
		t.Errorf("expected 2 points with no eviction, got %d", len(ts.Points))
	}
}

func TestTimeSeriesLabels(t *testing.T) {
	ts := &TimeSeries{Name: "test"}
	labels := map[string]string{"pool": "default"}
	ts.Add(5.0, labels)
	if ts.Points[0].Labels["pool"] != "default" {
		t.Error("expected label 'pool' to be 'default'")
	}
}

// --- RecordMetric / GetMetrics ---

func TestRecordMetric(t *testing.T) {
	m := newTestManager()
	m.RecordMetric("cpu", MetricWorkerUtil, 0.75, nil)
	m.RecordMetric("cpu", MetricWorkerUtil, 0.80, nil)

	m.mu.RLock()
	ts := m.metrics["cpu"]
	m.mu.RUnlock()
	if ts == nil {
		t.Fatal("expected metric to be recorded")
	}
	if len(ts.Points) != 2 {
		t.Errorf("expected 2 points, got %d", len(ts.Points))
	}
}

func TestRecordMetricCreatesNewTimeSeries(t *testing.T) {
	m := newTestManager()
	m.RecordMetric("new-metric", MetricLatency, 100.0, nil)

	m.mu.RLock()
	ts := m.metrics["new-metric"]
	m.mu.RUnlock()
	if ts == nil {
		t.Fatal("expected new time series to be created")
	}
	if ts.MetricType != MetricLatency {
		t.Errorf("expected metric type %s, got %s", MetricLatency, ts.MetricType)
	}
}

// --- Provider Health ---

func TestUpdateProviderHealth(t *testing.T) {
	m := newTestManager()
	m.UpdateProviderHealth("openai", 200.0, 0.01, true)

	health := m.GetProviderHealth()
	h, ok := health["openai"]
	if !ok {
		t.Fatal("expected provider health entry")
	}
	if !h.Available {
		t.Error("expected provider to be available")
	}
	if h.HealthScore <= 0 || h.HealthScore > 1.0 {
		t.Errorf("health score out of range: %v", h.HealthScore)
	}
	if h.AvgLatencyMs != 200.0 {
		t.Errorf("expected latency 200, got %v", h.AvgLatencyMs)
	}
}

func TestUpdateProviderHealthUnavailable(t *testing.T) {
	m := newTestManager()
	m.UpdateProviderHealth("broken", 0, 1.0, false)

	health := m.GetProviderHealth()
	if health["broken"].HealthScore != 0 {
		t.Errorf("expected health score 0 for unavailable, got %v", health["broken"].HealthScore)
	}
}

func TestUpdateProviderHealthHighLatency(t *testing.T) {
	m := newTestManager()
	m.UpdateProviderHealth("slow", 10000.0, 0.0, true)

	health := m.GetProviderHealth()
	if health["slow"].HealthScore > 0.6 {
		t.Errorf("expected penalized score for high latency, got %v", health["slow"].HealthScore)
	}
}

func TestUpdateProviderHealthHighErrorRate(t *testing.T) {
	m := newTestManager()
	m.UpdateProviderHealth("flaky", 100.0, 0.5, true)

	health := m.GetProviderHealth()
	if health["flaky"].HealthScore > 0.5 {
		t.Errorf("expected penalized score for high error rate, got %v", health["flaky"].HealthScore)
	}
}

// --- BestProvider ---

func TestBestProvider(t *testing.T) {
	m := newTestManager()
	m.UpdateProviderHealth("slow", 5000.0, 0.1, true)
	m.UpdateProviderHealth("fast", 100.0, 0.01, true)
	m.UpdateProviderHealth("down", 0, 0, false)

	best := m.BestProvider()
	if best != "fast" {
		t.Errorf("expected 'fast' as best provider, got %q", best)
	}
}

func TestBestProviderNoProviders(t *testing.T) {
	m := newTestManager()
	best := m.BestProvider()
	if best != "" {
		t.Errorf("expected empty string with no providers, got %q", best)
	}
}

func TestBestProviderAllDown(t *testing.T) {
	m := newTestManager()
	m.UpdateProviderHealth("p1", 0, 0, false)
	m.UpdateProviderHealth("p2", 0, 0, false)

	best := m.BestProvider()
	if best != "" {
		t.Errorf("expected empty string when all down, got %q", best)
	}
}

// --- EvaluateScaling ---

func TestEvaluateScalingScaleUp(t *testing.T) {
	m := newTestManager()
	policy := DefaultScalingPolicy()
	m.SetScalingPolicy("pool1", policy)

	decisions := m.EvaluateScaling(
		map[string]int{"pool1": 5},
		map[string]int{"pool1": 10}, // utilization = 10/5 = 2.0 > 0.8
	)
	if len(decisions) != 1 {
		t.Fatalf("expected 1 decision, got %d", len(decisions))
	}
	if decisions[0].TargetSize <= 5 {
		t.Errorf("expected scale up, got target %d", decisions[0].TargetSize)
	}
}

func TestEvaluateScalingScaleDown(t *testing.T) {
	m := newTestManager()
	policy := DefaultScalingPolicy()
	m.SetScalingPolicy("pool1", policy)

	decisions := m.EvaluateScaling(
		map[string]int{"pool1": 10},
		map[string]int{"pool1": 1}, // utilization = 1/10 = 0.1 < 0.3
	)
	if len(decisions) != 1 {
		t.Fatalf("expected 1 decision, got %d", len(decisions))
	}
	if decisions[0].TargetSize >= 10 {
		t.Errorf("expected scale down, got target %d", decisions[0].TargetSize)
	}
}

func TestEvaluateScalingNoAction(t *testing.T) {
	m := newTestManager()
	policy := DefaultScalingPolicy()
	m.SetScalingPolicy("pool1", policy)

	decisions := m.EvaluateScaling(
		map[string]int{"pool1": 10},
		map[string]int{"pool1": 5}, // utilization = 0.5, between 0.3 and 0.8
	)
	if len(decisions) != 0 {
		t.Errorf("expected no decisions, got %d", len(decisions))
	}
}

func TestEvaluateScalingNoPolicy(t *testing.T) {
	m := newTestManager()
	decisions := m.EvaluateScaling(
		map[string]int{"pool1": 5},
		map[string]int{"pool1": 10},
	)
	if len(decisions) != 0 {
		t.Errorf("expected no decisions without policy, got %d", len(decisions))
	}
}

func TestEvaluateScalingCooldown(t *testing.T) {
	m := newTestManager()
	policy := DefaultScalingPolicy()
	policy.CooldownPeriod = 1 * time.Hour
	m.SetScalingPolicy("pool1", policy)

	// First call triggers scaling
	m.EvaluateScaling(
		map[string]int{"pool1": 5},
		map[string]int{"pool1": 10},
	)
	// Second call within cooldown
	decisions := m.EvaluateScaling(
		map[string]int{"pool1": 5},
		map[string]int{"pool1": 10},
	)
	if len(decisions) != 0 {
		t.Errorf("expected no decisions during cooldown, got %d", len(decisions))
	}
}

func TestEvaluateScalingRespectsMaxWorkers(t *testing.T) {
	m := newTestManager()
	policy := DefaultScalingPolicy()
	policy.MaxWorkers = 6
	policy.ScaleUpStep = 10
	m.SetScalingPolicy("pool1", policy)

	decisions := m.EvaluateScaling(
		map[string]int{"pool1": 5},
		map[string]int{"pool1": 100},
	)
	if len(decisions) == 1 && decisions[0].TargetSize > 6 {
		t.Errorf("should not exceed max workers, got target %d", decisions[0].TargetSize)
	}
}

func TestEvaluateScalingRespectsMinWorkers(t *testing.T) {
	m := newTestManager()
	policy := DefaultScalingPolicy()
	policy.MinWorkers = 3
	policy.ScaleDownStep = 10
	m.SetScalingPolicy("pool1", policy)

	decisions := m.EvaluateScaling(
		map[string]int{"pool1": 5},
		map[string]int{"pool1": 0},
	)
	if len(decisions) == 1 && decisions[0].TargetSize < 3 {
		t.Errorf("should not go below min workers, got target %d", decisions[0].TargetSize)
	}
}

func TestEvaluateScalingAtMaxWorkers(t *testing.T) {
	m := newTestManager()
	policy := DefaultScalingPolicy()
	policy.MaxWorkers = 5
	m.SetScalingPolicy("pool1", policy)

	decisions := m.EvaluateScaling(
		map[string]int{"pool1": 5},
		map[string]int{"pool1": 100},
	)
	if len(decisions) != 0 {
		t.Errorf("should not scale up when already at max, got %d decisions", len(decisions))
	}
}

func TestEvaluateScalingZeroCurrentSize(t *testing.T) {
	m := newTestManager()
	policy := DefaultScalingPolicy()
	m.SetScalingPolicy("pool1", policy)

	decisions := m.EvaluateScaling(
		map[string]int{"pool1": 0},
		map[string]int{"pool1": 0},
	)
	// utilization = 0/0 = 0, below scale down threshold but currentSize <= minWorkers
	if len(decisions) != 0 {
		t.Errorf("expected no decisions for zero size at min, got %d", len(decisions))
	}
}

// --- ForecastWorkload ---

func TestForecastWorkloadInsufficientData(t *testing.T) {
	m := newTestManager()
	forecast := m.ForecastWorkload("pool1")
	if forecast.Trend != "unknown" {
		t.Errorf("expected unknown trend, got %s", forecast.Trend)
	}
	if forecast.Confidence > 0.2 {
		t.Errorf("expected low confidence, got %v", forecast.Confidence)
	}
}

func TestForecastWorkloadIncreasingTrend(t *testing.T) {
	m := newTestManager()
	for i := 0; i < 20; i++ {
		m.RecordMetric("queue_depth:pool1", MetricQueueDepth, float64(i*10), nil)
	}
	forecast := m.ForecastWorkload("pool1")
	if forecast.Trend != "increasing" {
		t.Errorf("expected increasing trend, got %s", forecast.Trend)
	}
	if forecast.PredictedLoad <= forecast.CurrentLoad {
		t.Error("predicted load should exceed current for increasing trend")
	}
}

func TestForecastWorkloadDecreasingTrend(t *testing.T) {
	m := newTestManager()
	for i := 20; i > 0; i-- {
		m.RecordMetric("queue_depth:pool1", MetricQueueDepth, float64(i*10), nil)
	}
	forecast := m.ForecastWorkload("pool1")
	if forecast.Trend != "decreasing" {
		t.Errorf("expected decreasing trend, got %s", forecast.Trend)
	}
}

func TestForecastWorkloadStable(t *testing.T) {
	m := newTestManager()
	for i := 0; i < 20; i++ {
		m.RecordMetric("queue_depth:pool1", MetricQueueDepth, 50.0, nil)
	}
	forecast := m.ForecastWorkload("pool1")
	if forecast.Trend != "stable" {
		t.Errorf("expected stable trend, got %s", forecast.Trend)
	}
}

func TestForecastWorkloadConfidenceScaling(t *testing.T) {
	m := newTestManager()
	for i := 0; i < 50; i++ {
		m.RecordMetric("queue_depth:pool1", MetricQueueDepth, float64(i), nil)
	}
	forecast := m.ForecastWorkload("pool1")
	if forecast.Confidence < 0.8 {
		t.Errorf("expected high confidence with 50 points, got %v", forecast.Confidence)
	}
}

// --- DetectAnomalies ---

func TestDetectAnomaliesNormal(t *testing.T) {
	m := newTestManager()
	// All values similar - no anomaly
	for i := 0; i < 20; i++ {
		m.RecordMetric("metric1", MetricLatency, 100.0, nil)
	}
	anomalies := m.DetectAnomalies()
	if len(anomalies) != 0 {
		t.Errorf("expected no anomalies for uniform data, got %d", len(anomalies))
	}
}

func TestDetectAnomaliesWithSpike(t *testing.T) {
	m := newTestManager()
	// Normal values followed by a spike
	for i := 0; i < 19; i++ {
		m.RecordMetric("metric1", MetricLatency, 100.0, nil)
	}
	m.RecordMetric("metric1", MetricLatency, 1000.0, nil) // spike

	anomalies := m.DetectAnomalies()
	if len(anomalies) == 0 {
		t.Error("expected anomaly for spike value")
	}
}

func TestDetectAnomaliesSeverityLevels(t *testing.T) {
	m := newTestManager()
	for i := 0; i < 99; i++ {
		m.RecordMetric("metric1", MetricLatency, 100.0, nil)
	}
	m.RecordMetric("metric1", MetricLatency, 10000.0, nil) // extreme spike

	anomalies := m.DetectAnomalies()
	if len(anomalies) == 0 {
		t.Fatal("expected anomaly")
	}
	if anomalies[0].Severity != "high" {
		t.Errorf("expected high severity for extreme spike, got %s", anomalies[0].Severity)
	}
}

func TestDetectAnomaliesInsufficientData(t *testing.T) {
	m := newTestManager()
	for i := 0; i < 5; i++ {
		m.RecordMetric("metric1", MetricLatency, float64(i*100), nil)
	}
	anomalies := m.DetectAnomalies()
	if len(anomalies) != 0 {
		t.Errorf("expected no anomalies with < 10 points, got %d", len(anomalies))
	}
}

// --- GetRecentAnomalies ---

func TestGetRecentAnomalies(t *testing.T) {
	m := newTestManager()
	// Create anomalies
	for i := 0; i < 19; i++ {
		m.RecordMetric("metric1", MetricLatency, 100.0, nil)
	}
	m.RecordMetric("metric1", MetricLatency, 10000.0, nil)
	m.DetectAnomalies()

	anomalies := m.GetRecentAnomalies(10)
	if len(anomalies) == 0 {
		t.Error("expected recent anomalies")
	}
}

func TestGetRecentAnomaliesEmpty(t *testing.T) {
	m := newTestManager()
	anomalies := m.GetRecentAnomalies(10)
	if len(anomalies) != 0 {
		t.Errorf("expected 0 anomalies, got %d", len(anomalies))
	}
}

func TestGetRecentAnomaliesLimitZero(t *testing.T) {
	m := newTestManager()
	anomalies := m.GetRecentAnomalies(0)
	if len(anomalies) != 0 {
		t.Errorf("expected 0 anomalies with limit 0, got %d", len(anomalies))
	}
}

// --- GetScalingHistory ---

func TestGetScalingHistory(t *testing.T) {
	m := newTestManager()
	policy := DefaultScalingPolicy()
	m.SetScalingPolicy("pool1", policy)
	m.EvaluateScaling(map[string]int{"pool1": 5}, map[string]int{"pool1": 100})

	history := m.GetScalingHistory(10)
	if len(history) == 0 {
		t.Error("expected scaling history")
	}
}

func TestGetScalingHistoryEmpty(t *testing.T) {
	m := newTestManager()
	history := m.GetScalingHistory(10)
	if len(history) != 0 {
		t.Errorf("expected empty history, got %d", len(history))
	}
}

// --- DefaultScalingPolicy ---

func TestDefaultScalingPolicy(t *testing.T) {
	p := DefaultScalingPolicy()
	if p.MinWorkers != 1 {
		t.Errorf("expected min 1, got %d", p.MinWorkers)
	}
	if p.MaxWorkers != 20 {
		t.Errorf("expected max 20, got %d", p.MaxWorkers)
	}
	if p.TargetUtilization != 0.7 {
		t.Errorf("expected target 0.7, got %v", p.TargetUtilization)
	}
}

// --- StartMetricsCollection ---

func TestStartMetricsCollection(t *testing.T) {
	m := newTestManager()
	ctx, cancel := context.WithCancel(context.Background())

	m.StartMetricsCollection(ctx, func() map[string]PoolStat {
		return map[string]PoolStat{
			"pool1": {Size: 5, QueueLen: 3, QueueCap: 100},
		}
	}, 10*time.Millisecond)

	time.Sleep(50 * time.Millisecond)
	cancel()

	m.mu.RLock()
	defer m.mu.RUnlock()
	if len(m.metrics) == 0 {
		t.Error("expected metrics to be recorded from collection")
	}
}
