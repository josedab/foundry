package dashboard

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"sort"
	"sync"
	"time"
)

// CostAnalytics provides cost breakdown and trending data.
type CostAnalytics struct {
	TotalCostUSD      float64                `json:"total_cost_usd"`
	PeriodStart       time.Time              `json:"period_start"`
	PeriodEnd         time.Time              `json:"period_end"`
	CostByWorkflow    map[string]float64     `json:"cost_by_workflow"`
	CostByProvider    map[string]float64     `json:"cost_by_provider"`
	CostByDay         []DailyCost            `json:"cost_by_day"`
	TopSteps          []StepCostEntry        `json:"top_steps"`
	ExecutionCount    int                    `json:"execution_count"`
	AvgCostPerExec    float64                `json:"avg_cost_per_execution"`
	BudgetUtilization float64                `json:"budget_utilization_pct"`
}

// DailyCost represents cost for a single day.
type DailyCost struct {
	Date     string  `json:"date"`
	CostUSD  float64 `json:"cost_usd"`
	ExecCount int    `json:"execution_count"`
}

// StepCostEntry ranks steps by cost.
type StepCostEntry struct {
	StepID      string  `json:"step_id"`
	Handler     string  `json:"handler"`
	TotalCost   float64 `json:"total_cost_usd"`
	Invocations int     `json:"invocations"`
	AvgCost     float64 `json:"avg_cost_usd"`
}

// ExecutionEvent is an SSE event for real-time monitoring.
type ExecutionEvent struct {
	Type      string      `json:"type"` // execution_started, step_started, step_completed, execution_completed, cost_update
	Timestamp time.Time   `json:"timestamp"`
	Data      interface{} `json:"data"`
}

// MonitoringHub manages SSE connections for real-time execution monitoring.
type MonitoringHub struct {
	mu      sync.RWMutex
	clients map[string]chan ExecutionEvent // clientID → channel
	logger  *slog.Logger
}

// NewMonitoringHub creates a new SSE monitoring hub.
func NewMonitoringHub(logger *slog.Logger) *MonitoringHub {
	return &MonitoringHub{
		clients: make(map[string]chan ExecutionEvent),
		logger:  logger,
	}
}

// Subscribe registers a new SSE client.
func (mh *MonitoringHub) Subscribe(clientID string) chan ExecutionEvent {
	mh.mu.Lock()
	defer mh.mu.Unlock()
	ch := make(chan ExecutionEvent, 64)
	mh.clients[clientID] = ch
	mh.logger.Debug("monitoring client subscribed", slog.String("client_id", clientID))
	return ch
}

// Unsubscribe removes an SSE client.
func (mh *MonitoringHub) Unsubscribe(clientID string) {
	mh.mu.Lock()
	defer mh.mu.Unlock()
	if ch, ok := mh.clients[clientID]; ok {
		close(ch)
		delete(mh.clients, clientID)
	}
}

// Broadcast sends an event to all connected clients.
func (mh *MonitoringHub) Broadcast(event ExecutionEvent) {
	mh.mu.RLock()
	defer mh.mu.RUnlock()
	for _, ch := range mh.clients {
		select {
		case ch <- event:
		default:
			// Drop event if client buffer is full
		}
	}
}

// HandleSSE serves Server-Sent Events for real-time monitoring.
func (mh *MonitoringHub) HandleSSE(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "SSE not supported", http.StatusInternalServerError)
		return
	}

	clientID := r.URL.Query().Get("client_id")
	if clientID == "" {
		clientID = fmt.Sprintf("client_%d", time.Now().UnixNano())
	}

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("Access-Control-Allow-Origin", "*")

	ch := mh.Subscribe(clientID)
	defer mh.Unsubscribe(clientID)

	// Send initial connection event
	data, _ := json.Marshal(ExecutionEvent{
		Type:      "connected",
		Timestamp: time.Now().UTC(),
		Data:      map[string]string{"client_id": clientID},
	})
	fmt.Fprintf(w, "data: %s\n\n", data)
	flusher.Flush()

	for {
		select {
		case <-r.Context().Done():
			return
		case event, ok := <-ch:
			if !ok {
				return
			}
			data, err := json.Marshal(event)
			if err != nil {
				continue
			}
			fmt.Fprintf(w, "event: %s\ndata: %s\n\n", event.Type, data)
			flusher.Flush()
		}
	}
}

// CostTracker collects cost data for analytics.
type CostTracker struct {
	mu      sync.RWMutex
	records []CostRecord
}

// CostRecord is a single cost entry.
type CostRecord struct {
	WorkflowID  string    `json:"workflow_id"`
	ExecutionID string    `json:"execution_id"`
	StepID      string    `json:"step_id"`
	Handler     string    `json:"handler"`
	Provider    string    `json:"provider"`
	CostUSD     float64   `json:"cost_usd"`
	Timestamp   time.Time `json:"timestamp"`
}

// NewCostTracker creates a new cost tracker.
func NewCostTracker() *CostTracker {
	return &CostTracker{}
}

// Record adds a cost entry.
func (ct *CostTracker) Record(rec CostRecord) {
	ct.mu.Lock()
	defer ct.mu.Unlock()
	ct.records = append(ct.records, rec)
}

// GetAnalytics computes cost analytics for a time range.
func (ct *CostTracker) GetAnalytics(from, to time.Time, budgetUSD float64) CostAnalytics {
	ct.mu.RLock()
	defer ct.mu.RUnlock()

	analytics := CostAnalytics{
		PeriodStart:    from,
		PeriodEnd:      to,
		CostByWorkflow: make(map[string]float64),
		CostByProvider: make(map[string]float64),
	}

	dailyCosts := make(map[string]*DailyCost)
	stepCosts := make(map[string]*StepCostEntry)
	execSeen := make(map[string]bool)

	for _, rec := range ct.records {
		if rec.Timestamp.Before(from) || rec.Timestamp.After(to) {
			continue
		}

		analytics.TotalCostUSD += rec.CostUSD
		analytics.CostByWorkflow[rec.WorkflowID] += rec.CostUSD
		if rec.Provider != "" {
			analytics.CostByProvider[rec.Provider] += rec.CostUSD
		}

		day := rec.Timestamp.Format("2006-01-02")
		if dc, ok := dailyCosts[day]; ok {
			dc.CostUSD += rec.CostUSD
		} else {
			dailyCosts[day] = &DailyCost{Date: day, CostUSD: rec.CostUSD}
		}

		if !execSeen[rec.ExecutionID] {
			execSeen[rec.ExecutionID] = true
			analytics.ExecutionCount++
			if dc, ok := dailyCosts[day]; ok {
				dc.ExecCount++
			}
		}

		key := rec.StepID + ":" + rec.Handler
		if sc, ok := stepCosts[key]; ok {
			sc.TotalCost += rec.CostUSD
			sc.Invocations++
			sc.AvgCost = sc.TotalCost / float64(sc.Invocations)
		} else {
			stepCosts[key] = &StepCostEntry{
				StepID:      rec.StepID,
				Handler:     rec.Handler,
				TotalCost:   rec.CostUSD,
				Invocations: 1,
				AvgCost:     rec.CostUSD,
			}
		}
	}

	if analytics.ExecutionCount > 0 {
		analytics.AvgCostPerExec = analytics.TotalCostUSD / float64(analytics.ExecutionCount)
	}
	if budgetUSD > 0 {
		analytics.BudgetUtilization = (analytics.TotalCostUSD / budgetUSD) * 100
	}

	// Sort daily costs
	for _, dc := range dailyCosts {
		analytics.CostByDay = append(analytics.CostByDay, *dc)
	}
	sort.Slice(analytics.CostByDay, func(i, j int) bool {
		return analytics.CostByDay[i].Date < analytics.CostByDay[j].Date
	})

	// Top steps by cost
	for _, sc := range stepCosts {
		analytics.TopSteps = append(analytics.TopSteps, *sc)
	}
	sort.Slice(analytics.TopSteps, func(i, j int) bool {
		return analytics.TopSteps[i].TotalCost > analytics.TopSteps[j].TotalCost
	})
	if len(analytics.TopSteps) > 10 {
		analytics.TopSteps = analytics.TopSteps[:10]
	}

	return analytics
}

// DashboardAPIHandler provides HTTP handlers for the dashboard v2.
type DashboardAPIHandler struct {
	monitor      *MonitoringHub
	costTracker  *CostTracker
	logger       *slog.Logger
}

// NewDashboardAPIHandler creates dashboard API handlers.
func NewDashboardAPIHandler(monitor *MonitoringHub, costTracker *CostTracker, logger *slog.Logger) *DashboardAPIHandler {
	return &DashboardAPIHandler{
		monitor:     monitor,
		costTracker: costTracker,
		logger:      logger,
	}
}

// HandleCostAnalytics returns cost analytics.
func (h *DashboardAPIHandler) HandleCostAnalytics(w http.ResponseWriter, r *http.Request) {
	days := 30
	if d := r.URL.Query().Get("days"); d != "" {
		fmt.Sscanf(d, "%d", &days)
	}
	budget := 0.0
	if b := r.URL.Query().Get("budget"); b != "" {
		fmt.Sscanf(b, "%f", &budget)
	}

	to := time.Now().UTC()
	from := to.AddDate(0, 0, -days)

	analytics := h.costTracker.GetAnalytics(from, to, budget)
	writeStudioJSON(w, http.StatusOK, analytics)
}

// HandleMonitorSSE proxies to the monitoring hub SSE handler.
func (h *DashboardAPIHandler) HandleMonitorSSE(w http.ResponseWriter, r *http.Request) {
	h.monitor.HandleSSE(w, r)
}

// TeamAdmin provides team management for the dashboard.
type TeamAdmin struct {
	mu      sync.RWMutex
	members map[string][]TeamMemberView // tenantID → members
}

// TeamMemberView is the dashboard view of a team member.
type TeamMemberView struct {
	ID          string    `json:"id"`
	Email       string    `json:"email"`
	Name        string    `json:"name"`
	Role        string    `json:"role"`
	LastActive  time.Time `json:"last_active"`
	Executions  int       `json:"executions"`
	TotalCost   float64   `json:"total_cost_usd"`
}

// NewTeamAdmin creates a new team admin.
func NewTeamAdmin() *TeamAdmin {
	return &TeamAdmin{members: make(map[string][]TeamMemberView)}
}

// AddMember adds a team member to the dashboard view.
func (ta *TeamAdmin) AddMember(tenantID string, member TeamMemberView) {
	ta.mu.Lock()
	defer ta.mu.Unlock()
	ta.members[tenantID] = append(ta.members[tenantID], member)
}

// ListMembers returns all members for a tenant.
func (ta *TeamAdmin) ListMembers(tenantID string) []TeamMemberView {
	ta.mu.RLock()
	defer ta.mu.RUnlock()
	members := ta.members[tenantID]
	result := make([]TeamMemberView, len(members))
	copy(result, members)
	return result
}

// HandleTeamMembers returns team members for the dashboard.
func (ta *TeamAdmin) HandleTeamMembers(w http.ResponseWriter, r *http.Request) {
	tenantID := r.URL.Query().Get("tenant_id")
	if tenantID == "" {
		writeStudioError(w, http.StatusBadRequest, "tenant_id required")
		return
	}
	members := ta.ListMembers(tenantID)
	writeStudioJSON(w, http.StatusOK, members)
}
