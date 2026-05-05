package collaboration

import (
	"encoding/json"
	"log/slog"
	"testing"
	"time"
)

func TestSessionManager_CreateAndJoin(t *testing.T) {
	manager := NewSessionManager(slog.Default())
	session := manager.CreateSession("wf-1")
	if session.ID == "" {
		t.Fatal("expected session ID")
	}

	err := manager.JoinSession(session.ID, User{ID: "u1", Name: "Alice"})
	if err != nil {
		t.Fatalf("JoinSession: %v", err)
	}

	session.mu.RLock()
	if len(session.Presence) != 1 {
		t.Errorf("expected 1 user, got %d", len(session.Presence))
	}
	if session.Presence["u1"].User.Color == "" {
		t.Error("expected color to be assigned")
	}
	session.mu.RUnlock()

	manager.LeaveSession(session.ID, "u1")
	session.mu.RLock()
	if len(session.Presence) != 0 {
		t.Error("expected 0 users after leave")
	}
	session.mu.RUnlock()
}

func TestSession_CursorTracking(t *testing.T) {
	manager := NewSessionManager(slog.Default())
	session := manager.CreateSession("wf-1")
	manager.JoinSession(session.ID, User{ID: "u1", Name: "Alice"})

	ch := session.Subscribe()
	defer session.Unsubscribe(ch)

	session.UpdateCursor("u1", 100, 200, "node-1")

	select {
	case event := <-ch:
		if event.Type != "cursor_move" {
			t.Errorf("expected cursor_move, got %s", event.Type)
		}
	case <-time.After(time.Second):
		t.Error("timeout waiting for cursor event")
	}
}

func TestSession_EditLock(t *testing.T) {
	manager := NewSessionManager(slog.Default())
	session := manager.CreateSession("wf-1")

	// Acquire lock
	lock, err := session.AcquireLock("u1", 5*time.Minute)
	if err != nil {
		t.Fatalf("AcquireLock: %v", err)
	}
	if lock.UserID != "u1" {
		t.Error("expected lock held by u1")
	}

	// Another user can't acquire
	_, err = session.AcquireLock("u2", 5*time.Minute)
	if err == nil {
		t.Error("expected error acquiring lock held by u1")
	}

	// Release
	if err := session.ReleaseLock("u1"); err != nil {
		t.Fatalf("ReleaseLock: %v", err)
	}

	// Now u2 can acquire
	_, err = session.AcquireLock("u2", 5*time.Minute)
	if err != nil {
		t.Fatalf("u2 AcquireLock: %v", err)
	}
}

func TestSession_Breakpoints(t *testing.T) {
	manager := NewSessionManager(slog.Default())
	session := manager.CreateSession("wf-1")

	bp := session.AddBreakpoint("step-1", "cost > 0.5", "u1")
	if bp.ID == "" {
		t.Error("expected breakpoint ID")
	}
	if !bp.Enabled {
		t.Error("expected breakpoint to be enabled")
	}

	session.mu.RLock()
	if len(session.Breakpoints) != 1 {
		t.Errorf("expected 1 breakpoint, got %d", len(session.Breakpoints))
	}
	session.mu.RUnlock()

	session.RemoveBreakpoint(bp.ID)
	session.mu.RLock()
	if len(session.Breakpoints) != 0 {
		t.Error("expected 0 breakpoints after removal")
	}
	session.mu.RUnlock()
}

func TestSession_Annotations(t *testing.T) {
	manager := NewSessionManager(slog.Default())
	session := manager.CreateSession("wf-1")

	ann := session.AddAnnotation("step-1", "u1", "Alice", "This step needs review", "")
	if ann.ID == "" {
		t.Error("expected annotation ID")
	}

	// Reply
	session.AddAnnotation("step-1", "u2", "Bob", "Looks good to me", ann.ID)

	anns := session.GetAnnotations("step-1")
	if len(anns) != 1 {
		t.Fatalf("expected 1 top-level annotation, got %d", len(anns))
	}
	if len(anns[0].Replies) != 1 {
		t.Errorf("expected 1 reply, got %d", len(anns[0].Replies))
	}

	session.ResolveAnnotation(ann.ID)
	anns = session.GetAnnotations("step-1")
	if !anns[0].Resolved {
		t.Error("expected annotation to be resolved")
	}
}

func TestSession_SharedInspection(t *testing.T) {
	manager := NewSessionManager(slog.Default())
	session := manager.CreateSession("wf-1")

	vars := json.RawMessage(`{"output": "hello", "tokens": 42}`)
	session.ShareInspection("step-1", "u1", vars)

	session.mu.RLock()
	inspection, ok := session.Inspections["step-1"]
	session.mu.RUnlock()

	if !ok {
		t.Fatal("expected inspection for step-1")
	}
	if inspection.InspectedBy != "u1" {
		t.Errorf("expected inspected by u1, got %s", inspection.InspectedBy)
	}
}
