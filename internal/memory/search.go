package memory

import (
	"context"
	"encoding/json"
	"log/slog"
	"math"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"
)

// WorkflowIndex is the semantic search index for workflow definitions.
type WorkflowIndex struct {
	mu       sync.RWMutex
	entries  []IndexEntry
	provider MemoryProvider
	logger   *slog.Logger
}

// IndexEntry represents an indexed workflow.
type IndexEntry struct {
	WorkflowID  string            `json:"workflow_id"`
	Name        string            `json:"name"`
	Description string            `json:"description"`
	Version     string            `json:"version"`
	Author      string            `json:"author,omitempty"`
	Tags        []string          `json:"tags,omitempty"`
	StepTypes   []string          `json:"step_types"`
	StepCount   int               `json:"step_count"`
	Handlers    []string          `json:"handlers"`
	CostBudget  float64           `json:"cost_budget"`
	Embedding   []float64         `json:"embedding,omitempty"`
	Content     string            `json:"content"` // combined text for search
	IndexedAt   time.Time         `json:"indexed_at"`
	Metadata    map[string]string `json:"metadata,omitempty"`
}

// SearchRequest defines a natural language search query.
type SearchRequest struct {
	Query      string            `json:"query"`
	Filters    SearchFilters     `json:"filters,omitempty"`
	Limit      int               `json:"limit,omitempty"`
	Offset     int               `json:"offset,omitempty"`
}

// SearchFilters allow filtering search results.
type SearchFilters struct {
	StepTypes  []string `json:"step_types,omitempty"`
	Handlers   []string `json:"handlers,omitempty"`
	Author     string   `json:"author,omitempty"`
	Tags       []string `json:"tags,omitempty"`
	MinCost    float64  `json:"min_cost,omitempty"`
	MaxCost    float64  `json:"max_cost,omitempty"`
	MinSteps   int      `json:"min_steps,omitempty"`
	MaxSteps   int      `json:"max_steps,omitempty"`
}

// SearchResult holds a search result with relevance score.
type WorkflowSearchResult struct {
	Entry     IndexEntry `json:"entry"`
	Score     float64    `json:"score"`
	Highlight string     `json:"highlight,omitempty"`
}

// SearchResponse is the API response for search queries.
type SearchResponse struct {
	Query        string                  `json:"query"`
	Results      []WorkflowSearchResult  `json:"results"`
	TotalCount   int                     `json:"total_count"`
	Suggestions  []string                `json:"suggestions,omitempty"`
	SearchTimeMs float64                 `json:"search_time_ms"`
}

// NewWorkflowIndex creates a new workflow search index.
func NewWorkflowIndex(provider MemoryProvider, logger *slog.Logger) *WorkflowIndex {
	return &WorkflowIndex{
		provider: provider,
		logger:   logger,
	}
}

// IndexWorkflow adds a workflow to the search index.
func (wi *WorkflowIndex) IndexWorkflow(entry IndexEntry) {
	wi.mu.Lock()
	defer wi.mu.Unlock()

	// Build combined content for text search
	var parts []string
	parts = append(parts, entry.Name, entry.Description)
	parts = append(parts, entry.Tags...)
	parts = append(parts, entry.StepTypes...)
	parts = append(parts, entry.Handlers...)
	entry.Content = strings.Join(parts, " ")
	entry.IndexedAt = time.Now().UTC()

	// Replace existing entry for same workflow
	for i, e := range wi.entries {
		if e.WorkflowID == entry.WorkflowID {
			wi.entries[i] = entry
			return
		}
	}
	wi.entries = append(wi.entries, entry)
}

// Search performs a natural language search across indexed workflows.
func (wi *WorkflowIndex) Search(_ context.Context, req SearchRequest) SearchResponse {
	start := time.Now()
	wi.mu.RLock()
	defer wi.mu.RUnlock()

	if req.Limit <= 0 {
		req.Limit = 20
	}

	query := strings.ToLower(req.Query)
	queryTerms := strings.Fields(query)

	var results []WorkflowSearchResult

	for _, entry := range wi.entries {
		// Apply filters
		if !wi.matchFilters(entry, req.Filters) {
			continue
		}

		// Score by text relevance
		score := wi.scoreEntry(entry, queryTerms)
		if score <= 0 && req.Query != "" {
			continue
		}

		highlight := wi.buildHighlight(entry, queryTerms)

		results = append(results, WorkflowSearchResult{
			Entry:     entry,
			Score:     score,
			Highlight: highlight,
		})
	}

	// Sort by score descending
	sort.Slice(results, func(i, j int) bool {
		return results[i].Score > results[j].Score
	})

	totalCount := len(results)

	// Pagination
	if req.Offset > 0 && req.Offset < len(results) {
		results = results[req.Offset:]
	}
	if req.Limit < len(results) {
		results = results[:req.Limit]
	}

	// Auto-suggestions
	suggestions := wi.generateSuggestions(queryTerms)

	return SearchResponse{
		Query:        req.Query,
		Results:      results,
		TotalCount:   totalCount,
		Suggestions:  suggestions,
		SearchTimeMs: float64(time.Since(start).Microseconds()) / 1000.0,
	}
}

func (wi *WorkflowIndex) matchFilters(entry IndexEntry, filters SearchFilters) bool {
	if len(filters.StepTypes) > 0 {
		if !hasAny(entry.StepTypes, filters.StepTypes) {
			return false
		}
	}
	if len(filters.Handlers) > 0 {
		if !hasAny(entry.Handlers, filters.Handlers) {
			return false
		}
	}
	if filters.Author != "" && entry.Author != filters.Author {
		return false
	}
	if len(filters.Tags) > 0 {
		if !hasAny(entry.Tags, filters.Tags) {
			return false
		}
	}
	if filters.MinCost > 0 && entry.CostBudget < filters.MinCost {
		return false
	}
	if filters.MaxCost > 0 && entry.CostBudget > filters.MaxCost {
		return false
	}
	if filters.MinSteps > 0 && entry.StepCount < filters.MinSteps {
		return false
	}
	if filters.MaxSteps > 0 && entry.StepCount > filters.MaxSteps {
		return false
	}
	return true
}

func (wi *WorkflowIndex) scoreEntry(entry IndexEntry, queryTerms []string) float64 {
	if len(queryTerms) == 0 {
		return 1.0 // Return all if no query
	}

	content := strings.ToLower(entry.Content)
	name := strings.ToLower(entry.Name)
	desc := strings.ToLower(entry.Description)

	score := 0.0
	for _, term := range queryTerms {
		// Name match (highest weight)
		if strings.Contains(name, term) {
			score += 3.0
		}
		// Description match
		if strings.Contains(desc, term) {
			score += 2.0
		}
		// Content match
		if strings.Contains(content, term) {
			score += 1.0
		}
		// Tag exact match
		for _, tag := range entry.Tags {
			if strings.EqualFold(tag, term) {
				score += 2.5
			}
		}
	}

	// Normalize by query length
	return score / float64(len(queryTerms))
}

func (wi *WorkflowIndex) buildHighlight(entry IndexEntry, queryTerms []string) string {
	if len(queryTerms) == 0 || entry.Description == "" {
		return entry.Description
	}
	// Simple highlighting: bold matching terms
	result := entry.Description
	for _, term := range queryTerms {
		idx := strings.Index(strings.ToLower(result), term)
		if idx >= 0 {
			matched := result[idx : idx+len(term)]
			result = result[:idx] + "**" + matched + "**" + result[idx+len(term):]
		}
	}
	// Truncate
	if len(result) > 200 {
		result = result[:200] + "..."
	}
	return result
}

func (wi *WorkflowIndex) generateSuggestions(queryTerms []string) []string {
	if len(queryTerms) == 0 {
		return nil
	}

	// Collect all tags and names for suggestions
	tagCounts := make(map[string]int)
	for _, entry := range wi.entries {
		for _, tag := range entry.Tags {
			tagCounts[strings.ToLower(tag)]++
		}
	}

	var suggestions []string
	for _, term := range queryTerms {
		for tag := range tagCounts {
			if strings.HasPrefix(tag, term) && tag != term {
				suggestions = append(suggestions, tag)
			}
		}
	}

	if len(suggestions) > 5 {
		suggestions = suggestions[:5]
	}
	return suggestions
}

// FindSimilar returns workflows similar to the given workflow.
func (wi *WorkflowIndex) FindSimilar(_ context.Context, workflowID string, limit int) []WorkflowSearchResult {
	wi.mu.RLock()
	defer wi.mu.RUnlock()

	var target *IndexEntry
	for i := range wi.entries {
		if wi.entries[i].WorkflowID == workflowID {
			target = &wi.entries[i]
			break
		}
	}
	if target == nil {
		return nil
	}

	targetTerms := strings.Fields(strings.ToLower(target.Content))
	var results []WorkflowSearchResult

	for _, entry := range wi.entries {
		if entry.WorkflowID == workflowID {
			continue
		}
		// Jaccard similarity on step types and handlers
		score := jaccardSimilarity(target.StepTypes, entry.StepTypes)*0.4 +
			jaccardSimilarity(target.Handlers, entry.Handlers)*0.3 +
			jaccardSimilarity(target.Tags, entry.Tags)*0.3

		// Text similarity bonus
		textScore := wi.scoreEntry(entry, targetTerms)
		if textScore > 0 {
			score += math.Min(textScore/10.0, 0.3)
		}

		if score > 0.1 {
			results = append(results, WorkflowSearchResult{
				Entry: entry,
				Score: score,
			})
		}
	}

	sort.Slice(results, func(i, j int) bool {
		return results[i].Score > results[j].Score
	})

	if limit > 0 && len(results) > limit {
		results = results[:limit]
	}
	return results
}

func jaccardSimilarity(a, b []string) float64 {
	if len(a) == 0 && len(b) == 0 {
		return 1.0
	}
	setA := make(map[string]bool)
	for _, s := range a {
		setA[s] = true
	}
	setB := make(map[string]bool)
	for _, s := range b {
		setB[s] = true
	}

	intersection := 0
	for s := range setA {
		if setB[s] {
			intersection++
		}
	}

	union := len(setA)
	for s := range setB {
		if !setA[s] {
			union++
		}
	}

	if union == 0 {
		return 0
	}
	return float64(intersection) / float64(union)
}

func hasAny(haystack, needles []string) bool {
	set := make(map[string]bool)
	for _, s := range haystack {
		set[s] = true
	}
	for _, n := range needles {
		if set[n] {
			return true
		}
	}
	return false
}

// SearchAPIHandler provides HTTP handlers for workflow search.
type SearchAPIHandler struct {
	index  *WorkflowIndex
	logger *slog.Logger
}

// NewSearchAPIHandler creates search API handlers.
func NewSearchAPIHandler(index *WorkflowIndex, logger *slog.Logger) *SearchAPIHandler {
	return &SearchAPIHandler{index: index, logger: logger}
}

// HandleSearch handles search queries.
func (h *SearchAPIHandler) HandleSearch(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet {
		query := r.URL.Query().Get("q")
		req := SearchRequest{Query: query, Limit: 20}
		resp := h.index.Search(r.Context(), req)
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(resp) //nolint:errcheck
		return
	}

	var req SearchRequest
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "invalid request", http.StatusBadRequest)
		return
	}
	resp := h.index.Search(r.Context(), req)
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(resp) //nolint:errcheck
}

// HandleSimilar returns workflows similar to the given one.
func (h *SearchAPIHandler) HandleSimilar(w http.ResponseWriter, r *http.Request) {
	workflowID := r.URL.Query().Get("workflow_id")
	if workflowID == "" {
		http.Error(w, "workflow_id required", http.StatusBadRequest)
		return
	}
	results := h.index.FindSimilar(r.Context(), workflowID, 10)
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(results) //nolint:errcheck
}

// HandleSuggest returns auto-complete suggestions.
func (h *SearchAPIHandler) HandleSuggest(w http.ResponseWriter, r *http.Request) {
	prefix := r.URL.Query().Get("q")
	if prefix == "" {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode([]string{}) //nolint:errcheck
		return
	}
	h.index.mu.RLock()
	defer h.index.mu.RUnlock()

	suggestions := make(map[string]bool)
	for _, entry := range h.index.entries {
		if strings.Contains(strings.ToLower(entry.Name), strings.ToLower(prefix)) {
			suggestions[entry.Name] = true
		}
		for _, tag := range entry.Tags {
			if strings.HasPrefix(strings.ToLower(tag), strings.ToLower(prefix)) {
				suggestions[tag] = true
			}
		}
	}

	var result []string
	for s := range suggestions {
		result = append(result, s)
		if len(result) >= 10 {
			break
		}
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(result) //nolint:errcheck
}
