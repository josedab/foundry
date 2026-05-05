package cloud

import (
	"fmt"
	"log/slog"
	"sync"
	"time"
)

// AutoScaler manages automatic scaling of deployments.
type AutoScaler struct {
	mu         sync.Mutex
	policies   map[string]*ScalePolicy // deploymentID → policy
	logger     *slog.Logger
}

// ScalePolicy defines auto-scaling rules.
type ScalePolicy struct {
	MinReplicas    int     `json:"min_replicas"`
	MaxReplicas    int     `json:"max_replicas"`
	TargetCPU      float64 `json:"target_cpu_percent"`
	ScaleUpCooldown  time.Duration `json:"scale_up_cooldown"`
	ScaleDownCooldown time.Duration `json:"scale_down_cooldown"`
	LastScaleUp    time.Time `json:"-"`
	LastScaleDown  time.Time `json:"-"`
}

// NewAutoScaler creates a new auto-scaler.
func NewAutoScaler(logger *slog.Logger) *AutoScaler {
	return &AutoScaler{
		policies: make(map[string]*ScalePolicy),
		logger:   logger,
	}
}

// SetPolicy configures auto-scaling for a deployment.
func (as *AutoScaler) SetPolicy(deploymentID string, policy *ScalePolicy) error {
	as.mu.Lock()
	defer as.mu.Unlock()

	if policy.MinReplicas < 0 || policy.MaxReplicas < policy.MinReplicas {
		return fmt.Errorf("invalid replica range: [%d, %d]", policy.MinReplicas, policy.MaxReplicas)
	}
	if policy.ScaleUpCooldown <= 0 {
		policy.ScaleUpCooldown = 60 * time.Second
	}
	if policy.ScaleDownCooldown <= 0 {
		policy.ScaleDownCooldown = 300 * time.Second
	}

	as.policies[deploymentID] = policy
	return nil
}

// Evaluate checks current metrics and returns desired replica count.
func (as *AutoScaler) Evaluate(deploymentID string, currentReplicas int, currentCPU float64) int {
	as.mu.Lock()
	defer as.mu.Unlock()

	policy, ok := as.policies[deploymentID]
	if !ok {
		return currentReplicas
	}

	now := time.Now()
	desired := currentReplicas

	if currentCPU > policy.TargetCPU && now.Sub(policy.LastScaleUp) > policy.ScaleUpCooldown {
		desired = min(currentReplicas+1, policy.MaxReplicas)
		if desired > currentReplicas {
			policy.LastScaleUp = now
		}
	} else if currentCPU < policy.TargetCPU*0.5 && now.Sub(policy.LastScaleDown) > policy.ScaleDownCooldown {
		desired = max(currentReplicas-1, policy.MinReplicas)
		if desired < currentReplicas {
			policy.LastScaleDown = now
		}
	}

	return desired
}
