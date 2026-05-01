package engine

import (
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
