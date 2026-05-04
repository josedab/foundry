package cloud

import (
	"context"
	"fmt"
	"log/slog"
	"sync"
	"time"
)

// DataPlane manages isolated execution environments for tenants.
type DataPlane struct {
	mu           sync.RWMutex
	environments map[string]*ExecutionEnvironment // tenantID → env
	logger       *slog.Logger
}

// ExecutionEnvironment represents an isolated tenant execution context.
type ExecutionEnvironment struct {
	TenantID        string            `json:"tenant_id"`
	Region          string            `json:"region"`
	Status          string            `json:"status"` // provisioning, ready, scaling, terminated
	ResourceLimits  ResourceLimits    `json:"resource_limits"`
	CurrentUsage    ResourceUsage     `json:"current_usage"`
	EnvironmentVars map[string]string `json:"environment_vars,omitempty"`
	CreatedAt       time.Time         `json:"created_at"`
}

// ResourceLimits defines per-tenant resource caps.
type ResourceLimits struct {
	MaxConcurrentExecutions int     `json:"max_concurrent_executions"`
	MaxMemoryMB             int     `json:"max_memory_mb"`
	MaxCPUCores             float64 `json:"max_cpu_cores"`
	MaxStorageGB            int     `json:"max_storage_gb"`
}

// ResourceUsage tracks current resource consumption.
type ResourceUsage struct {
	ActiveExecutions int     `json:"active_executions"`
	MemoryUsedMB     int     `json:"memory_used_mb"`
	CPUUsage         float64 `json:"cpu_usage"`
	StorageUsedGB    float64 `json:"storage_used_gb"`
}

// NewDataPlane creates a new data plane manager.
func NewDataPlane(logger *slog.Logger) *DataPlane {
	return &DataPlane{
		environments: make(map[string]*ExecutionEnvironment),
		logger:       logger,
	}
}

// ProvisionEnvironment creates an isolated execution environment for a tenant.
func (dp *DataPlane) ProvisionEnvironment(_ context.Context, tenantID, region string, plan Plan) (*ExecutionEnvironment, error) {
	dp.mu.Lock()
	defer dp.mu.Unlock()

	if _, exists := dp.environments[tenantID]; exists {
		return nil, fmt.Errorf("environment already exists for tenant %s", tenantID)
	}

	limits := defaultResourceLimits(plan)
	env := &ExecutionEnvironment{
		TenantID:       tenantID,
		Region:         region,
		Status:         "ready",
		ResourceLimits: limits,
		CreatedAt:      time.Now().UTC(),
	}

	dp.environments[tenantID] = env
	dp.logger.Info("environment provisioned",
		slog.String("tenant_id", tenantID),
		slog.String("region", region))
	return env, nil
}

func defaultResourceLimits(plan Plan) ResourceLimits {
	switch plan {
	case PlanFree:
		return ResourceLimits{MaxConcurrentExecutions: 2, MaxMemoryMB: 512, MaxCPUCores: 0.5, MaxStorageGB: 1}
	case PlanStarter:
		return ResourceLimits{MaxConcurrentExecutions: 10, MaxMemoryMB: 2048, MaxCPUCores: 2, MaxStorageGB: 10}
	case PlanPro:
		return ResourceLimits{MaxConcurrentExecutions: 50, MaxMemoryMB: 8192, MaxCPUCores: 8, MaxStorageGB: 100}
	case PlanEnterprise:
		return ResourceLimits{MaxConcurrentExecutions: 500, MaxMemoryMB: 32768, MaxCPUCores: 32, MaxStorageGB: 1000}
	default:
		return ResourceLimits{MaxConcurrentExecutions: 2, MaxMemoryMB: 512, MaxCPUCores: 0.5, MaxStorageGB: 1}
	}
}

// GetEnvironment retrieves a tenant's execution environment.
func (dp *DataPlane) GetEnvironment(_ context.Context, tenantID string) (*ExecutionEnvironment, error) {
	dp.mu.RLock()
	defer dp.mu.RUnlock()
	env, ok := dp.environments[tenantID]
	if !ok {
		return nil, fmt.Errorf("no environment for tenant %s", tenantID)
	}
	return env, nil
}

// CheckCapacity validates that a tenant has capacity for a new execution.
func (dp *DataPlane) CheckCapacity(_ context.Context, tenantID string) error {
	dp.mu.RLock()
	defer dp.mu.RUnlock()

	env, ok := dp.environments[tenantID]
	if !ok {
		return fmt.Errorf("no environment for tenant %s", tenantID)
	}

	if env.CurrentUsage.ActiveExecutions >= env.ResourceLimits.MaxConcurrentExecutions {
		return fmt.Errorf("concurrent execution limit reached (%d/%d)",
			env.CurrentUsage.ActiveExecutions, env.ResourceLimits.MaxConcurrentExecutions)
	}
	return nil
}

// RecordExecutionStart increments active execution count.
func (dp *DataPlane) RecordExecutionStart(_ context.Context, tenantID string) error {
	dp.mu.Lock()
	defer dp.mu.Unlock()
	env, ok := dp.environments[tenantID]
	if !ok {
		return fmt.Errorf("no environment for tenant %s", tenantID)
	}
	env.CurrentUsage.ActiveExecutions++
	return nil
}

// RecordExecutionEnd decrements active execution count.
func (dp *DataPlane) RecordExecutionEnd(_ context.Context, tenantID string) {
	dp.mu.Lock()
	defer dp.mu.Unlock()
	if env, ok := dp.environments[tenantID]; ok {
		if env.CurrentUsage.ActiveExecutions > 0 {
			env.CurrentUsage.ActiveExecutions--
		}
	}
}

// TerminateEnvironment removes a tenant's environment.
func (dp *DataPlane) TerminateEnvironment(_ context.Context, tenantID string) error {
	dp.mu.Lock()
	defer dp.mu.Unlock()
	if env, ok := dp.environments[tenantID]; ok {
		env.Status = "terminated"
		delete(dp.environments, tenantID)
		return nil
	}
	return fmt.Errorf("no environment for tenant %s", tenantID)
}

// EdgeRegion represents a global deployment region.
type EdgeRegion struct {
	ID             string  `json:"id"`
	Name           string  `json:"name"`
	Location       string  `json:"location"`
	Provider       string  `json:"provider"` // aws, gcp, azure
	Available      bool    `json:"available"`
	LatencyMs      int     `json:"latency_ms"`
	CostMultiplier float64 `json:"cost_multiplier"`
}

// DefaultEdgeRegions returns available edge regions.
func DefaultEdgeRegions() []EdgeRegion {
	return []EdgeRegion{
		{ID: "us-east-1", Name: "US East", Location: "Virginia", Provider: "aws", Available: true, LatencyMs: 10, CostMultiplier: 1.0},
		{ID: "us-west-2", Name: "US West", Location: "Oregon", Provider: "aws", Available: true, LatencyMs: 50, CostMultiplier: 1.0},
		{ID: "eu-west-1", Name: "EU West", Location: "Ireland", Provider: "aws", Available: true, LatencyMs: 80, CostMultiplier: 1.1},
		{ID: "ap-southeast-1", Name: "Asia Pacific", Location: "Singapore", Provider: "aws", Available: true, LatencyMs: 150, CostMultiplier: 1.2},
	}
}
