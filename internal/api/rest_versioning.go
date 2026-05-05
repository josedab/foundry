package api

import (
	"encoding/json"
	"log/slog"
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/foundry-ai/foundry/internal/parser"
	"github.com/foundry-ai/foundry/internal/versioning"
)

// ── Store a new workflow version ─────────────────────────────────────────────

// storeVersion stores a new immutable workflow version.
func (s *RESTServer) storeVersion(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxBodySize)
	var req struct {
		Name       string `json:"name"`
		Version    string `json:"version"`
		Definition string `json:"definition"` // YAML
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, r, http.StatusBadRequest, "invalid request body")
		return
	}
	if req.Name == "" || req.Version == "" || req.Definition == "" {
		writeError(w, r, http.StatusBadRequest, "name, version, and definition are required")
		return
	}

	wf, err := parser.Parse([]byte(req.Definition))
	if err != nil {
		writeError(w, r, http.StatusBadRequest, "invalid workflow definition: "+err.Error())
		return
	}
	wf.Name = req.Name
	wf.Version = req.Version

	if err := s.versionStore.Store(wf); err != nil {
		s.logError(r, "failed to store version", slog.String("error", err.Error()))
		writeError(w, r, http.StatusConflict, "version already exists or could not be stored")
		return
	}
	writeJSON(w, http.StatusCreated, wf)
}

// ── List versions ────────────────────────────────────────────────────────────

// listVersions returns all versions of a named workflow.
func (s *RESTServer) listVersions(w http.ResponseWriter, r *http.Request) {
	name := chi.URLParam(r, "name")
	versions := s.versionStore.ListVersions(name)
	writeJSON(w, http.StatusOK, versions)
}

// ── Get specific version ─────────────────────────────────────────────────────

// getVersion returns a specific version of a named workflow.
func (s *RESTServer) getVersion(w http.ResponseWriter, r *http.Request) {
	name := chi.URLParam(r, "name")
	version := chi.URLParam(r, "version")
	wf, err := s.versionStore.GetVersion(name, version)
	if err != nil {
		writeError(w, r, http.StatusNotFound, "version not found")
		return
	}
	writeJSON(w, http.StatusOK, wf)
}

// ── Get latest version ───────────────────────────────────────────────────────

// getLatestVersion returns the latest version of a named workflow.
func (s *RESTServer) getLatestVersion(w http.ResponseWriter, r *http.Request) {
	name := chi.URLParam(r, "name")
	wf, err := s.versionStore.LatestVersion(name)
	if err != nil {
		writeError(w, r, http.StatusNotFound, "no versions found")
		return
	}
	writeJSON(w, http.StatusOK, wf)
}

// ── Canary config CRUD ───────────────────────────────────────────────────────

// setCanary configures a canary version for gradual traffic shifting.
func (s *RESTServer) setCanary(w http.ResponseWriter, r *http.Request) {
	name := chi.URLParam(r, "name")
	r.Body = http.MaxBytesReader(w, r.Body, maxBodySize)
	var cfg versioning.CanaryConfig
	if err := json.NewDecoder(r.Body).Decode(&cfg); err != nil {
		writeError(w, r, http.StatusBadRequest, "invalid request body")
		return
	}
	if err := s.versionStore.SetCanary(name, &cfg); err != nil {
		writeError(w, r, http.StatusBadRequest, "invalid canary configuration")
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"success": true})
}

// removeCanary removes the canary configuration for a workflow.
func (s *RESTServer) removeCanary(w http.ResponseWriter, r *http.Request) {
	name := chi.URLParam(r, "name")
	s.versionStore.RemoveCanary(name)
	writeJSON(w, http.StatusOK, map[string]bool{"success": true})
}

// getCanary returns the current canary configuration.
func (s *RESTServer) getCanary(w http.ResponseWriter, r *http.Request) {
	name := chi.URLParam(r, "name")
	cfg := s.versionStore.GetCanary(name)
	if cfg == nil {
		writeError(w, r, http.StatusNotFound, "no canary configured for "+name)
		return
	}
	writeJSON(w, http.StatusOK, cfg)
}

// ── Canary policy ────────────────────────────────────────────────────────────

// setCanaryPolicy sets the promotion policy for canary deployments.
func (s *RESTServer) setCanaryPolicy(w http.ResponseWriter, r *http.Request) {
	name := chi.URLParam(r, "name")
	r.Body = http.MaxBytesReader(w, r.Body, maxBodySize)
	var policy versioning.CanaryPolicy
	if err := json.NewDecoder(r.Body).Decode(&policy); err != nil {
		writeError(w, r, http.StatusBadRequest, "invalid request body")
		return
	}
	s.healthMonitor.SetPolicy(name, &policy)
	writeJSON(w, http.StatusOK, map[string]bool{"success": true})
}

// ── Gradual rollout ──────────────────────────────────────────────────────────

// startRollout initiates a progressive rollout of a new version.
func (s *RESTServer) startRollout(w http.ResponseWriter, r *http.Request) {
	name := chi.URLParam(r, "name")
	r.Body = http.MaxBytesReader(w, r.Body, maxBodySize)
	var req struct {
		NewVersion    string                   `json:"new_version"`
		StableVersion string                   `json:"stable_version"`
		Policy        *versioning.CanaryPolicy `json:"policy,omitempty"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, r, http.StatusBadRequest, "invalid request body")
		return
	}
	if req.NewVersion == "" || req.StableVersion == "" {
		writeError(w, r, http.StatusBadRequest, "new_version and stable_version are required")
		return
	}

	plan, err := s.gradualRollout.StartRollout(name, req.NewVersion, req.StableVersion, req.Policy)
	if err != nil {
		s.logError(r, "failed to start rollout", slog.String("error", err.Error()))
		s.writeInternalError(w, r, "failed to start rollout", err)
		return
	}
	writeJSON(w, http.StatusCreated, plan)
}

// advanceRollout advances a rollout to the next stage.
func (s *RESTServer) advanceRollout(w http.ResponseWriter, r *http.Request) {
	name := chi.URLParam(r, "name")
	plan, err := s.gradualRollout.AdvanceStage(name)
	if err != nil {
		writeError(w, r, http.StatusBadRequest, "failed to advance rollout stage")
		return
	}
	writeJSON(w, http.StatusOK, plan)
}

// ── Version metrics ──────────────────────────────────────────────────────────

// getVersionMetrics returns performance metrics for a workflow version.
func (s *RESTServer) getVersionMetrics(w http.ResponseWriter, r *http.Request) {
	name := chi.URLParam(r, "name")
	metrics := s.versionStore.CompareVersions(name)
	writeJSON(w, http.StatusOK, metrics)
}

// ── Manual rollback ──────────────────────────────────────────────────────────

// rollbackVersion rolls back to a previous workflow version.
func (s *RESTServer) rollbackVersion(w http.ResponseWriter, r *http.Request) {
	name := chi.URLParam(r, "name")
	r.Body = http.MaxBytesReader(w, r.Body, maxBodySize)
	var req struct {
		Version string `json:"version"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, r, http.StatusBadRequest, "invalid request body")
		return
	}
	if req.Version == "" {
		writeError(w, r, http.StatusBadRequest, "version is required")
		return
	}
	if err := s.versionStore.Rollback(name, req.Version); err != nil {
		writeError(w, r, http.StatusNotFound, "rollback target version not found")
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"success": true})
}

// ── Rollback history ─────────────────────────────────────────────────────────

// getRollbackHistory returns the history of version rollbacks.
func (s *RESTServer) getRollbackHistory(w http.ResponseWriter, r *http.Request) {
	history := s.healthMonitor.GetRollbackHistory()
	writeJSON(w, http.StatusOK, history)
}

// ── Route a request via header routing ───────────────────────────────────────

// routeVersion sets custom routing rules for version traffic.
func (s *RESTServer) routeVersion(w http.ResponseWriter, r *http.Request) {
	name := chi.URLParam(r, "name")
	workflowID, err := s.headerRouter.RouteWithHeaders(name, r.Header)
	if err != nil {
		writeError(w, r, http.StatusNotFound, "no matching version route")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"workflow_id": workflowID})
}
