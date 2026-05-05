package worker

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/foundry-ai/foundry/internal/model"
)

func TestPoolManager_SubmitAndProcess(t *testing.T) {
	logger := slog.Default()
	pm := NewPoolManager(logger, map[string]int{"default": 2})

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	pm.Start(ctx)

	var processed atomic.Int32
	task := &Task{
		ExecutionID: "exec-1",
		Step:        model.Step{ID: "s1"},
		Handler: func(_ context.Context, _ *Task) error {
			processed.Add(1)
			return nil
		},
	}

	if err := pm.Submit(context.Background(), "default", task); err != nil {
		t.Fatalf("submit failed: %v", err)
	}

	// Wait for processing
	deadline := time.After(2 * time.Second)
	for processed.Load() == 0 {
		select {
		case <-deadline:
			t.Fatal("task not processed within timeout")
		default:
			time.Sleep(10 * time.Millisecond)
		}
	}

	if processed.Load() != 1 {
		t.Errorf("expected 1 processed, got %d", processed.Load())
	}

	pm.Stop()
}

func TestPoolManager_QueueFull(t *testing.T) {
	logger := slog.Default()
	// Pool with size 1 → queue capacity = 10
	pm := NewPoolManager(logger, map[string]int{"small": 1})

	// Don't start the pool so nothing is drained
	blocker := &Task{
		ExecutionID: "exec-1",
		Step:        model.Step{ID: "s1"},
		Handler: func(_ context.Context, _ *Task) error {
			time.Sleep(time.Hour)
			return nil
		},
	}

	// Fill the queue (capacity = 1 * 10 = 10)
	for i := 0; i < 10; i++ {
		if err := pm.Submit(context.Background(), "small", blocker); err != nil {
			t.Fatalf("submit %d should succeed: %v", i, err)
		}
	}

	// Next submit should block then fail via cancelled context
	submitCtx, submitCancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer submitCancel()
	err := pm.Submit(submitCtx, "small", blocker)
	if err == nil {
		t.Fatal("expected error when queue is full and context expires")
	}
}

func TestPoolManager_GracefulShutdown(t *testing.T) {
	logger := slog.Default()
	pm := NewPoolManager(logger, map[string]int{"default": 3})

	ctx, cancel := context.WithCancel(context.Background())
	pm.Start(ctx)

	// Submit a quick task
	var done atomic.Int32
	task := &Task{
		ExecutionID: "exec-1",
		Step:        model.Step{ID: "s1"},
		Handler: func(_ context.Context, _ *Task) error {
			done.Add(1)
			return nil
		},
	}
	if err := pm.Submit(context.Background(), "default", task); err != nil {
		t.Fatalf("submit failed: %v", err)
	}

	// Wait briefly for task to process
	time.Sleep(100 * time.Millisecond)

	cancel()
	// Stop should return without hanging
	stopped := make(chan struct{})
	go func() {
		pm.Stop()
		close(stopped)
	}()

	select {
	case <-stopped:
		// ok
	case <-time.After(5 * time.Second):
		t.Fatal("shutdown did not complete within 5s")
	}
}

func TestPoolManager_ContextCancellation(t *testing.T) {
	logger := slog.Default()
	pm := NewPoolManager(logger, map[string]int{"default": 1})

	ctx, cancel := context.WithCancel(context.Background())
	pm.Start(ctx)

	var handlerCtxCancelled atomic.Bool
	task := &Task{
		ExecutionID: "exec-1",
		Step:        model.Step{ID: "s1"},
		Handler: func(ctx context.Context, _ *Task) error {
			<-ctx.Done()
			handlerCtxCancelled.Store(true)
			return ctx.Err()
		},
	}

	if err := pm.Submit(context.Background(), "default", task); err != nil {
		t.Fatalf("submit failed: %v", err)
	}

	// Allow task to start processing
	time.Sleep(50 * time.Millisecond)

	cancel()
	pm.Stop()

	if !handlerCtxCancelled.Load() {
		t.Error("expected handler context to be cancelled")
	}
}

func TestPoolManager_FallbackToDefault(t *testing.T) {
	logger := slog.Default()
	pm := NewPoolManager(logger, map[string]int{"default": 1})

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	pm.Start(ctx)

	var processed atomic.Bool
	task := &Task{
		ExecutionID: "exec-1",
		Step:        model.Step{ID: "s1"},
		Handler: func(_ context.Context, _ *Task) error {
			processed.Store(true)
			return nil
		},
	}

	// Submit to unknown class should fall back to "default"
	if err := pm.Submit(context.Background(), "nonexistent-class", task); err != nil {
		t.Fatalf("expected fallback to default pool: %v", err)
	}

	time.Sleep(200 * time.Millisecond)
	if !processed.Load() {
		t.Error("expected task to be processed via default pool")
	}

	pm.Stop()
}

func TestPoolManager_NoPoolAvailable(t *testing.T) {
	logger := slog.Default()
	pm := NewPoolManager(logger, map[string]int{})

	task := &Task{
		ExecutionID: "exec-1",
		Step:        model.Step{ID: "s1"},
	}

	err := pm.Submit(context.Background(), "any", task)
	if err == nil {
		t.Fatal("expected error when no pool available")
	}
}

func TestPoolManager_TaskHandlerError(t *testing.T) {
	logger := slog.Default()
	pm := NewPoolManager(logger, map[string]int{"default": 1})

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	pm.Start(ctx)

	var called atomic.Bool
	task := &Task{
		ExecutionID: "exec-1",
		Step:        model.Step{ID: "s1"},
		Handler: func(_ context.Context, _ *Task) error {
			called.Store(true)
			return errors.New("handler failed")
		},
	}

	if err := pm.Submit(context.Background(), "default", task); err != nil {
		t.Fatalf("submit failed: %v", err)
	}

	time.Sleep(200 * time.Millisecond)
	if !called.Load() {
		t.Error("expected handler to be called")
	}

	pm.Stop()
}

func TestPoolStats(t *testing.T) {
	logger := slog.Default()
	pm := NewPoolManager(logger, map[string]int{"io": 4, "cpu": 2})

	stats := pm.PoolStats()
	if len(stats) != 2 {
		t.Fatalf("expected 2 pools, got %d", len(stats))
	}
	if stats["io"].Size != 4 {
		t.Errorf("expected io pool size 4, got %d", stats["io"].Size)
	}
	if stats["cpu"].Size != 2 {
		t.Errorf("expected cpu pool size 2, got %d", stats["cpu"].Size)
	}
}

func TestPoolManager_ConcurrentSubmits(t *testing.T) {
	logger := slog.Default()
	pm := NewPoolManager(logger, map[string]int{"default": 4})

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	pm.Start(ctx)

	var processed atomic.Int32
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			task := &Task{
				ExecutionID: "exec-1",
				Step:        model.Step{ID: "s1"},
				Handler: func(_ context.Context, _ *Task) error {
					processed.Add(1)
					return nil
				},
			}
			if err := pm.Submit(context.Background(), "default", task); err != nil {
				t.Errorf("submit failed: %v", err)
			}
		}()
	}
	wg.Wait()

	// Wait for processing
	deadline := time.After(3 * time.Second)
	for processed.Load() < 20 {
		select {
		case <-deadline:
			t.Fatalf("only processed %d/20 tasks within timeout", processed.Load())
		default:
			time.Sleep(10 * time.Millisecond)
		}
	}

	pm.Stop()
}

func TestPoolManager_FourLatencyClasses(t *testing.T) {
	logger := slog.Default()
	pm := NewPoolManager(logger, map[string]int{
		"inference":      2,
		"io":             4,
		"cpu":            2,
		"human_approval": 1,
	})

	stats := pm.PoolStats()
	if len(stats) != 4 {
		t.Fatalf("expected 4 pools, got %d", len(stats))
	}
	if stats["inference"].Size != 2 {
		t.Errorf("expected inference size 2, got %d", stats["inference"].Size)
	}
	if stats["human_approval"].Size != 1 {
		t.Errorf("expected human_approval size 1, got %d", stats["human_approval"].Size)
	}
}

func TestPoolManager_SubmitCancelledContext(t *testing.T) {
	logger := slog.Default()
	pm := NewPoolManager(logger, map[string]int{"small": 1})
	// Don't start pool - queue will fill

	blocker := &Task{
		ExecutionID: "exec-1",
		Step:        model.Step{ID: "s1"},
		Handler:     func(_ context.Context, _ *Task) error { return nil },
	}

	// Fill the queue (capacity = 1 * 10 = 10)
	for i := 0; i < 10; i++ {
		pm.Submit(context.Background(), "small", blocker)
	}

	// Submit with already-cancelled context
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	err := pm.Submit(ctx, "small", blocker)
	if err == nil {
		t.Fatal("expected error for cancelled context")
	}
}

func TestPoolManager_FallbackToFirstPool(t *testing.T) {
	logger := slog.Default()
	// No "default" pool, only "zeta" — should fallback to first alphabetically
	pm := NewPoolManager(logger, map[string]int{"zeta": 1})

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	pm.Start(ctx)

	var processed atomic.Bool
	task := &Task{
		ExecutionID: "exec-1",
		Step:        model.Step{ID: "s1"},
		Handler: func(_ context.Context, _ *Task) error {
			processed.Store(true)
			return nil
		},
	}

	// Submit to unknown class, no "default" pool exists, should fallback
	err := pm.Submit(context.Background(), "nonexistent", task)
	if err != nil {
		t.Fatalf("expected fallback to zeta pool: %v", err)
	}

	time.Sleep(200 * time.Millisecond)
	if !processed.Load() {
		t.Error("expected task to be processed via fallback pool")
	}
	pm.Stop()
}
