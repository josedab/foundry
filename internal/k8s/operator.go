// Package k8s provides Kubernetes-native operator types and controller logic
// for managing Foundry deployments as Custom Resource Definitions (CRDs).
// This package defines CRD schemas for FoundryCluster, FoundryWorkflow,
// and FoundryExecution without requiring k8s.io dependencies.
package k8s

import (
	"context"
	"fmt"
	"log/slog"
	"sync"
	"time"
)

// CRD type constants.
const (
	APIGroup   = "foundry.ai"
	APIVersion = "v1alpha1"
)

// FoundryClusterSpec defines the desired state of a Foundry cluster.
type FoundryClusterSpec struct {
	Replicas          int               `json:"replicas" yaml:"replicas"`
	Image             string            `json:"image" yaml:"image"`
	ImagePullPolicy   string            `json:"imagePullPolicy,omitempty" yaml:"imagePullPolicy,omitempty"`
	Database          DatabaseSpec      `json:"database" yaml:"database"`
	WorkerPools       map[string]PoolSpec `json:"workerPools,omitempty" yaml:"workerPools,omitempty"`
	Resources         ResourceSpec      `json:"resources,omitempty" yaml:"resources,omitempty"`
	ServiceType       string            `json:"serviceType,omitempty" yaml:"serviceType,omitempty"`
	LLMProviders      []LLMProviderSpec `json:"llmProviders,omitempty" yaml:"llmProviders,omitempty"`
	Monitoring        *MonitoringSpec   `json:"monitoring,omitempty" yaml:"monitoring,omitempty"`
	AutoScaling       *AutoScalingSpec  `json:"autoScaling,omitempty" yaml:"autoScaling,omitempty"`
}

// DatabaseSpec configures the database backend.
type DatabaseSpec struct {
	Type     string `json:"type" yaml:"type"` // sqlite, postgres
	URL      string `json:"url,omitempty" yaml:"url,omitempty"`
	SecretRef string `json:"secretRef,omitempty" yaml:"secretRef,omitempty"`
}

// PoolSpec configures a worker pool.
type PoolSpec struct {
	Size      int    `json:"size" yaml:"size"`
	QueueSize int    `json:"queueSize,omitempty" yaml:"queueSize,omitempty"`
}

// ResourceSpec defines resource requests and limits.
type ResourceSpec struct {
	RequestsCPU    string `json:"requestsCPU,omitempty" yaml:"requestsCPU,omitempty"`
	RequestsMemory string `json:"requestsMemory,omitempty" yaml:"requestsMemory,omitempty"`
	LimitsCPU      string `json:"limitsCPU,omitempty" yaml:"limitsCPU,omitempty"`
	LimitsMemory   string `json:"limitsMemory,omitempty" yaml:"limitsMemory,omitempty"`
}

// LLMProviderSpec configures an LLM provider.
type LLMProviderSpec struct {
	Name       string `json:"name" yaml:"name"`
	SecretRef  string `json:"secretRef" yaml:"secretRef"`
	BaseURL    string `json:"baseURL,omitempty" yaml:"baseURL,omitempty"`
}

// MonitoringSpec configures observability.
type MonitoringSpec struct {
	PrometheusEnabled bool   `json:"prometheusEnabled" yaml:"prometheusEnabled"`
	OTLPEndpoint      string `json:"otlpEndpoint,omitempty" yaml:"otlpEndpoint,omitempty"`
	ServiceMonitor    bool   `json:"serviceMonitor,omitempty" yaml:"serviceMonitor,omitempty"`
}

// AutoScalingSpec configures Horizontal Pod Autoscaling.
type AutoScalingSpec struct {
	Enabled       bool `json:"enabled" yaml:"enabled"`
	MinReplicas   int  `json:"minReplicas" yaml:"minReplicas"`
	MaxReplicas   int  `json:"maxReplicas" yaml:"maxReplicas"`
	TargetCPU     int  `json:"targetCPUUtilization,omitempty" yaml:"targetCPUUtilization,omitempty"`
	TargetMemory  int  `json:"targetMemoryUtilization,omitempty" yaml:"targetMemoryUtilization,omitempty"`
}

// FoundryClusterStatus tracks the observed state of a Foundry cluster.
type FoundryClusterStatus struct {
	Phase             ClusterPhase      `json:"phase"`
	ReadyReplicas     int               `json:"readyReplicas"`
	AvailableReplicas int               `json:"availableReplicas"`
	Conditions        []ClusterCondition `json:"conditions,omitempty"`
	DatabaseStatus    string            `json:"databaseStatus"`
	LastReconciled    time.Time         `json:"lastReconciled"`
}

// ClusterPhase represents the lifecycle phase of a cluster.
type ClusterPhase string

const (
	ClusterPending     ClusterPhase = "Pending"
	ClusterRunning     ClusterPhase = "Running"
	ClusterScaling     ClusterPhase = "Scaling"
	ClusterDegraded    ClusterPhase = "Degraded"
	ClusterFailed      ClusterPhase = "Failed"
	ClusterTerminating ClusterPhase = "Terminating"
)

// ClusterCondition represents a condition of the cluster.
type ClusterCondition struct {
	Type               string    `json:"type"`
	Status             string    `json:"status"` // True, False, Unknown
	LastTransitionTime time.Time `json:"lastTransitionTime"`
	Reason             string    `json:"reason"`
	Message            string    `json:"message"`
}

// FoundryCluster is the CRD for a Foundry cluster deployment.
type FoundryCluster struct {
	APIVersion string               `json:"apiVersion" yaml:"apiVersion"`
	Kind       string               `json:"kind" yaml:"kind"`
	Metadata   ObjectMeta           `json:"metadata" yaml:"metadata"`
	Spec       FoundryClusterSpec   `json:"spec" yaml:"spec"`
	Status     FoundryClusterStatus `json:"status,omitempty" yaml:"status,omitempty"`
}

// FoundryWorkflowSpec defines a workflow as a K8s resource.
type FoundryWorkflowSpec struct {
	Definition string            `json:"definition" yaml:"definition"` // YAML workflow definition
	Namespace  string            `json:"namespace,omitempty" yaml:"namespace,omitempty"`
	Schedule   string            `json:"schedule,omitempty" yaml:"schedule,omitempty"`
	Paused     bool              `json:"paused,omitempty" yaml:"paused,omitempty"`
	Labels     map[string]string `json:"labels,omitempty" yaml:"labels,omitempty"`
}

// FoundryWorkflowStatus tracks workflow deployment state.
type FoundryWorkflowStatus struct {
	WorkflowID   string    `json:"workflowID,omitempty"`
	Phase        string    `json:"phase"` // Synced, Error, Pending
	Error        string    `json:"error,omitempty"`
	LastSynced   time.Time `json:"lastSynced"`
	Executions   int       `json:"executions"`
}

// FoundryWorkflow is the CRD for a workflow definition.
type FoundryWorkflow struct {
	APIVersion string                `json:"apiVersion" yaml:"apiVersion"`
	Kind       string                `json:"kind" yaml:"kind"`
	Metadata   ObjectMeta            `json:"metadata" yaml:"metadata"`
	Spec       FoundryWorkflowSpec   `json:"spec" yaml:"spec"`
	Status     FoundryWorkflowStatus `json:"status,omitempty" yaml:"status,omitempty"`
}

// FoundryExecutionSpec defines an execution request as a K8s resource.
type FoundryExecutionSpec struct {
	WorkflowRef string            `json:"workflowRef" yaml:"workflowRef"`
	Input       map[string]interface{} `json:"input,omitempty" yaml:"input,omitempty"`
	Labels      map[string]string `json:"labels,omitempty" yaml:"labels,omitempty"`
}

// FoundryExecutionStatus tracks execution state.
type FoundryExecutionStatus struct {
	ExecutionID string    `json:"executionID,omitempty"`
	Phase       string    `json:"phase"` // Pending, Running, Completed, Failed
	TotalCost   float64   `json:"totalCost"`
	StartedAt   *time.Time `json:"startedAt,omitempty"`
	CompletedAt *time.Time `json:"completedAt,omitempty"`
	Error       string    `json:"error,omitempty"`
}

// FoundryExecution is the CRD for an execution request.
type FoundryExecution struct {
	APIVersion string                 `json:"apiVersion" yaml:"apiVersion"`
	Kind       string                 `json:"kind" yaml:"kind"`
	Metadata   ObjectMeta             `json:"metadata" yaml:"metadata"`
	Spec       FoundryExecutionSpec   `json:"spec" yaml:"spec"`
	Status     FoundryExecutionStatus `json:"status,omitempty" yaml:"status,omitempty"`
}

// ObjectMeta provides standard K8s-style metadata.
type ObjectMeta struct {
	Name            string            `json:"name" yaml:"name"`
	Namespace       string            `json:"namespace,omitempty" yaml:"namespace,omitempty"`
	Labels          map[string]string `json:"labels,omitempty" yaml:"labels,omitempty"`
	Annotations     map[string]string `json:"annotations,omitempty" yaml:"annotations,omitempty"`
	ResourceVersion string            `json:"resourceVersion,omitempty" yaml:"resourceVersion,omitempty"`
	Generation      int64             `json:"generation,omitempty" yaml:"generation,omitempty"`
	CreationTimestamp time.Time       `json:"creationTimestamp,omitempty" yaml:"creationTimestamp,omitempty"`
}

// ReconcileResult describes the outcome of a reconciliation loop.
type ReconcileResult struct {
	Requeue      bool          `json:"requeue"`
	RequeueAfter time.Duration `json:"requeueAfter,omitempty"`
	Error        error         `json:"error,omitempty"`
}

// Controller manages the reconciliation loop for Foundry CRDs.
type Controller struct {
	mu       sync.RWMutex
	clusters map[string]*FoundryCluster
	workflows map[string]*FoundryWorkflow
	executions map[string]*FoundryExecution
	logger   *slog.Logger
}

// NewController creates a new K8s controller.
func NewController(logger *slog.Logger) *Controller {
	return &Controller{
		clusters:   make(map[string]*FoundryCluster),
		workflows:  make(map[string]*FoundryWorkflow),
		executions: make(map[string]*FoundryExecution),
		logger:     logger,
	}
}

// ReconcileCluster reconciles a FoundryCluster resource.
func (c *Controller) ReconcileCluster(_ context.Context, cluster *FoundryCluster) ReconcileResult {
	c.mu.Lock()
	defer c.mu.Unlock()

	key := cluster.Metadata.Namespace + "/" + cluster.Metadata.Name
	existing := c.clusters[key]

	if existing == nil {
		c.logger.Info("creating Foundry cluster",
			slog.String("name", cluster.Metadata.Name),
			slog.Int("replicas", cluster.Spec.Replicas))

		cluster.Status.Phase = ClusterPending
		cluster.Status.LastReconciled = time.Now().UTC()
		c.clusters[key] = cluster

		return ReconcileResult{Requeue: true, RequeueAfter: 5 * time.Second}
	}

	// Update phase based on readiness
	if cluster.Status.ReadyReplicas >= cluster.Spec.Replicas {
		cluster.Status.Phase = ClusterRunning
	} else if cluster.Status.ReadyReplicas > 0 {
		cluster.Status.Phase = ClusterDegraded
	}

	// Handle scaling
	if existing.Spec.Replicas != cluster.Spec.Replicas {
		cluster.Status.Phase = ClusterScaling
		c.logger.Info("scaling Foundry cluster",
			slog.String("name", cluster.Metadata.Name),
			slog.Int("from", existing.Spec.Replicas),
			slog.Int("to", cluster.Spec.Replicas))
	}

	cluster.Status.LastReconciled = time.Now().UTC()
	c.clusters[key] = cluster

	return ReconcileResult{Requeue: false}
}

// ReconcileWorkflow reconciles a FoundryWorkflow resource.
func (c *Controller) ReconcileWorkflow(_ context.Context, workflow *FoundryWorkflow) ReconcileResult {
	c.mu.Lock()
	defer c.mu.Unlock()

	key := workflow.Metadata.Namespace + "/" + workflow.Metadata.Name

	if workflow.Spec.Definition == "" {
		workflow.Status.Phase = "Error"
		workflow.Status.Error = "workflow definition is required"
		c.workflows[key] = workflow
		return ReconcileResult{Requeue: false}
	}

	workflow.Status.Phase = "Synced"
	workflow.Status.LastSynced = time.Now().UTC()
	c.workflows[key] = workflow

	c.logger.Info("workflow synced",
		slog.String("name", workflow.Metadata.Name),
		slog.String("workflow_id", workflow.Status.WorkflowID))

	return ReconcileResult{Requeue: false}
}

// ReconcileExecution reconciles a FoundryExecution resource.
func (c *Controller) ReconcileExecution(_ context.Context, execution *FoundryExecution) ReconcileResult {
	c.mu.Lock()
	defer c.mu.Unlock()

	key := execution.Metadata.Namespace + "/" + execution.Metadata.Name

	if execution.Spec.WorkflowRef == "" {
		execution.Status.Phase = "Failed"
		execution.Status.Error = "workflowRef is required"
		c.executions[key] = execution
		return ReconcileResult{Requeue: false}
	}

	if execution.Status.ExecutionID == "" {
		execution.Status.Phase = "Pending"
		c.logger.Info("creating execution",
			slog.String("name", execution.Metadata.Name),
			slog.String("workflow_ref", execution.Spec.WorkflowRef))
	}

	c.executions[key] = execution
	return ReconcileResult{Requeue: true, RequeueAfter: 5 * time.Second}
}

// GetCluster returns a cluster by namespace/name.
func (c *Controller) GetCluster(namespace, name string) (*FoundryCluster, error) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	cluster, ok := c.clusters[namespace+"/"+name]
	if !ok {
		return nil, fmt.Errorf("cluster %s/%s not found", namespace, name)
	}
	return cluster, nil
}

// ListClusters returns all clusters.
func (c *Controller) ListClusters() []*FoundryCluster {
	c.mu.RLock()
	defer c.mu.RUnlock()
	var result []*FoundryCluster
	for _, cluster := range c.clusters {
		result = append(result, cluster)
	}
	return result
}

// GenerateCRDSchema generates the CRD schema YAML for kubectl apply.
func GenerateCRDSchema() string {
	return `apiVersion: apiextensions.k8s.io/v1
kind: CustomResourceDefinition
metadata:
  name: foundryclusters.foundry.ai
spec:
  group: foundry.ai
  versions:
    - name: v1alpha1
      served: true
      storage: true
      schema:
        openAPIV3Schema:
          type: object
          properties:
            spec:
              type: object
              properties:
                replicas:
                  type: integer
                  minimum: 1
                image:
                  type: string
                database:
                  type: object
                  properties:
                    type:
                      type: string
                      enum: [sqlite, postgres]
  scope: Namespaced
  names:
    plural: foundryclusters
    singular: foundrycluster
    kind: FoundryCluster
    shortNames: [fc]
---
apiVersion: apiextensions.k8s.io/v1
kind: CustomResourceDefinition
metadata:
  name: foundryworkflows.foundry.ai
spec:
  group: foundry.ai
  versions:
    - name: v1alpha1
      served: true
      storage: true
      schema:
        openAPIV3Schema:
          type: object
          properties:
            spec:
              type: object
              properties:
                definition:
                  type: string
  scope: Namespaced
  names:
    plural: foundryworkflows
    singular: foundryworkflow
    kind: FoundryWorkflow
    shortNames: [fw]
---
apiVersion: apiextensions.k8s.io/v1
kind: CustomResourceDefinition
metadata:
  name: foundryexecutions.foundry.ai
spec:
  group: foundry.ai
  versions:
    - name: v1alpha1
      served: true
      storage: true
      schema:
        openAPIV3Schema:
          type: object
          properties:
            spec:
              type: object
              properties:
                workflowRef:
                  type: string
  scope: Namespaced
  names:
    plural: foundryexecutions
    singular: foundryexecution
    kind: FoundryExecution
    shortNames: [fe]`
}

// GenerateHelmValues generates default Helm chart values.
func GenerateHelmValues() string {
	return `# Foundry Helm Chart Values
replicaCount: 2

image:
  repository: ghcr.io/foundry-ai/foundry
  tag: latest
  pullPolicy: IfNotPresent

service:
  type: ClusterIP
  httpPort: 8080
  grpcPort: 9090

database:
  type: postgres
  existingSecret: foundry-db-credentials

workerPools:
  inference:
    size: 4
  io:
    size: 4
  cpu:
    size: 2
  humanApproval:
    size: 1

resources:
  requests:
    cpu: 500m
    memory: 512Mi
  limits:
    cpu: "2"
    memory: 2Gi

autoscaling:
  enabled: false
  minReplicas: 2
  maxReplicas: 10
  targetCPUUtilization: 70

monitoring:
  prometheus: true
  serviceMonitor: true

llmProviders:
  - name: openai
    secretRef: openai-api-key
  - name: anthropic
    secretRef: anthropic-api-key`
}
