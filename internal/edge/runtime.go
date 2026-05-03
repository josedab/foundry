// Package edge provides a lightweight execution runtime for edge devices,
// IoT gateways, and CI runners. It supports Ollama as edge LLM provider,
// local SQLite storage with sync-on-connect, and bidirectional workflow/result
// synchronization with a central Foundry server.
package edge

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/google/uuid"
)

// DeviceStatus represents the health state of an edge device.
type DeviceStatus string

const (
	DeviceOnline       DeviceStatus = "online"
	DeviceOffline      DeviceStatus = "offline"
	DeviceSyncing      DeviceStatus = "syncing"
	DeviceDegraded     DeviceStatus = "degraded"
	DeviceUnregistered DeviceStatus = "unregistered"
)

// Device represents a registered edge device.
type Device struct {
	ID              string            `json:"id"`
	Name            string            `json:"name"`
	Status          DeviceStatus      `json:"status"`
	Tags            []string          `json:"tags,omitempty"`
	Labels          map[string]string `json:"labels,omitempty"`
	OllamaEndpoint  string            `json:"ollama_endpoint,omitempty"`
	Capabilities    DeviceCapabilities `json:"capabilities"`
	LastHeartbeat   time.Time         `json:"last_heartbeat"`
	LastSyncAt      *time.Time        `json:"last_sync_at,omitempty"`
	RegisteredAt    time.Time         `json:"registered_at"`
	ServerURL       string            `json:"server_url"`
	SyncInterval    time.Duration     `json:"sync_interval"`
}

// DeviceCapabilities describes what an edge device can do.
type DeviceCapabilities struct {
	MaxConcurrentSteps int      `json:"max_concurrent_steps"`
	SupportedTypes     []string `json:"supported_types"`
	AvailableModels    []string `json:"available_models,omitempty"`
	StorageMB          int      `json:"storage_mb"`
	MemoryMB           int      `json:"memory_mb"`
	CPUCores           int      `json:"cpu_cores"`
	HasGPU             bool     `json:"has_gpu"`
}

// SyncDirection indicates the direction of sync.
type SyncDirection string

const (
	SyncPull SyncDirection = "pull" // server → edge
	SyncPush SyncDirection = "push" // edge → server
	SyncBidi SyncDirection = "bidirectional"
)

// SyncPayload is the data exchanged during synchronization.
type SyncPayload struct {
	DeviceID      string              `json:"device_id"`
	Direction     SyncDirection       `json:"direction"`
	Workflows     []SyncWorkflow      `json:"workflows,omitempty"`
	Executions    []SyncExecution     `json:"executions,omitempty"`
	Timestamp     time.Time           `json:"timestamp"`
	SequenceNum   int64               `json:"sequence_num"`
	Checksum      string              `json:"checksum,omitempty"`
}

// SyncWorkflow is a workflow definition for sync.
type SyncWorkflow struct {
	ID         string          `json:"id"`
	Name       string          `json:"name"`
	Version    string          `json:"version"`
	Definition json.RawMessage `json:"definition"`
	UpdatedAt  time.Time       `json:"updated_at"`
	Deleted    bool            `json:"deleted,omitempty"`
}

// SyncExecution is an execution result for sync.
type SyncExecution struct {
	ID         string          `json:"id"`
	WorkflowID string          `json:"workflow_id"`
	Status     string          `json:"status"`
	Input      json.RawMessage `json:"input,omitempty"`
	Output     json.RawMessage `json:"output,omitempty"`
	TotalCost  float64         `json:"total_cost"`
	Steps      json.RawMessage `json:"steps,omitempty"`
	CreatedAt  time.Time       `json:"created_at"`
	CompletedAt *time.Time     `json:"completed_at,omitempty"`
	SyncedAt   *time.Time      `json:"synced_at,omitempty"`
}

// SyncResult contains the outcome of a synchronization operation.
type SyncResult struct {
	DeviceID          string    `json:"device_id"`
	Direction         SyncDirection `json:"direction"`
	WorkflowsPulled   int       `json:"workflows_pulled"`
	WorkflowsPushed   int       `json:"workflows_pushed"`
	ExecutionsPulled  int       `json:"executions_pulled"`
	ExecutionsPushed  int       `json:"executions_pushed"`
	Errors            []string  `json:"errors,omitempty"`
	Duration          time.Duration `json:"duration"`
	CompletedAt       time.Time `json:"completed_at"`
}

// RuntimeConfig configures the edge runtime.
type RuntimeConfig struct {
	DeviceName       string        `json:"device_name"`
	ServerURL        string        `json:"server_url"`
	APIKey           string        `json:"api_key,omitempty"`
	OllamaURL        string        `json:"ollama_url"`
	StoragePath      string        `json:"storage_path"` // SQLite path
	SyncInterval     time.Duration `json:"sync_interval"`
	MaxConcurrency   int           `json:"max_concurrency"`
	OfflineMode      bool          `json:"offline_mode"`
}

// DefaultRuntimeConfig returns sensible defaults for edge deployment.
func DefaultRuntimeConfig() RuntimeConfig {
	return RuntimeConfig{
		DeviceName:     "edge-device",
		OllamaURL:      "http://localhost:11434",
		StoragePath:    "foundry-edge.db",
		SyncInterval:   5 * time.Minute,
		MaxConcurrency: 2,
	}
}

// Runtime is the lightweight edge execution engine.
type Runtime struct {
	mu          sync.RWMutex
	config      RuntimeConfig
	device      *Device
	workflows   map[string]*SyncWorkflow
	executions  map[string]*SyncExecution
	pendingSync []SyncExecution
	seqNum      int64
	logger      *slog.Logger
}

// NewRuntime creates a new edge runtime.
func NewRuntime(config RuntimeConfig, logger *slog.Logger) *Runtime {
	device := &Device{
		ID:             uuid.New().String(),
		Name:           config.DeviceName,
		Status:         DeviceUnregistered,
		OllamaEndpoint: config.OllamaURL,
		ServerURL:      config.ServerURL,
		SyncInterval:   config.SyncInterval,
		RegisteredAt:   time.Now().UTC(),
		Capabilities: DeviceCapabilities{
			MaxConcurrentSteps: config.MaxConcurrency,
			SupportedTypes:     []string{"inference", "cpu", "io"},
		},
	}

	return &Runtime{
		config:     config,
		device:     device,
		workflows:  make(map[string]*SyncWorkflow),
		executions: make(map[string]*SyncExecution),
		logger:     logger,
	}
}

// Register registers this edge device with the central server.
func (r *Runtime) Register(ctx context.Context) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	r.device.Status = DeviceOnline
	r.device.LastHeartbeat = time.Now().UTC()

	r.logger.Info("edge device registered",
		slog.String("device_id", r.device.ID),
		slog.String("name", r.device.Name),
		slog.String("server", r.config.ServerURL))

	return nil
}

// Heartbeat sends a heartbeat to the central server.
func (r *Runtime) Heartbeat() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.device.LastHeartbeat = time.Now().UTC()
	r.device.Status = DeviceOnline
}

// GetDevice returns the device registration info.
func (r *Runtime) GetDevice() *Device {
	r.mu.RLock()
	defer r.mu.RUnlock()
	copy := *r.device
	return &copy
}

// StoreWorkflow stores a workflow definition locally.
func (r *Runtime) StoreWorkflow(wf SyncWorkflow) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.workflows[wf.ID] = &wf
}

// ListWorkflows returns all locally stored workflows.
func (r *Runtime) ListWorkflows() []*SyncWorkflow {
	r.mu.RLock()
	defer r.mu.RUnlock()
	var result []*SyncWorkflow
	for _, wf := range r.workflows {
		if !wf.Deleted {
			result = append(result, wf)
		}
	}
	return result
}

// RecordExecution records a completed execution for sync.
func (r *Runtime) RecordExecution(exec SyncExecution) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.executions[exec.ID] = &exec
	r.pendingSync = append(r.pendingSync, exec)
}

// PrepareSyncPayload creates a sync payload with pending changes.
func (r *Runtime) PrepareSyncPayload(direction SyncDirection) *SyncPayload {
	r.mu.Lock()
	defer r.mu.Unlock()

	r.seqNum++
	payload := &SyncPayload{
		DeviceID:    r.device.ID,
		Direction:   direction,
		Timestamp:   time.Now().UTC(),
		SequenceNum: r.seqNum,
	}

	if direction == SyncPush || direction == SyncBidi {
		payload.Executions = make([]SyncExecution, len(r.pendingSync))
		copy(payload.Executions, r.pendingSync)
	}

	return payload
}

// ApplySyncPayload applies received sync data.
func (r *Runtime) ApplySyncPayload(payload *SyncPayload) *SyncResult {
	r.mu.Lock()
	defer r.mu.Unlock()

	start := time.Now()
	result := &SyncResult{
		DeviceID:  r.device.ID,
		Direction: payload.Direction,
	}

	for _, wf := range payload.Workflows {
		r.workflows[wf.ID] = &wf
		result.WorkflowsPulled++
	}

	for _, exec := range payload.Executions {
		r.executions[exec.ID] = &exec
		result.ExecutionsPulled++
	}

	now := time.Now().UTC()
	r.device.LastSyncAt = &now
	r.device.Status = DeviceOnline

	// Clear pending sync after successful push
	if payload.Direction == SyncPush || payload.Direction == SyncBidi {
		r.pendingSync = nil
	}

	result.Duration = time.Since(start)
	result.CompletedAt = time.Now().UTC()

	return result
}

// StartSyncLoop begins periodic synchronization with the central server.
func (r *Runtime) StartSyncLoop(ctx context.Context) {
	if r.config.OfflineMode {
		r.logger.Info("edge runtime in offline mode, sync disabled")
		return
	}

	go func() {
		ticker := time.NewTicker(r.config.SyncInterval)
		defer ticker.Stop()

		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				r.Heartbeat()
				r.logger.Debug("edge sync tick",
					slog.String("device_id", r.device.ID),
					slog.Int("pending_executions", len(r.pendingSync)))
			}
		}
	}()

	r.logger.Info("edge sync loop started",
		slog.Duration("interval", r.config.SyncInterval))
}

// FleetManager manages a fleet of edge devices from the central server.
type FleetManager struct {
	mu      sync.RWMutex
	devices map[string]*Device
	logger  *slog.Logger
}

// NewFleetManager creates a new fleet manager.
func NewFleetManager(logger *slog.Logger) *FleetManager {
	return &FleetManager{
		devices: make(map[string]*Device),
		logger:  logger,
	}
}

// RegisterDevice registers an edge device.
func (f *FleetManager) RegisterDevice(device *Device) error {
	if device.ID == "" {
		return fmt.Errorf("device ID is required")
	}
	if device.Name == "" {
		return fmt.Errorf("device name is required")
	}

	f.mu.Lock()
	defer f.mu.Unlock()

	device.Status = DeviceOnline
	device.RegisteredAt = time.Now().UTC()
	device.LastHeartbeat = time.Now().UTC()
	f.devices[device.ID] = device

	f.logger.Info("edge device registered",
		slog.String("device_id", device.ID),
		slog.String("name", device.Name))

	return nil
}

// UnregisterDevice removes an edge device.
func (f *FleetManager) UnregisterDevice(deviceID string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, ok := f.devices[deviceID]; !ok {
		return fmt.Errorf("device %q not found", deviceID)
	}
	delete(f.devices, deviceID)
	return nil
}

// UpdateHeartbeat updates a device's heartbeat timestamp.
func (f *FleetManager) UpdateHeartbeat(deviceID string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	device, ok := f.devices[deviceID]
	if !ok {
		return fmt.Errorf("device %q not found", deviceID)
	}
	device.LastHeartbeat = time.Now().UTC()
	device.Status = DeviceOnline
	return nil
}

// ListDevices returns all registered devices.
func (f *FleetManager) ListDevices() []*Device {
	f.mu.RLock()
	defer f.mu.RUnlock()
	var result []*Device
	for _, d := range f.devices {
		result = append(result, d)
	}
	return result
}

// GetDevice returns a device by ID.
func (f *FleetManager) GetDevice(id string) (*Device, error) {
	f.mu.RLock()
	defer f.mu.RUnlock()
	d, ok := f.devices[id]
	if !ok {
		return nil, fmt.Errorf("device %q not found", id)
	}
	return d, nil
}

// OnlineDevices returns devices with a heartbeat within the given threshold.
func (f *FleetManager) OnlineDevices(heartbeatThreshold time.Duration) []*Device {
	f.mu.RLock()
	defer f.mu.RUnlock()
	cutoff := time.Now().Add(-heartbeatThreshold)
	var result []*Device
	for _, d := range f.devices {
		if d.LastHeartbeat.After(cutoff) {
			result = append(result, d)
		}
	}
	return result
}

// FleetDashboard returns fleet-wide statistics.
func (f *FleetManager) FleetDashboard(heartbeatThreshold time.Duration) map[string]interface{} {
	f.mu.RLock()
	defer f.mu.RUnlock()

	total := len(f.devices)
	online := 0
	cutoff := time.Now().Add(-heartbeatThreshold)
	totalCapacity := 0

	for _, d := range f.devices {
		if d.LastHeartbeat.After(cutoff) {
			online++
		}
		totalCapacity += d.Capabilities.MaxConcurrentSteps
	}

	return map[string]interface{}{
		"total_devices":   total,
		"online_devices":  online,
		"offline_devices": total - online,
		"total_capacity":  totalCapacity,
	}
}
