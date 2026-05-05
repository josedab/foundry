package api

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"

	"github.com/foundry-ai/foundry/internal/marketplace"
)

// --- Marketplace REST API handlers ---

// publishTemplate publishes a workflow template to the marketplace.
func (s *RESTServer) publishTemplate(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxBodySize)
	var req struct {
		Name        string            `json:"name"`
		Version     string            `json:"version"`
		Description string            `json:"description"`
		Author      string            `json:"author"`
		Category    string            `json:"category"`
		Tags        []string          `json:"tags"`
		Definition  string            `json:"definition"`
		Readme      string            `json:"readme"`
		Metadata    map[string]string `json:"metadata"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, r, http.StatusBadRequest, "invalid request body")
		return
	}
	if req.Name == "" {
		writeError(w, r, http.StatusBadRequest, "name is required")
		return
	}
	if req.Definition == "" {
		writeError(w, r, http.StatusBadRequest, "definition is required")
		return
	}

	manifest := marketplace.Manifest{
		Name:        req.Name,
		Version:     req.Version,
		Description: req.Description,
		Author:      req.Author,
		Category:    req.Category,
		Tags:        req.Tags,
		Readme:      req.Readme,
		Metadata:    req.Metadata,
	}

	tmpl, err := s.marketplaceRegistry.Publish(r.Context(), manifest, req.Definition)
	if err != nil {
		s.logError(r, "failed to publish template")
		s.writeInternalError(w, r, "failed to publish template", err)
		return
	}
	writeJSON(w, http.StatusCreated, tmpl)
}

// searchMarketplace searches marketplace templates by query and filters.
func (s *RESTServer) searchMarketplace(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	limit, offset := parsePagination(r)

	var tags []string
	if t := q.Get("tags"); t != "" {
		tags = strings.Split(t, ",")
	}

	filter := marketplace.Filter{
		Query:    q.Get("q"),
		Category: q.Get("category"),
		Tags:     tags,
		Author:   q.Get("author"),
		SortBy:   q.Get("sort"),
		Limit:    limit,
		Offset:   offset,
	}

	templates, err := s.marketplaceRegistry.Search(r.Context(), filter)
	if err != nil {
		s.logError(r, "marketplace search failed")
		s.writeInternalError(w, r, "search failed", err)
		return
	}
	writeJSON(w, http.StatusOK, templates)
}

// getMarketplaceTemplate returns a marketplace template by ID.
func (s *RESTServer) getMarketplaceTemplate(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if id == "" {
		writeError(w, r, http.StatusBadRequest, "template ID is required")
		return
	}

	tmpl, err := s.marketplaceRegistry.Get(r.Context(), id)
	if err != nil {
		writeError(w, r, http.StatusNotFound, "template not found")
		return
	}
	writeJSON(w, http.StatusOK, tmpl)
}

// installMarketplaceTemplate installs a marketplace template locally.
func (s *RESTServer) installMarketplaceTemplate(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if id == "" {
		writeError(w, r, http.StatusBadRequest, "template ID is required")
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, maxBodySize)
	var req struct {
		OutputPath string `json:"output_path"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil && err != io.EOF {
		writeError(w, r, http.StatusBadRequest, "invalid request body")
		return
	}

	if err := s.marketplaceRegistry.Deploy(r.Context(), id, req.OutputPath); err != nil {
		s.logError(r, "failed to install template")
		s.writeInternalError(w, r, "failed to install template", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"success":     true,
		"template_id": id,
		"message":     "template installed successfully",
	})
}

// deleteMarketplaceTemplate removes a template from the marketplace.
func (s *RESTServer) deleteMarketplaceTemplate(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if id == "" {
		writeError(w, r, http.StatusBadRequest, "template ID is required")
		return
	}

	if err := s.marketplaceRegistry.Delete(r.Context(), id); err != nil {
		writeError(w, r, http.StatusNotFound, "template not found")
		return
	}

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"success":     true,
		"template_id": id,
		"message":     "template deleted",
	})
}

// addTemplateReview adds a review to a marketplace template.
func (s *RESTServer) addTemplateReview(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if id == "" {
		writeError(w, r, http.StatusBadRequest, "template ID is required")
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, maxBodySize)
	var req struct {
		UserID  string  `json:"user_id"`
		Rating  float64 `json:"rating"`
		Comment string  `json:"comment"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, r, http.StatusBadRequest, "invalid request body")
		return
	}
	if req.UserID == "" {
		writeError(w, r, http.StatusBadRequest, "user_id is required")
		return
	}

	review, err := s.communityHub.AddReview(r.Context(), id, req.UserID, req.Rating, req.Comment)
	if err != nil {
		writeError(w, r, http.StatusBadRequest, "failed to add review")
		return
	}
	writeJSON(w, http.StatusCreated, review)
}

// getTemplateReviews returns reviews for a marketplace template.
func (s *RESTServer) getTemplateReviews(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if id == "" {
		writeError(w, r, http.StatusBadRequest, "template ID is required")
		return
	}

	reviews := s.communityHub.GetReviews(r.Context(), id)
	writeJSON(w, http.StatusOK, reviews)
}

// forkMarketplaceTemplate creates a personal copy of a marketplace template.
func (s *RESTServer) forkMarketplaceTemplate(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if id == "" {
		writeError(w, r, http.StatusBadRequest, "template ID is required")
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, maxBodySize)
	var req struct {
		UserID  string `json:"user_id"`
		NewName string `json:"new_name"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, r, http.StatusBadRequest, "invalid request body")
		return
	}
	if req.UserID == "" {
		writeError(w, r, http.StatusBadRequest, "user_id is required")
		return
	}

	forked, err := s.communityHub.ForkTemplate(r.Context(), id, req.UserID, req.NewName)
	if err != nil {
		writeError(w, r, http.StatusBadRequest, "failed to fork template")
		return
	}
	writeJSON(w, http.StatusCreated, forked)
}

// getTemplateStats returns download and usage statistics for a template.
func (s *RESTServer) getTemplateStats(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if id == "" {
		writeError(w, r, http.StatusBadRequest, "template ID is required")
		return
	}

	stats, err := s.communityHub.GetUsageStats(r.Context(), id)
	if err != nil {
		writeError(w, r, http.StatusNotFound, "template not found")
		return
	}
	writeJSON(w, http.StatusOK, stats)
}

// getMarketplaceTrending returns currently trending marketplace templates.
func (s *RESTServer) getMarketplaceTrending(w http.ResponseWriter, r *http.Request) {
	limit, _ := parsePagination(r)
	templates, err := s.communityHub.Trending(r.Context(), limit)
	if err != nil {
		s.logError(r, "failed to get trending templates")
		s.writeInternalError(w, r, "failed to get trending", err)
		return
	}
	writeJSON(w, http.StatusOK, templates)
}

// listMarketplaceCategories returns available marketplace categories.
func (s *RESTServer) listMarketplaceCategories(w http.ResponseWriter, r *http.Request) {
	categories := []map[string]string{
		{"id": marketplace.CategoryAI, "name": "AI"},
		{"id": marketplace.CategoryDataPipeline, "name": "Data Pipeline"},
		{"id": marketplace.CategoryAutomation, "name": "Automation"},
		{"id": marketplace.CategoryDevOps, "name": "DevOps"},
		{"id": marketplace.CategoryContentGen, "name": "Content Generation"},
		{"id": marketplace.CategoryAnalytics, "name": "Analytics"},
		{"id": marketplace.CategoryAgents, "name": "Agents"},
		{"id": marketplace.CategoryCustom, "name": "Custom"},
	}
	writeJSON(w, http.StatusOK, categories)
}

// listMarketplaceBuiltin returns built-in marketplace templates.
func (s *RESTServer) listMarketplaceBuiltin(w http.ResponseWriter, r *http.Request) {
	builtins := marketplace.BuiltinTemplates()
	writeJSON(w, http.StatusOK, builtins)
}
