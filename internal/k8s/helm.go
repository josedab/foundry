package k8s

import (
	"fmt"
	"strings"
)

// HelmChart generates a complete Helm chart structure as a map of path → content.
func GenerateHelmChart(name, version string) map[string]string {
	chart := make(map[string]string)

	chart["Chart.yaml"] = fmt.Sprintf(`apiVersion: v2
name: %s
description: Foundry AI Workflow Orchestrator
type: application
version: %s
appVersion: "%s"
keywords:
  - ai
  - workflow
  - orchestration
  - llm
home: https://github.com/foundry-ai/foundry
sources:
  - https://github.com/foundry-ai/foundry
maintainers:
  - name: Foundry Team
`, name, version, version)

	chart["values.yaml"] = GenerateHelmValues()

	chart["templates/deployment.yaml"] = `apiVersion: apps/v1
kind: Deployment
metadata:
  name: {{ include "foundry.fullname" . }}
  labels:
    {{- include "foundry.labels" . | nindent 4 }}
  annotations:
    {{- if .Values.gitops }}
    argocd.argoproj.io/sync-wave: "2"
    {{- end }}
spec:
  replicas: {{ .Values.replicaCount }}
  selector:
    matchLabels:
      {{- include "foundry.selectorLabels" . | nindent 6 }}
  template:
    metadata:
      labels:
        {{- include "foundry.selectorLabels" . | nindent 8 }}
    spec:
      containers:
        - name: foundry
          image: "{{ .Values.image.repository }}:{{ .Values.image.tag }}"
          imagePullPolicy: {{ .Values.image.pullPolicy }}
          ports:
            - containerPort: {{ .Values.service.httpPort }}
              name: http
            - containerPort: {{ .Values.service.grpcPort }}
              name: grpc
          env:
            - name: FOUNDRY_HTTP_PORT
              value: "{{ .Values.service.httpPort }}"
            - name: FOUNDRY_GRPC_PORT
              value: "{{ .Values.service.grpcPort }}"
            - name: FOUNDRY_DATABASE_URL
              valueFrom:
                secretKeyRef:
                  name: {{ .Values.database.existingSecret }}
                  key: url
            {{- range .Values.llmProviders }}
            - name: {{ upper .name }}_API_KEY
              valueFrom:
                secretKeyRef:
                  name: {{ .secretRef }}
                  key: api-key
            {{- end }}
          resources:
            {{- toYaml .Values.resources | nindent 12 }}
          livenessProbe:
            httpGet:
              path: /api/v1/health
              port: http
            initialDelaySeconds: 10
            periodSeconds: 30
          readinessProbe:
            httpGet:
              path: /api/v1/health
              port: http
            initialDelaySeconds: 5
            periodSeconds: 10
`

	chart["templates/service.yaml"] = `apiVersion: v1
kind: Service
metadata:
  name: {{ include "foundry.fullname" . }}
  labels:
    {{- include "foundry.labels" . | nindent 4 }}
spec:
  type: {{ .Values.service.type }}
  ports:
    - port: {{ .Values.service.httpPort }}
      targetPort: http
      protocol: TCP
      name: http
    - port: {{ .Values.service.grpcPort }}
      targetPort: grpc
      protocol: TCP
      name: grpc
  selector:
    {{- include "foundry.selectorLabels" . | nindent 4 }}
`

	chart["templates/hpa.yaml"] = `{{- if .Values.autoscaling.enabled }}
apiVersion: autoscaling/v2
kind: HorizontalPodAutoscaler
metadata:
  name: {{ include "foundry.fullname" . }}
  labels:
    {{- include "foundry.labels" . | nindent 4 }}
spec:
  scaleTargetRef:
    apiVersion: apps/v1
    kind: Deployment
    name: {{ include "foundry.fullname" . }}
  minReplicas: {{ .Values.autoscaling.minReplicas }}
  maxReplicas: {{ .Values.autoscaling.maxReplicas }}
  metrics:
    - type: Resource
      resource:
        name: cpu
        target:
          type: Utilization
          averageUtilization: {{ .Values.autoscaling.targetCPUUtilization }}
{{- end }}
`

	chart["templates/servicemonitor.yaml"] = `{{- if and .Values.monitoring.prometheus .Values.monitoring.serviceMonitor }}
apiVersion: monitoring.coreos.com/v1
kind: ServiceMonitor
metadata:
  name: {{ include "foundry.fullname" . }}
  labels:
    {{- include "foundry.labels" . | nindent 4 }}
spec:
  selector:
    matchLabels:
      {{- include "foundry.selectorLabels" . | nindent 6 }}
  endpoints:
    - port: http
      path: /metrics
      interval: 30s
{{- end }}
`

	chart["templates/_helpers.tpl"] = `{{- define "foundry.name" -}}
{{- .Chart.Name | trunc 63 | trimSuffix "-" }}
{{- end }}

{{- define "foundry.fullname" -}}
{{- printf "%s-%s" .Release.Name .Chart.Name | trunc 63 | trimSuffix "-" }}
{{- end }}

{{- define "foundry.labels" -}}
helm.sh/chart: {{ printf "%s-%s" .Chart.Name .Chart.Version | replace "+" "_" | trunc 63 }}
app.kubernetes.io/name: {{ include "foundry.name" . }}
app.kubernetes.io/instance: {{ .Release.Name }}
app.kubernetes.io/version: {{ .Chart.AppVersion | quote }}
app.kubernetes.io/managed-by: {{ .Release.Service }}
{{- end }}

{{- define "foundry.selectorLabels" -}}
app.kubernetes.io/name: {{ include "foundry.name" . }}
app.kubernetes.io/instance: {{ .Release.Name }}
{{- end }}
`

	chart["templates/crds.yaml"] = GenerateCRDSchema()

	return chart
}

// GitOpsAnnotations returns standard GitOps annotations for Argo CD / Flux.
type GitOpsConfig struct {
	Enabled     bool   `json:"enabled" yaml:"enabled"`
	SyncPolicy  string `json:"syncPolicy,omitempty" yaml:"syncPolicy,omitempty"` // auto, manual
	PrunePolicy string `json:"prunePolicy,omitempty" yaml:"prunePolicy,omitempty"`
	Repository  string `json:"repository,omitempty" yaml:"repository,omitempty"`
	Path        string `json:"path,omitempty" yaml:"path,omitempty"`
	Branch      string `json:"branch,omitempty" yaml:"branch,omitempty"`
}

// GenerateArgoCDApp generates an Argo CD Application manifest.
func GenerateArgoCDApp(config GitOpsConfig, namespace, clusterName string) string {
	repo := config.Repository
	if repo == "" {
		repo = "https://github.com/foundry-ai/foundry"
	}
	path := config.Path
	if path == "" {
		path = "deploy/helm"
	}
	branch := config.Branch
	if branch == "" {
		branch = "main"
	}

	var sb strings.Builder
	sb.WriteString(fmt.Sprintf(`apiVersion: argoproj.io/v1alpha1
kind: Application
metadata:
  name: %s
  namespace: argocd
  annotations:
    argocd.argoproj.io/manifest-generate-paths: .
spec:
  project: default
  source:
    repoURL: %s
    targetRevision: %s
    path: %s
    helm:
      releaseName: %s
  destination:
    server: https://kubernetes.default.svc
    namespace: %s
  syncPolicy:
`, clusterName, repo, branch, path, clusterName, namespace))

	if config.SyncPolicy == "auto" {
		sb.WriteString(`    automated:
      prune: true
      selfHeal: true
    syncOptions:
      - CreateNamespace=true
`)
	}

	return sb.String()
}

// GenerateFluxKustomization generates a Flux Kustomization manifest.
func GenerateFluxKustomization(config GitOpsConfig, namespace, name string) string {
	return fmt.Sprintf(`apiVersion: kustomize.toolkit.fluxcd.io/v1
kind: Kustomization
metadata:
  name: %s
  namespace: flux-system
spec:
  interval: 5m
  path: %s
  prune: true
  sourceRef:
    kind: GitRepository
    name: foundry
  targetNamespace: %s
  healthChecks:
    - apiVersion: apps/v1
      kind: Deployment
      name: %s
      namespace: %s
`, name, config.Path, namespace, name, namespace)
}
