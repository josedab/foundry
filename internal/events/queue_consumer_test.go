package events

import (
	"context"
	"encoding/json"
	"testing"
	"time"
)

func TestSimulatedQueueConsumer(t *testing.T) {
	var received []json.RawMessage
	done := make(chan struct{})

	consumer := NewSimulatedQueueConsumer("test", func(payload json.RawMessage) error {
		received = append(received, payload)
		if len(received) == 1 {
			close(done)
		}
		return nil
	})

	if consumer.Name() != "test" {
		t.Fatalf("expected name 'test', got %q", consumer.Name())
	}

	// Must start before sending
	if err := consumer.Start(context.Background()); err != nil {
		t.Fatalf("start error: %v", err)
	}

	consumer.Send(json.RawMessage(`{"key":"value"}`))

	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for message")
	}

	consumer.Stop()

	if len(received) != 1 {
		t.Fatalf("expected 1 message received, got %d", len(received))
	}
}

func TestSimulatedQueueConsumer_MultipleMessages(t *testing.T) {
	count := 0
	done := make(chan struct{})

	consumer := NewSimulatedQueueConsumer("multi", func(payload json.RawMessage) error {
		count++
		if count == 5 {
			close(done)
		}
		return nil
	})

	if err := consumer.Start(context.Background()); err != nil {
		t.Fatalf("start error: %v", err)
	}

	for i := 0; i < 5; i++ {
		consumer.Send(json.RawMessage(`{}`))
	}

	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for messages")
	}

	consumer.Stop()

	if count != 5 {
		t.Fatalf("expected 5 messages, got %d", count)
	}
}
