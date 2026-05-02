package distributed

import (
	"context"
	"log/slog"
	"testing"
	"time"
)

func TestPersistentWorkerRegistryRoundTrip(t *testing.T) {
	store := NewInMemoryDurableStore()
	logger := slog.Default()

	reg := NewPersistentWorkerRegistry(store, logger)
	node := &WorkerNode{
		Hostname:  "worker-1",
		Address:   "10.0.0.1:9090",
		Capacity:  4,
		PoolTypes: []string{"inference", "io"},
		Version:   "1.0",
	}
	if err := reg.Register(node); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// Restore into a new registry
	reg2 := NewPersistentWorkerRegistry(store, logger)
	if err := reg2.Restore(context.Background()); err != nil {
		t.Fatalf("restore error: %v", err)
	}

	workers := reg2.AllWorkers()
	if len(workers) != 1 {
		t.Fatalf("expected 1 worker, got %d", len(workers))
	}
	if workers[0].Hostname != "worker-1" {
		t.Fatalf("expected worker-1, got %s", workers[0].Hostname)
	}
}

func TestPersistentWorkerDeregister(t *testing.T) {
	store := NewInMemoryDurableStore()
	reg := NewPersistentWorkerRegistry(store, slog.Default())

	node := &WorkerNode{Hostname: "temp", Capacity: 1}
	reg.Register(node)
	reg.Deregister(node.ID)

	reg2 := NewPersistentWorkerRegistry(store, slog.Default())
	reg2.Restore(context.Background())
	if len(reg2.AllWorkers()) != 0 {
		t.Fatal("expected 0 workers after deregister and restore")
	}
}

func TestPersistentTaskQueueRoundTrip(t *testing.T) {
	store := NewInMemoryDurableStore()
	logger := slog.Default()

	q := NewPersistentTaskQueue(store, logger)
	q.Enqueue(&ClusterTask{ExecutionID: "exec-1", StepID: "step-1", PoolType: "inference"})
	q.Enqueue(&ClusterTask{ExecutionID: "exec-2", StepID: "step-2", PoolType: "io"})

	// Claim one
	claimed := q.Claim("worker-1", "inference")
	if claimed == nil {
		t.Fatal("expected to claim a task")
	}
	q.Complete(claimed.ID)

	// Restore into a new queue
	q2 := NewPersistentTaskQueue(store, logger)
	if err := q2.Restore(context.Background()); err != nil {
		t.Fatalf("restore error: %v", err)
	}

	// Only the pending task should be restored (completed is skipped)
	if q2.PendingCount() != 1 {
		t.Fatalf("expected 1 pending, got %d", q2.PendingCount())
	}
}

func TestPersistentTaskQueueRestoresClaimed(t *testing.T) {
	store := NewInMemoryDurableStore()
	logger := slog.Default()

	q := NewPersistentTaskQueue(store, logger)
	q.Enqueue(&ClusterTask{ExecutionID: "exec-1", StepID: "step-1", PoolType: "io"})
	q.Claim("dead-worker", "io")

	// Restore — claimed tasks from dead workers should be re-enqueued as pending
	q2 := NewPersistentTaskQueue(store, logger)
	q2.Restore(context.Background())

	if q2.PendingCount() != 1 {
		t.Fatalf("expected 1 re-enqueued, got %d", q2.PendingCount())
	}
}

func TestPersistentLeaderElection(t *testing.T) {
	store := NewInMemoryDurableStore()
	logger := slog.Default()

	le := NewPersistentLeaderElection(10*time.Second, store, logger)
	if !le.TryAcquire("node-1") {
		t.Fatal("expected to become leader")
	}

	// Restore into a new instance
	le2 := NewPersistentLeaderElection(10*time.Second, store, logger)
	le2.Restore(context.Background())

	leader := le2.CurrentLeader()
	if leader != "node-1" {
		t.Fatalf("expected node-1 as leader, got %s", leader)
	}
}

func TestInMemoryDurableStore(t *testing.T) {
	store := NewInMemoryDurableStore()
	ctx := context.Background()

	store.Put(ctx, "test", "key1", []byte("value1"))
	store.Put(ctx, "test", "key2", []byte("value2"))

	val, err := store.Get(ctx, "test", "key1")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if string(val) != "value1" {
		t.Fatalf("expected value1, got %s", string(val))
	}

	items, _ := store.List(ctx, "test")
	if len(items) != 2 {
		t.Fatalf("expected 2, got %d", len(items))
	}

	store.Delete(ctx, "test", "key1")
	_, err = store.Get(ctx, "test", "key1")
	if err == nil {
		t.Fatal("expected error after delete")
	}
}
