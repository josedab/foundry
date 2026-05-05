package cost

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"
)

func TestTracker_RecordAndTotal(t *testing.T) {
	t.Parallel()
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
	t.Parallel()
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
	t.Parallel()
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
	t.Parallel()
	tracker := NewTracker()

	_, err := tracker.RemainingBudget("unknown")
	if err == nil {
		t.Error("expected error for unknown execution")
	}
}

func TestTracker_CostBreakdown(t *testing.T) {
	t.Parallel()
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
	t.Parallel()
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
	t.Parallel()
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
	t.Parallel()
	tracker := NewTracker()

	if err := tracker.SetBudget("exec-1", 0); err == nil {
		t.Error("expected error for zero budget")
	}
	if err := tracker.SetBudget("exec-1", -5.0); err == nil {
		t.Error("expected error for negative budget")
	}
}

func TestTracker_ConcurrentRecordCost(t *testing.T) {
	t.Parallel()
	tracker := NewTracker()
	execID := "exec-concurrent"

	var wg sync.WaitGroup
	for i := 0; i < 100; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			stepID := fmt.Sprintf("step-%d", i%10)
			tracker.RecordCost(execID, stepID, 0.01)
		}(i)
	}
	wg.Wait()

	total := tracker.TotalCost(execID)
	expected := 1.0 // 100 * 0.01
	if total < expected-0.001 || total > expected+0.001 {
		t.Errorf("expected total ~%f, got %f", expected, total)
	}
}

func TestTracker_ConcurrentSetBudget_IsBudgetExceeded(t *testing.T) {
	t.Parallel()
	tracker := NewTracker()
	execID := "exec-budget-race"

	var wg sync.WaitGroup
	// Concurrent writers
	for i := 0; i < 50; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			tracker.SetBudget(execID, 1.0)
		}()
	}
	// Concurrent readers
	for i := 0; i < 50; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			tracker.IsBudgetExceeded(execID)
		}()
	}
	wg.Wait()
}

func TestTracker_EvictExpired(t *testing.T) {
	tracker := NewTracker()

	// Record cost, then manually set lastTouch to the past
	tracker.RecordCost("old-exec", "step", 0.5)
	tracker.mu.Lock()
	tracker.lastTouch["old-exec"] = time.Now().Add(-2 * entryTTL)
	tracker.mu.Unlock()

	tracker.RecordCost("new-exec", "step", 0.3)

	tracker.evictExpired()

	// Old should be evicted
	total := tracker.TotalCost("old-exec")
	if total != 0 {
		t.Errorf("expected old-exec evicted (total=0), got %f", total)
	}

	// New should remain
	total = tracker.TotalCost("new-exec")
	if total != 0.3 {
		t.Errorf("expected new-exec retained (total=0.3), got %f", total)
	}
}

func TestTracker_EvictExpired_RetainsRecent(t *testing.T) {
	tracker := NewTracker()

	tracker.RecordCost("recent-exec", "step", 0.1)

	tracker.evictExpired()

	total := tracker.TotalCost("recent-exec")
	if total != 0.1 {
		t.Errorf("expected recent entry retained, got %f", total)
	}
}

func TestTracker_StartEviction_ContextCancel(t *testing.T) {
	tracker := NewTracker()
	ctx, cancel := context.WithCancel(context.Background())
	tracker.StartEviction(ctx)
	cancel()
	// Goroutine should exit cleanly
	time.Sleep(10 * time.Millisecond)
}

func TestTracker_CostBreakdown_DuringConcurrentWrites(t *testing.T) {
	tracker := NewTracker()
	execID := "exec-snapshot"

	var wg sync.WaitGroup
	for i := 0; i < 50; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			tracker.RecordCost(execID, fmt.Sprintf("step-%d", i), 0.01)
		}(i)
	}

	// Read while writes are happening
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			breakdown := tracker.CostBreakdown(execID)
			// Should not panic — verify snapshot is a copy
			_ = breakdown
		}()
	}
	wg.Wait()

	breakdown := tracker.CostBreakdown(execID)
	if len(breakdown) != 50 {
		t.Errorf("expected 50 steps in breakdown, got %d", len(breakdown))
	}
}

func TestTracker_Touch_UpdatesLastAccess(t *testing.T) {
	tracker := NewTracker()

	tracker.RecordCost("exec-touch", "step", 0.1)

	tracker.mu.RLock()
	ts1 := tracker.lastTouch["exec-touch"]
	tracker.mu.RUnlock()

	time.Sleep(2 * time.Millisecond)
	tracker.RecordCost("exec-touch", "step", 0.1)

	tracker.mu.RLock()
	ts2 := tracker.lastTouch["exec-touch"]
	tracker.mu.RUnlock()

	if !ts2.After(ts1) {
		t.Errorf("expected touch to update timestamp: ts1=%v, ts2=%v", ts1, ts2)
	}
}

func TestTracker_StepCost_UnknownExecution(t *testing.T) {
	t.Parallel()
	tracker := NewTracker()
	cost := tracker.StepCost("nonexistent", "step")
	if cost != 0 {
		t.Errorf("expected 0 for unknown execution, got %f", cost)
	}
}

func TestTracker_IsBudgetExceeded_AtExactBudget(t *testing.T) {
	t.Parallel()
	tracker := NewTracker()
	tracker.SetBudget("exec-exact", 1.00)
	tracker.RecordCost("exec-exact", "step-a", 0.50)
	tracker.RecordCost("exec-exact", "step-b", 0.50)

	exceeded, err := tracker.IsBudgetExceeded("exec-exact")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	// Exactly at budget (remaining=0) is NOT exceeded (remaining < 0 check)
	if exceeded {
		t.Error("expected budget at exact limit to not be exceeded")
	}
}

func TestTracker_IsBudgetExceeded_NoBudgetSet(t *testing.T) {
	t.Parallel()
	tracker := NewTracker()
	tracker.RecordCost("exec-nobudget", "step-a", 0.50)

	_, err := tracker.IsBudgetExceeded("exec-nobudget")
	if err == nil {
		t.Error("expected error when no budget set")
	}
}

func TestTracker_CostBreakdown_Empty(t *testing.T) {
	t.Parallel()
	tracker := NewTracker()
	breakdown := tracker.CostBreakdown("nonexistent")
	if len(breakdown) != 0 {
		t.Errorf("expected empty breakdown, got %d entries", len(breakdown))
	}
}

func TestTracker_RemainingBudget_WithCosts(t *testing.T) {
	t.Parallel()
	tracker := NewTracker()
	tracker.SetBudget("exec-rem", 5.00)
	tracker.RecordCost("exec-rem", "step-a", 1.50)
	tracker.RecordCost("exec-rem", "step-b", 2.00)

	remaining, err := tracker.RemainingBudget("exec-rem")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if remaining != 1.50 {
		t.Errorf("expected remaining 1.50, got %f", remaining)
	}
}

func TestTracker_StepCost_KnownStep(t *testing.T) {
	t.Parallel()
	tracker := NewTracker()
	tracker.RecordCost("exec-step", "step-known", 0.42)

	cost := tracker.StepCost("exec-step", "step-known")
	if cost != 0.42 {
		t.Errorf("expected 0.42, got %f", cost)
	}

	cost = tracker.StepCost("exec-step", "step-unknown")
	if cost != 0 {
		t.Errorf("expected 0 for unknown step, got %f", cost)
	}
}

func TestTracker_ConcurrentRecordCost_IsBudgetExceeded(t *testing.T) {
	t.Parallel()
	tracker := NewTracker()
	execID := "exec-race-budget"
	tracker.SetBudget(execID, 1.0)

	var wg sync.WaitGroup
	for i := 0; i < 50; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			tracker.RecordCost(execID, fmt.Sprintf("step-%d", i), 0.01)
		}(i)
	}
	for i := 0; i < 50; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			tracker.IsBudgetExceeded(execID)
		}()
	}
	wg.Wait()

	total := tracker.TotalCost(execID)
	expected := 0.50
	if total < expected-0.001 || total > expected+0.001 {
		t.Errorf("expected total ~%f, got %f", expected, total)
	}
}

func TestTracker_Reset_UnknownExecution(t *testing.T) {
	t.Parallel()
	tracker := NewTracker()
	// Should not panic
	tracker.Reset("nonexistent")
	total := tracker.TotalCost("nonexistent")
	if total != 0 {
		t.Errorf("expected 0 after reset of unknown execution, got %f", total)
	}
}
