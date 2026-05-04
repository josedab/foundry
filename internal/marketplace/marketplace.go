// Package marketplace provides a workflow template hub for community-contributed
// workflow templates searchable by category with CLI commands.
package marketplace

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
)

// Template represents a workflow template in the marketplace.
type Template struct {
	ID          string            `json:"id" yaml:"id"`
	Name        string            `json:"name" yaml:"name"`
	Version     string            `json:"version" yaml:"version"`
	Description string            `json:"description" yaml:"description"`
	Author      string            `json:"author" yaml:"author"`
	Category    string            `json:"category" yaml:"category"`
	Tags        []string          `json:"tags" yaml:"tags"`
	Definition  string            `json:"definition" yaml:"definition"` // YAML workflow definition
	Readme      string            `json:"readme,omitempty" yaml:"readme,omitempty"`
	Rating      float64           `json:"rating" yaml:"rating"`
	Downloads   int               `json:"downloads" yaml:"downloads"`
	Metadata    map[string]string `json:"metadata,omitempty" yaml:"metadata,omitempty"`
	CreatedAt   time.Time         `json:"created_at"`
	UpdatedAt   time.Time         `json:"updated_at"`
}

// Manifest represents a foundry.yaml template manifest file.
type Manifest struct {
	Name        string            `yaml:"name" json:"name"`
	Version     string            `yaml:"version" json:"version"`
	Description string            `yaml:"description" json:"description"`
	Author      string            `yaml:"author" json:"author"`
	Category    string            `yaml:"category" json:"category"`
	Tags        []string          `yaml:"tags" json:"tags"`
	Definition  string            `yaml:"definition" json:"definition"` // path to workflow YAML
	Readme      string            `yaml:"readme,omitempty" json:"readme,omitempty"`
	Metadata    map[string]string `yaml:"metadata,omitempty" json:"metadata,omitempty"`
}

// Category constants for template classification.
const (
	CategoryAI         = "ai"
	CategoryDataPipeline = "data_pipeline"
	CategoryAutomation = "automation"
	CategoryDevOps     = "devops"
	CategoryContentGen = "content_generation"
	CategoryAnalytics  = "analytics"
	CategoryAgents     = "agents"
	CategoryCustom     = "custom"
)

// Store defines persistence for templates.
type Store interface {
	Create(ctx context.Context, t *Template) error
	Get(ctx context.Context, id string) (*Template, error)
	List(ctx context.Context, filter Filter) ([]*Template, error)
	Update(ctx context.Context, t *Template) error
	Delete(ctx context.Context, id string) error
	IncrementDownloads(ctx context.Context, id string) error
}

// Filter for searching templates.
type Filter struct {
	Category string
	Tags     []string
	Query    string
	Author   string
	Limit    int
	Offset   int
	SortBy   string // downloads, rating, name, created_at
}

// Registry manages the template marketplace.
type Registry struct {
	store     Store
	localDir  string // ~/.foundry/templates/
	logger    *slog.Logger
}

// NewRegistry creates a template registry.
func NewRegistry(store Store, logger *slog.Logger) *Registry {
	homeDir, err := os.UserHomeDir()
	if err != nil {
		logger.Warn("failed to get user home directory, using temp dir", slog.String("error", err.Error()))
		homeDir = os.TempDir()
	}
	localDir := filepath.Join(homeDir, ".foundry", "templates")
	return &Registry{
		store:    store,
		localDir: localDir,
		logger:   logger,
	}
}

// Publish publishes a template to the registry.
func (r *Registry) Publish(ctx context.Context, manifest Manifest, definition string) (*Template, error) {
	if manifest.Name == "" {
		return nil, fmt.Errorf("template name is required")
	}
	if definition == "" {
		return nil, fmt.Errorf("workflow definition is required")
	}

	t := &Template{
		ID:          uuid.New().String(),
		Name:        manifest.Name,
		Version:     manifest.Version,
		Description: manifest.Description,
		Author:      manifest.Author,
		Category:    manifest.Category,
		Tags:        manifest.Tags,
		Definition:  definition,
		Readme:      manifest.Readme,
		Metadata:    manifest.Metadata,
		CreatedAt:   time.Now().UTC(),
		UpdatedAt:   time.Now().UTC(),
	}

	if err := r.store.Create(ctx, t); err != nil {
		return nil, fmt.Errorf("publishing template: %w", err)
	}

	r.logger.Info("template published",
		slog.String("id", t.ID),
		slog.String("name", t.Name),
		slog.String("category", t.Category))

	return t, nil
}

// Search searches templates by filter criteria.
func (r *Registry) Search(ctx context.Context, filter Filter) ([]*Template, error) {
	if filter.Limit <= 0 {
		filter.Limit = 20
	}
	return r.store.List(ctx, filter)
}

// Get retrieves a template by ID.
func (r *Registry) Get(ctx context.Context, id string) (*Template, error) {
	return r.store.Get(ctx, id)
}

// Delete removes a template by ID.
func (r *Registry) Delete(ctx context.Context, id string) error {
	return r.store.Delete(ctx, id)
}

// Deploy downloads a template to the local directory.
func (r *Registry) Deploy(ctx context.Context, templateID, outputPath string) error {
	t, err := r.store.Get(ctx, templateID)
	if err != nil {
		return fmt.Errorf("template not found: %w", err)
	}

	if outputPath == "" {
		outputPath = filepath.Join(r.localDir, t.Name+".yaml")
	}

	// Prevent path traversal: resolve symlinks, then ensure the cleaned path doesn't escape via ..
	cleanPath := filepath.Clean(outputPath)
	if strings.Contains(cleanPath, "..") {
		return fmt.Errorf("output path must not contain path traversal")
	}

	writePath := cleanPath
	resolvedPath, err := filepath.EvalSymlinks(filepath.Dir(cleanPath))
	if err == nil {
		resolvedPath = filepath.Join(resolvedPath, filepath.Base(cleanPath))
		if strings.Contains(resolvedPath, "..") {
			return fmt.Errorf("output path must not contain path traversal after symlink resolution")
		}
		writePath = resolvedPath
	}

	// Ensure directory exists
	dir := filepath.Dir(writePath)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("creating directory: %w", err)
	}

	if err := os.WriteFile(writePath, []byte(t.Definition), 0o644); err != nil {
		return fmt.Errorf("writing template: %w", err)
	}

	// Increment download counter
	if err := r.store.IncrementDownloads(ctx, templateID); err != nil {
		r.logger.Warn("failed to increment download counter",
			slog.String("template_id", templateID),
			slog.String("error", err.Error()))
	}

	r.logger.Info("template deployed",
		slog.String("template", t.Name),
		slog.String("path", outputPath))

	return nil
}

// ListLocal lists templates in the local directory.
func (r *Registry) ListLocal() ([]string, error) {
	if err := os.MkdirAll(r.localDir, 0o755); err != nil {
		return nil, fmt.Errorf("creating template directory: %w", err)
	}

	entries, err := os.ReadDir(r.localDir)
	if err != nil {
		return nil, fmt.Errorf("reading template directory: %w", err)
	}

	var templates []string
	for _, entry := range entries {
		if !entry.IsDir() && (strings.HasSuffix(entry.Name(), ".yaml") || strings.HasSuffix(entry.Name(), ".yml")) {
			templates = append(templates, entry.Name())
		}
	}
	return templates, nil
}

// InMemoryTemplateStore implements Store for testing.
type InMemoryTemplateStore struct {
	mu        sync.RWMutex
	templates map[string]*Template
}

// NewInMemoryTemplateStore creates an in-memory template store.
func NewInMemoryTemplateStore() *InMemoryTemplateStore {
	return &InMemoryTemplateStore{
		templates: make(map[string]*Template),
	}
}

func (s *InMemoryTemplateStore) Create(_ context.Context, t *Template) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.templates[t.ID] = t
	return nil
}

func (s *InMemoryTemplateStore) Get(_ context.Context, id string) (*Template, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	t, ok := s.templates[id]
	if !ok {
		return nil, fmt.Errorf("template %s not found", id)
	}
	return t, nil
}

func (s *InMemoryTemplateStore) List(_ context.Context, filter Filter) ([]*Template, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	var results []*Template
	for _, t := range s.templates {
		if filter.Category != "" && t.Category != filter.Category {
			continue
		}
		if filter.Author != "" && t.Author != filter.Author {
			continue
		}
		if filter.Query != "" {
			query := strings.ToLower(filter.Query)
			if !strings.Contains(strings.ToLower(t.Name), query) &&
				!strings.Contains(strings.ToLower(t.Description), query) {
				continue
			}
		}
		if len(filter.Tags) > 0 {
			hasTag := false
			for _, filterTag := range filter.Tags {
				for _, templateTag := range t.Tags {
					if templateTag == filterTag {
						hasTag = true
						break
					}
				}
				if hasTag {
					break
				}
			}
			if !hasTag {
				continue
			}
		}
		results = append(results, t)
	}

	// Sort
	switch filter.SortBy {
	case "downloads":
		sort.Slice(results, func(i, j int) bool { return results[i].Downloads > results[j].Downloads })
	case "rating":
		sort.Slice(results, func(i, j int) bool { return results[i].Rating > results[j].Rating })
	case "name":
		sort.Slice(results, func(i, j int) bool { return results[i].Name < results[j].Name })
	default: // created_at
		sort.Slice(results, func(i, j int) bool { return results[i].CreatedAt.After(results[j].CreatedAt) })
	}

	// Pagination
	if filter.Offset >= len(results) {
		return nil, nil
	}
	end := filter.Offset + filter.Limit
	if end > len(results) {
		end = len(results)
	}
	return results[filter.Offset:end], nil
}

func (s *InMemoryTemplateStore) Update(_ context.Context, t *Template) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.templates[t.ID] = t
	return nil
}

func (s *InMemoryTemplateStore) Delete(_ context.Context, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.templates, id)
	return nil
}

func (s *InMemoryTemplateStore) IncrementDownloads(_ context.Context, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if t, ok := s.templates[id]; ok {
		t.Downloads++
	}
	return nil
}

// FormatTemplateList formats a list of templates for CLI output.
func FormatTemplateList(templates []*Template) string {
	if len(templates) == 0 {
		return "No templates found.\n"
	}
	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("%-36s %-25s %-15s %-10s %-8s\n", "ID", "NAME", "CATEGORY", "AUTHOR", "DOWNLOADS"))
	sb.WriteString(strings.Repeat("-", 100) + "\n")
	for _, t := range templates {
		sb.WriteString(fmt.Sprintf("%-36s %-25s %-15s %-10s %-8d\n",
			t.ID, truncate(t.Name, 25), t.Category, truncate(t.Author, 10), t.Downloads))
	}
	return sb.String()
}

func truncate(s string, maxLen int) string {
	if len(s) <= maxLen {
		return s
	}
	return s[:maxLen-3] + "..."
}

// BuiltinTemplates returns a set of default workflow templates.
func BuiltinTemplates() []Template {
	initExampleDefinitions()
	return []Template{
		{
			ID:       "builtin-rag-pipeline",
			Name:     "rag-pipeline",
			Version:  "1.0.0",
			Category: CategoryAI,
			Author:   "foundry",
			Tags:     []string{"rag", "ai", "search"},
			Description: "Retrieval-Augmented Generation pipeline with document search and LLM synthesis",
			Definition: exampleRAGDefinition,
		},
		{
			ID:       "builtin-content-moderation",
			Name:     "content-moderation",
			Version:  "1.0.0",
			Category: CategoryAI,
			Author:   "foundry",
			Tags:     []string{"moderation", "safety", "content"},
			Description: "AI-powered content moderation pipeline with multi-model consensus",
			Definition: exampleModerationDefinition,
		},
	}
}

var exampleRAGDefinition string
var exampleModerationDefinition string
var exampleDefsOnce sync.Once

// initExampleDefinitions builds the example workflow definitions as JSON strings.
func initExampleDefinitions() {
	exampleDefsOnce.Do(func() {
		ragDef := map[string]interface{}{
			"name":    "rag-pipeline",
			"version": "1.0.0",
			"steps": []map[string]interface{}{
				{"id": "embed", "name": "Embed Query", "type": "inference", "handler": "openai.chat"},
				{"id": "search", "name": "Search Documents", "type": "io", "handler": "knowledge_base.search", "dependencies": []string{"embed"}},
				{"id": "synthesize", "name": "Synthesize Answer", "type": "inference", "handler": "openai.chat", "dependencies": []string{"search"}},
			},
		}
		ragBytes, _ := json.MarshalIndent(ragDef, "", "  ")
		exampleRAGDefinition = string(ragBytes)

		modDef := map[string]interface{}{
			"name":    "content-moderation",
			"version": "1.0.0",
			"steps": []map[string]interface{}{
				{"id": "classify", "name": "Classify Content", "type": "inference", "handler": "openai.chat"},
				{"id": "review", "name": "Human Review", "type": "human_approval", "handler": "human.review", "dependencies": []string{"classify"}},
			},
		}
		modBytes, _ := json.MarshalIndent(modDef, "", "  ")
		exampleModerationDefinition = string(modBytes)
	})
}
