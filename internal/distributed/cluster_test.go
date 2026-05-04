package distributed

import (
	"fmt"
	"log/slog"
	"os"
	"sync"
	"testing"
	"time"
)

func clusterTestLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError}))
}

func TestHeartbeat_UpdatesTimestamp(t *testing.T) {
	reg := NewWorkerRegistry(clusterTestLogger())
	node := &WorkerNode{Hostname: "w1", Capacity: 4}
	reg.Register(node)

	// Ensure clock advances so heartbeat timestamp is strictly after registration
	time.Sleep(time.Millisecond)
	before := time.Now().UTC()
	if err := reg.Heartbeat(node.ID, 2); err != nil {
		t.Fatal(err)
	}

	reg.mu.RLock()
	w := reg.workers[node.ID]
	reg.mu.RUnlock()

	if w.LastHeartbeat.Before(before) {
		t.Error("heartbeat did not update timestamp")
	}
	if w.ActiveTasks != 2 {
		t.Errorf("expected 2 active tasks, got %d", w.ActiveTasks)
	}
}

func TestHeartbeat_UnknownWorker(t *testing.T) {
	reg := NewWorkerRegistry(clusterTestLogger())
	err := reg.Heartbeat("nonexistent", 0)
	if err == nil {
		t.Fatal("expected error for unknown worker")
	}
}

func TestActiveWorkers_FiltersByHeartbeat(t *testing.T) {
	reg := NewWorkerRegistry(clusterTestLogger())

	node1 := &WorkerNode{Hostname: "w1", Capacity: 4}
	node2 := &WorkerNode{Hostname: "w2", Capacity: 4}
	reg.Register(node1)
	reg.Register(node2)

	// Make node2 stale
	reg.mu.Lock()
	reg.workers[node2.ID].LastHeartbeat = time.Now().Add(-2 * heartbeatTimeout)
	reg.mu.Unlock()

	active := reg.ActiveWorkers()
	if len(active) != 1 {
		t.Fatalf("expected 1 active worker, got %d", len(active))
	}
	if active[0].ID != node1.ID {
		t.Errorf("expected %s, got %s", node1.ID, active[0].ID)
	}
}

func TestMarkStale_TransitionsWorkerState(t *testing.T) {
	reg := NewWorkerRegistry(clusterTestLogger())
	node := &WorkerNode{Hostname: "w1", Capacity: 4}
	reg.Register(node)

	// Make stale
	reg.mu.Lock()
	reg.workers[node.ID].LastHeartbeat = time.Now().Add(-2 * heartbeatTimeout)
	reg.mu.Unlock()

	reg.MarkStale()

	reg.mu.RLock()
	state := reg.workers[node.ID].State
	reg.mu.RUnlock()

	if state != WorkerOffline {
		t.Errorf("expected offline, got %s", state)
	}
}

func TestMarkStale_SkipsAlreadyOffline(t *testing.T) {
	reg := NewWorkerRegistry(clusterTestLogger())
	node := &WorkerNode{Hostname: "w1", Capacity: 4}
	reg.Register(node)

	// Set to offline and stale
	reg.mu.Lock()
	reg.workers[node.ID].State = WorkerOffline
	reg.workers[node.ID].LastHeartbeat = time.Now().Add(-2 * heartbeatTimeout)
	reg.mu.Unlock()

	// Should not panic or change state
	reg.MarkStale()

	reg.mu.RLock()
	state := reg.workers[node.ID].State
	reg.mu.RUnlock()
	if state != WorkerOffline {
		t.Errorf("expected offline, got %s", state)
	}
}

func TestReclaimStale_RequeuesTasks(t *testing.T) {
	reg := NewWorkerRegistry(clusterTestLogger())
	q := NewTaskQueue(clusterTestLogger())

	activeNode := &WorkerNode{Hostname: "active", Capacity: 4}
	reg.Register(activeNode)

	q.Enqueue(&ClusterTask{ExecutionID: "e1", StepID: "s1", PoolType: "io"})
	q.Claim("dead-worker", "io")

	reclaimed := q.ReclaimStale(reg)
	if reclaimed != 1 {
		t.Fatalf("expected 1 reclaimed, got %d", reclaimed)
	}
	if q.PendingCount() != 1 {
		t.Fatalf("expected 1 pending after reclaim, got %d", q.PendingCount())
	}
}

func TestTaskQueue_EnqueueAndClaim(t *testing.T) {
	q := NewTaskQueue(clusterTestLogger())
	q.Enqueue(&ClusterTask{ExecutionID: "e1", StepID: "s1", PoolType: "inference"})
	q.Enqueue(&ClusterTask{ExecutionID: "e2", StepID: "s2", PoolType: "io"})

	claimed := q.Claim("worker-1", "inference")
	if claimed == nil {
		t.Fatal("expected to claim a task")
	}
	if claimed.PoolType != "inference" {
		t.Errorf("expected inference pool, got %s", claimed.PoolType)
	}
	if claimed.ClaimedBy != "worker-1" {
		t.Errorf("expected worker-1, got %s", claimed.ClaimedBy)
	}

	// No more inference tasks
	if q.Claim("worker-1", "inference") != nil {
		t.Error("expected nil for no more inference tasks")
	}
}

func TestTaskQueue_CompleteAndFail(t *testing.T) {
	q := NewTaskQueue(clusterTestLogger())
	q.Enqueue(&ClusterTask{ExecutionID: "e1", StepID: "s1", PoolType: "io"})
	q.Enqueue(&ClusterTask{ExecutionID: "e2", StepID: "s2", PoolType: "io"})

	t1 := q.Claim("w1", "io")
	t2 := q.Claim("w1", "io")

	q.Complete(t1.ID)
	q.Fail(t2.ID)

	q.mu.Lock()
	if q.tasks[t1.ID].Status != "completed" {
		t.Errorf("expected completed, got %s", q.tasks[t1.ID].Status)
	}
	if q.tasks[t2.ID].Status != "failed" {
		t.Errorf("expected failed, got %s", q.tasks[t2.ID].Status)
	}
	q.mu.Unlock()
}

func TestLeaderElection_TryAcquire(t *testing.T) {
	le := NewLeaderElection(1*time.Second, clusterTestLogger())

	if !le.TryAcquire("node-1") {
		t.Fatal("expected to become leader")
	}
	if !le.TryAcquire("node-1") {
		t.Fatal("expected leader to re-acquire")
	}
	if le.TryAcquire("node-2") {
		t.Fatal("expected node-2 to fail while node-1 is leader")
	}
}

func TestLeaderElection_TTLExpiry(t *testing.T) {
	le := NewLeaderElection(10*time.Millisecond, clusterTestLogger())

	le.TryAcquire("node-1")

	// Poll until TTL expires instead of hard-coded sleep
	deadline := time.After(500 * time.Millisecond)
	for {
		if le.TryAcquire("node-2") {
			return // success
		}
		select {
		case <-deadline:
			t.Fatal("timed out waiting for TTL expiry; node-2 could not become leader")
		default:
			time.Sleep(time.Millisecond)
		}
	}
}

func TestLeaderElection_Renew(t *testing.T) {
	le := NewLeaderElection(1*time.Second, clusterTestLogger())

	le.TryAcquire("node-1")
	if !le.Renew("node-1") {
		t.Fatal("expected successful renewal")
	}
	if le.Renew("node-2") {
		t.Fatal("expected non-leader renewal to fail")
	}
}

func TestLeaderElection_IsLeader(t *testing.T) {
	le := NewLeaderElection(1*time.Second, clusterTestLogger())

	le.TryAcquire("node-1")
	if !le.IsLeader("node-1") {
		t.Fatal("expected node-1 to be leader")
	}
	if le.IsLeader("node-2") {
		t.Fatal("expected node-2 not to be leader")
	}
}

func TestLeaderElection_IsLeader_ExpiredTTL(t *testing.T) {
	le := NewLeaderElection(10*time.Millisecond, clusterTestLogger())

	le.TryAcquire("node-1")

	// Poll until TTL expires instead of hard-coded sleep
	deadline := time.After(500 * time.Millisecond)
	for {
		if !le.IsLeader("node-1") {
			return // success — no leader after TTL expiry
		}
		select {
		case <-deadline:
			t.Fatal("timed out waiting for TTL expiry; node-1 still leader")
		default:
			time.Sleep(time.Millisecond)
		}
	}
}

func TestLeaderElection_CurrentLeader(t *testing.T) {
	le := NewLeaderElection(1*time.Second, clusterTestLogger())

	if leader := le.CurrentLeader(); leader != "" {
		t.Fatalf("expected empty leader, got %s", leader)
	}

	le.TryAcquire("node-1")
	if leader := le.CurrentLeader(); leader != "node-1" {
		t.Fatalf("expected node-1, got %s", leader)
	}
}

func TestConcurrentClaim_OnlyOneSucceeds(t *testing.T) {
	q := NewTaskQueue(clusterTestLogger())
	q.Enqueue(&ClusterTask{ExecutionID: "e1", StepID: "s1", PoolType: "io"})

	var wg sync.WaitGroup
	results := make(chan *ClusterTask, 10)

	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			claimed := q.Claim(fmt.Sprintf("worker-%d", id), "io")
			if claimed != nil {
				results <- claimed
			}
		}(i)
	}

	wg.Wait()
	close(results)

	claimCount := 0
	for range results {
		claimCount++
	}
	if claimCount != 1 {
		t.Fatalf("expected exactly 1 claim, got %d", claimCount)
	}
}

func TestWorkerRegistry_Register_InvalidCapacity(t *testing.T) {
	reg := NewWorkerRegistry(clusterTestLogger())
	err := reg.Register(&WorkerNode{Hostname: "w1", Capacity: 0})
	if err == nil {
		t.Fatal("expected error for zero capacity")
	}
}

func TestWorkerRegistry_Deregister(t *testing.T) {
	reg := NewWorkerRegistry(clusterTestLogger())
	node := &WorkerNode{Hostname: "w1", Capacity: 4}
	reg.Register(node)
	reg.Deregister(node.ID)

	if len(reg.AllWorkers()) != 0 {
		t.Fatal("expected 0 workers after deregister")
	}
}

func TestWorkerRegistry_AllWorkers(t *testing.T) {
	reg := NewWorkerRegistry(clusterTestLogger())
	reg.Register(&WorkerNode{Hostname: "w1", Capacity: 1})
	reg.Register(&WorkerNode{Hostname: "w2", Capacity: 2})

	all := reg.AllWorkers()
	if len(all) != 2 {
		t.Fatalf("expected 2, got %d", len(all))
	}
}

func TestPendingCount(t *testing.T) {
	q := NewTaskQueue(clusterTestLogger())
	if q.PendingCount() != 0 {
		t.Fatalf("expected 0, got %d", q.PendingCount())
	}

	q.Enqueue(&ClusterTask{PoolType: "io"})
	q.Enqueue(&ClusterTask{PoolType: "io"})
	if q.PendingCount() != 2 {
		t.Fatalf("expected 2, got %d", q.PendingCount())
	}

	q.Claim("w1", "io")
	if q.PendingCount() != 1 {
		t.Fatalf("expected 1 after claim, got %d", q.PendingCount())
	}
}
