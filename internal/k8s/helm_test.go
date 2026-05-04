package k8s

import (
	"strings"
	"testing"
)

func TestGenerateHelmChart_Keys(t *testing.T) {
	chart := GenerateHelmChart("foundry", "0.1.0")

	expectedKeys := []string{
		"Chart.yaml",
		"values.yaml",
		"templates/deployment.yaml",
		"templates/service.yaml",
		"templates/hpa.yaml",
		"templates/servicemonitor.yaml",
		"templates/_helpers.tpl",
		"templates/crds.yaml",
	}
	for _, key := range expectedKeys {
		if _, ok := chart[key]; !ok {
			t.Errorf("missing key %q in helm chart", key)
		}
	}
}

func TestGenerateHelmChart_ChartYAML(t *testing.T) {
	chart := GenerateHelmChart("my-foundry", "1.2.3")
	chartYAML := chart["Chart.yaml"]

	if !strings.Contains(chartYAML, "name: my-foundry") {
		t.Error("expected name in Chart.yaml")
	}
	if !strings.Contains(chartYAML, "version: 1.2.3") {
		t.Error("expected version in Chart.yaml")
	}
	if !strings.Contains(chartYAML, `appVersion: "1.2.3"`) {
		t.Error("expected appVersion in Chart.yaml")
	}
	if !strings.Contains(chartYAML, "apiVersion: v2") {
		t.Error("expected apiVersion v2")
	}
}

func TestGenerateHelmChart_ValuesYAML(t *testing.T) {
	chart := GenerateHelmChart("foundry", "0.1.0")
	if chart["values.yaml"] != GenerateHelmValues() {
		t.Error("values.yaml should match GenerateHelmValues()")
	}
}

func TestGenerateHelmChart_Templates(t *testing.T) {
	chart := GenerateHelmChart("foundry", "0.1.0")

	deployment := chart["templates/deployment.yaml"]
	if !strings.Contains(deployment, "kind: Deployment") {
		t.Error("expected Deployment kind")
	}
	if !strings.Contains(deployment, "livenessProbe") {
		t.Error("expected livenessProbe in deployment")
	}

	svc := chart["templates/service.yaml"]
	if !strings.Contains(svc, "kind: Service") {
		t.Error("expected Service kind")
	}
}

func TestGenerateHelmChart_EmptyName(t *testing.T) {
	chart := GenerateHelmChart("", "0.0.0")
	if !strings.Contains(chart["Chart.yaml"], "name: ") {
		t.Error("Chart.yaml should still contain name field")
	}
}

func TestGenerateArgoCDApp(t *testing.T) {
	config := GitOpsConfig{
		Repository: "https://github.com/example/repo",
		Path:       "charts/foundry",
		Branch:     "develop",
		SyncPolicy: "auto",
	}
	result := GenerateArgoCDApp(config, "production", "my-cluster")

	if !strings.Contains(result, "kind: Application") {
		t.Error("expected Application kind")
	}
	if !strings.Contains(result, "name: my-cluster") {
		t.Error("expected cluster name")
	}
	if !strings.Contains(result, "namespace: production") {
		t.Error("expected target namespace")
	}
	if !strings.Contains(result, "repoURL: https://github.com/example/repo") {
		t.Error("expected custom repo URL")
	}
	if !strings.Contains(result, "targetRevision: develop") {
		t.Error("expected develop branch")
	}
	if !strings.Contains(result, "selfHeal: true") {
		t.Error("expected auto sync with selfHeal")
	}
}

func TestGenerateArgoCDApp_Defaults(t *testing.T) {
	config := GitOpsConfig{}
	result := GenerateArgoCDApp(config, "default", "test")

	if !strings.Contains(result, "repoURL: https://github.com/foundry-ai/foundry") {
		t.Error("expected default repo URL")
	}
	if !strings.Contains(result, "path: deploy/helm") {
		t.Error("expected default path")
	}
	if !strings.Contains(result, "targetRevision: main") {
		t.Error("expected default branch")
	}
	// No auto sync
	if strings.Contains(result, "selfHeal") {
		t.Error("should not have auto sync without policy=auto")
	}
}

func TestGenerateFluxKustomization(t *testing.T) {
	config := GitOpsConfig{Path: "deploy/kustomize"}
	result := GenerateFluxKustomization(config, "staging", "foundry-app")

	if !strings.Contains(result, "kind: Kustomization") {
		t.Error("expected Kustomization kind")
	}
	if !strings.Contains(result, "name: foundry-app") {
		t.Error("expected app name")
	}
	if !strings.Contains(result, "targetNamespace: staging") {
		t.Error("expected target namespace")
	}
	if !strings.Contains(result, "path: deploy/kustomize") {
		t.Error("expected custom path")
	}
	if !strings.Contains(result, "prune: true") {
		t.Error("expected prune enabled")
	}
}

func TestGenerateArgoCDApp_SpecialChars(t *testing.T) {
	config := GitOpsConfig{SyncPolicy: "manual"}
	result := GenerateArgoCDApp(config, "my-namespace-123", "cluster-prod_v2")

	if !strings.Contains(result, "namespace: my-namespace-123") {
		t.Error("expected namespace with special chars")
	}
	if !strings.Contains(result, "name: cluster-prod_v2") {
		t.Error("expected cluster name with special chars")
	}
}
