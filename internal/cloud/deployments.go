package cloud

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"
)

// Deployment represents a deployed workflow in the cloud.
type Deployment struct {
	ID          string    `json:"id"`
	TenantID    string    `json:"tenant_id"`
	WorkflowID  string    `json:"workflow_id"`
	Version     string    `json:"version"`
	Status      string    `json:"status"` // deploying, active, stopped, failed
	Replicas    int       `json:"replicas"`
	Region      string    `json:"region"`
	Endpoint    string    `json:"endpoint"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

// Deploy creates a cloud deployment for a workflow.
func (cp *ControlPlane) Deploy(_ context.Context, tenantID, workflowID, version, region string) (*Deployment, error) {
	cp.mu.Lock()
	defer cp.mu.Unlock()

	if _, ok := cp.tenants[tenantID]; !ok {
		return nil, fmt.Errorf("tenant %s not found", tenantID)
	}

	dep := &Deployment{
		ID:         uuid.New().String(),
		TenantID:   tenantID,
		WorkflowID: workflowID,
		Version:    version,
		Status:     "active",
		Replicas:   1,
		Region:     region,
		Endpoint:   fmt.Sprintf("https://%s.foundry.cloud/v1/workflows/%s", tenantID, workflowID),
		CreatedAt:  time.Now().UTC(),
		UpdatedAt:  time.Now().UTC(),
	}

	cp.deployments[tenantID] = append(cp.deployments[tenantID], dep)
	cp.logger.Info("workflow deployed",
		slog.String("tenant_id", tenantID),
		slog.String("workflow_id", workflowID),
		slog.String("region", region))
	return dep, nil
}

// ListDeployments returns all deployments for a tenant.
func (cp *ControlPlane) ListDeployments(_ context.Context, tenantID string) ([]*Deployment, error) {
	cp.mu.RLock()
	defer cp.mu.RUnlock()
	deps := cp.deployments[tenantID]
	result := make([]*Deployment, len(deps))
	copy(result, deps)
	return result, nil
}

// ScaleDeployment adjusts the replica count.
func (cp *ControlPlane) ScaleDeployment(_ context.Context, tenantID, deploymentID string, replicas int) error {
	cp.mu.Lock()
	defer cp.mu.Unlock()

	if replicas < 0 || replicas > 100 {
		return fmt.Errorf("replicas must be between 0 and 100")
	}

	for _, dep := range cp.deployments[tenantID] {
		if dep.ID == deploymentID {
			dep.Replicas = replicas
			dep.UpdatedAt = time.Now().UTC()
			if replicas == 0 {
				dep.Status = "stopped"
			} else {
				dep.Status = "active"
			}
			return nil
		}
	}
	return fmt.Errorf("deployment %s not found", deploymentID)
}
