package choreography

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func testLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

// --- InMemoryStore Tests ---

func TestInMemoryStore_SaveAndGetEvent(t *testing.T) {
	s := NewInMemoryStore()
	ctx := context.Background()

	event := &WorkflowEvent{ID: "e1", Topic: "test", Status: DeliveryPending}
	if err := s.SaveEvent(ctx, event); err != nil {
		t.Fatal(err)
	}

	got, err := s.GetEvent(ctx, "e1")
	if err != nil {
		t.Fatal(err)
	}
	if got.Topic != "test" {
		t.Errorf("expected topic test, got %s", got.Topic)
	}
}

func TestInMemoryStore_GetEvent_NotFound(t *testing.T) {
	s := NewInMemoryStore()
	_, err := s.GetEvent(context.Background(), "nonexistent")
	if err == nil {
		t.Error("expected error for nonexistent event")
	}
}

func TestInMemoryStore_ListPendingEvents(t *testing.T) {
	s := NewInMemoryStore()
	ctx := context.Background()

	_ = s.SaveEvent(ctx, &WorkflowEvent{ID: "e1", Topic: "t1", Status: DeliveryPending})
	_ = s.SaveEvent(ctx, &WorkflowEvent{ID: "e2", Topic: "t1", Status: DeliveryDelivered})
	_ = s.SaveEvent(ctx, &WorkflowEvent{ID: "e3", Topic: "t2", Status: DeliveryPending})

	pending, _ := s.ListPendingEvents(ctx, "t1", 10)
	if len(pending) != 1 {
		t.Errorf("expected 1 pending event for t1, got %d", len(pending))
	}
}

func TestInMemoryStore_UpdateEventStatus(t *testing.T) {
	s := NewInMemoryStore()
	ctx := context.Background()

	_ = s.SaveEvent(ctx, &WorkflowEvent{ID: "e1", Status: DeliveryPending})
	if err := s.UpdateEventStatus(ctx, "e1", DeliveryDelivered); err != nil {
		t.Fatal(err)
	}
	got, _ := s.GetEvent(ctx, "e1")
	if got.Status != DeliveryDelivered {
		t.Errorf("expected delivered, got %s", got.Status)
	}

	if err := s.UpdateEventStatus(ctx, "nonexistent", DeliveryFailed); err == nil {
		t.Error("expected error for nonexistent event")
	}
}

func TestInMemoryStore_Subscriptions(t *testing.T) {
	s := NewInMemoryStore()
	ctx := context.Background()

	sub := &Subscription{ID: "s1", Topic: "test", WorkflowID: "wf1", Active: true}
	if err := s.SaveSubscription(ctx, sub); err != nil {
		t.Fatal(err)
	}

	subs, _ := s.GetSubscriptions(ctx, "test")
	if len(subs) != 1 {
		t.Errorf("expected 1 subscription, got %d", len(subs))
	}

	if err := s.DeleteSubscription(ctx, "s1"); err != nil {
		t.Fatal(err)
	}
	subs, _ = s.GetSubscriptions(ctx, "test")
	if len(subs) != 0 {
		t.Errorf("expected 0 subscriptions after delete, got %d", len(subs))
	}
}

func TestInMemoryStore_SagaExecution(t *testing.T) {
	s := NewInMemoryStore()
	ctx := context.Background()

	saga := &SagaExecution{ID: "saga-1", SagaID: "def-1", Status: SagaRunning}
	if err := s.SaveSagaExecution(ctx, saga); err != nil {
		t.Fatal(err)
	}

	got, err := s.GetSagaExecution(ctx, "saga-1")
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != SagaRunning {
		t.Errorf("expected running, got %s", got.Status)
	}

	saga.Status = SagaCompleted
	if err := s.UpdateSagaExecution(ctx, saga); err != nil {
		t.Fatal(err)
	}

	got, _ = s.GetSagaExecution(ctx, "saga-1")
	if got.Status != SagaCompleted {
		t.Errorf("expected completed, got %s", got.Status)
	}

	_, err = s.GetSagaExecution(ctx, "nonexistent")
	if err == nil {
		t.Error("expected error for nonexistent saga")
	}
}

// --- Router Tests ---

func TestRouter_RegisterSchema(t *testing.T) {
	r := NewRouter(NewInMemoryStore(), testLogger())
	r.RegisterSchema(EventSchema{Topic: "orders.created", Version: "1.0"})

	// No panic, and schema is stored
	r.mu.RLock()
	_, ok := r.schemas["orders.created"]
	r.mu.RUnlock()
	if !ok {
		t.Error("expected schema to be registered")
	}
}

func TestRouter_Subscribe_And_Emit(t *testing.T) {
	r := NewRouter(NewInMemoryStore(), testLogger())
	r.retryDelay = time.Millisecond // Speed up test

	var received atomic.Int32
	r.Subscribe("orders", func(_ context.Context, event *WorkflowEvent) error {
		received.Add(1)
		return nil
	})

	payload, _ := json.Marshal(map[string]string{"item": "widget"})
	_, err := r.Emit(context.Background(), "orders", payload)
	if err != nil {
		t.Fatal(err)
	}

	// Wait for async delivery
	time.Sleep(100 * time.Millisecond)
	if received.Load() != 1 {
		t.Errorf("expected 1 delivery, got %d", received.Load())
	}
}

func TestRouter_Emit_NoSubscribers(t *testing.T) {
	r := NewRouter(NewInMemoryStore(), testLogger())
	_, err := r.Emit(context.Background(), "empty-topic", nil)
	if err != nil {
		t.Fatal(err)
	}
}

func TestRouter_Emit_WithRetry(t *testing.T) {
	r := NewRouter(NewInMemoryStore(), testLogger())
	r.retryDelay = time.Millisecond

	var attempts atomic.Int32
	r.Subscribe("retry-topic", func(_ context.Context, _ *WorkflowEvent) error {
		if attempts.Add(1) <= 2 {
			return fmt.Errorf("transient error")
		}
		return nil
	})

	r.RegisterSchema(EventSchema{Topic: "retry-topic", Version: "1.0"})
	_, err := r.Emit(context.Background(), "retry-topic", nil)
	if err != nil {
		t.Fatal(err)
	}

	time.Sleep(200 * time.Millisecond)
	if attempts.Load() < 3 {
		t.Errorf("expected at least 3 attempts, got %d", attempts.Load())
	}
}

func TestRouter_Emit_WithOptions(t *testing.T) {
	r := NewRouter(NewInMemoryStore(), testLogger())

	event, err := r.Emit(context.Background(), "test", nil,
		WithCorrelationID("corr-123"),
		WithSource("wf-1", "exec-1", "step-1"),
		WithMetadata(map[string]string{"key": "val"}),
	)
	if err != nil {
		t.Fatal(err)
	}
	if event.CorrelationID != "corr-123" {
		t.Errorf("expected corr-123, got %s", event.CorrelationID)
	}
	if event.SourceWorkflow != "wf-1" {
		t.Errorf("expected wf-1, got %s", event.SourceWorkflow)
	}
}

func TestRouter_StartSaga(t *testing.T) {
	r := NewRouter(NewInMemoryStore(), testLogger())
	r.retryDelay = time.Millisecond

	r.RegisterSaga(SagaDefinition{
		ID:   "order-saga",
		Name: "Order Processing",
		Steps: []SagaStep{
			{StepID: "reserve", Action: "reserve", Topic: "inventory.reserve", CompensateTopic: "inventory.release"},
			{StepID: "charge", Action: "charge", Topic: "payment.charge", CompensateTopic: "payment.refund"},
		},
	})

	exec, err := r.StartSaga(context.Background(), "order-saga", "corr-1")
	if err != nil {
		t.Fatal(err)
	}
	if exec.Status != SagaRunning {
		t.Errorf("expected running, got %s", exec.Status)
	}
	if exec.CorrelationID != "corr-1" {
		t.Errorf("expected corr-1, got %s", exec.CorrelationID)
	}
}

func TestRouter_StartSaga_NotFound(t *testing.T) {
	r := NewRouter(NewInMemoryStore(), testLogger())
	_, err := r.StartSaga(context.Background(), "nonexistent", "corr-1")
	if err == nil {
		t.Error("expected error for nonexistent saga")
	}
}

func TestRouter_StartSaga_NoSteps(t *testing.T) {
	r := NewRouter(NewInMemoryStore(), testLogger())
	r.RegisterSaga(SagaDefinition{ID: "empty-saga", Name: "Empty"})
	_, err := r.StartSaga(context.Background(), "empty-saga", "corr-1")
	if err == nil {
		t.Error("expected error for saga with no steps")
	}
}

func TestRouter_CompensateSaga(t *testing.T) {
	store := NewInMemoryStore()
	r := NewRouter(store, testLogger())
	r.retryDelay = time.Millisecond

	r.RegisterSaga(SagaDefinition{
		ID: "test-saga",
		Steps: []SagaStep{
			{StepID: "step-1", CompensateTopic: "compensate.step1"},
			{StepID: "step-2", CompensateTopic: "compensate.step2"},
		},
	})

	var compensated []string
	var mu sync.Mutex
	r.Subscribe("compensate.step1", func(_ context.Context, _ *WorkflowEvent) error {
		mu.Lock()
		compensated = append(compensated, "step-1")
		mu.Unlock()
		return nil
	})
	r.Subscribe("compensate.step2", func(_ context.Context, _ *WorkflowEvent) error {
		mu.Lock()
		compensated = append(compensated, "step-2")
		mu.Unlock()
		return nil
	})

	// Save saga execution with completed steps
	sagaExec := &SagaExecution{
		ID:             "se-1",
		SagaID:         "test-saga",
		CorrelationID:  "c-1",
		Status:         SagaFailed,
		CompletedSteps: []string{"step-1", "step-2"},
	}
	_ = store.SaveSagaExecution(context.Background(), sagaExec)

	err := r.CompensateSaga(context.Background(), "se-1")
	if err != nil {
		t.Fatal(err)
	}

	time.Sleep(200 * time.Millisecond)

	mu.Lock()
	if len(compensated) != 2 {
		t.Errorf("expected 2 compensations, got %d", len(compensated))
	}
	mu.Unlock()
}

func TestRouter_CompensateSaga_NotFound(t *testing.T) {
	r := NewRouter(NewInMemoryStore(), testLogger())
	err := r.CompensateSaga(context.Background(), "nonexistent")
	if err == nil {
		t.Error("expected error for nonexistent saga execution")
	}
}

func TestRouter_ConcurrentEmit(t *testing.T) {
	r := NewRouter(NewInMemoryStore(), testLogger())
	r.retryDelay = time.Millisecond

	var count atomic.Int32
	r.Subscribe("concurrent", func(_ context.Context, _ *WorkflowEvent) error {
		count.Add(1)
		return nil
	})

	var wg sync.WaitGroup
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			r.Emit(context.Background(), "concurrent", nil)
		}()
	}
	wg.Wait()
	time.Sleep(200 * time.Millisecond)

	if count.Load() != 10 {
		t.Errorf("expected 10 deliveries, got %d", count.Load())
	}
}
