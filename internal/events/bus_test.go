package events

import (
	"sync"
	"testing"
	"time"
)

func TestPublish_ExecutionSubscribers(t *testing.T) {
	bus := NewBus(16)
	ch := bus.Subscribe("exec-1")

	event := Event{
		Type:        EventStepStarted,
		ExecutionID: "exec-1",
		StepID:      "step-1",
	}
	bus.Publish(event)

	select {
	case got := <-ch:
		if got.Type != EventStepStarted {
			t.Errorf("expected type %s, got %s", EventStepStarted, got.Type)
		}
		if got.ExecutionID != "exec-1" {
			t.Errorf("expected execution_id exec-1, got %s", got.ExecutionID)
		}
		if got.Timestamp.IsZero() {
			t.Error("expected non-zero timestamp")
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for event")
	}
}

func TestPublish_GlobalSubscribers(t *testing.T) {
	bus := NewBus(16)
	ch := bus.SubscribeAll()

	bus.Publish(Event{Type: EventExecStarted, ExecutionID: "exec-1"})
	bus.Publish(Event{Type: EventExecStarted, ExecutionID: "exec-2"})

	for i := 0; i < 2; i++ {
		select {
		case <-ch:
		case <-time.After(time.Second):
			t.Fatal("timed out waiting for global event")
		}
	}
}

func TestPublish_NoSubscribers(t *testing.T) {
	bus := NewBus(16)
	// Should not panic
	bus.Publish(Event{Type: EventStepCompleted, ExecutionID: "no-one"})
}

func TestPublish_ChannelFullDrop(t *testing.T) {
	bus := NewBus(1)
	ch := bus.Subscribe("exec-1")

	// Fill the buffer
	bus.Publish(Event{Type: EventStepStarted, ExecutionID: "exec-1"})
	// This should be dropped (non-blocking)
	bus.Publish(Event{Type: EventStepCompleted, ExecutionID: "exec-1"})

	got := <-ch
	if got.Type != EventStepStarted {
		t.Errorf("expected first event, got %s", got.Type)
	}
	// Channel should be empty now
	select {
	case <-ch:
		t.Error("expected channel to be empty after drop")
	default:
	}
}

func TestSubscribe_MultipleSubscribers(t *testing.T) {
	bus := NewBus(16)
	ch1 := bus.Subscribe("exec-1")
	ch2 := bus.Subscribe("exec-1")

	bus.Publish(Event{Type: EventStepStarted, ExecutionID: "exec-1"})

	for _, ch := range []chan Event{ch1, ch2} {
		select {
		case <-ch:
		case <-time.After(time.Second):
			t.Fatal("subscriber did not receive event")
		}
	}
}

func TestUnsubscribe(t *testing.T) {
	bus := NewBus(16)
	ch := bus.Subscribe("exec-1")
	bus.Unsubscribe("exec-1", ch)

	// Channel should be closed
	_, ok := <-ch
	if ok {
		t.Error("expected channel to be closed after unsubscribe")
	}
}

func TestUnsubscribe_Idempotent(t *testing.T) {
	bus := NewBus(16)
	ch := bus.Subscribe("exec-1")
	bus.Unsubscribe("exec-1", ch)
	// Second unsubscribe should be a no-op (channel not found)
	bus.Unsubscribe("exec-1", ch)
}

func TestUnsubscribeAll(t *testing.T) {
	bus := NewBus(16)
	ch := bus.SubscribeAll()
	bus.UnsubscribeAll(ch)

	_, ok := <-ch
	if ok {
		t.Error("expected global channel to be closed")
	}
}

func TestUnsubscribeAll_Idempotent(t *testing.T) {
	bus := NewBus(16)
	ch := bus.SubscribeAll()
	bus.UnsubscribeAll(ch)
	bus.UnsubscribeAll(ch)
}

func TestCleanup(t *testing.T) {
	bus := NewBus(16)
	ch1 := bus.Subscribe("exec-1")
	ch2 := bus.Subscribe("exec-1")
	other := bus.Subscribe("exec-2")

	bus.Cleanup("exec-1")

	// Both channels for exec-1 should be closed
	for _, ch := range []chan Event{ch1, ch2} {
		_, ok := <-ch
		if ok {
			t.Error("expected channel to be closed after cleanup")
		}
	}

	// exec-2 channel should still be open
	bus.Publish(Event{Type: EventStepStarted, ExecutionID: "exec-2"})
	select {
	case <-other:
	case <-time.After(time.Second):
		t.Fatal("exec-2 subscriber should still work after exec-1 cleanup")
	}
}

func TestSubscribeAfterCleanup(t *testing.T) {
	bus := NewBus(16)
	ch1 := bus.Subscribe("exec-1")
	bus.Cleanup("exec-1")
	<-ch1 // drain closed channel

	ch2 := bus.Subscribe("exec-1")
	bus.Publish(Event{Type: EventExecStarted, ExecutionID: "exec-1"})

	select {
	case got := <-ch2:
		if got.Type != EventExecStarted {
			t.Errorf("expected %s, got %s", EventExecStarted, got.Type)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out on re-subscribed channel")
	}
}

func TestPublish_SetsTimestamp(t *testing.T) {
	bus := NewBus(16)
	ch := bus.Subscribe("exec-1")

	before := time.Now().UTC()
	bus.Publish(Event{Type: EventStepStarted, ExecutionID: "exec-1"})
	after := time.Now().UTC()

	got := <-ch
	if got.Timestamp.Before(before) || got.Timestamp.After(after.Add(time.Second)) {
		t.Errorf("timestamp %v not in expected range [%v, %v]", got.Timestamp, before, after)
	}
}

func TestPublish_PreservesExistingTimestamp(t *testing.T) {
	bus := NewBus(16)
	ch := bus.Subscribe("exec-1")

	ts := time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)
	bus.Publish(Event{Type: EventStepStarted, ExecutionID: "exec-1", Timestamp: ts})

	got := <-ch
	if !got.Timestamp.Equal(ts) {
		t.Errorf("expected preserved timestamp %v, got %v", ts, got.Timestamp)
	}
}

func TestNewBus_DefaultBufferSize(t *testing.T) {
	bus := NewBus(0)
	if bus.bufferSize != 256 {
		t.Errorf("expected default buffer size 256, got %d", bus.bufferSize)
	}

	bus = NewBus(-1)
	if bus.bufferSize != 256 {
		t.Errorf("expected default buffer size 256, got %d", bus.bufferSize)
	}
}

func TestConcurrentPublishSubscribeUnsubscribe(t *testing.T) {
	bus := NewBus(256)
	var wg sync.WaitGroup

	// Concurrent publishers
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 100; j++ {
				bus.Publish(Event{Type: EventStepStarted, ExecutionID: "exec-1"})
			}
		}()
	}

	// Concurrent subscribe/unsubscribe
	for i := 0; i < 5; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 20; j++ {
				ch := bus.Subscribe("exec-1")
				bus.Unsubscribe("exec-1", ch)
			}
		}()
	}

	// Concurrent global subscribe/unsubscribe
	for i := 0; i < 5; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 20; j++ {
				ch := bus.SubscribeAll()
				bus.UnsubscribeAll(ch)
			}
		}()
	}

	wg.Wait()
}
