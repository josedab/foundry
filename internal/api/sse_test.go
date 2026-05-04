package api

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/foundry-ai/foundry/internal/events"
	"github.com/google/uuid"
)

func eventForExec(execID, eventType, stepID string) events.Event {
	return events.Event{
		Type:        events.EventType(eventType),
		ExecutionID: execID,
		StepID:      stepID,
		Timestamp:   time.Now(),
	}
}

func TestStreamEvents_InvalidID_SSE(t *testing.T) {
	srv, _ := setupTestServer(t)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/executions/not-a-uuid/events", nil)
	w := httptest.NewRecorder()
	srv.Router().ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", w.Code)
	}
}

func TestStreamEvents_NoFlusher(t *testing.T) {
	srv, _ := setupTestServer(t)

	execID := uuid.New().String()

	// httptest.NewRecorder implements Flusher, so this should work or return 429
	req := httptest.NewRequest(http.MethodGet, "/api/v1/executions/"+execID+"/events", nil)
	w := httptest.NewRecorder()

	// Run in goroutine and cancel via event bus cleanup after brief delay
	done := make(chan struct{})
	go func() {
		defer close(done)
		srv.Router().ServeHTTP(w, req)
	}()

	// Cleanup the subscription to unblock the handler
	time.Sleep(50 * time.Millisecond)
	srv.eventBus.Cleanup(execID)

	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("handler did not return after cleanup")
	}

	// Should be 200 (SSE stream) or 429 (subscriber limit)
	if w.Code != http.StatusOK && w.Code != http.StatusTooManyRequests {
		t.Fatalf("expected 200 or 429, got %d", w.Code)
	}
}

func TestStreamEvents_Headers(t *testing.T) {
	srv, _ := setupTestServer(t)
	execID := uuid.New().String()

	req := httptest.NewRequest(http.MethodGet, "/api/v1/executions/"+execID+"/events", nil)
	w := httptest.NewRecorder()

	done := make(chan struct{})
	go func() {
		defer close(done)
		srv.Router().ServeHTTP(w, req)
	}()

	time.Sleep(50 * time.Millisecond)
	srv.eventBus.Cleanup(execID)

	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("handler did not return")
	}

	if w.Code == http.StatusOK {
		if ct := w.Header().Get("Content-Type"); ct != "text/event-stream" {
			t.Errorf("expected text/event-stream, got %s", ct)
		}
		if cc := w.Header().Get("Cache-Control"); cc != "no-cache" {
			t.Errorf("expected no-cache, got %s", cc)
		}
		if xab := w.Header().Get("X-Accel-Buffering"); xab != "no" {
			t.Errorf("expected X-Accel-Buffering=no, got %s", xab)
		}
	}
}

func TestStreamEvents_EventWritten(t *testing.T) {
	srv, _ := setupTestServer(t)
	execID := uuid.New().String()

	req := httptest.NewRequest(http.MethodGet, "/api/v1/executions/"+execID+"/events", nil)
	w := httptest.NewRecorder()

	done := make(chan struct{})
	go func() {
		defer close(done)
		srv.Router().ServeHTTP(w, req)
	}()

	// Give time for subscription setup
	time.Sleep(50 * time.Millisecond)

	// Publish an event
	srv.eventBus.Publish(eventForExec(execID, "step.started", "step1"))
	time.Sleep(50 * time.Millisecond)

	// Cleanup to close the stream
	srv.eventBus.Cleanup(execID)

	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("handler did not return")
	}

	if w.Code == http.StatusOK {
		body := w.Body.String()
		if len(body) == 0 {
			t.Error("expected non-empty response body with events")
		}
	}
}

