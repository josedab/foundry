package api

import (
	"encoding/json"
	"net/http"
	"time"

	"github.com/foundry-ai/foundry/internal/cost"
)

// handleAnalyticsSummary returns a tenant usage summary.
func (s *RESTServer) handleAnalyticsSummary(w http.ResponseWriter, r *http.Request) {
	tenant := r.URL.Query().Get("tenant")
	period, ok := parseTimePeriod(r)
	if !ok {
		writeError(w, r, http.StatusBadRequest, "invalid start/end time format, use RFC3339")
		return
	}
	summary := s.analyticsService.GetTenantSummary(tenant, period)
	writeJSON(w, http.StatusOK, summary)
}

// handleAnalyticsCostTrends returns cost trend data.
func (s *RESTServer) handleAnalyticsCostTrends(w http.ResponseWriter, r *http.Request) {
	tenant := r.URL.Query().Get("tenant")
	granularity := r.URL.Query().Get("granularity")
	if granularity == "" {
		granularity = "daily"
	}
	period, ok := parseTimePeriod(r)
	if !ok {
		writeError(w, r, http.StatusBadRequest, "invalid start/end time format, use RFC3339")
		return
	}
	trends := s.analyticsService.GetCostTrends(tenant, period, granularity)
	writeJSON(w, http.StatusOK, trends)
}

// handleAnalyticsModelUsage returns model usage breakdown.
func (s *RESTServer) handleAnalyticsModelUsage(w http.ResponseWriter, r *http.Request) {
	tenant := r.URL.Query().Get("tenant")
	period, ok := parseTimePeriod(r)
	if !ok {
		writeError(w, r, http.StatusBadRequest, "invalid start/end time format, use RFC3339")
		return
	}
	usage := s.analyticsService.GetModelUsage(tenant, period)
	writeJSON(w, http.StatusOK, usage)
}

// handleAnalyticsLatency returns latency percentiles.
func (s *RESTServer) handleAnalyticsLatency(w http.ResponseWriter, r *http.Request) {
	tenant := r.URL.Query().Get("tenant")
	period, ok := parseTimePeriod(r)
	if !ok {
		writeError(w, r, http.StatusBadRequest, "invalid start/end time format, use RFC3339")
		return
	}
	percentiles := s.analyticsService.GetLatencyPercentiles(tenant, period)
	writeJSON(w, http.StatusOK, percentiles)
}

// handleAnalyticsAnomalies detects cost anomalies.
func (s *RESTServer) handleAnalyticsAnomalies(w http.ResponseWriter, r *http.Request) {
	tenant := r.URL.Query().Get("tenant")
	anomalies := s.analyticsService.DetectAnomalies(tenant)
	if anomalies == nil {
		anomalies = []cost.Alert{}
	}
	writeJSON(w, http.StatusOK, anomalies)
}

// handleAnalyticsPatterns returns execution patterns.
func (s *RESTServer) handleAnalyticsPatterns(w http.ResponseWriter, r *http.Request) {
	tenant := r.URL.Query().Get("tenant")
	period, ok := parseTimePeriod(r)
	if !ok {
		writeError(w, r, http.StatusBadRequest, "invalid start/end time format, use RFC3339")
		return
	}
	patterns := s.analyticsService.GetExecutionPatterns(tenant, period)
	writeJSON(w, http.StatusOK, patterns)
}

// handleAnalyticsSetBudget sets a budget for a tenant.
func (s *RESTServer) handleAnalyticsSetBudget(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxBodySize)
	var budget cost.Budget
	if err := json.NewDecoder(r.Body).Decode(&budget); err != nil {
		writeError(w, r, http.StatusBadRequest, "invalid budget payload")
		return
	}
	if budget.Owner == "" {
		writeError(w, r, http.StatusBadRequest, "owner is required")
		return
	}
	s.analyticsService.Analytics().SetBudget(&budget)
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

// handleAnalyticsForecast returns cost forecast for a tenant.
func (s *RESTServer) handleAnalyticsForecast(w http.ResponseWriter, r *http.Request) {
	tenant := r.URL.Query().Get("tenant")
	forecast := s.analyticsService.Analytics().GetForecast(tenant)
	writeJSON(w, http.StatusOK, forecast)
}

// handleAnalyticsAlerts returns all alerts.
func (s *RESTServer) handleAnalyticsAlerts(w http.ResponseWriter, r *http.Request) {
	alerts := s.analyticsService.Analytics().GetAlerts()
	if alerts == nil {
		alerts = []cost.Alert{}
	}
	writeJSON(w, http.StatusOK, alerts)
}

// parseTimePeriod extracts start/end query params as a TimePeriod.
func parseTimePeriod(r *http.Request) (cost.TimePeriod, bool) {
	startStr := r.URL.Query().Get("start")
	endStr := r.URL.Query().Get("end")

	period := cost.TimePeriod{
		Start: time.Now().UTC().AddDate(0, 0, -30),
		End:   time.Now().UTC(),
	}

	if startStr != "" {
		t, err := time.Parse(time.RFC3339, startStr)
		if err != nil {
			return period, false
		}
		period.Start = t
	}
	if endStr != "" {
		t, err := time.Parse(time.RFC3339, endStr)
		if err != nil {
			return period, false
		}
		period.End = t
	}
	return period, true
}
