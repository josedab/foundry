// Package cost provides per-workflow cost tracking and budget enforcement.
package cost

import (
	"context"
	"fmt"
	"sync"
	"time"
)

// entryTTL is the duration after which idle cost entries are evicted.
const entryTTL = 1 * time.Hour

// Tracker tracks per-step and per-execution costs and enforces budgets.
type Tracker struct {
	mu        sync.RWMutex
	costs     map[string]map[string]float64 // executionID -> stepID -> cost
	budgets   map[string]float64            // executionID -> budget
	lastTouch map[string]time.Time          // executionID -> last activity time
}

// NewTracker creates a new cost tracker.
func NewTracker() *Tracker {
	return &Tracker{
		costs:     make(map[string]map[string]float64),
		budgets:   make(map[string]float64),
		lastTouch: make(map[string]time.Time),
	}
}

// StartEviction starts a background goroutine that evicts entries older than
// entryTTL. It stops when the context is cancelled.
func (t *Tracker) StartEviction(ctx context.Context) {
	go func() {
		ticker := time.NewTicker(5 * time.Minute)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				t.evictExpired()
			}
		}
	}()
}

func (t *Tracker) evictExpired() {
	t.mu.Lock()
	defer t.mu.Unlock()
	cutoff := time.Now().Add(-entryTTL)
	for id, ts := range t.lastTouch {
		if ts.Before(cutoff) {
			delete(t.costs, id)
			delete(t.budgets, id)
			delete(t.lastTouch, id)
		}
	}
}

func (t *Tracker) touch(executionID string) {
	t.lastTouch[executionID] = time.Now()
}

// SetBudget sets a cost budget for an execution. Budget must be positive.
func (t *Tracker) SetBudget(executionID string, budget float64) error {
	if budget <= 0 {
		return fmt.Errorf("budget must be positive, got %f", budget)
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	t.budgets[executionID] = budget
	t.touch(executionID)
	return nil
}

// RecordCost records the cost of a step execution. Cost must be non-negative.
func (t *Tracker) RecordCost(executionID, stepID string, cost float64) error {
	if cost < 0 {
		return fmt.Errorf("cost must be non-negative, got %f", cost)
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.costs[executionID] == nil {
		t.costs[executionID] = make(map[string]float64)
	}
	t.costs[executionID][stepID] += cost
	t.touch(executionID)
	return nil
}

// TotalCost returns the total cost for an execution.
func (t *Tracker) TotalCost(executionID string) float64 {
	t.mu.RLock()
	defer t.mu.RUnlock()
	total := 0.0
	for _, c := range t.costs[executionID] {
		total += c
	}
	return total
}

// StepCost returns the cost of a specific step.
func (t *Tracker) StepCost(executionID, stepID string) float64 {
	t.mu.RLock()
	defer t.mu.RUnlock()
	if m, ok := t.costs[executionID]; ok {
		return m[stepID]
	}
	return 0
}

// RemainingBudget returns how much budget remains for an execution.
func (t *Tracker) RemainingBudget(executionID string) (float64, error) {
	t.mu.RLock()
	defer t.mu.RUnlock()
	budget, ok := t.budgets[executionID]
	if !ok {
		return 0, fmt.Errorf("no budget set for execution %s", executionID)
	}
	total := 0.0
	for _, c := range t.costs[executionID] {
		total += c
	}
	return budget - total, nil
}

// IsBudgetExceeded checks if the execution has exceeded its budget.
func (t *Tracker) IsBudgetExceeded(executionID string) (bool, error) {
	remaining, err := t.RemainingBudget(executionID)
	if err != nil {
		return false, err
	}
	return remaining < 0, nil
}

// CostBreakdown returns cost per step for an execution.
func (t *Tracker) CostBreakdown(executionID string) map[string]float64 {
	t.mu.RLock()
	defer t.mu.RUnlock()
	result := make(map[string]float64)
	for k, v := range t.costs[executionID] {
		result[k] = v
	}
	return result
}

// Reset clears cost data for an execution.
func (t *Tracker) Reset(executionID string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	delete(t.costs, executionID)
	delete(t.budgets, executionID)
	delete(t.lastTouch, executionID)
}
