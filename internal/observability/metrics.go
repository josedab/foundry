// Package observability provides Prometheus metrics registration and collection.
package observability

import (
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
)

// Known label value sets for cardinality control.
var (
	knownPoolNames = map[string]bool{
		"inference": true, "io": true, "cpu": true,
		"human_approval": true, "default": true,
	}
	knownStepTypes = map[string]bool{
		"inference": true, "io": true, "cpu": true,
		"human_approval": true, "eval": true, "memory": true,
		"ensemble": true, "multimodal": true, "transform": true,
		"condition": true, "default": true,
	}
	knownStatuses = map[string]bool{
		"completed": true, "failed": true, "cancelled": true,
		"timed_out": true, "running": true, "pending": true,
		"suspended": true,
	}
)

// SanitizePoolName returns the pool name if known, otherwise "other".
func SanitizePoolName(name string) string {
	if knownPoolNames[name] {
		return name
	}
	return "other"
}

// SanitizeStepType returns the step type if known, otherwise "other".
func SanitizeStepType(t string) string {
	if knownStepTypes[t] {
		return t
	}
	return "other"
}

// SanitizeStatus returns the status if known, otherwise "other".
func SanitizeStatus(s string) string {
	if knownStatuses[s] {
		return s
	}
	return "other"
}

var (
	// WorkflowsCreated counts the total number of workflow definitions created.
	WorkflowsCreated = promauto.NewCounter(prometheus.CounterOpts{
		Name: "foundry_workflows_created_total",
		Help: "Total number of workflow definitions created",
	})

	// ExecutionsStarted counts the total number of workflow executions started.
	ExecutionsStarted = promauto.NewCounter(prometheus.CounterOpts{
		Name: "foundry_executions_started_total",
		Help: "Total number of workflow executions started",
	})

	// ExecutionsCompleted counts workflow executions that reached a terminal state, labeled by status.
	ExecutionsCompleted = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "foundry_executions_completed_total",
		Help: "Total number of workflow executions completed by status",
	}, []string{"status"})

	// StepDurationSeconds records the duration of step executions, labeled by step type and status.
	StepDurationSeconds = promauto.NewHistogramVec(prometheus.HistogramOpts{
		Name:    "foundry_step_duration_seconds",
		Help:    "Duration of step executions in seconds",
		Buckets: prometheus.ExponentialBuckets(0.001, 2, 15), // 1ms to ~16s
	}, []string{"step_type", "status"})

	// StepDispatchLatency records the latency from a step becoming ready to being picked up by a worker.
	StepDispatchLatency = promauto.NewHistogram(prometheus.HistogramOpts{
		Name:    "foundry_step_dispatch_latency_seconds",
		Help:    "Latency from step becoming ready to worker receiving task",
		Buckets: prometheus.ExponentialBuckets(0.0001, 2, 12), // 0.1ms to ~200ms
	})

	// WorkflowCostUSD records the total cost of completed workflow executions in USD.
	WorkflowCostUSD = promauto.NewHistogram(prometheus.HistogramOpts{
		Name:    "foundry_workflow_cost_usd",
		Help:    "Cost of workflow executions in USD",
		Buckets: []float64{0.001, 0.01, 0.05, 0.1, 0.5, 1, 5, 10, 50},
	})

	// ActiveExecutions tracks the number of currently running or suspended workflow executions.
	ActiveExecutions = promauto.NewGauge(prometheus.GaugeOpts{
		Name: "foundry_active_executions",
		Help: "Number of currently active workflow executions",
	})

	// WorkerPoolSize reports the number of workers in each pool, labeled by pool name.
	WorkerPoolSize = promauto.NewGaugeVec(prometheus.GaugeOpts{
		Name: "foundry_worker_pool_size",
		Help: "Number of workers in each pool",
	}, []string{"pool"})

	// WorkerQueueDepth reports the number of tasks waiting in each worker pool queue.
	WorkerQueueDepth = promauto.NewGaugeVec(prometheus.GaugeOpts{
		Name: "foundry_worker_queue_depth",
		Help: "Number of tasks waiting in each worker pool queue",
	}, []string{"pool"})
)
