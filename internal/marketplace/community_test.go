package marketplace

import (
	"context"
	"log/slog"
	"testing"
)

func TestCommunityHub_Reviews(t *testing.T) {
	store := NewInMemoryTemplateStore()
	registry := NewRegistry(store, slog.Default())
	hub := NewCommunityHub(registry, slog.Default())
	ctx := context.Background()

	// Publish template
	tmpl, _ := registry.Publish(ctx, Manifest{
		Name:     "test-template",
		Category: CategoryAI,
		Author:   "alice",
	}, "name: test\nsteps: []")

	// Add review
	review, err := hub.AddReview(ctx, tmpl.ID, "bob", 4.5, "Great template!")
	if err != nil {
		t.Fatal(err)
	}
	if review.Rating != 4.5 {
		t.Errorf("expected rating 4.5, got %f", review.Rating)
	}

	// Duplicate review
	_, err = hub.AddReview(ctx, tmpl.ID, "bob", 5.0, "Updated review")
	if err == nil {
		t.Error("expected error for duplicate review")
	}

	// Invalid rating
	_, err = hub.AddReview(ctx, tmpl.ID, "carol", 6.0, "Too high")
	if err == nil {
		t.Error("expected error for rating > 5")
	}

	// Get reviews
	reviews := hub.GetReviews(ctx, tmpl.ID)
	if len(reviews) != 1 {
		t.Errorf("expected 1 review, got %d", len(reviews))
	}

	// Check rating updated
	got, _ := store.Get(ctx, tmpl.ID)
	if got.Rating != 4.5 {
		t.Errorf("expected template rating 4.5, got %f", got.Rating)
	}
}

func TestCommunityHub_Fork(t *testing.T) {
	store := NewInMemoryTemplateStore()
	registry := NewRegistry(store, slog.Default())
	hub := NewCommunityHub(registry, slog.Default())
	ctx := context.Background()

	original, _ := registry.Publish(ctx, Manifest{
		Name:     "original-wf",
		Category: CategoryAI,
		Author:   "alice",
		Tags:     []string{"ai", "chat"},
	}, "name: original\nsteps: []")

	forked, err := hub.ForkTemplate(ctx, original.ID, "bob", "")
	if err != nil {
		t.Fatal(err)
	}
	if forked.Name != "original-wf-fork" {
		t.Errorf("expected fork name 'original-wf-fork', got %s", forked.Name)
	}
	if forked.Author != "bob" {
		t.Errorf("expected author bob, got %s", forked.Author)
	}

	// Custom name
	forked2, err := hub.ForkTemplate(ctx, original.ID, "carol", "my-custom-fork")
	if err != nil {
		t.Fatal(err)
	}
	if forked2.Name != "my-custom-fork" {
		t.Errorf("expected 'my-custom-fork', got %s", forked2.Name)
	}
}

func TestCommunityHub_UsageStats(t *testing.T) {
	store := NewInMemoryTemplateStore()
	registry := NewRegistry(store, slog.Default())
	hub := NewCommunityHub(registry, slog.Default())
	ctx := context.Background()

	tmpl, _ := registry.Publish(ctx, Manifest{
		Name:     "popular-wf",
		Category: CategoryAI,
		Author:   "alice",
	}, "name: popular\nsteps: []")

	_, _ = hub.AddReview(ctx, tmpl.ID, "bob", 5.0, "Amazing")
	_, _ = hub.AddReview(ctx, tmpl.ID, "carol", 4.0, "Good")
	_, _ = hub.ForkTemplate(ctx, tmpl.ID, "dave", "")

	stats, err := hub.GetUsageStats(ctx, tmpl.ID)
	if err != nil {
		t.Fatal(err)
	}
	if stats.ReviewCount != 2 {
		t.Errorf("expected 2 reviews, got %d", stats.ReviewCount)
	}
	if stats.ForkCount != 1 {
		t.Errorf("expected 1 fork, got %d", stats.ForkCount)
	}
	if stats.AvgRating != 4.5 {
		t.Errorf("expected avg rating 4.5, got %f", stats.AvgRating)
	}
}

func TestFullTextSearch(t *testing.T) {
	templates := []*Template{
		{Name: "RAG Pipeline", Description: "Retrieval augmented generation", Tags: []string{"ai", "rag"}, Category: CategoryAI},
		{Name: "Data ETL", Description: "Extract transform load", Tags: []string{"data", "etl"}, Category: CategoryDataPipeline},
		{Name: "AI Chatbot", Description: "Conversational AI bot", Tags: []string{"ai", "chat"}, Category: CategoryAI},
	}

	results := FullTextSearch(templates, "ai")
	if len(results) != 2 {
		t.Errorf("expected 2 AI results, got %d", len(results))
	}

	results = FullTextSearch(templates, "rag")
	if len(results) == 0 || results[0].Name != "RAG Pipeline" {
		t.Error("expected RAG Pipeline first")
	}

	results = FullTextSearch(templates, "")
	if len(results) != 3 {
		t.Error("empty query should return all")
	}
}

func TestTrending(t *testing.T) {
	store := NewInMemoryTemplateStore()
	registry := NewRegistry(store, slog.Default())
	hub := NewCommunityHub(registry, slog.Default())
	ctx := context.Background()

	tmpl1, _ := registry.Publish(ctx, Manifest{Name: "popular", Category: CategoryAI, Author: "a"}, "def: 1")
	tmpl2, _ := registry.Publish(ctx, Manifest{Name: "unpopular", Category: CategoryAI, Author: "b"}, "def: 2")

	// Make tmpl1 popular
	_, _ = hub.AddReview(ctx, tmpl1.ID, "u1", 5.0, "Great")
	_, _ = hub.AddReview(ctx, tmpl1.ID, "u2", 4.0, "Good")
	_, _ = hub.ForkTemplate(ctx, tmpl1.ID, "u3", "")
	_ = store.IncrementDownloads(ctx, tmpl1.ID)
	_ = store.IncrementDownloads(ctx, tmpl1.ID)

	_ = tmpl2 // unpopular, no activity

	trending, err := hub.Trending(ctx, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(trending) < 2 {
		t.Fatalf("expected at least 2 trending, got %d", len(trending))
	}
	if trending[0].Name != "popular" {
		t.Errorf("expected 'popular' first in trending, got %s", trending[0].Name)
	}
}
