package api

import (
	"encoding/json"
	"net/http"
)

// handleGetCacheStats returns cache statistics.
func (s *RESTServer) handleGetCacheStats(w http.ResponseWriter, r *http.Request) {
	if s.semanticCache == nil {
		writeError(w, r, http.StatusServiceUnavailable, "semantic cache not initialized")
		return
	}
	writeJSON(w, http.StatusOK, s.semanticCache.GetStats())
}

// handleInvalidateCache invalidates cache entries by key or model.
func (s *RESTServer) handleInvalidateCache(w http.ResponseWriter, r *http.Request) {
	if s.semanticCache == nil {
		writeError(w, r, http.StatusServiceUnavailable, "semantic cache not initialized")
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, maxBodySize)
	var req struct {
		Key   string `json:"key"`
		Model string `json:"model"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, r, http.StatusBadRequest, "invalid request body")
		return
	}

	if req.Key != "" {
		s.semanticCache.Invalidate(req.Key)
	}
	if req.Model != "" {
		s.semanticCache.InvalidateByModel(req.Model)
	}

	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

// handleClearCache clears all cache entries.
func (s *RESTServer) handleClearCache(w http.ResponseWriter, r *http.Request) {
	if s.semanticCache == nil {
		writeError(w, r, http.StatusServiceUnavailable, "semantic cache not initialized")
		return
	}
	s.semanticCache.Clear()
	writeJSON(w, http.StatusOK, map[string]string{"status": "cleared"})
}

// handleGetCacheConfig returns the current cache configuration.
func (s *RESTServer) handleGetCacheConfig(w http.ResponseWriter, r *http.Request) {
	if s.semanticCache == nil {
		writeError(w, r, http.StatusServiceUnavailable, "semantic cache not initialized")
		return
	}
	cfg := s.semanticCache.Config()
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"similarity_threshold": cfg.SimilarityThreshold,
		"ttl_seconds":          int(cfg.DefaultTTL.Seconds()),
		"max_entries":          cfg.MaxEntries,
		"enabled":              cfg.Enabled,
	})
}

// handleUpdateCacheConfig updates mutable cache configuration fields.
func (s *RESTServer) handleUpdateCacheConfig(w http.ResponseWriter, r *http.Request) {
	if s.semanticCache == nil {
		writeError(w, r, http.StatusServiceUnavailable, "semantic cache not initialized")
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, maxBodySize)
	var req struct {
		SimilarityThreshold *float64 `json:"similarity_threshold"`
		TTLSeconds          *int     `json:"ttl_seconds"`
		Enabled             *bool    `json:"enabled"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, r, http.StatusBadRequest, "invalid request body")
		return
	}

	s.semanticCache.UpdateConfig(req.SimilarityThreshold, req.TTLSeconds, req.Enabled)

	cfg := s.semanticCache.Config()
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"similarity_threshold": cfg.SimilarityThreshold,
		"ttl_seconds":          int(cfg.DefaultTTL.Seconds()),
		"max_entries":          cfg.MaxEntries,
		"enabled":              cfg.Enabled,
	})
}
