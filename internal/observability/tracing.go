package observability

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"sort"
	"sync"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
)

// LLM-specific Prometheus metrics for observability.
var (
	LLMTokensInput = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "foundry_llm_tokens_input_total",
		Help: "Total input tokens sent to LLM providers",
	}, []string{"provider", "model"})

	LLMTokensOutput = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "foundry_llm_tokens_output_total",
		Help: "Total output tokens received from LLM providers",
	}, []string{"provider", "model"})

	LLMRequestDuration = promauto.NewHistogramVec(prometheus.HistogramOpts{
		Name:    "foundry_llm_request_duration_seconds",
		Help:    "Duration of LLM API requests in seconds",
		Buckets: prometheus.ExponentialBuckets(0.1, 2, 12),
	}, []string{"provider", "model", "status"})

	LLMCostUSD = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "foundry_llm_cost_usd_total",
		Help: "Total cost of LLM API calls in USD",
	}, []string{"provider", "model"})

	LLMRequestsTotal = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "foundry_llm_requests_total",
		Help: "Total number of LLM API requests",
	}, []string{"provider", "model", "status"})

	LLMCacheHits = promauto.NewCounter(prometheus.CounterOpts{
		Name: "foundry_llm_cache_hits_total",
		Help: "Total semantic cache hits",
	})

	LLMCacheMisses = promauto.NewCounter(prometheus.CounterOpts{
		Name: "foundry_llm_cache_misses_total",
		Help: "Total semantic cache misses",
	})
)

// PromptTrace records a complete prompt/completion pair with metadata.
type PromptTrace struct {
	ID           string                 `json:"id"`
	ExecutionID  string                 `json:"execution_id"`
	StepID       string                 `json:"step_id"`
	Provider     string                 `json:"provider"`
	Model        string                 `json:"model"`
	Prompt       string                 `json:"prompt"`
	SystemPrompt string                 `json:"system_prompt,omitempty"`
	Completion   string                 `json:"completion"`
	InputTokens  int                    `json:"input_tokens"`
	OutputTokens int                    `json:"output_tokens"`
	CostUSD      float64                `json:"cost_usd"`
	LatencyMs    float64                `json:"latency_ms"`
	Temperature  float64                `json:"temperature,omitempty"`
	MaxTokens    int                    `json:"max_tokens,omitempty"`
	ToolCalls    int                    `json:"tool_calls,omitempty"`
	CacheHit     bool                   `json:"cache_hit"`
	Error        string                 `json:"error,omitempty"`
	Metadata     map[string]interface{} `json:"metadata,omitempty"`
	RecordedAt   time.Time              `json:"recorded_at"`
}

// TokenUsageHeatmap aggregates token usage by model and hour.
type TokenUsageHeatmap struct {
	Model   string  `json:"model"`
	Hour    int     `json:"hour"`
	Day     string  `json:"day"`
	Input   int     `json:"input_tokens"`
	Output  int     `json:"output_tokens"`
	CostUSD float64 `json:"cost_usd"`
	Count   int     `json:"count"`
}

// LatencySpan represents a span in the latency flame graph.
type LatencySpan struct {
	StepID    string  `json:"step_id"`
	Handler   string  `json:"handler"`
	Model     string  `json:"model,omitempty"`
	StartMs   float64 `json:"start_ms"`
	DurationMs float64 `json:"duration_ms"`
	CostUSD   float64 `json:"cost_usd"`
	Depth     int     `json:"depth"`
}

// CostWaterfall represents a cost waterfall entry.
type CostWaterfallEntry struct {
	StepID     string  `json:"step_id"`
	StepName   string  `json:"step_name"`
	Handler    string  `json:"handler"`
	CostUSD    float64 `json:"cost_usd"`
	Cumulative float64 `json:"cumulative"`
	Percent    float64 `json:"percent"`
}

// CostAnomaly represents a detected cost anomaly.
type CostAnomaly struct {
	ExecutionID string    `json:"execution_id"`
	StepID      string    `json:"step_id"`
	Model       string    `json:"model"`
	ActualCost  float64   `json:"actual_cost"`
	ExpectedCost float64  `json:"expected_cost"`
	Deviation   float64   `json:"deviation_percent"`
	Severity    string    `json:"severity"` // "warning", "critical"
	DetectedAt  time.Time `json:"detected_at"`
}

// TenantUsage tracks per-tenant LLM usage.
type TenantUsage struct {
	TenantID    string  `json:"tenant_id"`
	TotalCost   float64 `json:"total_cost_usd"`
	TotalTokens int     `json:"total_tokens"`
	RequestCount int    `json:"request_count"`
	TopModels   []ModelUsage `json:"top_models"`
}

// ModelUsage tracks usage for a specific model.
type ModelUsage struct {
	Model    string  `json:"model"`
	CostUSD  float64 `json:"cost_usd"`
	Requests int     `json:"requests"`
	Tokens   int     `json:"tokens"`
}

// TraceStore stores and queries prompt traces.
type TraceStore struct {
	mu     sync.RWMutex
	traces []PromptTrace
	maxSize int
	anomalyThreshold float64 // standard deviations for anomaly detection
	logger *slog.Logger
}

// NewTraceStore creates a new trace store.
func NewTraceStore(logger *slog.Logger) *TraceStore {
	return &TraceStore{
		maxSize:          50000,
		anomalyThreshold: 3.0,
		logger:           logger,
	}
}

// Record adds a prompt trace.
func (ts *TraceStore) Record(trace PromptTrace) {
	ts.mu.Lock()
	defer ts.mu.Unlock()

	trace.RecordedAt = time.Now().UTC()
	ts.traces = append(ts.traces, trace)
	if len(ts.traces) > ts.maxSize {
		ts.traces = ts.traces[len(ts.traces)-ts.maxSize:]
	}

	// Update Prometheus metrics
	LLMTokensInput.WithLabelValues(SanitizeProvider(trace.Provider), trace.Model).Add(float64(trace.InputTokens))
	LLMTokensOutput.WithLabelValues(SanitizeProvider(trace.Provider), trace.Model).Add(float64(trace.OutputTokens))
	LLMCostUSD.WithLabelValues(SanitizeProvider(trace.Provider), trace.Model).Add(trace.CostUSD)

	status := "success"
	if trace.Error != "" {
		status = "error"
	}
	LLMRequestsTotal.WithLabelValues(SanitizeProvider(trace.Provider), trace.Model, status).Inc()
	LLMRequestDuration.WithLabelValues(SanitizeProvider(trace.Provider), trace.Model, status).Observe(trace.LatencyMs / 1000.0)

	if trace.CacheHit {
		LLMCacheHits.Inc()
	} else {
		LLMCacheMisses.Inc()
	}
}

// GetTraces returns traces filtered by execution ID.
func (ts *TraceStore) GetTraces(executionID string, limit int) []PromptTrace {
	ts.mu.RLock()
	defer ts.mu.RUnlock()

	var results []PromptTrace
	for i := len(ts.traces) - 1; i >= 0 && len(results) < limit; i-- {
		if executionID == "" || ts.traces[i].ExecutionID == executionID {
			results = append(results, ts.traces[i])
		}
	}
	return results
}

// GetTokenHeatmap returns token usage aggregated by model and hour.
func (ts *TraceStore) GetTokenHeatmap(since time.Time) []TokenUsageHeatmap {
	ts.mu.RLock()
	defer ts.mu.RUnlock()

	type key struct {
		model string
		day   string
		hour  int
	}
	agg := make(map[key]*TokenUsageHeatmap)

	for _, t := range ts.traces {
		if t.RecordedAt.Before(since) {
			continue
		}
		k := key{t.Model, t.RecordedAt.Format("2006-01-02"), t.RecordedAt.Hour()}
		if _, ok := agg[k]; !ok {
			agg[k] = &TokenUsageHeatmap{Model: t.Model, Day: k.day, Hour: k.hour}
		}
		h := agg[k]
		h.Input += t.InputTokens
		h.Output += t.OutputTokens
		h.CostUSD += t.CostUSD
		h.Count++
	}

	results := make([]TokenUsageHeatmap, 0, len(agg))
	for _, h := range agg {
		results = append(results, *h)
	}
	return results
}

// GetCostWaterfall returns a cost waterfall for an execution.
func (ts *TraceStore) GetCostWaterfall(executionID string) []CostWaterfallEntry {
	ts.mu.RLock()
	defer ts.mu.RUnlock()

	var entries []CostWaterfallEntry
	var totalCost float64
	for _, t := range ts.traces {
		if t.ExecutionID != executionID {
			continue
		}
		totalCost += t.CostUSD
	}

	cumulative := 0.0
	for _, t := range ts.traces {
		if t.ExecutionID != executionID {
			continue
		}
		cumulative += t.CostUSD
		pct := 0.0
		if totalCost > 0 {
			pct = t.CostUSD / totalCost * 100
		}
		entries = append(entries, CostWaterfallEntry{
			StepID:     t.StepID,
			StepName:   t.StepID,
			Handler:    t.Model,
			CostUSD:    t.CostUSD,
			Cumulative: cumulative,
			Percent:    pct,
		})
	}
	return entries
}

// DetectAnomalies finds cost anomalies based on statistical deviation.
func (ts *TraceStore) DetectAnomalies() []CostAnomaly {
	ts.mu.RLock()
	defer ts.mu.RUnlock()

	// Compute mean and stddev per model
	type stats struct {
		sum, sumSq float64
		count      int
	}
	modelStats := make(map[string]*stats)
	for _, t := range ts.traces {
		if t.Error != "" {
			continue
		}
		s, ok := modelStats[t.Model]
		if !ok {
			s = &stats{}
			modelStats[t.Model] = s
		}
		s.sum += t.CostUSD
		s.sumSq += t.CostUSD * t.CostUSD
		s.count++
	}

	var anomalies []CostAnomaly
	for _, t := range ts.traces {
		if t.Error != "" || t.CostUSD == 0 {
			continue
		}
		s, ok := modelStats[t.Model]
		if !ok || s.count < 10 {
			continue
		}
		mean := s.sum / float64(s.count)
		variance := s.sumSq/float64(s.count) - mean*mean
		if variance <= 0 {
			continue
		}
		stddev := 0.0
		if variance > 0 {
			stddev = sqrt(variance)
		}
		if stddev == 0 {
			continue
		}
		deviation := (t.CostUSD - mean) / stddev
		if deviation > ts.anomalyThreshold {
			severity := "warning"
			if deviation > ts.anomalyThreshold*2 {
				severity = "critical"
			}
			anomalies = append(anomalies, CostAnomaly{
				ExecutionID:  t.ExecutionID,
				StepID:       t.StepID,
				Model:        t.Model,
				ActualCost:   t.CostUSD,
				ExpectedCost: mean,
				Deviation:    deviation * 100 / ts.anomalyThreshold,
				Severity:     severity,
				DetectedAt:   time.Now().UTC(),
			})
		}
	}
	return anomalies
}

// GetTenantUsage returns usage aggregated by tenant (namespace).
func (ts *TraceStore) GetTenantUsage() []TenantUsage {
	ts.mu.RLock()
	defer ts.mu.RUnlock()

	type tenantAgg struct {
		cost     float64
		tokens   int
		requests int
		models   map[string]*ModelUsage
	}

	tenants := make(map[string]*tenantAgg)
	for _, t := range ts.traces {
		tenant := t.ExecutionID // Use execution ID as tenant proxy
		if ns, ok := t.Metadata["namespace"].(string); ok && ns != "" {
			tenant = ns
		}
		a, ok := tenants[tenant]
		if !ok {
			a = &tenantAgg{models: make(map[string]*ModelUsage)}
			tenants[tenant] = a
		}
		a.cost += t.CostUSD
		a.tokens += t.InputTokens + t.OutputTokens
		a.requests++

		m, ok := a.models[t.Model]
		if !ok {
			m = &ModelUsage{Model: t.Model}
			a.models[t.Model] = m
		}
		m.CostUSD += t.CostUSD
		m.Requests++
		m.Tokens += t.InputTokens + t.OutputTokens
	}

	var results []TenantUsage
	for id, a := range tenants {
		usage := TenantUsage{
			TenantID:     id,
			TotalCost:    a.cost,
			TotalTokens:  a.tokens,
			RequestCount: a.requests,
		}
		for _, m := range a.models {
			usage.TopModels = append(usage.TopModels, *m)
		}
		sort.Slice(usage.TopModels, func(i, j int) bool {
			return usage.TopModels[i].CostUSD > usage.TopModels[j].CostUSD
		})
		if len(usage.TopModels) > 5 {
			usage.TopModels = usage.TopModels[:5]
		}
		results = append(results, usage)
	}
	return results
}

func sqrt(x float64) float64 {
	if x <= 0 {
		return 0
	}
	z := x
	for i := 0; i < 100; i++ {
		z = (z + x/z) / 2
	}
	return z
}

// SanitizeProvider returns a known provider label or "other".
func SanitizeProvider(p string) string {
	switch p {
	case "openai", "anthropic", "google", "ollama":
		return p
	default:
		return "other"
	}
}

// TracingAPIHandler provides HTTP handlers for the tracing dashboard.
type TracingAPIHandler struct {
	store  *TraceStore
	logger *slog.Logger
}

// NewTracingAPIHandler creates tracing API handlers.
func NewTracingAPIHandler(store *TraceStore, logger *slog.Logger) *TracingAPIHandler {
	return &TracingAPIHandler{store: store, logger: logger}
}

// HandleGetTraces returns prompt traces.
func (h *TracingAPIHandler) HandleGetTraces(w http.ResponseWriter, r *http.Request) {
	executionID := r.URL.Query().Get("execution_id")
	traces := h.store.GetTraces(executionID, 100)
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(traces) //nolint:errcheck
}

// HandleGetHeatmap returns token usage heatmap data.
func (h *TracingAPIHandler) HandleGetHeatmap(w http.ResponseWriter, _ *http.Request) {
	since := time.Now().Add(-7 * 24 * time.Hour)
	heatmap := h.store.GetTokenHeatmap(since)
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(heatmap) //nolint:errcheck
}

// HandleGetWaterfall returns cost waterfall for an execution.
func (h *TracingAPIHandler) HandleGetWaterfall(w http.ResponseWriter, r *http.Request) {
	executionID := r.URL.Query().Get("execution_id")
	if executionID == "" {
		http.Error(w, "execution_id required", http.StatusBadRequest)
		return
	}
	waterfall := h.store.GetCostWaterfall(executionID)
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(waterfall) //nolint:errcheck
}

// HandleGetAnomalies returns detected cost anomalies.
func (h *TracingAPIHandler) HandleGetAnomalies(w http.ResponseWriter, _ *http.Request) {
	anomalies := h.store.DetectAnomalies()
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(anomalies) //nolint:errcheck
}

// HandleGetTenantUsage returns per-tenant usage dashboards.
func (h *TracingAPIHandler) HandleGetTenantUsage(w http.ResponseWriter, _ *http.Request) {
	usage := h.store.GetTenantUsage()
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(usage) //nolint:errcheck
}
