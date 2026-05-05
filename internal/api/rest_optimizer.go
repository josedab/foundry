package api

import (
	"encoding/json"
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/foundry-ai/foundry/internal/optimizer"
)

// analyzeWorkflowOptimizer runs a full optimization analysis on a workflow.
func (s *RESTServer) analyzeWorkflowOptimizer(w http.ResponseWriter, r *http.Request) {
	workflowID := chi.URLParam(r, "workflowId")
	if workflowID == "" {
		writeError(w, r, http.StatusBadRequest, "workflowId is required")
		return
	}
	result, err := s.optimizer.Analyze(r.Context(), workflowID)
	if err != nil {
		s.writeInternalError(w, r, "optimization analysis failed", err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

// dryRunOptimizer simulates applying suggestions without making changes.
func (s *RESTServer) dryRunOptimizer(w http.ResponseWriter, r *http.Request) {
	workflowID := chi.URLParam(r, "workflowId")
	if workflowID == "" {
		writeError(w, r, http.StatusBadRequest, "workflowId is required")
		return
	}
	result, err := s.autoTuner.DryRun(r.Context(), workflowID)
	if err != nil {
		s.writeInternalError(w, r, "dry run failed", err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

// applyOptimizer applies specific suggestions or auto-applies above a confidence threshold.
func (s *RESTServer) applyOptimizer(w http.ResponseWriter, r *http.Request) {
	workflowID := chi.URLParam(r, "workflowId")
	if workflowID == "" {
		writeError(w, r, http.StatusBadRequest, "workflowId is required")
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, maxBodySize)
	var req struct {
		SuggestionIDs []string `json:"suggestion_ids"`
		MinConfidence *float64 `json:"min_confidence"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, r, http.StatusBadRequest, "invalid request body")
		return
	}

	var result interface{}
	var err error

	if req.MinConfidence != nil {
		result, err = s.autoTuner.AutoApply(r.Context(), workflowID, *req.MinConfidence)
	} else if len(req.SuggestionIDs) > 0 {
		result, err = s.autoTuner.Apply(r.Context(), workflowID, req.SuggestionIDs)
	} else {
		writeError(w, r, http.StatusBadRequest, "either suggestion_ids or min_confidence is required")
		return
	}

	if err != nil {
		s.writeInternalError(w, r, "apply failed", err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

// autoApplyOptimizer auto-applies all confident suggestions.
func (s *RESTServer) autoApplyOptimizer(w http.ResponseWriter, r *http.Request) {
	workflowID := chi.URLParam(r, "workflowId")
	if workflowID == "" {
		writeError(w, r, http.StatusBadRequest, "workflowId is required")
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, maxBodySize)
	var req struct {
		MinConfidence float64 `json:"min_confidence"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, r, http.StatusBadRequest, "invalid request body")
		return
	}
	if req.MinConfidence <= 0 || req.MinConfidence > 1.0 {
		req.MinConfidence = 0.8
	}

	result, err := s.autoTuner.AutoApply(r.Context(), workflowID, req.MinConfidence)
	if err != nil {
		s.writeInternalError(w, r, "auto-apply failed", err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

// recordOptimizerFeedback records the outcome of a previously applied suggestion.
func (s *RESTServer) recordOptimizerFeedback(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxBodySize)
	var req struct {
		SuggestionID string  `json:"suggestion_id"`
		ActualSaving float64 `json:"actual_saving"`
		Success      bool    `json:"success"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, r, http.StatusBadRequest, "invalid request body")
		return
	}
	if req.SuggestionID == "" {
		writeError(w, r, http.StatusBadRequest, "suggestion_id is required")
		return
	}
	s.autoTuner.Feedback().RecordOutcome(req.SuggestionID, req.ActualSaving, req.Success)
	writeJSON(w, http.StatusOK, map[string]string{"status": "recorded"})
}

// getOptimizerEffectiveness returns an effectiveness report.
func (s *RESTServer) getOptimizerEffectiveness(w http.ResponseWriter, r *http.Request) {
	report := s.autoTuner.Feedback().GetEffectiveness()
	writeJSON(w, http.StatusOK, report)
}

// getOptimizerProfiles returns model profiles for a step.
func (s *RESTServer) getOptimizerProfiles(w http.ResponseWriter, r *http.Request) {
	stepID := chi.URLParam(r, "stepId")
	if stepID == "" {
		writeError(w, r, http.StatusBadRequest, "stepId is required")
		return
	}
	profiles := s.adaptiveOptimizer.Learner().ProfilesForStep(stepID)
	if profiles == nil {
		profiles = []optimizer.ModelProfile{}
	}
	writeJSON(w, http.StatusOK, profiles)
}

// getOptimizerDecisions returns routing decision history.
func (s *RESTServer) getOptimizerDecisions(w http.ResponseWriter, r *http.Request) {
	decisions := s.adaptiveOptimizer.Router().Decisions()
	if decisions == nil {
		decisions = []optimizer.RoutingDecision{}
	}
	writeJSON(w, http.StatusOK, decisions)
}
