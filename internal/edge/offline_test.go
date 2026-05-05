package edge

import (
	"encoding/json"
	"log/slog"
	"testing"
	"time"
)

func TestOfflineQueue_EnqueueDequeue(t *testing.T) {
	q := NewOfflineQueue(100)

	for i := 0; i < 5; i++ {
		err := q.Enqueue(QueueItem{
			ExecutionID: "exec-" + string(rune('a'+i)),
			WorkflowID:  "wf-1",
			Status:      "completed",
		})
		if err != nil {
			t.Fatalf("enqueue failed: %v", err)
		}
	}

	if q.Size() != 5 {
		t.Fatalf("expected 5 items, got %d", q.Size())
	}

	items := q.Dequeue(3)
	if len(items) != 3 {
		t.Fatalf("expected 3 items, got %d", len(items))
	}
	if q.Size() != 2 {
		t.Fatalf("expected 2 remaining, got %d", q.Size())
	}
}

func TestOfflineQueue_MaxSize(t *testing.T) {
	q := NewOfflineQueue(2)

	q.Enqueue(QueueItem{ExecutionID: "1"})
	q.Enqueue(QueueItem{ExecutionID: "2"})

	err := q.Enqueue(QueueItem{ExecutionID: "3"})
	if err == nil {
		t.Fatal("should fail when queue is full")
	}
}

func TestOfflineQueue_Peek(t *testing.T) {
	q := NewOfflineQueue(100)
	q.Enqueue(QueueItem{ExecutionID: "1"})
	q.Enqueue(QueueItem{ExecutionID: "2"})

	peeked := q.Peek(1)
	if len(peeked) != 1 {
		t.Fatalf("expected 1 peeked item, got %d", len(peeked))
	}
	// Size should not change
	if q.Size() != 2 {
		t.Fatalf("peek should not change size")
	}
}

func TestLocalModelCache(t *testing.T) {
	cache := NewLocalModelCache()

	cache.Register(CachedModel{
		Name:     "llama3:8b",
		Provider: "ollama",
		SizeMB:   4096,
	})
	cache.Register(CachedModel{
		Name:     "phi3:mini",
		Provider: "ollama",
		SizeMB:   2048,
	})

	model, ok := cache.Get("llama3:8b")
	if !ok {
		t.Fatal("expected to find llama3:8b")
	}
	if model.SizeMB != 4096 {
		t.Fatalf("expected 4096MB, got %d", model.SizeMB)
	}

	models := cache.List()
	if len(models) != 2 {
		t.Fatalf("expected 2 models, got %d", len(models))
	}

	if cache.TotalSizeMB() != 6144 {
		t.Fatalf("expected 6144MB total, got %d", cache.TotalSizeMB())
	}

	cache.MarkUsed("llama3:8b")
}

func TestSyncReconciler(t *testing.T) {
	q := NewOfflineQueue(100)
	sr := NewSyncReconciler(q, slog.Default())

	// Empty queue
	payload := sr.ReconcilePayload("device-1")
	if payload != nil {
		t.Fatal("empty queue should return nil payload")
	}

	// Add items
	q.Enqueue(QueueItem{
		ExecutionID: "exec-1",
		WorkflowID:  "wf-1",
		Status:      "completed",
		Output:      json.RawMessage(`{"result":"ok"}`),
	})

	payload = sr.ReconcilePayload("device-1")
	if payload == nil {
		t.Fatal("expected non-nil payload")
	}
	if len(payload.Executions) != 1 {
		t.Fatalf("expected 1 execution, got %d", len(payload.Executions))
	}
	if payload.Direction != SyncPush {
		t.Fatalf("expected push direction, got %s", payload.Direction)
	}

	// Queue should be empty after reconcile
	if q.Size() != 0 {
		t.Fatalf("queue should be empty after reconcile")
	}
}

func TestSyncReconciler_HandleConflict(t *testing.T) {
	sr := NewSyncReconciler(NewOfflineQueue(10), slog.Default())

	now := time.Now()
	later := now.Add(time.Hour)

	local := &SyncExecution{ID: "e1", Status: "completed", CompletedAt: &now}
	remote := &SyncExecution{ID: "e1", Status: "completed", CompletedAt: &later}

	result := sr.HandleConflict(local, remote)
	if result != remote {
		t.Fatal("server (remote) with later completion should win")
	}

	result2 := sr.HandleConflict(local, nil)
	if result2 != local {
		t.Fatal("local should win when remote is nil")
	}
}

func TestDeviceMetrics(t *testing.T) {
	m := &DeviceMetrics{}

	m.RecordExecution(true, 0.05)
	m.RecordExecution(true, 0.03)
	m.RecordExecution(false, 0.01)

	if m.ExecutionsTotal != 3 {
		t.Fatalf("expected 3 total, got %d", m.ExecutionsTotal)
	}
	if m.SuccessRate() < 0.66 || m.SuccessRate() > 0.67 {
		t.Fatalf("expected ~66%% success rate, got %f", m.SuccessRate())
	}

	m.RecordSync(true)
	m.RecordSync(false)
	if m.SyncAttempts != 2 {
		t.Fatalf("expected 2 sync attempts, got %d", m.SyncAttempts)
	}
}

func TestEdgeWorkerPool(t *testing.T) {
	cache := NewLocalModelCache()
	pool := NewEdgeWorkerPool(2, cache, slog.Default())

	if pool.QueueSize() != 0 {
		t.Fatal("empty pool should have 0 queue size")
	}

	err := pool.Submit(EdgeJob{
		ID:       "job-1",
		StepType: "inference",
		Handler:  "ollama/chat",
	})
	if err != nil {
		t.Fatalf("submit failed: %v", err)
	}
	if pool.QueueSize() != 1 {
		t.Fatalf("expected queue size 1, got %d", pool.QueueSize())
	}
}

func TestFleetSummary(t *testing.T) {
	fm := NewFleetManager(slog.Default())

	fm.RegisterDevice(&Device{
		ID: "d1", Name: "edge-1",
		Capabilities: DeviceCapabilities{MaxConcurrentSteps: 2},
	})
	fm.RegisterDevice(&Device{
		ID: "d2", Name: "edge-2",
		Capabilities: DeviceCapabilities{MaxConcurrentSteps: 4},
	})

	summary := fm.FleetSummary(5 * time.Minute)
	if summary.TotalDevices != 2 {
		t.Fatalf("expected 2 devices, got %d", summary.TotalDevices)
	}
	if summary.TotalCapacity != 6 {
		t.Fatalf("expected 6 capacity, got %d", summary.TotalCapacity)
	}
	if len(summary.TopDevices) != 2 {
		t.Fatalf("expected 2 top devices, got %d", len(summary.TopDevices))
	}
}

func TestRuntimeHealthCheck(t *testing.T) {
	config := DefaultRuntimeConfig()
	rt := NewRuntime(config, slog.Default())

	health := rt.HealthCheck()
	if health.DeviceID == "" {
		t.Fatal("device ID should not be empty")
	}
	if health.Status != DeviceUnregistered {
		t.Fatalf("expected unregistered, got %s", health.Status)
	}
}

func TestRuntimeOfflineMode(t *testing.T) {
	rt := NewRuntime(DefaultRuntimeConfig(), slog.Default())

	rt.SetOfflineMode(true)
	if !rt.IsOffline() {
		t.Fatal("should be offline")
	}

	rt.SetOfflineMode(false)
	if rt.IsOffline() {
		t.Fatal("should be online")
	}
}
