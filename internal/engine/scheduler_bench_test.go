package engine

import (
	"context"
	"log/slog"
	"testing"

	"github.com/foundry-ai/foundry/internal/cost"
	"github.com/foundry-ai/foundry/internal/dag"
	"github.com/foundry-ai/foundry/internal/model"
)

func BenchmarkSchedulerTick(b *testing.B) {
	ms := newMockStore()
	tracker := cost.NewTracker()
	logger := slog.New(slog.NewTextHandler(nil, nil))
	scheduler := NewScheduler(ms, tracker, logger)

	wf := &model.Workflow{
		ID: "wf-bench",
		Steps: []model.Step{
			{ID: "a", Type: model.StepTypeIO},
			{ID: "b", Type: model.StepTypeInference},
			{ID: "c", Type: model.StepTypeCPU},
			{ID: "d", Type: model.StepTypeIO, Dependencies: []string{"a"}},
			{ID: "e", Type: model.StepTypeInference, Dependencies: []string{"b", "c"}},
		},
	}
	exec := model.NewExecution(wf.ID, 0, nil)
	scheduler.ScheduleExecution(context.Background(), exec, wf)

	ctx := context.Background()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		scheduler.Tick(ctx, exec, wf)
	}
}

func BenchmarkDAGSort(b *testing.B) {
	wf := &model.Workflow{
		ID: "wf-dag",
		Steps: []model.Step{
			{ID: "s1", Type: model.StepTypeIO},
			{ID: "s2", Type: model.StepTypeIO, Dependencies: []string{"s1"}},
			{ID: "s3", Type: model.StepTypeIO, Dependencies: []string{"s1"}},
			{ID: "s4", Type: model.StepTypeIO, Dependencies: []string{"s2", "s3"}},
			{ID: "s5", Type: model.StepTypeIO, Dependencies: []string{"s4"}},
			{ID: "s6", Type: model.StepTypeIO, Dependencies: []string{"s3"}},
			{ID: "s7", Type: model.StepTypeIO, Dependencies: []string{"s5", "s6"}},
			{ID: "s8", Type: model.StepTypeIO},
			{ID: "s9", Type: model.StepTypeIO, Dependencies: []string{"s8"}},
			{ID: "s10", Type: model.StepTypeIO, Dependencies: []string{"s7", "s9"}},
		},
	}
	g, err := dag.BuildFromWorkflow(wf)
	if err != nil {
		b.Fatalf("building DAG: %v", err)
	}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		g.TopologicalOrder()
	}
}

func BenchmarkStoreOps(b *testing.B) {
	ms := newMockStore()
	ctx := context.Background()

	b.Run("CreateStepExecution", func(b *testing.B) {
		for i := 0; i < b.N; i++ {
			se := model.NewStepExecution("exec-1", "step-1")
			ms.CreateStepExecution(ctx, se)
		}
	})

	b.Run("ListStepExecutions", func(b *testing.B) {
		// Seed some data
		for j := 0; j < 20; j++ {
			se := model.NewStepExecution("exec-list", "step-"+string(rune('a'+j)))
			ms.CreateStepExecution(ctx, se)
		}
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			ms.ListStepExecutions(ctx, "exec-list")
		}
	})

	b.Run("UpdateStepExecution", func(b *testing.B) {
		se := model.NewStepExecution("exec-upd", "step-upd")
		ms.CreateStepExecution(ctx, se)
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			ms.UpdateStepExecution(ctx, se)
		}
	})
}
