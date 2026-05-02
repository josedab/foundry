package marketplace

import (
	"context"
	"fmt"
	"log/slog"
	"math"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
)

// Review represents a user review on a template.
type Review struct {
	ID         string    `json:"id"`
	TemplateID string    `json:"template_id"`
	UserID     string    `json:"user_id"`
	Rating     float64   `json:"rating"` // 1.0-5.0
	Comment    string    `json:"comment"`
	CreatedAt  time.Time `json:"created_at"`
}

// Fork represents a forked template.
type Fork struct {
	ID             string    `json:"id"`
	OriginalID     string    `json:"original_id"`
	ForkedByUserID string    `json:"forked_by_user_id"`
	Template       *Template `json:"template"`
	CreatedAt      time.Time `json:"created_at"`
}

// UsageStats tracks template usage across the community.
type UsageStats struct {
	TemplateID       string  `json:"template_id"`
	TotalDeployments int     `json:"total_deployments"`
	ActiveUsers      int     `json:"active_users"`
	AvgRating        float64 `json:"avg_rating"`
	ReviewCount      int     `json:"review_count"`
	ForkCount        int     `json:"fork_count"`
	WeeklyDownloads  int     `json:"weekly_downloads"`
}

// CommunityHub extends the Registry with community features.
type CommunityHub struct {
	registry *Registry
	mu       sync.RWMutex
	reviews  map[string][]Review // templateID → reviews
	forks    map[string][]Fork   // templateID → forks
	logger   *slog.Logger
}

// NewCommunityHub creates a community hub wrapping a registry.
func NewCommunityHub(registry *Registry, logger *slog.Logger) *CommunityHub {
	return &CommunityHub{
		registry: registry,
		reviews:  make(map[string][]Review),
		forks:    make(map[string][]Fork),
		logger:   logger,
	}
}

// AddReview adds a user review to a template.
func (ch *CommunityHub) AddReview(ctx context.Context, templateID, userID string, rating float64, comment string) (*Review, error) {
	if rating < 1.0 || rating > 5.0 {
		return nil, fmt.Errorf("rating must be between 1.0 and 5.0")
	}
	if userID == "" {
		return nil, fmt.Errorf("user_id is required")
	}

	// Verify template exists
	_, err := ch.registry.store.Get(ctx, templateID)
	if err != nil {
		return nil, fmt.Errorf("template not found: %w", err)
	}

	ch.mu.Lock()
	defer ch.mu.Unlock()

	// Check for duplicate review
	for _, r := range ch.reviews[templateID] {
		if r.UserID == userID {
			return nil, fmt.Errorf("user %s already reviewed this template", userID)
		}
	}

	review := Review{
		ID:         uuid.New().String(),
		TemplateID: templateID,
		UserID:     userID,
		Rating:     rating,
		Comment:    comment,
		CreatedAt:  time.Now().UTC(),
	}

	ch.reviews[templateID] = append(ch.reviews[templateID], review)

	// Update template rating
	ch.updateRating(ctx, templateID)

	return &review, nil
}

// GetReviews returns all reviews for a template.
func (ch *CommunityHub) GetReviews(_ context.Context, templateID string) []Review {
	ch.mu.RLock()
	defer ch.mu.RUnlock()
	reviews := ch.reviews[templateID]
	result := make([]Review, len(reviews))
	copy(result, reviews)
	return result
}

// ForkTemplate creates a fork of an existing template.
func (ch *CommunityHub) ForkTemplate(ctx context.Context, templateID, userID, newName string) (*Template, error) {
	original, err := ch.registry.store.Get(ctx, templateID)
	if err != nil {
		return nil, fmt.Errorf("template not found: %w", err)
	}

	if newName == "" {
		newName = original.Name + "-fork"
	}

	forked := &Template{
		ID:          uuid.New().String(),
		Name:        newName,
		Version:     "1.0.0",
		Description: fmt.Sprintf("Forked from %s by %s", original.Name, userID),
		Author:      userID,
		Category:    original.Category,
		Tags:        append([]string{"fork"}, original.Tags...),
		Definition:  original.Definition,
		Readme:      original.Readme,
		Metadata:    map[string]string{"forked_from": templateID},
		CreatedAt:   time.Now().UTC(),
		UpdatedAt:   time.Now().UTC(),
	}

	if err := ch.registry.store.Create(ctx, forked); err != nil {
		return nil, fmt.Errorf("creating forked template: %w", err)
	}

	ch.mu.Lock()
	ch.forks[templateID] = append(ch.forks[templateID], Fork{
		ID:             uuid.New().String(),
		OriginalID:     templateID,
		ForkedByUserID: userID,
		Template:       forked,
		CreatedAt:      time.Now().UTC(),
	})
	ch.mu.Unlock()

	ch.logger.Info("template forked",
		slog.String("original", templateID),
		slog.String("fork", forked.ID),
		slog.String("user", userID))

	return forked, nil
}

// GetUsageStats returns community usage statistics for a template.
func (ch *CommunityHub) GetUsageStats(ctx context.Context, templateID string) (*UsageStats, error) {
	t, err := ch.registry.store.Get(ctx, templateID)
	if err != nil {
		return nil, err
	}

	ch.mu.RLock()
	defer ch.mu.RUnlock()

	reviews := ch.reviews[templateID]
	forks := ch.forks[templateID]

	avgRating := 0.0
	if len(reviews) > 0 {
		total := 0.0
		for _, r := range reviews {
			total += r.Rating
		}
		avgRating = total / float64(len(reviews))
	}

	return &UsageStats{
		TemplateID:       templateID,
		TotalDeployments: t.Downloads,
		AvgRating:        math.Round(avgRating*10) / 10,
		ReviewCount:      len(reviews),
		ForkCount:        len(forks),
	}, nil
}

// updateRating recalculates and persists the average rating.
func (ch *CommunityHub) updateRating(ctx context.Context, templateID string) {
	reviews := ch.reviews[templateID]
	if len(reviews) == 0 {
		return
	}

	total := 0.0
	for _, r := range reviews {
		total += r.Rating
	}
	avg := total / float64(len(reviews))

	t, err := ch.registry.store.Get(ctx, templateID)
	if err != nil {
		return
	}
	t.Rating = math.Round(avg*10) / 10
	if err := ch.registry.store.Update(ctx, t); err != nil {
		ch.registry.logger.Warn("failed to update template rating",
			slog.String("template_id", templateID),
			slog.String("error", err.Error()))
	}
}

// FullTextSearch performs full-text search across template names, descriptions, and tags.
func FullTextSearch(templates []*Template, query string) []*Template {
	if query == "" {
		return templates
	}

	query = strings.ToLower(query)
	terms := strings.Fields(query)

	type scored struct {
		template *Template
		score    float64
	}

	var results []scored
	for _, t := range templates {
		score := 0.0
		searchable := strings.ToLower(t.Name + " " + t.Description + " " + strings.Join(t.Tags, " ") + " " + t.Category)

		for _, term := range terms {
			// Name match (highest weight)
			if strings.Contains(strings.ToLower(t.Name), term) {
				score += 10
			}
			// Tag match
			for _, tag := range t.Tags {
				if strings.Contains(strings.ToLower(tag), term) {
					score += 5
					break
				}
			}
			// Category match
			if strings.Contains(strings.ToLower(t.Category), term) {
				score += 3
			}
			// Description match
			if strings.Contains(searchable, term) {
				score += 1
			}
		}

		if score > 0 {
			results = append(results, scored{template: t, score: score})
		}
	}

	sort.Slice(results, func(i, j int) bool {
		return results[i].score > results[j].score
	})

	out := make([]*Template, len(results))
	for i, r := range results {
		out[i] = r.template
	}
	return out
}

// Trending returns templates sorted by recent activity (downloads + forks + reviews).
func (ch *CommunityHub) Trending(ctx context.Context, limit int) ([]*Template, error) {
	if limit <= 0 {
		limit = 10
	}

	allTemplates, err := ch.registry.store.List(ctx, Filter{Limit: 1000, SortBy: "downloads"})
	if err != nil {
		return nil, err
	}

	ch.mu.RLock()
	defer ch.mu.RUnlock()

	type trendScore struct {
		template *Template
		score    float64
	}

	var scored []trendScore
	for _, t := range allTemplates {
		s := float64(t.Downloads)
		s += float64(len(ch.reviews[t.ID])) * 2
		s += float64(len(ch.forks[t.ID])) * 3
		s += t.Rating * 10
		scored = append(scored, trendScore{template: t, score: s})
	}

	sort.Slice(scored, func(i, j int) bool {
		return scored[i].score > scored[j].score
	})

	if len(scored) > limit {
		scored = scored[:limit]
	}

	result := make([]*Template, len(scored))
	for i, s := range scored {
		result[i] = s.template
	}
	return result, nil
}
