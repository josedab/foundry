package model

import (
	"testing"
	"time"
)

func TestDefaultRetryPolicy(t *testing.T) {
	t.Parallel()
	rp := DefaultRetryPolicy()
	if rp.MaxAttempts != 3 {
		t.Errorf("expected MaxAttempts 3, got %d", rp.MaxAttempts)
	}
	if rp.InitialInterval != 1*time.Second {
		t.Errorf("expected InitialInterval 1s, got %v", rp.InitialInterval)
	}
	if rp.MaxInterval != 30*time.Second {
		t.Errorf("expected MaxInterval 30s, got %v", rp.MaxInterval)
	}
	if rp.BackoffFactor != 2.0 {
		t.Errorf("expected BackoffFactor 2.0, got %f", rp.BackoffFactor)
	}
}

func TestNewWorkflow(t *testing.T) {
	t.Parallel()
	steps := []Step{
		{ID: "step1", Name: "Step 1", Type: StepTypeInference, Handler: "test.handler"},
		{ID: "step2", Name: "Step 2", Type: StepTypeIO, Handler: "io.handler"},
	}
	wf := NewWorkflow("test-workflow", "2.0", steps)

	if wf.ID == "" {
		t.Fatal("expected non-empty ID")
	}
	if wf.Name != "test-workflow" {
		t.Errorf("expected name test-workflow, got %s", wf.Name)
	}
	if wf.Version != "2.0" {
		t.Errorf("expected version 2.0, got %s", wf.Version)
	}
	if len(wf.Steps) != 2 {
		t.Fatalf("expected 2 steps, got %d", len(wf.Steps))
	}
	if wf.CreatedAt.IsZero() {
		t.Error("expected non-zero CreatedAt")
	}
	if wf.UpdatedAt.IsZero() {
		t.Error("expected non-zero UpdatedAt")
	}
	if !wf.CreatedAt.Equal(wf.UpdatedAt) {
		t.Error("expected CreatedAt == UpdatedAt for new workflow")
	}
}

func TestNewWorkflow_EmptySteps(t *testing.T) {
	t.Parallel()
	wf := NewWorkflow("empty", "1.0", nil)
	if wf.ID == "" {
		t.Fatal("expected non-empty ID")
	}
	if len(wf.Steps) != 0 {
		t.Errorf("expected 0 steps, got %d", len(wf.Steps))
	}
}

func TestStepByID_Found(t *testing.T) {
	t.Parallel()
	wf := NewWorkflow("test", "1.0", []Step{
		{ID: "a", Name: "Alpha"},
		{ID: "b", Name: "Beta"},
		{ID: "c", Name: "Charlie"},
	})

	step := wf.StepByID("b")
	if step == nil {
		t.Fatal("expected step b to be found")
	}
	if step.Name != "Beta" {
		t.Errorf("expected Beta, got %s", step.Name)
	}
}

func TestStepByID_NotFound(t *testing.T) {
	t.Parallel()
	wf := NewWorkflow("test", "1.0", []Step{
		{ID: "a"},
	})

	step := wf.StepByID("nonexistent")
	if step != nil {
		t.Errorf("expected nil for missing step, got %v", step)
	}
}

func TestStepByID_EmptyWorkflow(t *testing.T) {
	t.Parallel()
	wf := NewWorkflow("test", "1.0", nil)
	step := wf.StepByID("any")
	if step != nil {
		t.Error("expected nil for empty workflow")
	}
}

func TestStepByID_ReturnsPointer(t *testing.T) {
	t.Parallel()
	wf := NewWorkflow("test", "1.0", []Step{
		{ID: "a", Name: "original"},
	})
	step := wf.StepByID("a")
	step.Name = "modified"
	if wf.Steps[0].Name != "modified" {
		t.Error("expected StepByID to return a pointer to the original step")
	}
}

func TestExecution_PreviousUpdatedAt_RoundTrip(t *testing.T) {
	exec := NewExecution("wf-1", 10.0, nil)

	// Before transition, previousUpdatedAt should be zero
	if !exec.PreviousUpdatedAt().IsZero() {
		t.Fatal("expected zero PreviousUpdatedAt before transition")
	}

	origUpdatedAt := exec.UpdatedAt
	time.Sleep(time.Millisecond)

	if err := exec.Transition(ExecutionRunning); err != nil {
		t.Fatal(err)
	}

	prev := exec.PreviousUpdatedAt()
	if !prev.Equal(origUpdatedAt) {
		t.Errorf("expected PreviousUpdatedAt %v, got %v", origUpdatedAt, prev)
	}

	exec.ResetOptimisticLock()
	if !exec.PreviousUpdatedAt().IsZero() {
		t.Error("expected zero PreviousUpdatedAt after reset")
	}
}

func TestStepExecution_PreviousUpdatedAt_RoundTrip(t *testing.T) {
	se := NewStepExecution("exec-1", "step-1")

	if !se.PreviousUpdatedAt().IsZero() {
		t.Fatal("expected zero PreviousUpdatedAt before transition")
	}

	origUpdatedAt := se.UpdatedAt
	time.Sleep(time.Millisecond)

	if err := se.TransitionStep(StepReady); err != nil {
		t.Fatal(err)
	}

	prev := se.PreviousUpdatedAt()
	if !prev.Equal(origUpdatedAt) {
		t.Errorf("expected PreviousUpdatedAt %v, got %v", origUpdatedAt, prev)
	}

	se.ResetOptimisticLock()
	if !se.PreviousUpdatedAt().IsZero() {
		t.Error("expected zero PreviousUpdatedAt after reset")
	}
}

func TestExecution_ChainedTransitions_PreservePreviousUpdatedAt(t *testing.T) {
	exec := NewExecution("wf-1", 5.0, nil)
	origUpdatedAt := exec.UpdatedAt

	// Chain: pending -> running -> completed
	_ = exec.Transition(ExecutionRunning)
	_ = exec.Transition(ExecutionCompleted)

	// previousUpdatedAt should still be the original (before first transition)
	if !exec.PreviousUpdatedAt().Equal(origUpdatedAt) {
		t.Error("chained transitions should preserve the first previousUpdatedAt")
	}
}
