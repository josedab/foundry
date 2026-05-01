// Package observability provides Prometheus metrics registration and collection.
package observability

import (
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
)

var (
	WorkflowsCreated = promauto.NewCounter(prometheus.CounterOpts{
		Name: "foundry_workflows_created_total",
		Help: "Total number of workflow definitions created",
	})

	ExecutionsStarted = promauto.NewCounter(prometheus.CounterOpts{
		Name: "foundry_executions_started_total",
		Help: "Total number of workflow executions started",
	})

	ExecutionsCompleted = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "foundry_executions_completed_total",
		Help: "Total number of workflow executions completed by status",
	}, []string{"status"})

	StepDurationSeconds = promauto.NewHistogramVec(prometheus.HistogramOpts{
		Name:    "foundry_step_duration_seconds",
		Help:    "Duration of step executions in seconds",
		Buckets: prometheus.ExponentialBuckets(0.001, 2, 15), // 1ms to ~16s
	}, []string{"step_type", "status"})

	StepDispatchLatency = promauto.NewHistogram(prometheus.HistogramOpts{
		Name:    "foundry_step_dispatch_latency_seconds",
		Help:    "Latency from step becoming ready to worker receiving task",
		Buckets: prometheus.ExponentialBuckets(0.0001, 2, 12), // 0.1ms to ~200ms
	})

	WorkflowCostUSD = promauto.NewHistogram(prometheus.HistogramOpts{
		Name:    "foundry_workflow_cost_usd",
		Help:    "Cost of workflow executions in USD",
		Buckets: []float64{0.001, 0.01, 0.05, 0.1, 0.5, 1, 5, 10, 50},
	})

	ActiveExecutions = promauto.NewGauge(prometheus.GaugeOpts{
		Name: "foundry_active_executions",
		Help: "Number of currently active workflow executions",
	})

	WorkerPoolSize = promauto.NewGaugeVec(prometheus.GaugeOpts{
		Name: "foundry_worker_pool_size",
		Help: "Number of workers in each pool",
	}, []string{"pool"})

	WorkerQueueDepth = promauto.NewGaugeVec(prometheus.GaugeOpts{
		Name: "foundry_worker_queue_depth",
		Help: "Number of tasks waiting in each worker pool queue",
	}, []string{"pool"})
)
