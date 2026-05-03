package streaming

import (
	"sync"
	"testing"
	"time"
)

func TestHub_Subscribe_And_Publish(t *testing.T) {
	hub := NewHub(0) // Use default buffer size
	ch := hub.Subscribe("exec-1")
	if ch == nil {
		t.Fatal("expected non-nil channel")
	}

	hub.Publish(StreamChunk{
		ExecutionID: "exec-1",
		StepID:      "step-1",
		Type:        ChunkTypeToken,
		Content:     "hello",
	})

	select {
	case chunk := <-ch:
		if chunk.Content != "hello" {
			t.Errorf("expected hello, got %s", chunk.Content)
		}
		if chunk.Timestamp.IsZero() {
			t.Error("expected timestamp to be set")
		}
	case <-time.After(time.Second):
		t.Fatal("timeout waiting for chunk")
	}
}

func TestHub_SubscribeStep(t *testing.T) {
	hub := NewHub(16)
	ch := hub.SubscribeStep("exec-1", "step-1")
	if ch == nil {
		t.Fatal("expected non-nil channel")
	}

	// Publish to step
	hub.Publish(StreamChunk{ExecutionID: "exec-1", StepID: "step-1", Content: "matched"})
	// Publish to different step
	hub.Publish(StreamChunk{ExecutionID: "exec-1", StepID: "step-2", Content: "unmatched"})

	select {
	case chunk := <-ch:
		if chunk.Content != "matched" {
			t.Errorf("expected matched, got %s", chunk.Content)
		}
	case <-time.After(time.Second):
		t.Fatal("timeout")
	}

	// Ensure step-2 doesn't arrive
	select {
	case <-ch:
		t.Error("should not receive chunk for different step")
	case <-time.After(50 * time.Millisecond):
	}
}

func TestHub_Publish_BroadcastToBoth(t *testing.T) {
	hub := NewHub(16)
	execCh := hub.Subscribe("exec-1")
	stepCh := hub.SubscribeStep("exec-1", "step-1")

	hub.Publish(StreamChunk{ExecutionID: "exec-1", StepID: "step-1", Content: "data"})

	// Both should receive
	select {
	case <-execCh:
	case <-time.After(time.Second):
		t.Fatal("exec subscriber timeout")
	}
	select {
	case <-stepCh:
	case <-time.After(time.Second):
		t.Fatal("step subscriber timeout")
	}
}

func TestHub_Publish_NoSubscribers(t *testing.T) {
	hub := NewHub(16)
	// Should not panic
	hub.Publish(StreamChunk{ExecutionID: "exec-1", StepID: "step-1", Content: "data"})
}

func TestHub_Unsubscribe(t *testing.T) {
	hub := NewHub(16)
	ch := hub.Subscribe("exec-1")

	hub.Unsubscribe("exec-1", ch)

	// Channel should be closed
	_, ok := <-ch
	if ok {
		t.Error("expected channel to be closed")
	}

	// Publish should not deliver
	hub.Publish(StreamChunk{ExecutionID: "exec-1", Content: "after-unsub"})
}

func TestHub_UnsubscribeStep(t *testing.T) {
	hub := NewHub(16)
	ch := hub.SubscribeStep("exec-1", "step-1")

	hub.UnsubscribeStep("exec-1", "step-1", ch)

	_, ok := <-ch
	if ok {
		t.Error("expected channel to be closed")
	}
}

func TestHub_Subscribe_MaxLimit(t *testing.T) {
	hub := NewHub(16)
	hub.maxSubscribers = 2

	ch1 := hub.Subscribe("exec-1")
	ch2 := hub.Subscribe("exec-1")
	ch3 := hub.Subscribe("exec-1")

	if ch1 == nil || ch2 == nil {
		t.Error("first two subscribers should succeed")
	}
	if ch3 != nil {
		t.Error("third subscriber should return nil (limit reached)")
	}
}

func TestHub_SubscribeStep_MaxLimit(t *testing.T) {
	hub := NewHub(16)
	hub.maxSubscribers = 1

	ch1 := hub.SubscribeStep("exec-1", "step-1")
	ch2 := hub.SubscribeStep("exec-1", "step-1")

	if ch1 == nil {
		t.Error("first subscriber should succeed")
	}
	if ch2 != nil {
		t.Error("second subscriber should return nil")
	}
}

func TestHub_StartSession_EndSession(t *testing.T) {
	hub := NewHub(16)
	session := hub.StartSession("exec-1", "step-1", "gpt-4o", "openai")
	if session == nil {
		t.Fatal("expected non-nil session")
	}
	if !session.Active {
		t.Error("expected active session")
	}

	hub.EndSession("exec-1", "step-1")

	got := hub.GetSession("exec-1", "step-1")
	if got.Active {
		t.Error("expected inactive session after end")
	}
}

func TestHub_ActiveSessions(t *testing.T) {
	hub := NewHub(16)
	hub.StartSession("exec-1", "step-1", "gpt-4o", "openai")
	hub.StartSession("exec-1", "step-2", "gpt-4o", "openai")
	hub.StartSession("exec-2", "step-1", "gpt-4o", "openai")

	active := hub.ActiveSessions("exec-1")
	if len(active) != 2 {
		t.Errorf("expected 2 active sessions for exec-1, got %d", len(active))
	}
}

func TestHub_Cleanup(t *testing.T) {
	hub := NewHub(16)
	execCh := hub.Subscribe("exec-1")
	stepCh := hub.SubscribeStep("exec-1", "step-1")
	hub.StartSession("exec-1", "step-1", "gpt-4o", "openai")

	hub.Cleanup("exec-1")

	// Channels should be closed
	_, ok := <-execCh
	if ok {
		t.Error("exec channel should be closed")
	}
	_, ok = <-stepCh
	if ok {
		t.Error("step channel should be closed")
	}

	// Sessions should be removed
	if hub.GetSession("exec-1", "step-1") != nil {
		t.Error("session should be removed after cleanup")
	}
}

func TestHub_SafeClose_DoubleClose(t *testing.T) {
	hub := NewHub(16)
	ch := hub.Subscribe("exec-1")

	// First unsubscribe closes channel
	hub.Unsubscribe("exec-1", ch)

	// Second close via cleanup should not panic
	hub.mu.Lock()
	hub.safeClose(ch)
	hub.mu.Unlock()
}

func TestHub_BufferOverflow_DroppedChunks(t *testing.T) {
	hub := NewHub(2) // Tiny buffer
	ch := hub.Subscribe("exec-1")

	// Fill buffer
	for i := 0; i < 5; i++ {
		hub.Publish(StreamChunk{ExecutionID: "exec-1", Content: "data"})
	}

	// Should only get buffer-size worth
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
	if count != 2 {
		t.Errorf("expected 2 chunks (buffer size), got %d", count)
	}
}

func TestHub_Concurrent(t *testing.T) {
	hub := NewHub(64)
	var wg sync.WaitGroup

	// Concurrent subscribe/publish/cleanup
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ch := hub.Subscribe("exec-1")
			if ch != nil {
				hub.Publish(StreamChunk{ExecutionID: "exec-1", Content: "data"})
				hub.Unsubscribe("exec-1", ch)
			}
		}()
	}
	wg.Wait()
}
