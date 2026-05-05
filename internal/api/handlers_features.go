package api

import (
	"encoding/json"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/foundry-ai/foundry/internal/cloud"
	"github.com/foundry-ai/foundry/internal/composition"
	"github.com/foundry-ai/foundry/internal/eval"
	"github.com/foundry-ai/foundry/internal/gitops"
	"github.com/foundry-ai/foundry/internal/importbridge"
	"github.com/foundry-ai/foundry/internal/migrate"
	"github.com/foundry-ai/foundry/internal/multimodal"
	"github.com/foundry-ai/foundry/internal/optimizer"
	"github.com/foundry-ai/foundry/internal/prompt"
	"github.com/foundry-ai/foundry/internal/webhooks"
)

// --- 1. Temporal Migration ---

// migrateFromTemporal converts Temporal workflow definitions to Foundry format.
func (s *RESTServer) migrateFromTemporal(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxBodySize)
	var req struct {
		Source   string `json:"source"`
		Filename string `json:"filename"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, r, http.StatusBadRequest, "invalid request body")
		return
	}
	if req.Source == "" {
		writeError(w, r, http.StatusBadRequest, "source is required")
		return
	}
	converter := migrate.NewTemporalConverter()
	result, err := converter.Convert(req.Source, req.Filename)
	if err != nil {
		s.logError(r, "temporal migration failed")
		s.writeInternalError(w, r, "migration failed", err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

// importFromFormat imports workflow definitions from an external format.
func (s *RESTServer) importFromFormat(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxBodySize)
	var req struct {
		Format     string `json:"format"`
		Definition string `json:"definition"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, r, http.StatusBadRequest, "invalid request body")
		return
	}
	if req.Format == "" || req.Definition == "" {
		writeError(w, r, http.StatusBadRequest, "format and definition are required")
		return
	}
	result, err := importbridge.Import(importbridge.SourceFormat(req.Format), []byte(req.Definition))
	if err != nil {
		s.writeInternalError(w, r, "import failed", err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

// listImportFormats returns the list of supported import formats.
func (s *RESTServer) listImportFormats(w http.ResponseWriter, r *http.Request) {
	formats := importbridge.SupportedFormats()
	writeJSON(w, http.StatusOK, map[string]interface{}{"formats": formats})
}

// getCloudUsage returns current cloud resource usage metrics.
func (s *RESTServer) getCloudUsage(w http.ResponseWriter, r *http.Request) {
	tenantID := r.URL.Query().Get("tenant_id")
	if tenantID == "" {
		writeError(w, r, http.StatusBadRequest, "tenant_id query parameter is required")
		return
	}
	usage, err := s.metering.GetCurrentUsage(r.Context(), tenantID)
	if err != nil {
		s.writeInternalError(w, r, "failed to get usage", err)
		return
	}
	writeJSON(w, http.StatusOK, usage)
}

// getCloudPlans returns available cloud subscription plans.
func (s *RESTServer) getCloudPlans(w http.ResponseWriter, r *http.Request) {
	plans := []cloud.Plan{cloud.PlanFree, cloud.PlanStarter, cloud.PlanPro, cloud.PlanEnterprise}
	result := make([]map[string]interface{}, 0, len(plans))
	for _, p := range plans {
		result = append(result, map[string]interface{}{
			"plan":   p,
			"limits": cloud.DefaultPlanLimits(p),
		})
	}
	writeJSON(w, http.StatusOK, result)
}

// --- 3. Visual Debugger ---

// getExecutionDAG returns the directed acyclic graph for an execution.
func (s *RESTServer) getExecutionDAG(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	layout, err := s.visualDebugger.BuildDAGLayout(r.Context(), id)
	if err != nil {
		s.logError(r, "failed to build DAG layout")
		s.writeInternalError(w, r, "failed to build DAG", err)
		return
	}
	writeJSON(w, http.StatusOK, layout)
}

// inspectStep returns detailed inspection data for a specific step in an execution.
func (s *RESTServer) inspectStep(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	stepID := chi.URLParam(r, "stepId")
	if stepID == "" {
		writeError(w, r, http.StatusBadRequest, "stepId is required")
		return
	}
	detail, err := s.visualDebugger.InspectStep(r.Context(), id, stepID)
	if err != nil {
		s.writeInternalError(w, r, "failed to inspect step", err)
		return
	}
	writeJSON(w, http.StatusOK, detail)
}

// createCheckpoint creates a checkpoint snapshot of the current execution state.
func (s *RESTServer) createCheckpoint(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	r.Body = http.MaxBytesReader(w, r.Body, maxBodySize)
	var req struct {
		StepID string `json:"step_id"`
		Label  string `json:"label"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, r, http.StatusBadRequest, "invalid request body")
		return
	}
	cp, err := s.visualDebugger.CreateCheckpoint(r.Context(), id, req.StepID, req.Label)
	if err != nil {
		s.writeInternalError(w, r, "failed to create checkpoint", err)
		return
	}
	writeJSON(w, http.StatusCreated, cp)
}

// --- 4. Eval Benchmarks ---

// runBenchmark starts an evaluation benchmark run.
func (s *RESTServer) runBenchmark(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxBodySize)
	var config eval.BenchmarkConfig
	if err := json.NewDecoder(r.Body).Decode(&config); err != nil {
		writeError(w, r, http.StatusBadRequest, "invalid benchmark config")
		return
	}
	bench := eval.NewBenchmark(s.llmRegistry, s.logger)
	result, err := bench.Run(r.Context(), &config)
	if err != nil {
		s.logError(r, "benchmark failed")
		s.writeInternalError(w, r, "benchmark failed", err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

// listDatasets returns available evaluation datasets.
func (s *RESTServer) listDatasets(w http.ResponseWriter, r *http.Request) {
	store := eval.NewInMemoryDatasetStore()
	datasets, err := store.List()
	if err != nil {
		s.writeInternalError(w, r, "failed to list datasets", err)
		return
	}
	writeJSON(w, http.StatusOK, datasets)
}

// getEvalHistory returns evaluation history for a specific workflow.
func (s *RESTServer) getEvalHistory(w http.ResponseWriter, r *http.Request) {
	workflowID := chi.URLParam(r, "workflowId")
	if workflowID == "" {
		writeError(w, r, http.StatusBadRequest, "workflowId is required")
		return
	}
	dashboard := eval.NewEvalDashboard(1000)
	history := dashboard.GetHistory(workflowID)
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"workflow_id": workflowID,
		"records":     history,
		"count":       len(history),
	})
}

// --- 5. Composition ---

// resolveTemplate resolves a parameterized workflow template with provided values.
func (s *RESTServer) resolveTemplate(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxBodySize)
	var req struct {
		Template string                 `json:"template"`
		Params   map[string]interface{} `json:"params"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, r, http.StatusBadRequest, "invalid request body")
		return
	}
	if req.Template == "" {
		writeError(w, r, http.StatusBadRequest, "template name is required")
		return
	}
	store := composition.NewInMemoryComponentStore()
	registry := composition.NewRegistry(store, s.logger)
	engine := composition.NewTemplateEngine(registry, s.logger)
	instance, err := engine.Instantiate(r.Context(), req.Template, req.Params)
	if err != nil {
		s.writeInternalError(w, r, "template resolution failed", err)
		return
	}
	writeJSON(w, http.StatusOK, instance)
}

// listStepLibrary returns the built-in step template library.
func (s *RESTServer) listStepLibrary(w http.ResponseWriter, r *http.Request) {
	entries := s.compositionLib.List(nil)
	writeJSON(w, http.StatusOK, entries)
}

// --- 6. Multi-Modal ---

// detectModality detects the modality of input data (text, image, audio, video).
func (s *RESTServer) detectModality(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxBodySize)
	var req struct {
		Input string `json:"input"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, r, http.StatusBadRequest, "invalid request body")
		return
	}
	modality := multimodal.DetectModality([]byte(req.Input))
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"modality": modality,
		"input":    req.Input,
	})
}

// listMultimodalProviders returns available multimodal inference providers.
func (s *RESTServer) listMultimodalProviders(w http.ResponseWriter, r *http.Request) {
	registry := multimodal.NewMediaRegistry(s.logger)
	providers := registry.Providers()
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"providers": providers,
	})
}

// --- 7. Prompt IDE ---

// previewPrompt renders a prompt template with sample variables.
func (s *RESTServer) previewPrompt(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxBodySize)
	var req struct {
		Content   string            `json:"content"`
		Model     string            `json:"model"`
		Variables map[string]string `json:"variables,omitempty"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, r, http.StatusBadRequest, "invalid request body")
		return
	}
	if req.Content == "" {
		writeError(w, r, http.StatusBadRequest, "content is required")
		return
	}
	previewReq := prompt.PreviewRequest{
		Content:   req.Content,
		Model:     req.Model,
		Variables: req.Variables,
	}
	result, err := s.promptIDE.PreviewPrompt(previewReq)
	if err != nil {
		s.writeInternalError(w, r, "prompt preview failed", err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

// lintPrompt validates a prompt template for common issues.
func (s *RESTServer) lintPrompt(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxBodySize)
	var req struct {
		Content string `json:"content"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, r, http.StatusBadRequest, "invalid request body")
		return
	}
	if req.Content == "" {
		writeError(w, r, http.StatusBadRequest, "content is required")
		return
	}
	result := s.promptIDE.LintPrompt(req.Content)
	writeJSON(w, http.StatusOK, result)
}

// listPromptTemplates returns all registered prompt templates.
func (s *RESTServer) listPromptTemplates(w http.ResponseWriter, r *http.Request) {
	registry := s.promptIDE.GetRegistry()
	names := registry.ListTemplates()
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"templates": names,
		"count":     len(names),
	})
}

// --- 8. Adaptive Optimizer ---

// getOptimizerSavings returns cumulative cost savings from optimizer recommendations.
func (s *RESTServer) getOptimizerSavings(w http.ResponseWriter, r *http.Request) {
	report := s.adaptiveOptimizer.GenerateReport()
	writeJSON(w, http.StatusOK, report)
}

// routeOptimizer routes an inference request through the cost-aware optimizer.
func (s *RESTServer) routeOptimizer(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxBodySize)
	var req struct {
		StepID        string                    `json:"step_id"`
		CurrentModel  string                    `json:"current_model"`
		Strategy      optimizer.RoutingStrategy `json:"strategy"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, r, http.StatusBadRequest, "invalid request body")
		return
	}
	if req.StepID == "" || req.CurrentModel == "" {
		writeError(w, r, http.StatusBadRequest, "step_id and current_model are required")
		return
	}
	decision, err := s.adaptiveOptimizer.Recommend(req.StepID, req.CurrentModel)
	if err != nil {
		s.writeInternalError(w, r, "routing decision failed", err)
		return
	}
	writeJSON(w, http.StatusOK, decision)
}

// --- 9. GitOps ---

// listGitOpsRepos returns all configured GitOps repositories.
func (s *RESTServer) listGitOpsRepos(w http.ResponseWriter, r *http.Request) {
	repos := s.gitopsController.ListRepos(r.Context())
	writeJSON(w, http.StatusOK, repos)
}

// addGitOpsRepo registers a new GitOps repository for workflow auto-deployment.
func (s *RESTServer) addGitOpsRepo(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxBodySize)
	var req struct {
		URL    string `json:"url"`
		Branch string `json:"branch"`
		Path   string `json:"path"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, r, http.StatusBadRequest, "invalid request body")
		return
	}
	if req.URL == "" {
		writeError(w, r, http.StatusBadRequest, "url is required")
		return
	}
	if req.Branch == "" {
		req.Branch = "main"
	}
	if req.Path == "" {
		req.Path = "."
	}
	config := gitops.RepoConfig{
		URL:      req.URL,
		Branch:   req.Branch,
		Path:     req.Path,
		Interval: 30 * time.Second,
	}
	state, err := s.gitopsController.AddRepo(r.Context(), config)
	if err != nil {
		s.writeInternalError(w, r, "failed to add repo", err)
		return
	}
	writeJSON(w, http.StatusCreated, state)
}

// --- 10. Event Mesh ---

// createTopic creates a new event topic for pub/sub messaging.
func (s *RESTServer) createTopic(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxBodySize)
	var req struct {
		Name       string `json:"name"`
		SchemaName string `json:"schema_name"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, r, http.StatusBadRequest, "invalid request body")
		return
	}
	if req.Name == "" {
		writeError(w, r, http.StatusBadRequest, "topic name is required")
		return
	}
	if err := s.eventMesh.CreateTopic(req.Name, req.SchemaName); err != nil {
		s.writeInternalError(w, r, "failed to create topic", err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]string{"name": req.Name, "status": "created"})
}

// listTopics returns all registered event topics.
func (s *RESTServer) listTopics(w http.ResponseWriter, r *http.Request) {
	topics := s.eventMesh.ListTopics()
	writeJSON(w, http.StatusOK, map[string]interface{}{"topics": topics})
}

// publishToTopic publishes an event payload to a named topic.
func (s *RESTServer) publishToTopic(w http.ResponseWriter, r *http.Request) {
	name := chi.URLParam(r, "name")
	if name == "" {
		writeError(w, r, http.StatusBadRequest, "topic name is required")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxBodySize)
	var req struct {
		EventType string          `json:"event_type"`
		Data      json.RawMessage `json:"data"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, r, http.StatusBadRequest, "invalid request body")
		return
	}
	if err := s.eventMesh.Publish(name, req.EventType, req.Data); err != nil {
		s.writeInternalError(w, r, "failed to publish event", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "published", "topic": name})
}

// --- Inbound Webhooks ---

// handleInboundWebhook processes an incoming webhook request.
func (s *RESTServer) handleInboundWebhook(w http.ResponseWriter, r *http.Request) {
	path := chi.URLParam(r, "*")
	if path == "" {
		writeError(w, r, http.StatusBadRequest, "webhook path is required")
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, maxBodySize)
	var payload json.RawMessage
	if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
		writeError(w, r, http.StatusBadRequest, "invalid request body")
		return
	}

	headers := make(map[string]string)
	for k, v := range r.Header {
		if len(v) > 0 {
			headers[k] = v[0]
		}
	}

	result, err := s.webhookInbound.HandleRequest(r.Context(), "/"+path, payload, headers, r.RemoteAddr)
	if err != nil {
		s.writeInternalError(w, r, "webhook processing failed", err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

// createInboundEndpoint registers a new inbound webhook endpoint.
func (s *RESTServer) createInboundEndpoint(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxBodySize)
	var req struct {
		Path           string `json:"path"`
		TargetWorkflow string `json:"target_workflow"`
		AuthType       string `json:"auth_type"`
		Secret         string `json:"secret"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, r, http.StatusBadRequest, "invalid request body")
		return
	}
	if req.Path == "" || req.TargetWorkflow == "" {
		writeError(w, r, http.StatusBadRequest, "path and target_workflow are required")
		return
	}

	ep, err := s.webhookInbound.CreateEndpoint(req.Path, req.TargetWorkflow, webhooks.InboundAuth(req.AuthType), req.Secret)
	if err != nil {
		s.writeInternalError(w, r, "failed to create endpoint", err)
		return
	}
	writeJSON(w, http.StatusCreated, ep)
}

// listInboundEndpoints returns all registered inbound webhook endpoints.
func (s *RESTServer) listInboundEndpoints(w http.ResponseWriter, r *http.Request) {
	endpoints := s.webhookInbound.ListEndpoints()
	writeJSON(w, http.StatusOK, map[string]interface{}{"endpoints": endpoints})
}
