package worker

import (
	"context"
	"log/slog"
	"sync"
)

// Worker dequeues tasks from its pool and executes them.
type Worker struct {
	ID     int
	pool   *Pool
	logger *slog.Logger
}

// Run starts the worker loop. It processes tasks until the context is cancelled.
func (w *Worker) Run(ctx context.Context, wg *sync.WaitGroup) {
	defer wg.Done()

	w.logger.Debug("worker started",
		slog.String("pool", w.pool.Name),
		slog.Int("worker_id", w.ID))

	for {
		select {
		case <-ctx.Done():
			w.logger.Debug("worker shutting down",
				slog.String("pool", w.pool.Name),
				slog.Int("worker_id", w.ID))
			return
		case task, ok := <-w.pool.queue:
			if !ok {
				return
			}
			w.execute(ctx, task)
		}
	}
}

func (w *Worker) execute(ctx context.Context, task *Task) {
	w.logger.Debug("executing task",
		slog.String("pool", w.pool.Name),
		slog.Int("worker_id", w.ID),
		slog.String("step_id", task.Step.ID),
		slog.String("execution_id", task.ExecutionID))

	if task.Handler != nil {
		if err := task.Handler(ctx, task); err != nil {
			w.logger.Error("task execution failed",
				slog.String("step_id", task.Step.ID),
				slog.String("error", err.Error()))
		}
	}
}
