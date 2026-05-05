package engine

import (
	"context"
	"errors"
	"log/slog"
	"testing"

	"github.com/foundry-ai/foundry/internal/cost"
	"github.com/foundry-ai/foundry/internal/model"
)

func TestReadySteps_NoDependencies(t *testing.T) {
	tracker := cost.NewTracker()
	logger := slog.Default()
	scheduler := NewScheduler(nil, tracker, logger)

	workflow := &model.Workflow{
		Steps: []model.Step{
			{ID: "a", Type: model.StepTypeIO},
			{ID: "b", Type: model.StepTypeInference},
		},
	}

	ready := scheduler.ReadySteps(workflow, nil)
	if len(ready) != 2 {
		t.Errorf("expected 2 ready steps, got %d", len(ready))
	}
}

func TestReadySteps_WithDependencies(t *testing.T) {
	tracker := cost.NewTracker()
	logger := slog.Default()
	scheduler := NewScheduler(nil, tracker, logger)

	workflow := &model.Workflow{
		Steps: []model.Step{
			{ID: "a", Type: model.StepTypeIO},
			{ID: "b", Type: model.StepTypeInference, Dependencies: []string{"a"}},
			{ID: "c", Type: model.StepTypeCPU, Dependencies: []string{"a", "b"}},
		},
	}

	// Nothing completed yet
	stepExecs := []*model.StepExecution{
		{StepID: "a", Status: model.StepPending},
		{StepID: "b", Status: model.StepPending},
		{StepID: "c", Status: model.StepPending},
	}

	ready := scheduler.ReadySteps(workflow, stepExecs)
	if len(ready) != 1 || ready[0].ID != "a" {
		t.Errorf("expected only step 'a' ready, got %v", ready)
	}

	// After 'a' completes
	stepExecs[0].Status = model.StepCompleted
	ready = scheduler.ReadySteps(workflow, stepExecs)
	if len(ready) != 1 || ready[0].ID != "b" {
		t.Errorf("expected only step 'b' ready, got %v", ready)
	}

	// After 'a' and 'b' complete
	stepExecs[1].Status = model.StepCompleted
	ready = scheduler.ReadySteps(workflow, stepExecs)
	if len(ready) != 1 || ready[0].ID != "c" {
		t.Errorf("expected only step 'c' ready, got %v", ready)
	}
}

func TestLatencyClass(t *testing.T) {
	tests := []struct {
		input model.StepType
		want  string
	}{
		{model.StepTypeInference, "inference"},
		{model.StepTypeIO, "io"},
		{model.StepTypeCPU, "cpu"},
		{model.StepTypeHumanApproval, "human_approval"},
		{model.StepType("unknown"), "default"},
	}

	for _, tt := range tests {
		got := LatencyClass(tt.input)
		if got != tt.want {
			t.Errorf("LatencyClass(%s) = %s, want %s", tt.input, got, tt.want)
		}
	}
}

func TestReadySteps_AllCompleted(t *testing.T) {
	tracker := cost.NewTracker()
	logger := slog.Default()
	scheduler := NewScheduler(nil, tracker, logger)

	workflow := &model.Workflow{
		Steps: []model.Step{
			{ID: "a", Type: model.StepTypeIO},
			{ID: "b", Type: model.StepTypeIO, Dependencies: []string{"a"}},
		},
	}

	stepExecs := []*model.StepExecution{
		{StepID: "a", Status: model.StepCompleted},
		{StepID: "b", Status: model.StepCompleted},
	}

	ready := scheduler.ReadySteps(workflow, stepExecs)
	if len(ready) != 0 {
		t.Errorf("expected 0 ready steps when all completed, got %d", len(ready))
	}
}

func TestScheduleExecution(t *testing.T) {
	ms := newMockStore()
	tracker := cost.NewTracker()
	logger := slog.Default()
	scheduler := NewScheduler(ms, tracker, logger)

	wf := &model.Workflow{
		ID:         "wf-1",
		CostBudget: 5.0,
		Steps: []model.Step{
			{ID: "a", Type: model.StepTypeIO},
			{ID: "b", Type: model.StepTypeInference, Dependencies: []string{"a"}},
		},
	}
	exec := model.NewExecution(wf.ID, wf.CostBudget, nil)

	err := scheduler.ScheduleExecution(context.Background(), exec, wf)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if exec.Status != model.ExecutionRunning {
		t.Errorf("expected running, got %s", exec.Status)
	}

	// Should have created step executions
	steps, _ := ms.ListStepExecutions(context.Background(), exec.ID)
	if len(steps) != 2 {
		t.Fatalf("expected 2 step executions, got %d", len(steps))
	}
}

func TestTick_ProcessesReadySteps(t *testing.T) {
	ms := newMockStore()
	tracker := cost.NewTracker()
	logger := slog.Default()
	scheduler := NewScheduler(ms, tracker, logger)

	wf := &model.Workflow{
		ID: "wf-1",
		Steps: []model.Step{
			{ID: "a", Type: model.StepTypeIO},
			{ID: "b", Type: model.StepTypeInference, Dependencies: []string{"a"}},
		},
	}
	exec := model.NewExecution(wf.ID, 0, nil)

	// Schedule to create step executions
	scheduler.ScheduleExecution(context.Background(), exec, wf)

	// First tick: step "a" should be dispatched
	dispatched, err := scheduler.Tick(context.Background(), exec, wf)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if dispatched == nil {
		t.Fatal("expected dispatched steps")
	}

	totalDispatched := 0
	for _, steps := range dispatched {
		totalDispatched += len(steps)
	}
	if totalDispatched != 1 {
		t.Errorf("expected 1 dispatched step, got %d", totalDispatched)
	}
}

func TestTick_NoReadySteps(t *testing.T) {
	ms := newMockStore()
	tracker := cost.NewTracker()
	logger := slog.Default()
	scheduler := NewScheduler(ms, tracker, logger)

	wf := &model.Workflow{
		ID: "wf-1",
		Steps: []model.Step{
			{ID: "a", Type: model.StepTypeIO},
			{ID: "b", Type: model.StepTypeInference, Dependencies: []string{"a"}},
		},
	}
	exec := model.NewExecution(wf.ID, 0, nil)
	scheduler.ScheduleExecution(context.Background(), exec, wf)

	// First tick dispatches "a" (transitions it to ready)
	scheduler.Tick(context.Background(), exec, wf)

	// Second tick: "a" is already ready, "b" has unmet deps → no new dispatches
	dispatched, err := scheduler.Tick(context.Background(), exec, wf)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	totalDispatched := 0
	for _, steps := range dispatched {
		totalDispatched += len(steps)
	}
	if totalDispatched != 0 {
		t.Errorf("expected 0 dispatched steps on second tick, got %d", totalDispatched)
	}
}

func TestTick_AllComplete(t *testing.T) {
	ms := newMockStore()
	tracker := cost.NewTracker()
	logger := slog.Default()
	scheduler := NewScheduler(ms, tracker, logger)

	wf := &model.Workflow{
		ID: "wf-1",
		Steps: []model.Step{
			{ID: "a", Type: model.StepTypeIO},
		},
	}
	exec := model.NewExecution(wf.ID, 0, nil)
	scheduler.ScheduleExecution(context.Background(), exec, wf)

	// Manually complete the step
	steps, _ := ms.ListStepExecutions(context.Background(), exec.ID)
	for _, se := range steps {
		se.TransitionStep(model.StepReady)
		se.TransitionStep(model.StepRunning)
		se.TransitionStep(model.StepCompleted)
		ms.UpdateStepExecution(context.Background(), se)
	}

	dispatched, err := scheduler.Tick(context.Background(), exec, wf)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if dispatched != nil {
		t.Error("expected nil dispatched when all steps complete")
	}
	if exec.Status != model.ExecutionCompleted {
		t.Errorf("expected completed, got %s", exec.Status)
	}
}

func TestTick_FailedStep(t *testing.T) {
	ms := newMockStore()
	tracker := cost.NewTracker()
	logger := slog.Default()
	scheduler := NewScheduler(ms, tracker, logger)

	wf := &model.Workflow{
		ID: "wf-1",
		Steps: []model.Step{
			{ID: "a", Type: model.StepTypeIO},
		},
	}
	exec := model.NewExecution(wf.ID, 0, nil)
	scheduler.ScheduleExecution(context.Background(), exec, wf)

	// Fail the step
	steps, _ := ms.ListStepExecutions(context.Background(), exec.ID)
	for _, se := range steps {
		se.TransitionStep(model.StepReady)
		se.TransitionStep(model.StepRunning)
		se.TransitionStep(model.StepFailed)
		ms.UpdateStepExecution(context.Background(), se)
	}

	// Tick after fail → should mark step as ready (retry) but since failed is terminal for tick check
	dispatched, err := scheduler.Tick(context.Background(), exec, wf)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	// Failed steps are terminal → allDone=true, anyFailed=true → execution failed
	if dispatched != nil {
		// expected no more dispatches when failed
	}
	if exec.Status != model.ExecutionFailed {
		t.Errorf("expected failed, got %s", exec.Status)
	}
}

func TestTick_CostBudgetExceeded(t *testing.T) {
	ms := newMockStore()
	tracker := cost.NewTracker()
	logger := slog.Default()
	scheduler := NewScheduler(ms, tracker, logger)

	wf := &model.Workflow{
		ID:         "wf-1",
		CostBudget: 0.01,
		Steps: []model.Step{
			{ID: "a", Type: model.StepTypeIO},
			{ID: "b", Type: model.StepTypeIO, Dependencies: []string{"a"}},
		},
	}
	exec := model.NewExecution(wf.ID, wf.CostBudget, nil)
	scheduler.ScheduleExecution(context.Background(), exec, wf)

	// Record cost exceeding budget
	tracker.RecordCost(exec.ID, "prev", 0.05)

	dispatched, err := scheduler.Tick(context.Background(), exec, wf)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if dispatched != nil {
		t.Error("expected nil dispatched when budget exceeded")
	}
	if exec.Status != model.ExecutionSuspended {
		t.Errorf("expected suspended due to budget, got %s", exec.Status)
	}
}

func TestLatencyClass_AllTypes(t *testing.T) {
	tests := []struct {
		input model.StepType
		want  string
	}{
		{model.StepTypeInference, "inference"},
		{model.StepTypeIO, "io"},
		{model.StepTypeCPU, "cpu"},
		{model.StepTypeHumanApproval, "human_approval"},
		{model.StepTypeAgentLoop, "inference"},
		{model.StepTypeWorkflow, "io"},
		{model.StepTypeEval, "cpu"},
		{model.StepTypeMemory, "io"},
		{model.StepTypeEnsemble, "inference"},
		{model.StepType("custom"), "default"},
	}
	for _, tt := range tests {
		got := LatencyClass(tt.input)
		if got != tt.want {
			t.Errorf("LatencyClass(%s) = %s, want %s", tt.input, got, tt.want)
		}
	}
}

func TestScheduleExecution_StoreError(t *testing.T) {
	ms := newMockStore()
	ms.createStepErr = errors.New("store fail")
	tracker := cost.NewTracker()
	scheduler := NewScheduler(ms, tracker, slog.Default())

	wf := &model.Workflow{
		ID: "wf-err",
		Steps: []model.Step{
			{ID: "a", Type: model.StepTypeIO},
		},
	}
	exec := model.NewExecution(wf.ID, 0, nil)

	err := scheduler.ScheduleExecution(context.Background(), exec, wf)
	if err == nil {
		t.Fatal("expected error from store when creating step execution")
	}
}

func TestScheduleExecution_NoBudget(t *testing.T) {
	ms := newMockStore()
	tracker := cost.NewTracker()
	scheduler := NewScheduler(ms, tracker, slog.Default())

	wf := &model.Workflow{
		ID:         "wf-nobudget",
		CostBudget: 0,
		Steps: []model.Step{
			{ID: "a", Type: model.StepTypeIO},
		},
	}
	exec := model.NewExecution(wf.ID, 0, nil)

	err := scheduler.ScheduleExecution(context.Background(), exec, wf)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if exec.Status != model.ExecutionRunning {
		t.Errorf("expected running, got %s", exec.Status)
	}
}

func TestTick_MultipleReadySteps(t *testing.T) {
	ms := newMockStore()
	tracker := cost.NewTracker()
	scheduler := NewScheduler(ms, tracker, slog.Default())

	wf := &model.Workflow{
		ID: "wf-multi",
		Steps: []model.Step{
			{ID: "a", Type: model.StepTypeIO},
			{ID: "b", Type: model.StepTypeInference},
			{ID: "c", Type: model.StepTypeCPU},
		},
	}
	exec := model.NewExecution(wf.ID, 0, nil)
	scheduler.ScheduleExecution(context.Background(), exec, wf)

	dispatched, err := scheduler.Tick(context.Background(), exec, wf)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	total := 0
	for _, steps := range dispatched {
		total += len(steps)
	}
	if total != 3 {
		t.Errorf("expected 3 dispatched steps, got %d", total)
	}
	// Verify grouping by latency class
	if _, ok := dispatched["io"]; !ok {
		t.Error("expected io class in dispatched")
	}
	if _, ok := dispatched["inference"]; !ok {
		t.Error("expected inference class in dispatched")
	}
	if _, ok := dispatched["cpu"]; !ok {
		t.Error("expected cpu class in dispatched")
	}
}
