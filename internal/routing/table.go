package routing

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"sort"
	"sync"
	"time"
)

// RoutingRecord captures a cost/quality/latency triple from execution history.
type RoutingRecord struct {
	StepType     string    `json:"step_type"`
	Handler      string    `json:"handler"`
	ModelUsed    string    `json:"model_used"`
	CostUSD      float64   `json:"cost_usd"`
	QualityScore float64   `json:"quality_score"`
	LatencyMs    float64   `json:"latency_ms"`
	Success      bool      `json:"success"`
	RecordedAt   time.Time `json:"recorded_at"`
}

// RoutingTableEntry summarizes model performance for a step type.
type RoutingTableEntry struct {
	StepType     string  `json:"step_type"`
	Handler      string  `json:"handler"`
	Model        string  `json:"model"`
	AvgCostUSD   float64 `json:"avg_cost_usd"`
	AvgQuality   float64 `json:"avg_quality"`
	AvgLatencyMs float64 `json:"avg_latency_ms"`
	SuccessRate  float64 `json:"success_rate"`
	SampleCount  int     `json:"sample_count"`
	Recommended  bool    `json:"recommended"`
}

// CostSavings tracks cost savings from auto-routing.
type CostSavings struct {
	TotalBaselineCost float64            `json:"total_baseline_cost"`
	TotalActualCost   float64            `json:"total_actual_cost"`
	TotalSaved        float64            `json:"total_saved"`
	SavingsPercent    float64            `json:"savings_percent"`
	ByModel           map[string]float64 `json:"by_model"`
	ByStepType        map[string]float64 `json:"by_step_type"`
	Period            string             `json:"period"`
}

// RoutingTable aggregates execution history into a model performance table.
type RoutingTable struct {
	mu      sync.RWMutex
	records []RoutingRecord
	maxSize int
	logger  *slog.Logger
}

// NewRoutingTable creates a routing table with history aggregation.
func NewRoutingTable(logger *slog.Logger) *RoutingTable {
	return &RoutingTable{
		maxSize: 10000,
		logger:  logger,
	}
}

// Record adds an execution record to the routing table.
func (rt *RoutingTable) Record(record RoutingRecord) {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	rt.records = append(rt.records, record)
	if len(rt.records) > rt.maxSize {
		rt.records = rt.records[len(rt.records)-rt.maxSize:]
	}
}

// BuildTable builds the routing table from aggregated records.
func (rt *RoutingTable) BuildTable() []RoutingTableEntry {
	rt.mu.RLock()
	defer rt.mu.RUnlock()

	type key struct {
		stepType, handler, model string
	}
	agg := make(map[key]*struct {
		totalCost, totalQuality, totalLatency float64
		successes, total                      int
	})

	for _, r := range rt.records {
		k := key{r.StepType, r.Handler, r.ModelUsed}
		if _, ok := agg[k]; !ok {
			agg[k] = &struct {
				totalCost, totalQuality, totalLatency float64
				successes, total                      int
			}{}
		}
		a := agg[k]
		a.totalCost += r.CostUSD
		a.totalQuality += r.QualityScore
		a.totalLatency += r.LatencyMs
		a.total++
		if r.Success {
			a.successes++
		}
	}

	entries := make([]RoutingTableEntry, 0, len(agg))
	for k, a := range agg {
		n := float64(a.total)
		entries = append(entries, RoutingTableEntry{
			StepType:     k.stepType,
			Handler:      k.handler,
			Model:        k.model,
			AvgCostUSD:   a.totalCost / n,
			AvgQuality:   a.totalQuality / n,
			AvgLatencyMs: a.totalLatency / n,
			SuccessRate:  float64(a.successes) / n,
			SampleCount:  a.total,
		})
	}

	// Mark recommendations: cheapest model meeting quality > 0.7 per step type
	byStepType := make(map[string][]int)
	for i, e := range entries {
		byStepType[e.StepType] = append(byStepType[e.StepType], i)
	}
	for _, indices := range byStepType {
		sort.Slice(indices, func(a, b int) bool {
			return entries[indices[a]].AvgCostUSD < entries[indices[b]].AvgCostUSD
		})
		for _, idx := range indices {
			if entries[idx].AvgQuality >= 0.7 && entries[idx].SuccessRate >= 0.8 {
				entries[idx].Recommended = true
				break
			}
		}
	}

	return entries
}

// ComputeSavings calculates cost savings vs always using the most expensive model.
func (rt *RoutingTable) ComputeSavings() CostSavings {
	rt.mu.RLock()
	defer rt.mu.RUnlock()

	if len(rt.records) == 0 {
		return CostSavings{Period: "all_time"}
	}

	// Find max cost model per step type as baseline
	maxCosts := make(map[string]float64)
	for _, r := range rt.records {
		if r.CostUSD > maxCosts[r.StepType] {
			maxCosts[r.StepType] = r.CostUSD
		}
	}

	var totalBaseline, totalActual float64
	byModel := make(map[string]float64)
	byStepType := make(map[string]float64)

	for _, r := range rt.records {
		baseline := maxCosts[r.StepType]
		totalBaseline += baseline
		totalActual += r.CostUSD
		saved := baseline - r.CostUSD
		byModel[r.ModelUsed] += saved
		byStepType[r.StepType] += saved
	}

	savingsPercent := 0.0
	if totalBaseline > 0 {
		savingsPercent = (totalBaseline - totalActual) / totalBaseline * 100
	}

	return CostSavings{
		TotalBaselineCost: totalBaseline,
		TotalActualCost:   totalActual,
		TotalSaved:        totalBaseline - totalActual,
		SavingsPercent:    savingsPercent,
		ByModel:           byModel,
		ByStepType:        byStepType,
		Period:            "all_time",
	}
}

// RoutingDashboardHandler provides HTTP handlers for the routing dashboard.
type RoutingDashboardHandler struct {
	table    *RoutingTable
	adaptive *AdaptiveRouter
	logger   *slog.Logger
}

// NewRoutingDashboardHandler creates routing dashboard handlers.
func NewRoutingDashboardHandler(table *RoutingTable, adaptive *AdaptiveRouter, logger *slog.Logger) *RoutingDashboardHandler {
	return &RoutingDashboardHandler{table: table, adaptive: adaptive, logger: logger}
}

// HandleGetRoutingTable returns the aggregated routing table.
func (h *RoutingDashboardHandler) HandleGetRoutingTable(w http.ResponseWriter, _ *http.Request) {
	entries := h.table.BuildTable()
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(entries) //nolint:errcheck
}

// HandleGetCostSavings returns cost savings metrics.
func (h *RoutingDashboardHandler) HandleGetCostSavings(w http.ResponseWriter, _ *http.Request) {
	savings := h.table.ComputeSavings()
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(savings) //nolint:errcheck
}

// HandleGetArmStats returns Thompson sampling arm statistics.
func (h *RoutingDashboardHandler) HandleGetArmStats(w http.ResponseWriter, _ *http.Request) {
	stats := h.adaptive.GetArmStats()
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(stats) //nolint:errcheck
}
