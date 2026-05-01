// Package distributed provides multi-node worker registration, task claiming,
// and leader election for horizontal scaling of Foundry worker pools.
package distributed

import (
	"context"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/google/uuid"
)

// WorkerState represents the current state of a worker node.
type WorkerState string

const (
	WorkerActive   WorkerState = "active"
	WorkerDraining WorkerState = "draining"
	WorkerOffline  WorkerState = "offline"
)

// WorkerNode represents a registered worker in the cluster.
type WorkerNode struct {
	ID            string      `json:"id"`
	Hostname      string      `json:"hostname"`
	Address       string      `json:"address"`
	State         WorkerState `json:"state"`
	PoolTypes     []string    `json:"pool_types"`
	Capacity      int         `json:"capacity"`
	ActiveTasks   int         `json:"active_tasks"`
	LastHeartbeat time.Time   `json:"last_heartbeat"`
	RegisteredAt  time.Time   `json:"registered_at"`
	Version       string      `json:"version"`
}

// ClusterTask represents a task that can be claimed by a worker node.
type ClusterTask struct {
	ID          string    `json:"id"`
	ExecutionID string    `json:"execution_id"`
	StepID      string    `json:"step_id"`
	PoolType    string    `json:"pool_type"`
	ClaimedBy   string    `json:"claimed_by,omitempty"`
	ClaimedAt   time.Time `json:"claimed_at,omitempty"`
	CreatedAt   time.Time `json:"created_at"`
	Status      string    `json:"status"` // pending, claimed, completed, failed
}

// heartbeatTimeout defines how long before a worker is considered dead.
const heartbeatTimeout = 30 * time.Second

// heartbeatInterval defines how often workers send heartbeats.
const heartbeatInterval = 10 * time.Second

// WorkerRegistry manages worker node registration and health monitoring.
type WorkerRegistry struct {
	mu      sync.RWMutex
	workers map[string]*WorkerNode
	logger  *slog.Logger
}

// NewWorkerRegistry creates a new worker registry.
func NewWorkerRegistry(logger *slog.Logger) *WorkerRegistry {
	return &WorkerRegistry{
		workers: make(map[string]*WorkerNode),
		logger:  logger,
	}
}

// Register adds or updates a worker node in the registry.
func (r *WorkerRegistry) Register(node *WorkerNode) error {
	if node.ID == "" {
		node.ID = uuid.New().String()
	}
	if node.Capacity <= 0 {
		return fmt.Errorf("worker capacity must be positive")
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	node.State = WorkerActive
	node.LastHeartbeat = time.Now().UTC()
	node.RegisteredAt = time.Now().UTC()
	r.workers[node.ID] = node

	r.logger.Info("worker registered",
		slog.String("worker_id", node.ID),
		slog.String("hostname", node.Hostname),
		slog.Int("capacity", node.Capacity))
	return nil
}

// Heartbeat updates the heartbeat timestamp for a worker.
func (r *WorkerRegistry) Heartbeat(workerID string, activeTasks int) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	w, ok := r.workers[workerID]
	if !ok {
		return fmt.Errorf("worker %s not found", workerID)
	}
	w.LastHeartbeat = time.Now().UTC()
	w.ActiveTasks = activeTasks
	return nil
}

// Deregister removes a worker from the registry.
func (r *WorkerRegistry) Deregister(workerID string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.workers, workerID)
	r.logger.Info("worker deregistered", slog.String("worker_id", workerID))
}

// ActiveWorkers returns all workers that have recent heartbeats.
func (r *WorkerRegistry) ActiveWorkers() []*WorkerNode {
	r.mu.RLock()
	defer r.mu.RUnlock()
	cutoff := time.Now().Add(-heartbeatTimeout)
	var active []*WorkerNode
	for _, w := range r.workers {
		if w.LastHeartbeat.After(cutoff) && w.State == WorkerActive {
			active = append(active, w)
		}
	}
	return active
}

// AllWorkers returns all registered workers.
func (r *WorkerRegistry) AllWorkers() []*WorkerNode {
	r.mu.RLock()
	defer r.mu.RUnlock()
	result := make([]*WorkerNode, 0, len(r.workers))
	for _, w := range r.workers {
		result = append(result, w)
	}
	return result
}

// MarkStale detects and marks workers with expired heartbeats.
func (r *WorkerRegistry) MarkStale() {
	r.mu.Lock()
	defer r.mu.Unlock()
	cutoff := time.Now().Add(-heartbeatTimeout)
	for _, w := range r.workers {
		if w.LastHeartbeat.Before(cutoff) && w.State == WorkerActive {
			w.State = WorkerOffline
			r.logger.Warn("worker marked offline (heartbeat timeout)",
				slog.String("worker_id", w.ID),
				slog.String("hostname", w.Hostname))
		}
	}
}

// StartHealthCheck starts a periodic check for stale workers.
func (r *WorkerRegistry) StartHealthCheck(ctx context.Context) {
	go func() {
		ticker := time.NewTicker(heartbeatInterval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				r.MarkStale()
			}
		}
	}()
}

// TaskQueue manages distributed task claiming.
type TaskQueue struct {
	mu     sync.Mutex
	tasks  map[string]*ClusterTask
	logger *slog.Logger
}

// NewTaskQueue creates a new distributed task queue.
func NewTaskQueue(logger *slog.Logger) *TaskQueue {
	return &TaskQueue{
		tasks:  make(map[string]*ClusterTask),
		logger: logger,
	}
}

// Enqueue adds a task to the queue.
func (q *TaskQueue) Enqueue(task *ClusterTask) {
	q.mu.Lock()
	defer q.mu.Unlock()
	task.ID = uuid.New().String()
	task.CreatedAt = time.Now().UTC()
	task.Status = "pending"
	q.tasks[task.ID] = task
}

// Claim atomically claims the next available task for a worker (SKIP LOCKED pattern).
func (q *TaskQueue) Claim(workerID string, poolType string) *ClusterTask {
	q.mu.Lock()
	defer q.mu.Unlock()
	for _, task := range q.tasks {
		if task.Status == "pending" && task.PoolType == poolType {
			task.Status = "claimed"
			task.ClaimedBy = workerID
			task.ClaimedAt = time.Now().UTC()
			return task
		}
	}
	return nil
}

// Complete marks a task as completed.
func (q *TaskQueue) Complete(taskID string) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if task, ok := q.tasks[taskID]; ok {
		task.Status = "completed"
	}
}

// Fail marks a task as failed.
func (q *TaskQueue) Fail(taskID string) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if task, ok := q.tasks[taskID]; ok {
		task.Status = "failed"
	}
}

// ReclaimStale reclaims tasks from workers that have gone offline.
func (q *TaskQueue) ReclaimStale(registry *WorkerRegistry) int {
	q.mu.Lock()
	defer q.mu.Unlock()
	activeWorkers := make(map[string]bool)
	for _, w := range registry.ActiveWorkers() {
		activeWorkers[w.ID] = true
	}
	reclaimed := 0
	for _, task := range q.tasks {
		if task.Status == "claimed" && !activeWorkers[task.ClaimedBy] {
			task.Status = "pending"
			task.ClaimedBy = ""
			task.ClaimedAt = time.Time{}
			reclaimed++
		}
	}
	return reclaimed
}

// PendingCount returns the number of pending tasks.
func (q *TaskQueue) PendingCount() int {
	q.mu.Lock()
	defer q.mu.Unlock()
	count := 0
	for _, t := range q.tasks {
		if t.Status == "pending" {
			count++
		}
	}
	return count
}

// LeaderElection provides simple leader election for scheduler HA.
type LeaderElection struct {
	mu       sync.Mutex
	leaderID string
	leaderAt time.Time
	ttl      time.Duration
	logger   *slog.Logger
}

// NewLeaderElection creates a leader election coordinator.
func NewLeaderElection(ttl time.Duration, logger *slog.Logger) *LeaderElection {
	if ttl <= 0 {
		ttl = 15 * time.Second
	}
	return &LeaderElection{
		ttl:    ttl,
		logger: logger,
	}
}

// TryAcquire attempts to become the leader. Returns true if successful.
func (le *LeaderElection) TryAcquire(candidateID string) bool {
	le.mu.Lock()
	defer le.mu.Unlock()

	now := time.Now()
	if le.leaderID == "" || now.Sub(le.leaderAt) > le.ttl {
		le.leaderID = candidateID
		le.leaderAt = now
		le.logger.Info("leader elected", slog.String("leader_id", candidateID))
		return true
	}
	return le.leaderID == candidateID
}

// Renew extends the leader lease.
func (le *LeaderElection) Renew(leaderID string) bool {
	le.mu.Lock()
	defer le.mu.Unlock()
	if le.leaderID == leaderID {
		le.leaderAt = time.Now()
		return true
	}
	return false
}

// IsLeader checks if the given ID is the current leader.
func (le *LeaderElection) IsLeader(candidateID string) bool {
	le.mu.Lock()
	defer le.mu.Unlock()
	if time.Since(le.leaderAt) > le.ttl {
		return false
	}
	return le.leaderID == candidateID
}

// CurrentLeader returns the current leader ID.
func (le *LeaderElection) CurrentLeader() string {
	le.mu.Lock()
	defer le.mu.Unlock()
	if time.Since(le.leaderAt) > le.ttl {
		return ""
	}
	return le.leaderID
}
