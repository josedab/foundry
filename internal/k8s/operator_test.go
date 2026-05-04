package k8s

import (
	"context"
	"log/slog"
	"strings"
	"testing"
	"time"
)

func TestNewController(t *testing.T) {
	c := NewController(slog.Default())
	if c == nil {
		t.Fatal("expected non-nil controller")
	}
	if clusters := c.ListClusters(); len(clusters) != 0 {
		t.Fatalf("expected 0 clusters, got %d", len(clusters))
	}
}

func TestReconcileCluster_CreateNew(t *testing.T) {
	c := NewController(slog.Default())
	ctx := context.Background()

	cluster := &FoundryCluster{
		Metadata: ObjectMeta{Name: "test", Namespace: "default"},
		Spec:     FoundryClusterSpec{Replicas: 3, Image: "foundry:latest"},
	}

	result := c.ReconcileCluster(ctx, cluster)
	if !result.Requeue {
		t.Fatal("expected requeue for new cluster")
	}
	if result.RequeueAfter != 5*time.Second {
		t.Fatalf("expected 5s requeue, got %v", result.RequeueAfter)
	}
	if cluster.Status.Phase != ClusterPending {
		t.Fatalf("expected Pending, got %s", cluster.Status.Phase)
	}
}

func TestReconcileCluster_StatusTransitions(t *testing.T) {
	c := NewController(slog.Default())
	ctx := context.Background()

	// Create initial cluster
	cluster := &FoundryCluster{
		Metadata: ObjectMeta{Name: "test", Namespace: "default"},
		Spec:     FoundryClusterSpec{Replicas: 3, Image: "foundry:latest"},
	}
	c.ReconcileCluster(ctx, cluster)

	// Update with partial ready → Degraded
	updated := &FoundryCluster{
		Metadata: ObjectMeta{Name: "test", Namespace: "default"},
		Spec:     FoundryClusterSpec{Replicas: 3, Image: "foundry:latest"},
		Status:   FoundryClusterStatus{ReadyReplicas: 1},
	}
	result := c.ReconcileCluster(ctx, updated)
	if result.Requeue {
		t.Fatal("unexpected requeue for existing cluster")
	}
	if updated.Status.Phase != ClusterDegraded {
		t.Fatalf("expected Degraded, got %s", updated.Status.Phase)
	}

	// Update with all ready → Running
	running := &FoundryCluster{
		Metadata: ObjectMeta{Name: "test", Namespace: "default"},
		Spec:     FoundryClusterSpec{Replicas: 3, Image: "foundry:latest"},
		Status:   FoundryClusterStatus{ReadyReplicas: 3},
	}
	c.ReconcileCluster(ctx, running)
	if running.Status.Phase != ClusterRunning {
		t.Fatalf("expected Running, got %s", running.Status.Phase)
	}
}

func TestReconcileCluster_Scaling(t *testing.T) {
	c := NewController(slog.Default())
	ctx := context.Background()

	cluster := &FoundryCluster{
		Metadata: ObjectMeta{Name: "test", Namespace: "default"},
		Spec:     FoundryClusterSpec{Replicas: 2},
	}
	c.ReconcileCluster(ctx, cluster)

	// Scale up
	scaled := &FoundryCluster{
		Metadata: ObjectMeta{Name: "test", Namespace: "default"},
		Spec:     FoundryClusterSpec{Replicas: 5},
		Status:   FoundryClusterStatus{ReadyReplicas: 5},
	}
	c.ReconcileCluster(ctx, scaled)
	if scaled.Status.Phase != ClusterScaling {
		t.Fatalf("expected Scaling, got %s", scaled.Status.Phase)
	}
}

func TestReconcileWorkflow(t *testing.T) {
	c := NewController(slog.Default())
	ctx := context.Background()

	// Empty definition → Error
	wf := &FoundryWorkflow{
		Metadata: ObjectMeta{Name: "wf1", Namespace: "default"},
		Spec:     FoundryWorkflowSpec{Definition: ""},
	}
	c.ReconcileWorkflow(ctx, wf)
	if wf.Status.Phase != "Error" {
		t.Fatalf("expected Error, got %s", wf.Status.Phase)
	}

	// Valid definition → Synced
	wf2 := &FoundryWorkflow{
		Metadata: ObjectMeta{Name: "wf2", Namespace: "default"},
		Spec:     FoundryWorkflowSpec{Definition: "name: test\nsteps: []"},
	}
	c.ReconcileWorkflow(ctx, wf2)
	if wf2.Status.Phase != "Synced" {
		t.Fatalf("expected Synced, got %s", wf2.Status.Phase)
	}
}

func TestReconcileExecution(t *testing.T) {
	c := NewController(slog.Default())
	ctx := context.Background()

	// Missing workflowRef → Failed
	exec := &FoundryExecution{
		Metadata: ObjectMeta{Name: "exec1", Namespace: "default"},
		Spec:     FoundryExecutionSpec{WorkflowRef: ""},
	}
	c.ReconcileExecution(ctx, exec)
	if exec.Status.Phase != "Failed" {
		t.Fatalf("expected Failed, got %s", exec.Status.Phase)
	}

	// Valid execution → Pending
	exec2 := &FoundryExecution{
		Metadata: ObjectMeta{Name: "exec2", Namespace: "default"},
		Spec:     FoundryExecutionSpec{WorkflowRef: "wf1"},
	}
	result := c.ReconcileExecution(ctx, exec2)
	if exec2.Status.Phase != "Pending" {
		t.Fatalf("expected Pending, got %s", exec2.Status.Phase)
	}
	if !result.Requeue {
		t.Fatal("expected requeue for execution")
	}
}

func TestGetCluster(t *testing.T) {
	c := NewController(slog.Default())
	ctx := context.Background()

	_, err := c.GetCluster("default", "nonexistent")
	if err == nil {
		t.Fatal("expected error for nonexistent cluster")
	}

	cluster := &FoundryCluster{
		Metadata: ObjectMeta{Name: "test", Namespace: "default"},
		Spec:     FoundryClusterSpec{Replicas: 1},
	}
	c.ReconcileCluster(ctx, cluster)

	got, err := c.GetCluster("default", "test")
	if err != nil {
		t.Fatal(err)
	}
	if got.Metadata.Name != "test" {
		t.Fatalf("expected test, got %s", got.Metadata.Name)
	}
}

func TestListClusters(t *testing.T) {
	c := NewController(slog.Default())
	ctx := context.Background()

	c.ReconcileCluster(ctx, &FoundryCluster{
		Metadata: ObjectMeta{Name: "c1", Namespace: "default"},
		Spec:     FoundryClusterSpec{Replicas: 1},
	})
	c.ReconcileCluster(ctx, &FoundryCluster{
		Metadata: ObjectMeta{Name: "c2", Namespace: "prod"},
		Spec:     FoundryClusterSpec{Replicas: 2},
	})

	clusters := c.ListClusters()
	if len(clusters) != 2 {
		t.Fatalf("expected 2 clusters, got %d", len(clusters))
	}
}

func TestGenerateCRDSchema(t *testing.T) {
	schema := GenerateCRDSchema()
	if !strings.Contains(schema, "foundryclusters.foundry.ai") {
		t.Fatal("expected CRD for foundryclusters")
	}
	if !strings.Contains(schema, "foundryworkflows.foundry.ai") {
		t.Fatal("expected CRD for foundryworkflows")
	}
	if !strings.Contains(schema, "foundryexecutions.foundry.ai") {
		t.Fatal("expected CRD for foundryexecutions")
	}
	if !strings.Contains(schema, APIGroup) {
		t.Fatalf("expected API group %s", APIGroup)
	}
}

func TestGenerateHelmValues(t *testing.T) {
	values := GenerateHelmValues()
	if !strings.Contains(values, "replicaCount:") {
		t.Fatal("expected replicaCount in values")
	}
	if !strings.Contains(values, "ghcr.io/foundry-ai/foundry") {
		t.Fatal("expected image repository")
	}
}
