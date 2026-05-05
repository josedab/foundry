package cli

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"strings"

	"github.com/foundry-ai/foundry/internal/marketplace"
	"gopkg.in/yaml.v3"
)

func init() {
	Register(&Command{
		Name:        "marketplace",
		Description: "Manage marketplace templates",
		Usage:       "<subcommand> [arguments]",
		SubCommands: map[string]*Command{
			"search": {
				Name:        "search",
				Description: "Search marketplace templates",
				Usage:       "<query>",
				Run:         runMarketplaceSearch,
			},
			"install": {
				Name:        "install",
				Description: "Install a marketplace template",
				Usage:       "<template-id> [--output <path>]",
				Run:         runMarketplaceInstall,
			},
			"publish": {
				Name:        "publish",
				Description: "Publish a template to the marketplace",
				Usage:       "<manifest.yaml>",
				Run:         runMarketplacePublish,
			},
			"list": {
				Name:        "list",
				Description: "List locally installed templates",
				Usage:       "",
				Run:         runMarketplaceList,
			},
			"trending": {
				Name:        "trending",
				Description: "Show trending templates",
				Usage:       "",
				Run:         runMarketplaceTrending,
			},
			"browse": {
				Name:        "browse",
				Description: "Browse templates by category",
				Usage:       "[category]",
				Run:         runMarketplaceBrowse,
			},
			"info": {
				Name:        "info",
				Description: "Show detailed template information",
				Usage:       "<template-id>",
				Run:         runMarketplaceInfo,
			},
		},
	})
}

func newMarketplaceRegistry() *marketplace.Registry {
	store := marketplace.NewInMemoryTemplateStore()
	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelWarn}))

	// Seed with production templates
	ctx := context.Background()
	for _, t := range marketplace.GetProductionTemplates() {
		tpl := t
		store.Create(ctx, &tpl) //nolint:errcheck
	}
	// Also seed with builtin templates
	for _, t := range marketplace.BuiltinTemplates() {
		tpl := t
		store.Create(ctx, &tpl) //nolint:errcheck
	}

	return marketplace.NewRegistry(store, logger)
}

func runMarketplaceSearch(args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("usage: foundry marketplace search <query>")
	}

	query := args[0]
	registry := newMarketplaceRegistry()

	filter := marketplace.Filter{
		Query: query,
		Limit: 20,
	}

	templates, err := registry.Search(context.Background(), filter)
	if err != nil {
		return fmt.Errorf("search failed: %w", err)
	}

	fmt.Print(marketplace.FormatTemplateList(templates))
	return nil
}

func runMarketplaceInstall(args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("usage: foundry marketplace install <template-id> [--output <path>]")
	}

	templateID := args[0]
	outputPath, _ := ParseFlag(args[1:], "--output")

	registry := newMarketplaceRegistry()

	if err := registry.Deploy(context.Background(), templateID, outputPath); err != nil {
		return fmt.Errorf("install failed: %w", err)
	}

	fmt.Printf("✓ Template %s installed successfully\n", templateID)
	return nil
}

func runMarketplacePublish(args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("usage: foundry marketplace publish <manifest.yaml>")
	}

	manifestPath := args[0]
	data, err := os.ReadFile(manifestPath)
	if err != nil {
		return fmt.Errorf("reading manifest: %w", err)
	}

	var manifest marketplace.Manifest
	if err := yaml.Unmarshal(data, &manifest); err != nil {
		return fmt.Errorf("parsing manifest: %w", err)
	}

	definition := manifest.Definition
	if definition == "" {
		return fmt.Errorf("manifest must include a definition field")
	}

	registry := newMarketplaceRegistry()

	tmpl, err := registry.Publish(context.Background(), manifest, definition)
	if err != nil {
		return fmt.Errorf("publish failed: %w", err)
	}

	fmt.Printf("✓ Template published: %s (ID: %s)\n", tmpl.Name, tmpl.ID)
	return nil
}

func runMarketplaceList(_ []string) error {
	registry := newMarketplaceRegistry()

	templates, err := registry.ListLocal()
	if err != nil {
		return fmt.Errorf("listing templates: %w", err)
	}

	if len(templates) == 0 {
		fmt.Println("No locally installed templates found.")
		fmt.Println("Use 'foundry marketplace install <id>' to install templates.")
		return nil
	}

	fmt.Println("Locally installed templates:")
	for _, t := range templates {
		fmt.Printf("  • %s\n", t)
	}
	return nil
}

func runMarketplaceTrending(_ []string) error {
	store := marketplace.NewInMemoryTemplateStore()
	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelWarn}))

	ctx := context.Background()
	for _, t := range marketplace.GetProductionTemplates() {
		tpl := t
		store.Create(ctx, &tpl) //nolint:errcheck
	}

	registry := marketplace.NewRegistry(store, logger)
	hub := marketplace.NewCommunityHub(registry, logger)

	templates, err := hub.Trending(context.Background(), 10)
	if err != nil {
		return fmt.Errorf("failed to get trending: %w", err)
	}

	fmt.Println("🔥 Trending Templates:")
	fmt.Print(marketplace.FormatTemplateList(templates))
	return nil
}

func runMarketplaceBrowse(args []string) error {
	registry := newMarketplaceRegistry()

	category := ""
	if len(args) > 0 {
		category = args[0]
	}

	filter := marketplace.Filter{
		Category: category,
		Limit:    50,
		SortBy:   "downloads",
	}

	templates, err := registry.Search(context.Background(), filter)
	if err != nil {
		return fmt.Errorf("browse failed: %w", err)
	}

	if category != "" {
		fmt.Printf("📂 Templates in category '%s':\n", category)
	} else {
		fmt.Println("📂 All Templates (sorted by downloads):")
		fmt.Println("  Categories: ai, data_pipeline, automation, devops, content_generation, analytics, agents")
		fmt.Println()
	}

	fmt.Print(marketplace.FormatTemplateList(templates))
	return nil
}

func runMarketplaceInfo(args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("usage: foundry marketplace info <template-id>")
	}

	registry := newMarketplaceRegistry()
	tmpl, err := registry.Get(context.Background(), args[0])
	if err != nil {
		return fmt.Errorf("template not found: %w", err)
	}

	fmt.Printf("📦 %s v%s\n", tmpl.Name, tmpl.Version)
	fmt.Printf("   Author:    %s\n", tmpl.Author)
	fmt.Printf("   Category:  %s\n", tmpl.Category)
	fmt.Printf("   Rating:    %.1f ⭐\n", tmpl.Rating)
	fmt.Printf("   Downloads: %d\n", tmpl.Downloads)
	if len(tmpl.Tags) > 0 {
		fmt.Printf("   Tags:      %s\n", strings.Join(tmpl.Tags, ", "))
	}
	fmt.Printf("   Description: %s\n", tmpl.Description)
	if len(tmpl.Metadata) > 0 {
		fmt.Println("   Metadata:")
		for k, v := range tmpl.Metadata {
			fmt.Printf("     %s: %s\n", k, v)
		}
	}
	return nil
}
