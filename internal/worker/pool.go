package worker

import (
	"context"
	"fmt"
	"log/slog"
	"sort"
	"sync"

	"github.com/foundry-ai/foundry/internal/model"
)

// PoolManager manages per-latency-class worker pools.
type PoolManager struct {
	pools  map[string]*Pool
	logger *slog.Logger
	mu     sync.RWMutex
}

// Pool represents a pool of workers for a specific latency class.
type Pool struct {
	Name    string
	Size    int
	queue   chan *Task
	workers []*Worker
	logger  *slog.Logger
	wg      sync.WaitGroup
	cancel  context.CancelFunc
}

// Task represents a unit of work to be processed by a worker.
type Task struct {
	ExecutionID string
	Step        model.Step
	StepExec    *model.StepExecution
	Handler     func(ctx context.Context, task *Task) error
}

// NewPoolManager creates a pool manager with the specified pool sizes.
func NewPoolManager(logger *slog.Logger, pools map[string]int) *PoolManager {
	pm := &PoolManager{
		pools:  make(map[string]*Pool),
		logger: logger,
	}
	for name, size := range pools {
		pm.pools[name] = newPool(name, size, logger)
	}
	return pm
}

func newPool(name string, size int, logger *slog.Logger) *Pool {
	return &Pool{
		Name:   name,
		Size:   size,
		queue:  make(chan *Task, size*10),
		logger: logger,
	}
}

// Start starts all worker pools.
func (pm *PoolManager) Start(ctx context.Context) {
	pm.mu.Lock()
	defer pm.mu.Unlock()
	for _, pool := range pm.pools {
		pool.Start(ctx)
	}
}

// Stop gracefully stops all worker pools.
func (pm *PoolManager) Stop() {
	pm.mu.Lock()
	defer pm.mu.Unlock()
	for _, pool := range pm.pools {
		pool.Stop()
	}
}

// Submit submits a task to the appropriate pool. It blocks until the task is
// enqueued or the context is cancelled, providing backpressure to callers.
func (pm *PoolManager) Submit(ctx context.Context, latencyClass string, task *Task) error {
	pm.mu.RLock()
	defer pm.mu.RUnlock()
	pool, ok := pm.pools[latencyClass]
	if !ok {
		pool = pm.pools["default"]
		if pool == nil {
			// Use first available pool as fallback (deterministic order)
			names := make([]string, 0, len(pm.pools))
			for name := range pm.pools {
				names = append(names, name)
			}
			sort.Strings(names)
			if len(names) > 0 {
				pool = pm.pools[names[0]]
			}
		}
	}
	if pool == nil {
		return fmt.Errorf("no worker pool available for latency class %q", latencyClass)
	}
	select {
	case pool.queue <- task:
		return nil
	case <-ctx.Done():
		return fmt.Errorf("context cancelled while waiting for pool %q: %w", pool.Name, ctx.Err())
	}
}

// PoolStats returns current stats for all pools.
func (pm *PoolManager) PoolStats() map[string]PoolStat {
	pm.mu.RLock()
	defer pm.mu.RUnlock()
	stats := make(map[string]PoolStat)
	for name, pool := range pm.pools {
		stats[name] = PoolStat{
			Name:      name,
			Size:      pool.Size,
			QueueLen:  len(pool.queue),
			QueueCap:  cap(pool.queue),
		}
	}
	return stats
}

// PoolStat reports pool metrics.
type PoolStat struct {
	Name     string `json:"name"`
	Size     int    `json:"size"`
	QueueLen int    `json:"queue_length"`
	QueueCap int    `json:"queue_capacity"`
}

// Start launches workers in the pool.
func (p *Pool) Start(ctx context.Context) {
	poolCtx, cancel := context.WithCancel(ctx)
	p.cancel = cancel
	p.workers = make([]*Worker, p.Size)
	for i := 0; i < p.Size; i++ {
		w := &Worker{
			ID:     i,
			pool:   p,
			logger: p.logger,
		}
		p.workers[i] = w
		p.wg.Add(1)
		go w.Run(poolCtx, &p.wg)
	}
	p.logger.Info("pool started", slog.String("pool", p.Name), slog.Int("workers", p.Size))
}

// Stop gracefully shuts down the pool.
func (p *Pool) Stop() {
	if p.cancel != nil {
		p.cancel()
	}
	p.wg.Wait()
	p.logger.Info("pool stopped", slog.String("pool", p.Name))
}
