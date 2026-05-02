package observability

import (
	"testing"

	"github.com/prometheus/client_golang/prometheus"
)

func TestMetricsRegistered(t *testing.T) {
	// Verify all metrics are registered without panics by collecting them.
	// promauto registers metrics with the default registry at init time.
	metrics := []prometheus.Collector{
		WorkflowsCreated,
		ExecutionsStarted,
		ExecutionsCompleted,
		StepDurationSeconds,
		StepDispatchLatency,
		WorkflowCostUSD,
		ActiveExecutions,
		WorkerPoolSize,
		WorkerQueueDepth,
	}
	for _, m := range metrics {
		if m == nil {
			t.Fatal("expected non-nil metric collector")
		}
	}
}

func TestMetricsCanBeUsed(t *testing.T) {
	// Verify counters, gauges, and histograms can be incremented/observed
	// without panicking (catches duplicate registration issues).
	WorkflowsCreated.Inc()
	ExecutionsStarted.Inc()
	ExecutionsCompleted.WithLabelValues("completed").Inc()
	StepDurationSeconds.WithLabelValues("inference", "completed").Observe(1.5)
	StepDispatchLatency.Observe(0.01)
	WorkflowCostUSD.Observe(0.5)
	ActiveExecutions.Inc()
	ActiveExecutions.Dec()
	WorkerPoolSize.WithLabelValues("default").Set(4)
	WorkerQueueDepth.WithLabelValues("default").Set(0)
}
