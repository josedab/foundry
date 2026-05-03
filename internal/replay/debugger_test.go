package replay

import (
	"encoding/json"
	"log/slog"
	"testing"
	"time"
)

func TestDebugger_Breakpoints(t *testing.T) {
	d := NewDebugger(slog.Default())

	err := d.SetBreakpoint("exec1", &Breakpoint{StepID: "step1"})
	if err != nil {
		t.Fatal(err)
	}

	bps := d.ListBreakpoints("exec1")
	if len(bps) != 1 {
		t.Fatalf("expected 1 breakpoint, got %d", len(bps))
	}

	bp, hit := d.CheckBreakpoint("exec1", "step1", 0, 0)
	if !hit {
		t.Fatal("expected breakpoint hit")
	}
	if bp.HitCount != 1 {
		t.Errorf("expected hit count 1, got %d", bp.HitCount)
	}

	_, hit = d.CheckBreakpoint("exec1", "step2", 0, 0)
	if hit {
		t.Error("unexpected hit for step2")
	}
}

func TestDebugger_ConditionalBreakpoint(t *testing.T) {
	d := NewDebugger(slog.Default())
	_ = d.SetBreakpoint("exec1", &Breakpoint{
		StepID: "step1",
		Condition: &BreakpointCondition{
			Type:      "cost_exceeds",
			CostLimit: 1.0,
		},
	})

	// Below threshold - no hit
	_, hit := d.CheckBreakpoint("exec1", "step1", 0.5, 0)
	if hit {
		t.Error("should not hit below cost threshold")
	}

	// Above threshold - hit
	_, hit = d.CheckBreakpoint("exec1", "step1", 1.5, 0)
	if !hit {
		t.Error("should hit above cost threshold")
	}
}

func TestDebugger_RemoveBreakpoint(t *testing.T) {
	d := NewDebugger(slog.Default())
	_ = d.SetBreakpoint("exec1", &Breakpoint{StepID: "step1"})
	d.RemoveBreakpoint("exec1", "step1")
	bps := d.ListBreakpoints("exec1")
	if len(bps) != 0 {
		t.Errorf("expected 0 breakpoints, got %d", len(bps))
	}
}

func TestDebugger_CaptureAndDiff(t *testing.T) {
	d := NewDebugger(slog.Default())

	d.CaptureState(DebugState{
		ExecutionID: "exec1",
		StepID:      "step1",
		Variables:   map[string]json.RawMessage{"x": json.RawMessage(`"hello"`)},
		TotalCost:   0.1,
		ElapsedMs:   100,
	})
	d.CaptureState(DebugState{
		ExecutionID: "exec1",
		StepID:      "step2",
		Variables:   map[string]json.RawMessage{"x": json.RawMessage(`"world"`), "y": json.RawMessage(`42`)},
		TotalCost:   0.3,
		ElapsedMs:   200,
	})

	states := d.GetStates("exec1")
	if len(states) != 2 {
		t.Fatalf("expected 2 states, got %d", len(states))
	}

	diff, err := d.ComputeDiff("exec1", 0, 1)
	if err != nil {
		t.Fatal(err)
	}
	if diff.CostDelta < 0.19 || diff.CostDelta > 0.21 {
		t.Errorf("expected cost delta ~0.2, got %f", diff.CostDelta)
	}
	if len(diff.Changes) != 2 {
		t.Errorf("expected 2 changes, got %d", len(diff.Changes))
	}
	if diff.Changes["x"].Type != "modified" {
		t.Errorf("expected x modified, got %s", diff.Changes["x"].Type)
	}
	if diff.Changes["y"].Type != "added" {
		t.Errorf("expected y added, got %s", diff.Changes["y"].Type)
	}
}

func TestDebugger_BuildScrubber(t *testing.T) {
	d := NewDebugger(slog.Default())

	for i := 0; i < 5; i++ {
		d.CaptureState(DebugState{
			ExecutionID: "exec1",
			StepID:      "step" + string(rune('0'+i)),
			TotalCost:   float64(i) * 0.1,
		})
	}

	scrubber := d.BuildScrubber("exec1")
	if scrubber.TotalSteps != 5 {
		t.Errorf("expected 5 steps, got %d", scrubber.TotalSteps)
	}
}

func TestDebugger_CollaborativeSession(t *testing.T) {
	d := NewDebugger(slog.Default())
	d.CaptureState(DebugState{ExecutionID: "exec1", StepID: "step1"})

	session, err := d.CreateCollaborativeSession("exec1", "user1", 1*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if session.ShareToken == "" {
		t.Error("expected share token")
	}

	// Join session
	joined, err := d.JoinSession(session.ShareToken, "user2", "User 2")
	if err != nil {
		t.Fatal(err)
	}
	if len(joined.Participants) != 2 {
		t.Errorf("expected 2 participants, got %d", len(joined.Participants))
	}

	// Add annotation
	annotation, err := d.AddAnnotation(session.ID, "user2", "", "step1", "looks wrong here")
	if err != nil {
		t.Fatal(err)
	}
	if annotation.Content != "looks wrong here" {
		t.Errorf("unexpected annotation content")
	}

	// Update cursor
	err = d.UpdateCursor(session.ID, "user2", "step1")
	if err != nil {
		t.Fatal(err)
	}
}

func TestDebugger_InvalidShareToken(t *testing.T) {
	d := NewDebugger(slog.Default())
	_, err := d.JoinSession("invalid-token", "user", "User")
	if err == nil {
		t.Error("expected error for invalid share token")
	}
}

func TestDeltaCompressor(t *testing.T) {
	dc := NewDeltaCompressor()

	state1 := DebugState{
		ExecutionID: "exec1",
		StepID:      "step1",
		Variables:   map[string]json.RawMessage{"x": json.RawMessage(`1`)},
		TotalCost:   0.1,
	}
	full, err := dc.Compress(state1)
	if err != nil {
		t.Fatal(err)
	}
	if len(full) == 0 {
		t.Error("expected full state")
	}

	state2 := DebugState{
		ExecutionID: "exec1",
		StepID:      "step2",
		Variables:   map[string]json.RawMessage{"x": json.RawMessage(`1`), "y": json.RawMessage(`2`)},
		TotalCost:   0.2,
	}
	delta, err := dc.Compress(state2)
	if err != nil {
		t.Fatal(err)
	}

	var parsed map[string]interface{}
	json.Unmarshal(delta, &parsed)
	if parsed["type"] != "delta" {
		t.Error("expected delta type")
	}
}

func TestDebugger_BreakpointValidation(t *testing.T) {
	d := NewDebugger(slog.Default())
	err := d.SetBreakpoint("exec1", &Breakpoint{})
	if err == nil {
		t.Error("expected error for empty step_id")
	}
}

func TestDefaultInstrumentationConfig(t *testing.T) {
	cfg := DefaultInstrumentationConfig()
	if !cfg.CaptureInputs {
		t.Error("expected capture inputs true")
	}
	if cfg.SampleRate != 1.0 {
		t.Errorf("expected sample rate 1.0, got %f", cfg.SampleRate)
	}
}
