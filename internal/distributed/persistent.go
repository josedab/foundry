package distributed

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"sync"
	"time"
)

// DurableStore defines the persistence interface for distributed state.
// Implementations can use the existing store backends (SQLite, PostgreSQL)
// via a key-value abstraction to persist worker registrations, tasks, and
// leader election state.
type DurableStore interface {
	Put(ctx context.Context, bucket, key string, value []byte) error
	Get(ctx context.Context, bucket, key string) ([]byte, error)
	Delete(ctx context.Context, bucket, key string) error
	List(ctx context.Context, bucket string) ([][]byte, error)
}

// PersistentWorkerRegistry wraps WorkerRegistry with durable storage.
type PersistentWorkerRegistry struct {
	*WorkerRegistry
	store  DurableStore
	logger *slog.Logger
}

// persistTimeout is the maximum duration for persistence operations.
const persistTimeout = 10 * time.Second

const workerBucket = "distributed_workers"

// NewPersistentWorkerRegistry creates a registry backed by durable storage.
func NewPersistentWorkerRegistry(store DurableStore, logger *slog.Logger) *PersistentWorkerRegistry {
	return &PersistentWorkerRegistry{
		WorkerRegistry: NewWorkerRegistry(logger),
		store:          store,
		logger:         logger,
	}
}

// Register adds a worker and persists it.
func (r *PersistentWorkerRegistry) Register(node *WorkerNode) error {
	return r.RegisterContext(context.Background(), node)
}

// RegisterContext adds a worker and persists it, respecting the caller's context.
func (r *PersistentWorkerRegistry) RegisterContext(ctx context.Context, node *WorkerNode) error {
	if err := r.WorkerRegistry.Register(node); err != nil {
		return err
	}
	data, err := json.Marshal(node)
	if err != nil {
		return fmt.Errorf("marshaling worker: %w", err)
	}
	pctx, cancel := context.WithTimeout(ctx, persistTimeout)
	defer cancel()
	if err := r.store.Put(pctx, workerBucket, node.ID, data); err != nil {
		r.logger.Warn("failed to persist worker registration",
			slog.String("worker_id", node.ID),
			slog.String("error", err.Error()))
	}
	return nil
}

// Deregister removes a worker from memory and storage.
func (r *PersistentWorkerRegistry) Deregister(workerID string) {
	r.DeregisterContext(context.Background(), workerID)
}

// DeregisterContext removes a worker from memory and storage, respecting the caller's context.
func (r *PersistentWorkerRegistry) DeregisterContext(ctx context.Context, workerID string) {
	r.WorkerRegistry.Deregister(workerID)
	pctx, cancel := context.WithTimeout(ctx, persistTimeout)
	defer cancel()
	if err := r.store.Delete(pctx, workerBucket, workerID); err != nil {
		r.logger.Warn("failed to delete worker from store",
			slog.String("worker_id", workerID),
			slog.String("error", err.Error()))
	}
}

// Restore loads workers from durable storage into memory on startup.
func (r *PersistentWorkerRegistry) Restore(ctx context.Context) error {
	items, err := r.store.List(ctx, workerBucket)
	if err != nil {
		return fmt.Errorf("listing workers from store: %w", err)
	}
	for _, data := range items {
		var node WorkerNode
		if err := json.Unmarshal(data, &node); err != nil {
			r.logger.Warn("skipping corrupt worker record", slog.String("error", err.Error()))
			continue
		}
		r.mu.Lock()
		r.workers[node.ID] = &node
		r.mu.Unlock()
	}
	r.logger.Info("restored workers from storage", slog.Int("count", len(items)))
	return nil
}

// PersistentTaskQueue wraps TaskQueue with durable storage.
type PersistentTaskQueue struct {
	*TaskQueue
	store  DurableStore
	logger *slog.Logger
}

const taskBucket = "distributed_tasks"

// NewPersistentTaskQueue creates a task queue backed by durable storage.
func NewPersistentTaskQueue(store DurableStore, logger *slog.Logger) *PersistentTaskQueue {
	return &PersistentTaskQueue{
		TaskQueue: NewTaskQueue(logger),
		store:     store,
		logger:    logger,
	}
}

// Enqueue adds a task and persists it.
func (q *PersistentTaskQueue) Enqueue(task *ClusterTask) {
	q.TaskQueue.Enqueue(task)
	q.persist(context.Background(), task)
}

// Claim claims a task and updates persistent state.
func (q *PersistentTaskQueue) Claim(workerID, poolType string) *ClusterTask {
	task := q.TaskQueue.Claim(workerID, poolType)
	if task != nil {
		q.persist(context.Background(), task)
	}
	return task
}

// Complete marks a task complete and updates storage.
func (q *PersistentTaskQueue) Complete(taskID string) {
	q.TaskQueue.Complete(taskID)
	q.mu.Lock()
	task := q.tasks[taskID]
	var taskCopy ClusterTask
	if task != nil {
		taskCopy = *task
	}
	q.mu.Unlock()
	if task != nil {
		q.persist(context.Background(), &taskCopy)
	}
}

// Fail marks a task failed and updates storage.
func (q *PersistentTaskQueue) Fail(taskID string) {
	q.TaskQueue.Fail(taskID)
	q.mu.Lock()
	task := q.tasks[taskID]
	var taskCopy ClusterTask
	if task != nil {
		taskCopy = *task
	}
	q.mu.Unlock()
	if task != nil {
		q.persist(context.Background(), &taskCopy)
	}
}

// EnqueueContext adds a task and persists it, respecting the caller's context.
func (q *PersistentTaskQueue) EnqueueContext(ctx context.Context, task *ClusterTask) {
	q.TaskQueue.Enqueue(task)
	q.persist(ctx, task)
}

// ClaimContext claims a task and updates persistent state, respecting the caller's context.
func (q *PersistentTaskQueue) ClaimContext(ctx context.Context, workerID, poolType string) *ClusterTask {
	task := q.TaskQueue.Claim(workerID, poolType)
	if task != nil {
		q.persist(ctx, task)
	}
	return task
}

// CompleteContext marks a task complete and updates storage, respecting the caller's context.
func (q *PersistentTaskQueue) CompleteContext(ctx context.Context, taskID string) {
	q.TaskQueue.Complete(taskID)
	q.mu.Lock()
	task := q.tasks[taskID]
	var taskCopy ClusterTask
	if task != nil {
		taskCopy = *task
	}
	q.mu.Unlock()
	if task != nil {
		q.persist(ctx, &taskCopy)
	}
}

// FailContext marks a task failed and updates storage, respecting the caller's context.
func (q *PersistentTaskQueue) FailContext(ctx context.Context, taskID string) {
	q.TaskQueue.Fail(taskID)
	q.mu.Lock()
	task := q.tasks[taskID]
	var taskCopy ClusterTask
	if task != nil {
		taskCopy = *task
	}
	q.mu.Unlock()
	if task != nil {
		q.persist(ctx, &taskCopy)
	}
}

func (q *PersistentTaskQueue) persist(ctx context.Context, task *ClusterTask) {
	data, err := json.Marshal(task)
	if err != nil {
		q.logger.Warn("failed to marshal task", slog.String("error", err.Error()))
		return
	}
	pctx, cancel := context.WithTimeout(ctx, persistTimeout)
	defer cancel()
	if err := q.store.Put(pctx, taskBucket, task.ID, data); err != nil {
		q.logger.Warn("failed to persist task",
			slog.String("task_id", task.ID),
			slog.String("error", err.Error()))
	}
}

// Restore loads incomplete tasks from durable storage on startup.
func (q *PersistentTaskQueue) Restore(ctx context.Context) error {
	items, err := q.store.List(ctx, taskBucket)
	if err != nil {
		return fmt.Errorf("listing tasks from store: %w", err)
	}
	restored := 0
	for _, data := range items {
		var task ClusterTask
		if err := json.Unmarshal(data, &task); err != nil {
			q.logger.Warn("skipping corrupt task record", slog.String("error", err.Error()))
			continue
		}
		// Only restore non-terminal tasks
		if task.Status == "pending" || task.Status == "claimed" {
			if task.Status == "claimed" {
				// Re-enqueue claimed tasks (worker may be dead)
				task.Status = "pending"
				task.ClaimedBy = ""
				task.ClaimedAt = time.Time{}
			}
			q.mu.Lock()
			q.tasks[task.ID] = &task
			q.mu.Unlock()
			restored++
		}
	}
	q.logger.Info("restored tasks from storage", slog.Int("count", restored))
	return nil
}

// PersistentLeaderElection wraps LeaderElection with durable storage for
// distributed leader election across restarts.
type PersistentLeaderElection struct {
	*LeaderElection
	store  DurableStore
	logger *slog.Logger
}

const leaderBucket = "distributed_leader"
const leaderKey = "current_leader"

type leaderRecord struct {
	LeaderID string    `json:"leader_id"`
	ElectedAt time.Time `json:"elected_at"`
}

// NewPersistentLeaderElection creates a persistent leader election.
func NewPersistentLeaderElection(ttl time.Duration, store DurableStore, logger *slog.Logger) *PersistentLeaderElection {
	return &PersistentLeaderElection{
		LeaderElection: NewLeaderElection(ttl, logger),
		store:          store,
		logger:         logger,
	}
}

// TryAcquire attempts to become leader and persists the result.
func (le *PersistentLeaderElection) TryAcquire(candidateID string) bool {
	return le.TryAcquireContext(context.Background(), candidateID)
}

// TryAcquireContext attempts to become leader and persists the result, respecting the caller's context.
func (le *PersistentLeaderElection) TryAcquireContext(ctx context.Context, candidateID string) bool {
	acquired := le.LeaderElection.TryAcquire(candidateID)
	if acquired {
		record := leaderRecord{LeaderID: candidateID, ElectedAt: time.Now().UTC()}
		data, err := json.Marshal(record)
		if err != nil {
			le.logger.Error("failed to marshal leader record", slog.String("error", err.Error()))
			return acquired
		}
		pctx, cancel := context.WithTimeout(ctx, persistTimeout)
		defer cancel()
		if err := le.store.Put(pctx, leaderBucket, leaderKey, data); err != nil {
			le.logger.Warn("failed to persist leader election",
				slog.String("error", err.Error()))
		}
	}
	return acquired
}

// Restore loads leader state from storage.
func (le *PersistentLeaderElection) Restore(ctx context.Context) error {
	data, err := le.store.Get(ctx, leaderBucket, leaderKey)
	if err != nil {
		return nil // No leader record is fine
	}
	var record leaderRecord
	if err := json.Unmarshal(data, &record); err != nil {
		return fmt.Errorf("corrupt leader record: %w", err)
	}
	le.mu.Lock()
	le.leaderID = record.LeaderID
	le.leaderAt = record.ElectedAt
	le.mu.Unlock()
	le.logger.Info("restored leader from storage",
		slog.String("leader_id", record.LeaderID))
	return nil
}

// InMemoryDurableStore is a simple in-memory implementation of DurableStore
// for testing. Production deployments should use a database-backed implementation.
type InMemoryDurableStore struct {
	mu   sync.RWMutex
	data map[string]map[string][]byte // bucket → key → value
}

// NewInMemoryDurableStore creates an in-memory durable store.
func NewInMemoryDurableStore() *InMemoryDurableStore {
	return &InMemoryDurableStore{
		data: make(map[string]map[string][]byte),
	}
}

func (s *InMemoryDurableStore) Put(_ context.Context, bucket, key string, value []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.data[bucket] == nil {
		s.data[bucket] = make(map[string][]byte)
	}
	cp := make([]byte, len(value))
	copy(cp, value)
	s.data[bucket][key] = cp
	return nil
}

func (s *InMemoryDurableStore) Get(_ context.Context, bucket, key string) ([]byte, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if b, ok := s.data[bucket]; ok {
		if v, ok := b[key]; ok {
			cp := make([]byte, len(v))
			copy(cp, v)
			return cp, nil
		}
	}
	return nil, fmt.Errorf("key %s not found in bucket %s", key, bucket)
}

func (s *InMemoryDurableStore) Delete(_ context.Context, bucket, key string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if b, ok := s.data[bucket]; ok {
		delete(b, key)
	}
	return nil
}

func (s *InMemoryDurableStore) List(_ context.Context, bucket string) ([][]byte, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var result [][]byte
	if b, ok := s.data[bucket]; ok {
		for _, v := range b {
			cp := make([]byte, len(v))
			copy(cp, v)
			result = append(result, cp)
		}
	}
	return result, nil
}
