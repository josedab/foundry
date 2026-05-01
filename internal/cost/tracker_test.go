package cost

import (
	"testing"
)

func TestTracker_RecordAndTotal(t *testing.T) {
	tracker := NewTracker()

	tracker.RecordCost("exec-1", "step-a", 0.05)
	tracker.RecordCost("exec-1", "step-b", 0.10)
	tracker.RecordCost("exec-1", "step-a", 0.03) // additional cost on same step

	total := tracker.TotalCost("exec-1")
	if total != 0.18 {
		t.Errorf("expected total 0.18, got %f", total)
	}

	stepA := tracker.StepCost("exec-1", "step-a")
	if stepA != 0.08 {
		t.Errorf("expected step-a cost 0.08, got %f", stepA)
	}
}

func TestTracker_BudgetEnforcement(t *testing.T) {
	tracker := NewTracker()

	tracker.SetBudget("exec-1", 0.10)
	tracker.RecordCost("exec-1", "step-a", 0.05)

	exceeded, err := tracker.IsBudgetExceeded("exec-1")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if exceeded {
		t.Error("budget should not be exceeded yet")
	}

	tracker.RecordCost("exec-1", "step-b", 0.06)

	exceeded, err = tracker.IsBudgetExceeded("exec-1")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !exceeded {
		t.Error("budget should be exceeded")
	}
}

func TestTracker_RemainingBudget(t *testing.T) {
	tracker := NewTracker()

	tracker.SetBudget("exec-1", 1.00)
	tracker.RecordCost("exec-1", "step-a", 0.30)

	remaining, err := tracker.RemainingBudget("exec-1")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if remaining != 0.70 {
		t.Errorf("expected remaining 0.70, got %f", remaining)
	}
}

func TestTracker_NoBudgetSet(t *testing.T) {
	tracker := NewTracker()

	_, err := tracker.RemainingBudget("unknown")
	if err == nil {
		t.Error("expected error for unknown execution")
	}
}

func TestTracker_CostBreakdown(t *testing.T) {
	tracker := NewTracker()

	tracker.RecordCost("exec-1", "step-a", 0.10)
	tracker.RecordCost("exec-1", "step-b", 0.20)

	breakdown := tracker.CostBreakdown("exec-1")
	if len(breakdown) != 2 {
		t.Errorf("expected 2 entries, got %d", len(breakdown))
	}
	if breakdown["step-a"] != 0.10 {
		t.Errorf("expected step-a=0.10, got %f", breakdown["step-a"])
	}
}

func TestTracker_Reset(t *testing.T) {
	tracker := NewTracker()

	tracker.SetBudget("exec-1", 1.00)
	tracker.RecordCost("exec-1", "step-a", 0.50)
	tracker.Reset("exec-1")

	total := tracker.TotalCost("exec-1")
	if total != 0 {
		t.Errorf("expected total 0 after reset, got %f", total)
	}
}

func TestTracker_RejectNegativeCost(t *testing.T) {
	tracker := NewTracker()

	if err := tracker.RecordCost("exec-1", "step-a", -1.0); err == nil {
		t.Error("expected error for negative cost")
	}
	total := tracker.TotalCost("exec-1")
	if total != 0 {
		t.Errorf("expected total 0 after rejected negative cost, got %f", total)
	}
}

func TestTracker_RejectNonPositiveBudget(t *testing.T) {
	tracker := NewTracker()

	if err := tracker.SetBudget("exec-1", 0); err == nil {
		t.Error("expected error for zero budget")
	}
	if err := tracker.SetBudget("exec-1", -5.0); err == nil {
		t.Error("expected error for negative budget")
	}
}
