package capacity

import (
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
	Timestamp time.Time         `json:"timestamp"`
	Value     float64           `json:"value"`
	Labels    map[string]string `json:"labels,omitempty"`
}

// TimeSeries stores a named time-series of data points.
type TimeSeries struct {
	Name       string        `json:"name"`
	MetricType MetricType    `json:"metric_type"`
	Points     []DataPoint   `json:"points"`
	MaxAge     time.Duration `json:"-"`
	mu         sync.Mutex
}

// Add appends a data point and evicts expired ones.
func (ts *TimeSeries) Add(value float64, labels map[string]string) {
	ts.mu.Lock()
	defer ts.mu.Unlock()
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
	ts.mu.Lock()
	defer ts.mu.Unlock()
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
	ts.mu.Lock()
	defer ts.mu.Unlock()
	if len(ts.Points) == 0 {
		return 0
	}
	return ts.Points[len(ts.Points)-1].Value
}

// Trend returns the linear trend (positive = increasing).
func (ts *TimeSeries) Trend() float64 {
	ts.mu.Lock()
	defer ts.mu.Unlock()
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
