package dashboard

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http/httptest"
	"sync"
	"testing"
	"time"
)

// --- MonitoringHub ---

func TestMonitoringHubSubscribeUnsubscribe(t *testing.T) {
	hub := NewMonitoringHub(slog.Default())
	ch := hub.Subscribe("client1")
	if ch == nil {
		t.Fatal("expected non-nil channel")
	}

	hub.mu.RLock()
	if _, ok := hub.clients["client1"]; !ok {
		t.Error("expected client to be registered")
	}
	hub.mu.RUnlock()

	hub.Unsubscribe("client1")
	hub.mu.RLock()
	if _, ok := hub.clients["client1"]; ok {
		t.Error("expected client to be unregistered")
	}
	hub.mu.RUnlock()
}

func TestMonitoringHubBroadcast(t *testing.T) {
	hub := NewMonitoringHub(slog.Default())
	ch1 := hub.Subscribe("c1")
	ch2 := hub.Subscribe("c2")

	event := ExecutionEvent{Type: "test", Timestamp: time.Now()}
	hub.Broadcast(event)

	select {
	case e := <-ch1:
		if e.Type != "test" {
			t.Errorf("expected test event, got %s", e.Type)
		}
	case <-time.After(100 * time.Millisecond):
		t.Error("client 1 did not receive event")
	}
	select {
	case e := <-ch2:
		if e.Type != "test" {
			t.Errorf("expected test event, got %s", e.Type)
		}
	case <-time.After(100 * time.Millisecond):
		t.Error("client 2 did not receive event")
	}
}

func TestMonitoringHubBroadcastDropsFullBuffer(t *testing.T) {
	hub := NewMonitoringHub(slog.Default())
	ch := hub.Subscribe("c1")

	// Fill buffer (capacity 64)
	for i := 0; i < 64; i++ {
		hub.Broadcast(ExecutionEvent{Type: "fill"})
	}
	// This should be dropped, not block
	hub.Broadcast(ExecutionEvent{Type: "dropped"})

	count := 0
	for {
		select {
		case <-ch:
			count++
		default:
			goto done
		}
	}
done:
	if count != 64 {
		t.Errorf("expected 64 events (dropped 1), got %d", count)
	}
}

func TestMonitoringHubConcurrentSubscriptions(t *testing.T) {
	hub := NewMonitoringHub(slog.Default())
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			clientID := "client-" + string(rune('a'+id))
			ch := hub.Subscribe(clientID)
			hub.Broadcast(ExecutionEvent{Type: "test"})
			<-ch
			hub.Unsubscribe(clientID)
		}(i)
	}
	wg.Wait()
}

func TestMonitoringHubHandleSSE(t *testing.T) {
	hub := NewMonitoringHub(slog.Default())

	ctx, cancel := context.WithCancel(context.Background())
	req := httptest.NewRequest("GET", "/sse?client_id=test-client", nil)
	req = req.WithContext(ctx)
	w := httptest.NewRecorder()

	done := make(chan struct{})
	go func() {
		hub.HandleSSE(w, req)
		close(done)
	}()

	// Give handler time to start
	time.Sleep(50 * time.Millisecond)

	// Send an event
	hub.Broadcast(ExecutionEvent{Type: "step_completed", Timestamp: time.Now()})
	time.Sleep(50 * time.Millisecond)

	cancel()
	<-done

	body := w.Body.String()
	if body == "" {
		t.Error("expected SSE output")
	}
	if w.Header().Get("Content-Type") != "text/event-stream" {
		t.Errorf("expected text/event-stream content type, got %s", w.Header().Get("Content-Type"))
	}
}

func TestMonitoringHubHandleSSEAutoClientID(t *testing.T) {
	hub := NewMonitoringHub(slog.Default())

	ctx, cancel := context.WithCancel(context.Background())
	req := httptest.NewRequest("GET", "/sse", nil) // no client_id
	req = req.WithContext(ctx)
	w := httptest.NewRecorder()

	done := make(chan struct{})
	go func() {
		hub.HandleSSE(w, req)
		close(done)
	}()

	time.Sleep(50 * time.Millisecond)
	cancel()
	<-done

	if w.Body.Len() == 0 {
		t.Error("expected connection event even without client_id")
	}
}

// --- CostTracker ---

func TestCostTrackerGetAnalyticsEmpty(t *testing.T) {
	ct := NewCostTracker()
	from := time.Now().Add(-24 * time.Hour)
	to := time.Now()
	analytics := ct.GetAnalytics(from, to, 100.0)

	if analytics.TotalCostUSD != 0 {
		t.Errorf("expected 0 cost, got %v", analytics.TotalCostUSD)
	}
	if analytics.ExecutionCount != 0 {
		t.Errorf("expected 0 executions, got %d", analytics.ExecutionCount)
	}
}

func TestCostTrackerGetAnalytics(t *testing.T) {
	ct := NewCostTracker()
	now := time.Now()

	ct.Record(CostRecord{
		WorkflowID: "wf1", ExecutionID: "ex1", StepID: "s1",
		Handler: "openai.chat", Provider: "openai",
		CostUSD: 0.05, Timestamp: now,
	})
	ct.Record(CostRecord{
		WorkflowID: "wf1", ExecutionID: "ex1", StepID: "s2",
		Handler: "http.request", Provider: "",
		CostUSD: 0.01, Timestamp: now,
	})
	ct.Record(CostRecord{
		WorkflowID: "wf2", ExecutionID: "ex2", StepID: "s1",
		Handler: "openai.chat", Provider: "openai",
		CostUSD: 0.10, Timestamp: now,
	})

	analytics := ct.GetAnalytics(now.Add(-1*time.Hour), now.Add(1*time.Hour), 1.0)

	if analytics.TotalCostUSD != 0.16 {
		t.Errorf("expected total 0.16, got %v", analytics.TotalCostUSD)
	}
	if analytics.ExecutionCount != 2 {
		t.Errorf("expected 2 executions, got %d", analytics.ExecutionCount)
	}
	if wf1Cost := analytics.CostByWorkflow["wf1"]; wf1Cost < 0.059 || wf1Cost > 0.061 {
		t.Errorf("expected wf1 cost ~0.06, got %v", wf1Cost)
	}
	if openaiCost := analytics.CostByProvider["openai"]; openaiCost < 0.149 || openaiCost > 0.151 {
		t.Errorf("expected openai cost ~0.15, got %v", openaiCost)
	}
	if analytics.BudgetUtilization < 15.9 || analytics.BudgetUtilization > 16.1 {
		t.Errorf("expected budget util ~16%%, got %v", analytics.BudgetUtilization)
	}
	if analytics.AvgCostPerExec < 0.079 || analytics.AvgCostPerExec > 0.081 {
		t.Errorf("expected avg ~0.08, got %v", analytics.AvgCostPerExec)
	}
}

func TestCostTrackerFiltersByTimeRange(t *testing.T) {
	ct := NewCostTracker()
	now := time.Now()

	ct.Record(CostRecord{
		WorkflowID: "wf1", ExecutionID: "ex1", StepID: "s1",
		CostUSD: 0.10, Timestamp: now.Add(-48 * time.Hour), // outside range
	})
	ct.Record(CostRecord{
		WorkflowID: "wf1", ExecutionID: "ex2", StepID: "s1",
		CostUSD: 0.05, Timestamp: now, // inside range
	})

	analytics := ct.GetAnalytics(now.Add(-24*time.Hour), now.Add(1*time.Hour), 0)
	if analytics.TotalCostUSD != 0.05 {
		t.Errorf("expected 0.05, got %v", analytics.TotalCostUSD)
	}
}

func TestCostTrackerZeroBudget(t *testing.T) {
	ct := NewCostTracker()
	now := time.Now()
	ct.Record(CostRecord{
		WorkflowID: "wf1", ExecutionID: "ex1", StepID: "s1",
		CostUSD: 0.10, Timestamp: now,
	})
	analytics := ct.GetAnalytics(now.Add(-1*time.Hour), now.Add(1*time.Hour), 0)
	if analytics.BudgetUtilization != 0 {
		t.Errorf("expected 0 utilization with 0 budget, got %v", analytics.BudgetUtilization)
	}
}

func TestCostTrackerTopSteps(t *testing.T) {
	ct := NewCostTracker()
	now := time.Now()
	// Create more than 10 step entries
	for i := 0; i < 15; i++ {
		ct.Record(CostRecord{
			WorkflowID:  "wf1",
			ExecutionID: "ex1",
			StepID:      "step-" + string(rune('a'+i)),
			Handler:     "handler",
			CostUSD:     float64(i) * 0.01,
			Timestamp:   now,
		})
	}
	analytics := ct.GetAnalytics(now.Add(-1*time.Hour), now.Add(1*time.Hour), 0)
	if len(analytics.TopSteps) > 10 {
		t.Errorf("expected at most 10 top steps, got %d", len(analytics.TopSteps))
	}
}

// --- DashboardAPIHandler ---

func TestHandleCostAnalytics(t *testing.T) {
	hub := NewMonitoringHub(slog.Default())
	ct := NewCostTracker()
	now := time.Now()
	ct.Record(CostRecord{
		WorkflowID: "wf1", ExecutionID: "ex1", StepID: "s1",
		CostUSD: 0.05, Timestamp: now,
	})

	handler := NewDashboardAPIHandler(hub, ct, slog.Default())
	req := httptest.NewRequest("GET", "/api/cost-analytics?days=7&budget=1.0", nil)
	w := httptest.NewRecorder()
	handler.HandleCostAnalytics(w, req)

	if w.Code != 200 {
		t.Errorf("expected 200, got %d", w.Code)
	}
	var analytics CostAnalytics
	json.NewDecoder(w.Body).Decode(&analytics)
	if analytics.TotalCostUSD == 0 {
		t.Error("expected non-zero cost")
	}
}

func TestHandleCostAnalyticsDefaults(t *testing.T) {
	hub := NewMonitoringHub(slog.Default())
	ct := NewCostTracker()
	handler := NewDashboardAPIHandler(hub, ct, slog.Default())

	req := httptest.NewRequest("GET", "/api/cost-analytics", nil) // no params
	w := httptest.NewRecorder()
	handler.HandleCostAnalytics(w, req)

	if w.Code != 200 {
		t.Errorf("expected 200, got %d", w.Code)
	}
}

// --- TeamAdmin ---

func TestTeamAdminAddAndListMembers(t *testing.T) {
	ta := NewTeamAdmin()
	ta.AddMember("tenant1", TeamMemberView{
		ID: "u1", Email: "a@b.com", Name: "Alice", Role: "admin",
	})
	ta.AddMember("tenant1", TeamMemberView{
		ID: "u2", Email: "b@b.com", Name: "Bob", Role: "editor",
	})

	members := ta.ListMembers("tenant1")
	if len(members) != 2 {
		t.Errorf("expected 2 members, got %d", len(members))
	}
}

func TestTeamAdminListMembersEmpty(t *testing.T) {
	ta := NewTeamAdmin()
	members := ta.ListMembers("nonexistent")
	if len(members) != 0 {
		t.Errorf("expected 0 members, got %d", len(members))
	}
}

func TestTeamAdminHandleTeamMembers(t *testing.T) {
	ta := NewTeamAdmin()
	ta.AddMember("t1", TeamMemberView{ID: "u1", Name: "Alice"})

	req := httptest.NewRequest("GET", "/api/team?tenant_id=t1", nil)
	w := httptest.NewRecorder()
	ta.HandleTeamMembers(w, req)

	if w.Code != 200 {
		t.Errorf("expected 200, got %d", w.Code)
	}
}

func TestTeamAdminHandleTeamMembersMissingTenant(t *testing.T) {
	ta := NewTeamAdmin()
	req := httptest.NewRequest("GET", "/api/team", nil) // no tenant_id
	w := httptest.NewRecorder()
	ta.HandleTeamMembers(w, req)

	if w.Code != 400 {
		t.Errorf("expected 400, got %d", w.Code)
	}
}
