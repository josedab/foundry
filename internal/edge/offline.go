package edge

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"sort"
	"sync"
	"time"

	"github.com/google/uuid"
)

// OfflineQueue stores execution results when the device is offline.
type OfflineQueue struct {
	mu       sync.Mutex
	items    []QueueItem
	maxSize  int
}

// QueueItem represents a queued execution result.
type QueueItem struct {
	ID          string          `json:"id"`
	ExecutionID string          `json:"execution_id"`
	WorkflowID  string          `json:"workflow_id"`
	Status      string          `json:"status"`
	Output      json.RawMessage `json:"output,omitempty"`
	TotalCost   float64         `json:"total_cost"`
	CreatedAt   time.Time       `json:"created_at"`
	RetryCount  int             `json:"retry_count"`
}

// NewOfflineQueue creates a new offline queue.
func NewOfflineQueue(maxSize int) *OfflineQueue {
	if maxSize <= 0 {
		maxSize = 10000
	}
	return &OfflineQueue{
		maxSize: maxSize,
	}
}

// Enqueue adds an item to the offline queue.
func (q *OfflineQueue) Enqueue(item QueueItem) error {
	q.mu.Lock()
	defer q.mu.Unlock()

	if len(q.items) >= q.maxSize {
		return fmt.Errorf("offline queue full (%d items)", q.maxSize)
	}

	if item.ID == "" {
		item.ID = uuid.New().String()
	}
	if item.CreatedAt.IsZero() {
		item.CreatedAt = time.Now().UTC()
	}

	q.items = append(q.items, item)
	return nil
}

// Dequeue removes and returns up to n items from the queue.
func (q *OfflineQueue) Dequeue(n int) []QueueItem {
	q.mu.Lock()
	defer q.mu.Unlock()

	if n <= 0 || len(q.items) == 0 {
		return nil
	}
	if n > len(q.items) {
		n = len(q.items)
	}

	items := make([]QueueItem, n)
	copy(items, q.items[:n])
	q.items = q.items[n:]
	return items
}

// Size returns the number of items in the queue.
func (q *OfflineQueue) Size() int {
	q.mu.Lock()
	defer q.mu.Unlock()
	return len(q.items)
}

// Peek returns up to n items without removing them.
func (q *OfflineQueue) Peek(n int) []QueueItem {
	q.mu.Lock()
	defer q.mu.Unlock()

	if n > len(q.items) {
		n = len(q.items)
	}
	result := make([]QueueItem, n)
	copy(result, q.items[:n])
	return result
}

// LocalModelCache tracks locally cached models for offline inference.
type LocalModelCache struct {
	mu     sync.RWMutex
	models map[string]*CachedModel
}

// CachedModel represents a locally available model.
type CachedModel struct {
	Name         string    `json:"name"`
	Provider     string    `json:"provider"` // ollama, local
	SizeMB       int       `json:"size_mb"`
	Quantization string    `json:"quantization,omitempty"` // q4_0, q4_1, q5_0, etc.
	CachedAt     time.Time `json:"cached_at"`
	LastUsed     time.Time `json:"last_used"`
	Available    bool      `json:"available"`
}

// NewLocalModelCache creates a new model cache.
func NewLocalModelCache() *LocalModelCache {
	return &LocalModelCache{
		models: make(map[string]*CachedModel),
	}
}

// Register registers a locally available model.
func (c *LocalModelCache) Register(model CachedModel) {
	c.mu.Lock()
	defer c.mu.Unlock()
	model.Available = true
	if model.CachedAt.IsZero() {
		model.CachedAt = time.Now().UTC()
	}
	c.models[model.Name] = &model
}

// Get returns a cached model by name.
func (c *LocalModelCache) Get(name string) (*CachedModel, bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	m, ok := c.models[name]
	if ok && m.Available {
		return m, true
	}
	return nil, false
}

// List returns all cached models.
func (c *LocalModelCache) List() []*CachedModel {
	c.mu.RLock()
	defer c.mu.RUnlock()
	result := make([]*CachedModel, 0, len(c.models))
	for _, m := range c.models {
		result = append(result, m)
	}
	return result
}

// MarkUsed updates the last-used timestamp.
func (c *LocalModelCache) MarkUsed(name string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if m, ok := c.models[name]; ok {
		m.LastUsed = time.Now().UTC()
	}
}

// TotalSizeMB returns the total size of cached models.
func (c *LocalModelCache) TotalSizeMB() int {
	c.mu.RLock()
	defer c.mu.RUnlock()
	total := 0
	for _, m := range c.models {
		total += m.SizeMB
	}
	return total
}

// SyncReconciler handles reconciliation between edge and server on reconnect.
type SyncReconciler struct {
	queue  *OfflineQueue
	logger *slog.Logger
}

// NewSyncReconciler creates a new sync reconciler.
func NewSyncReconciler(queue *OfflineQueue, logger *slog.Logger) *SyncReconciler {
	return &SyncReconciler{
		queue:  queue,
		logger: logger,
	}
}

// ReconcilePayload builds a reconciliation payload from the offline queue.
func (sr *SyncReconciler) ReconcilePayload(deviceID string) *SyncPayload {
	items := sr.queue.Dequeue(100)
	if len(items) == 0 {
		return nil
	}

	payload := &SyncPayload{
		DeviceID:  deviceID,
		Direction: SyncPush,
		Timestamp: time.Now().UTC(),
	}

	for _, item := range items {
		payload.Executions = append(payload.Executions, SyncExecution{
			ID:         item.ExecutionID,
			WorkflowID: item.WorkflowID,
			Status:     item.Status,
			Output:     item.Output,
			TotalCost:  item.TotalCost,
			CreatedAt:  item.CreatedAt,
		})
	}

	return payload
}

// HandleConflict resolves conflicts between edge and server data.
func (sr *SyncReconciler) HandleConflict(local, remote *SyncExecution) *SyncExecution {
	// Server wins for status, but preserve edge timing data
	if remote == nil {
		return local
	}
	if local == nil {
		return remote
	}

	// If server has a more recent completion, use server version
	if remote.CompletedAt != nil && (local.CompletedAt == nil || remote.CompletedAt.After(*local.CompletedAt)) {
		return remote
	}
	return local
}

// EdgeWorkerPool manages a small pool of workers for edge execution.
type EdgeWorkerPool struct {
	mu          sync.RWMutex
	workers     int
	running     int
	queue       chan EdgeJob
	modelCache  *LocalModelCache
	logger      *slog.Logger
}

// EdgeJob represents a job to be executed on an edge device.
type EdgeJob struct {
	ID         string          `json:"id"`
	WorkflowID string          `json:"workflow_id"`
	StepID     string          `json:"step_id"`
	StepType   string          `json:"step_type"`
	Handler    string          `json:"handler"`
	Input      json.RawMessage `json:"input"`
	Config     map[string]interface{} `json:"config,omitempty"`
}

// EdgeJobResult is the result of an edge job execution.
type EdgeJobResult struct {
	JobID     string          `json:"job_id"`
	StepID    string          `json:"step_id"`
	Output    json.RawMessage `json:"output"`
	CostUSD   float64         `json:"cost_usd"`
	DurationMs float64        `json:"duration_ms"`
	Error     string          `json:"error,omitempty"`
	Model     string          `json:"model,omitempty"`
}

// NewEdgeWorkerPool creates a worker pool for edge execution.
func NewEdgeWorkerPool(workers int, modelCache *LocalModelCache, logger *slog.Logger) *EdgeWorkerPool {
	if workers <= 0 {
		workers = 2
	}
	return &EdgeWorkerPool{
		workers:    workers,
		queue:      make(chan EdgeJob, workers*10),
		modelCache: modelCache,
		logger:     logger,
	}
}

// Submit submits a job to the edge worker pool.
func (pool *EdgeWorkerPool) Submit(job EdgeJob) error {
	select {
	case pool.queue <- job:
		return nil
	default:
		return fmt.Errorf("edge worker pool queue full")
	}
}

// Start begins processing jobs.
func (pool *EdgeWorkerPool) Start(ctx context.Context, handler func(EdgeJob) EdgeJobResult) {
	for i := 0; i < pool.workers; i++ {
		go func(workerID int) {
			pool.logger.Debug("edge worker started", slog.Int("worker_id", workerID))
			for {
				select {
				case <-ctx.Done():
					return
				case job, ok := <-pool.queue:
					if !ok {
						return
					}
					pool.mu.Lock()
					pool.running++
					pool.mu.Unlock()

					result := handler(job)
					if result.Error != "" {
						pool.logger.Warn("edge job failed",
							slog.String("job_id", job.ID),
							slog.String("error", result.Error))
					}

					pool.mu.Lock()
					pool.running--
					pool.mu.Unlock()
				}
			}
		}(i)
	}
}

// QueueSize returns the number of jobs waiting.
func (pool *EdgeWorkerPool) QueueSize() int {
	return len(pool.queue)
}

// RunningCount returns the number of currently executing jobs.
func (pool *EdgeWorkerPool) RunningCount() int {
	pool.mu.RLock()
	defer pool.mu.RUnlock()
	return pool.running
}

// EdgeHealthCheck reports health status of the edge runtime.
type EdgeHealthCheck struct {
	DeviceID      string            `json:"device_id"`
	Status        DeviceStatus      `json:"status"`
	Uptime        time.Duration     `json:"uptime"`
	QueuedJobs    int               `json:"queued_jobs"`
	RunningJobs   int               `json:"running_jobs"`
	PendingSync   int               `json:"pending_sync"`
	CachedModels  int               `json:"cached_models"`
	ModelCacheMB  int               `json:"model_cache_mb"`
	LastSyncAt    *time.Time        `json:"last_sync_at"`
	LastHeartbeat time.Time         `json:"last_heartbeat"`
	Capabilities  DeviceCapabilities `json:"capabilities"`
}

// HealthCheck returns the current health status of the edge runtime.
func (r *Runtime) HealthCheck() *EdgeHealthCheck {
	r.mu.RLock()
	defer r.mu.RUnlock()

	return &EdgeHealthCheck{
		DeviceID:      r.device.ID,
		Status:        r.device.Status,
		Uptime:        time.Since(r.device.RegisteredAt),
		PendingSync:   len(r.pendingSync),
		LastSyncAt:    r.device.LastSyncAt,
		LastHeartbeat: r.device.LastHeartbeat,
		Capabilities:  r.device.Capabilities,
	}
}

// SetOfflineMode toggles offline mode.
func (r *Runtime) SetOfflineMode(offline bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.config.OfflineMode = offline
	if offline {
		r.device.Status = DeviceOffline
	} else {
		r.device.Status = DeviceOnline
	}
}

// IsOffline returns whether the device is in offline mode.
func (r *Runtime) IsOffline() bool {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.config.OfflineMode
}

// DeviceMetrics tracks operational metrics for an edge device.
type DeviceMetrics struct {
	mu               sync.Mutex
	ExecutionsTotal   int64   `json:"executions_total"`
	ExecutionsSuccess int64   `json:"executions_success"`
	ExecutionsFailed  int64   `json:"executions_failed"`
	TotalCostUSD      float64 `json:"total_cost_usd"`
	SyncAttempts      int64   `json:"sync_attempts"`
	SyncFailures      int64   `json:"sync_failures"`
	LastError         string  `json:"last_error,omitempty"`
}

// RecordExecution records execution metrics.
func (m *DeviceMetrics) RecordExecution(success bool, costUSD float64) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.ExecutionsTotal++
	if success {
		m.ExecutionsSuccess++
	} else {
		m.ExecutionsFailed++
	}
	m.TotalCostUSD += costUSD
}

// RecordSync records sync attempt metrics.
func (m *DeviceMetrics) RecordSync(success bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.SyncAttempts++
	if !success {
		m.SyncFailures++
	}
}

// SuccessRate returns the execution success rate.
func (m *DeviceMetrics) SuccessRate() float64 {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.ExecutionsTotal == 0 {
		return 0
	}
	return float64(m.ExecutionsSuccess) / float64(m.ExecutionsTotal)
}

// FleetSummary provides an aggregate view of all edge devices.
type FleetSummary struct {
	TotalDevices    int               `json:"total_devices"`
	OnlineDevices   int               `json:"online_devices"`
	OfflineDevices  int               `json:"offline_devices"`
	TotalCapacity   int               `json:"total_capacity"`
	ActiveJobs      int               `json:"active_jobs"`
	PendingSync     int               `json:"pending_sync"`
	DevicesByStatus map[string]int    `json:"devices_by_status"`
	TopDevices      []DeviceSummary   `json:"top_devices"`
}

// DeviceSummary is a brief summary of a device for fleet views.
type DeviceSummary struct {
	ID            string       `json:"id"`
	Name          string       `json:"name"`
	Status        DeviceStatus `json:"status"`
	LastHeartbeat time.Time    `json:"last_heartbeat"`
	Capacity      int          `json:"capacity"`
}

// FleetSummary returns an aggregate summary of all devices in the fleet.
func (f *FleetManager) FleetSummary(heartbeatThreshold time.Duration) *FleetSummary {
	f.mu.RLock()
	defer f.mu.RUnlock()

	summary := &FleetSummary{
		TotalDevices:    len(f.devices),
		DevicesByStatus: make(map[string]int),
	}

	cutoff := time.Now().Add(-heartbeatThreshold)
	var devices []DeviceSummary

	for _, d := range f.devices {
		if d.LastHeartbeat.After(cutoff) {
			summary.OnlineDevices++
		} else {
			summary.OfflineDevices++
		}
		summary.TotalCapacity += d.Capabilities.MaxConcurrentSteps
		summary.DevicesByStatus[string(d.Status)]++

		devices = append(devices, DeviceSummary{
			ID:            d.ID,
			Name:          d.Name,
			Status:        d.Status,
			LastHeartbeat: d.LastHeartbeat,
			Capacity:      d.Capabilities.MaxConcurrentSteps,
		})
	}

	sort.Slice(devices, func(i, j int) bool {
		return devices[i].LastHeartbeat.After(devices[j].LastHeartbeat)
	})

	if len(devices) > 10 {
		devices = devices[:10]
	}
	summary.TopDevices = devices

	return summary
}
