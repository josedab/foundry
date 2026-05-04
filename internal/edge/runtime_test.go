package edge

import (
	"context"
	"encoding/json"
	"log/slog"
	"testing"
	"time"
)

func TestRuntimeRegister(t *testing.T) {
	cfg := DefaultRuntimeConfig()
	cfg.ServerURL = "http://server:8080"
	r := NewRuntime(cfg, slog.Default())

	dev := r.GetDevice()
	if dev.Status != DeviceUnregistered {
		t.Fatalf("expected unregistered, got %s", dev.Status)
	}

	if err := r.Register(context.Background()); err != nil {
		t.Fatal(err)
	}

	dev = r.GetDevice()
	if dev.Status != DeviceOnline {
		t.Fatalf("expected online, got %s", dev.Status)
	}
	if dev.LastHeartbeat.IsZero() {
		t.Fatal("expected non-zero heartbeat")
	}
}

func TestRuntimeHeartbeat(t *testing.T) {
	r := NewRuntime(DefaultRuntimeConfig(), slog.Default())
	before := time.Now().Add(-time.Second)
	r.Heartbeat()

	dev := r.GetDevice()
	if dev.Status != DeviceOnline {
		t.Fatalf("expected online after heartbeat, got %s", dev.Status)
	}
	if dev.LastHeartbeat.Before(before) {
		t.Fatal("heartbeat time not updated")
	}
}

func TestRuntimeStoreAndListWorkflows(t *testing.T) {
	r := NewRuntime(DefaultRuntimeConfig(), slog.Default())

	if wfs := r.ListWorkflows(); len(wfs) != 0 {
		t.Fatalf("expected 0 workflows, got %d", len(wfs))
	}

	r.StoreWorkflow(SyncWorkflow{ID: "wf-1", Name: "test", Version: "1.0"})
	r.StoreWorkflow(SyncWorkflow{ID: "wf-2", Name: "test2", Version: "1.0", Deleted: true})

	wfs := r.ListWorkflows()
	if len(wfs) != 1 {
		t.Fatalf("expected 1 non-deleted workflow, got %d", len(wfs))
	}
	if wfs[0].ID != "wf-1" {
		t.Fatalf("expected wf-1, got %s", wfs[0].ID)
	}
}

func TestRuntimeRecordExecution(t *testing.T) {
	r := NewRuntime(DefaultRuntimeConfig(), slog.Default())
	exec := SyncExecution{
		ID:         "exec-1",
		WorkflowID: "wf-1",
		Status:     "completed",
		TotalCost:  0.05,
	}
	r.RecordExecution(exec)

	// Verify stored
	r.mu.RLock()
	if _, ok := r.executions["exec-1"]; !ok {
		t.Fatal("execution not stored")
	}
	if len(r.pendingSync) != 1 {
		t.Fatalf("expected 1 pending sync, got %d", len(r.pendingSync))
	}
	r.mu.RUnlock()
}

func TestRuntimePrepareSyncPayload(t *testing.T) {
	r := NewRuntime(DefaultRuntimeConfig(), slog.Default())
	r.RecordExecution(SyncExecution{ID: "e1", Status: "completed"})

	// Push includes pending executions
	payload := r.PrepareSyncPayload(SyncPush)
	if payload.Direction != SyncPush {
		t.Fatalf("expected push, got %s", payload.Direction)
	}
	if len(payload.Executions) != 1 {
		t.Fatalf("expected 1 execution in push payload, got %d", len(payload.Executions))
	}
	if payload.SequenceNum != 1 {
		t.Fatalf("expected seq 1, got %d", payload.SequenceNum)
	}

	// Pull does not include pending executions
	payload = r.PrepareSyncPayload(SyncPull)
	if len(payload.Executions) != 0 {
		t.Fatalf("expected 0 executions in pull payload, got %d", len(payload.Executions))
	}
	if payload.SequenceNum != 2 {
		t.Fatalf("expected seq 2, got %d", payload.SequenceNum)
	}
}

func TestRuntimeApplySyncPayload(t *testing.T) {
	r := NewRuntime(DefaultRuntimeConfig(), slog.Default())
	r.RecordExecution(SyncExecution{ID: "local-e1", Status: "done"})

	payload := &SyncPayload{
		DeviceID:  "server",
		Direction: SyncBidi,
		Workflows: []SyncWorkflow{
			{ID: "wf-100", Name: "remote-wf", Definition: json.RawMessage(`{}`)},
		},
		Executions: []SyncExecution{
			{ID: "remote-e1", Status: "completed"},
		},
	}

	result := r.ApplySyncPayload(payload)
	if result.WorkflowsPulled != 1 {
		t.Fatalf("expected 1 workflow pulled, got %d", result.WorkflowsPulled)
	}
	if result.ExecutionsPulled != 1 {
		t.Fatalf("expected 1 execution pulled, got %d", result.ExecutionsPulled)
	}

	dev := r.GetDevice()
	if dev.LastSyncAt == nil {
		t.Fatal("expected LastSyncAt to be set")
	}

	// Bidi clears pending sync
	r.mu.RLock()
	if len(r.pendingSync) != 0 {
		t.Fatalf("expected pending sync cleared, got %d", len(r.pendingSync))
	}
	r.mu.RUnlock()
}

func TestRuntimeSyncLoopCancelledContext(t *testing.T) {
	cfg := DefaultRuntimeConfig()
	cfg.SyncInterval = 10 * time.Millisecond
	r := NewRuntime(cfg, slog.Default())

	ctx, cancel := context.WithCancel(context.Background())
	r.StartSyncLoop(ctx)

	time.Sleep(30 * time.Millisecond)
	cancel()
	time.Sleep(20 * time.Millisecond)
	// Verify no panic and goroutine exits cleanly
}

func TestRuntimeSyncLoopOfflineMode(t *testing.T) {
	cfg := DefaultRuntimeConfig()
	cfg.OfflineMode = true
	r := NewRuntime(cfg, slog.Default())

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	r.StartSyncLoop(ctx)
	// Should return immediately without starting goroutine
}

func TestFleetManagerRegisterDevice(t *testing.T) {
	fm := NewFleetManager(slog.Default())

	err := fm.RegisterDevice(&Device{ID: "", Name: "test"})
	if err == nil {
		t.Fatal("expected error for empty ID")
	}

	err = fm.RegisterDevice(&Device{ID: "d1", Name: ""})
	if err == nil {
		t.Fatal("expected error for empty name")
	}

	err = fm.RegisterDevice(&Device{ID: "d1", Name: "device-1"})
	if err != nil {
		t.Fatal(err)
	}

	dev, err := fm.GetDevice("d1")
	if err != nil {
		t.Fatal(err)
	}
	if dev.Status != DeviceOnline {
		t.Fatalf("expected online, got %s", dev.Status)
	}
}

func TestFleetManagerUnregisterDevice(t *testing.T) {
	fm := NewFleetManager(slog.Default())
	_ = fm.RegisterDevice(&Device{ID: "d1", Name: "device-1"})

	if err := fm.UnregisterDevice("nonexistent"); err == nil {
		t.Fatal("expected error for nonexistent device")
	}

	if err := fm.UnregisterDevice("d1"); err != nil {
		t.Fatal(err)
	}

	if _, err := fm.GetDevice("d1"); err == nil {
		t.Fatal("expected error after unregister")
	}
}

func TestFleetManagerOnlineDevices(t *testing.T) {
	fm := NewFleetManager(slog.Default())
	_ = fm.RegisterDevice(&Device{ID: "d1", Name: "online"})
	_ = fm.RegisterDevice(&Device{ID: "d2", Name: "stale"})

	// Make d2 stale
	fm.mu.Lock()
	fm.devices["d2"].LastHeartbeat = time.Now().Add(-10 * time.Minute)
	fm.mu.Unlock()

	online := fm.OnlineDevices(5 * time.Minute)
	if len(online) != 1 {
		t.Fatalf("expected 1 online device, got %d", len(online))
	}
}

func TestFleetManagerFleetDashboard(t *testing.T) {
	fm := NewFleetManager(slog.Default())
	dashboard := fm.FleetDashboard(5 * time.Minute)
	if dashboard["total_devices"].(int) != 0 {
		t.Fatal("expected 0 total devices for empty fleet")
	}

	_ = fm.RegisterDevice(&Device{
		ID: "d1", Name: "dev1",
		Capabilities: DeviceCapabilities{MaxConcurrentSteps: 4},
	})
	_ = fm.RegisterDevice(&Device{
		ID: "d2", Name: "dev2",
		Capabilities: DeviceCapabilities{MaxConcurrentSteps: 2},
	})

	// Make d2 offline
	fm.mu.Lock()
	fm.devices["d2"].LastHeartbeat = time.Now().Add(-10 * time.Minute)
	fm.mu.Unlock()

	dashboard = fm.FleetDashboard(5 * time.Minute)
	if dashboard["total_devices"].(int) != 2 {
		t.Fatalf("expected 2, got %v", dashboard["total_devices"])
	}
	if dashboard["online_devices"].(int) != 1 {
		t.Fatalf("expected 1 online, got %v", dashboard["online_devices"])
	}
	if dashboard["offline_devices"].(int) != 1 {
		t.Fatalf("expected 1 offline, got %v", dashboard["offline_devices"])
	}
	if dashboard["total_capacity"].(int) != 6 {
		t.Fatalf("expected capacity 6, got %v", dashboard["total_capacity"])
	}
}
