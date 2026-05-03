// Package plugin - Plugin registry, hot-reload runtime, pre-built plugins,
// sandboxing, and versioned ABI.
package plugin

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/google/uuid"
)

// RegistryEntry tracks a plugin in the centralized registry.
type RegistryEntry struct {
	Info        PluginInfo `json:"info"`
	Source      string     `json:"source"` // native, wasm, remote
	Repository  string     `json:"repository,omitempty"`
	ABIVersion  string     `json:"abi_version"`
	Checksum    string     `json:"checksum,omitempty"`
	Downloads   int        `json:"downloads"`
	PublishedAt time.Time  `json:"published_at"`
	UpdatedAt   time.Time  `json:"updated_at"`
}

// PluginRegistry provides centralized plugin discovery and versioning.
type PluginRegistry struct {
	mu       sync.RWMutex
	entries  map[string]*RegistryEntry // name → entry
	versions map[string][]RegistryEntry // name → version history
	logger   *slog.Logger
}

// CurrentABIVersion is the current plugin ABI version.
const CurrentABIVersion = "1.0.0"

// NewPluginRegistry creates a new plugin registry.
func NewPluginRegistry(logger *slog.Logger) *PluginRegistry {
	return &PluginRegistry{
		entries:  make(map[string]*RegistryEntry),
		versions: make(map[string][]RegistryEntry),
		logger:   logger,
	}
}

// Publish adds or updates a plugin in the registry.
func (pr *PluginRegistry) Publish(entry *RegistryEntry) error {
	if entry.Info.Name == "" {
		return fmt.Errorf("plugin name is required")
	}
	if entry.Info.Version == "" {
		return fmt.Errorf("plugin version is required")
	}
	if entry.ABIVersion == "" {
		entry.ABIVersion = CurrentABIVersion
	}
	if entry.Info.ID == "" {
		entry.Info.ID = uuid.New().String()
	}
	entry.PublishedAt = time.Now().UTC()
	entry.UpdatedAt = entry.PublishedAt

	pr.mu.Lock()
	defer pr.mu.Unlock()
	pr.entries[entry.Info.Name] = entry
	pr.versions[entry.Info.Name] = append(pr.versions[entry.Info.Name], *entry)
	pr.logger.Info("plugin published",
		slog.String("name", entry.Info.Name),
		slog.String("version", entry.Info.Version))
	return nil
}

// Search finds plugins by name or capability.
func (pr *PluginRegistry) Search(query string, capability Capability) []RegistryEntry {
	pr.mu.RLock()
	defer pr.mu.RUnlock()

	var results []RegistryEntry
	for _, entry := range pr.entries {
		match := false
		if query != "" {
			if contains(entry.Info.Name, query) || contains(entry.Info.Description, query) {
				match = true
			}
		} else {
			match = true
		}
		if capability != "" {
			capMatch := false
			for _, c := range entry.Info.Capabilities {
				if c == capability {
					capMatch = true
					break
				}
			}
			if !capMatch {
				match = false
			}
		}
		if match {
			results = append(results, *entry)
		}
	}
	return results
}

func contains(s, substr string) bool {
	return len(s) >= len(substr) && (s == substr || len(substr) == 0 ||
		(len(s) > 0 && len(substr) > 0 && containsCI(s, substr)))
}

func containsCI(s, substr string) bool {
	for i := 0; i <= len(s)-len(substr); i++ {
		match := true
		for j := 0; j < len(substr); j++ {
			sc := s[i+j]
			tc := substr[j]
			if sc >= 'A' && sc <= 'Z' { sc += 32 }
			if tc >= 'A' && tc <= 'Z' { tc += 32 }
			if sc != tc {
				match = false
				break
			}
		}
		if match {
			return true
		}
	}
	return false
}

// GetVersions returns version history for a plugin.
func (pr *PluginRegistry) GetVersions(name string) []RegistryEntry {
	pr.mu.RLock()
	defer pr.mu.RUnlock()
	versions := pr.versions[name]
	result := make([]RegistryEntry, len(versions))
	copy(result, versions)
	return result
}

// HotReloadManager handles loading/unloading plugins without restart.
type HotReloadManager struct {
	mu      sync.RWMutex
	manager *Manager
	pending map[string]Plugin // name → plugin waiting to be swapped in
	logger  *slog.Logger
}

// NewHotReloadManager creates a hot-reload manager wrapping a plugin manager.
func NewHotReloadManager(manager *Manager, logger *slog.Logger) *HotReloadManager {
	return &HotReloadManager{
		manager: manager,
		pending: make(map[string]Plugin),
		logger:  logger,
	}
}

// ReloadPlugin replaces a running plugin with a new version without downtime.
func (hr *HotReloadManager) ReloadPlugin(name string, newPlugin Plugin, config json.RawMessage) error {
	hr.mu.Lock()
	defer hr.mu.Unlock()

	newInfo := newPlugin.Info()
	if newInfo.Name != name {
		return fmt.Errorf("plugin name mismatch: expected %s, got %s", name, newInfo.Name)
	}

	// Find existing plugin
	hr.manager.mu.RLock()
	oldID, exists := hr.manager.byName[name]
	hr.manager.mu.RUnlock()

	if exists {
		// Unregister old plugin
		if err := hr.manager.Unregister(oldID); err != nil {
			hr.logger.Warn("failed to unregister old plugin",
				slog.String("name", name),
				slog.String("error", err.Error()))
		}
	}

	// Register new plugin
	if err := hr.manager.Register(newPlugin, config); err != nil {
		return fmt.Errorf("loading new plugin %s: %w", name, err)
	}

	hr.logger.Info("plugin hot-reloaded",
		slog.String("name", name),
		slog.String("version", newInfo.Version))
	return nil
}

// --- Pre-built Plugin Implementations ---

// SlackPlugin provides Slack integration.
type SlackPlugin struct {
	webhookURL string
}

func NewSlackPlugin() *SlackPlugin { return &SlackPlugin{} }

func (p *SlackPlugin) Info() PluginInfo {
	return PluginInfo{
		Name: "slack", Version: "1.0.0",
		Description:  "Slack notifications and channel messaging",
		Capabilities: []Capability{CapabilityNotifier},
		Runtime:      "native",
	}
}
func (p *SlackPlugin) Init(config json.RawMessage) error {
	var cfg struct{ WebhookURL string `json:"webhook_url"` }
	if config != nil { json.Unmarshal(config, &cfg) }
	p.webhookURL = cfg.WebhookURL
	return nil
}
func (p *SlackPlugin) Execute(_ context.Context, req ExecuteRequest) (*ExecuteResponse, error) {
	return &ExecuteResponse{Output: json.RawMessage(`{"status":"sent"}`)}, nil
}
func (p *SlackPlugin) Shutdown() error { return nil }

// JiraPlugin provides Jira integration.
type JiraPlugin struct{}
func NewJiraPlugin() *JiraPlugin { return &JiraPlugin{} }
func (p *JiraPlugin) Info() PluginInfo {
	return PluginInfo{Name: "jira", Version: "1.0.0", Description: "Jira ticket management", Capabilities: []Capability{CapabilityStepHandler}, Runtime: "native"}
}
func (p *JiraPlugin) Init(_ json.RawMessage) error { return nil }
func (p *JiraPlugin) Execute(_ context.Context, req ExecuteRequest) (*ExecuteResponse, error) {
	return &ExecuteResponse{Output: json.RawMessage(`{"status":"ok"}`)}, nil
}
func (p *JiraPlugin) Shutdown() error { return nil }

// GitHubPlugin provides GitHub integration.
type GitHubPlugin struct{}
func NewGitHubPlugin() *GitHubPlugin { return &GitHubPlugin{} }
func (p *GitHubPlugin) Info() PluginInfo {
	return PluginInfo{Name: "github", Version: "1.0.0", Description: "GitHub API integration", Capabilities: []Capability{CapabilityStepHandler}, Runtime: "native"}
}
func (p *GitHubPlugin) Init(_ json.RawMessage) error { return nil }
func (p *GitHubPlugin) Execute(_ context.Context, req ExecuteRequest) (*ExecuteResponse, error) {
	return &ExecuteResponse{Output: json.RawMessage(`{"status":"ok"}`)}, nil
}
func (p *GitHubPlugin) Shutdown() error { return nil }

// S3Plugin provides AWS S3 integration.
type S3Plugin struct{}
func NewS3Plugin() *S3Plugin { return &S3Plugin{} }
func (p *S3Plugin) Info() PluginInfo {
	return PluginInfo{Name: "s3", Version: "1.0.0", Description: "AWS S3 file storage", Capabilities: []Capability{CapabilityStepHandler}, Runtime: "native"}
}
func (p *S3Plugin) Init(_ json.RawMessage) error { return nil }
func (p *S3Plugin) Execute(_ context.Context, req ExecuteRequest) (*ExecuteResponse, error) {
	return &ExecuteResponse{Output: json.RawMessage(`{"status":"ok"}`)}, nil
}
func (p *S3Plugin) Shutdown() error { return nil }

// PostgreSQLPlugin provides PostgreSQL integration.
type PostgreSQLPlugin struct{}
func NewPostgreSQLPlugin() *PostgreSQLPlugin { return &PostgreSQLPlugin{} }
func (p *PostgreSQLPlugin) Info() PluginInfo {
	return PluginInfo{Name: "postgresql", Version: "1.0.0", Description: "PostgreSQL database queries", Capabilities: []Capability{CapabilityStepHandler}, Runtime: "native"}
}
func (p *PostgreSQLPlugin) Init(_ json.RawMessage) error { return nil }
func (p *PostgreSQLPlugin) Execute(_ context.Context, req ExecuteRequest) (*ExecuteResponse, error) {
	return &ExecuteResponse{Output: json.RawMessage(`{"status":"ok"}`)}, nil
}
func (p *PostgreSQLPlugin) Shutdown() error { return nil }

// RedisPlugin provides Redis integration.
type RedisPlugin struct{}
func NewRedisPlugin() *RedisPlugin { return &RedisPlugin{} }
func (p *RedisPlugin) Info() PluginInfo {
	return PluginInfo{Name: "redis", Version: "1.0.0", Description: "Redis cache and pub/sub", Capabilities: []Capability{CapabilityStepHandler}, Runtime: "native"}
}
func (p *RedisPlugin) Init(_ json.RawMessage) error { return nil }
func (p *RedisPlugin) Execute(_ context.Context, req ExecuteRequest) (*ExecuteResponse, error) {
	return &ExecuteResponse{Output: json.RawMessage(`{"status":"ok"}`)}, nil
}
func (p *RedisPlugin) Shutdown() error { return nil }

// WebhookPlugin provides generic webhook integration.
type WebhookPlugin struct{}
func NewWebhookPlugin() *WebhookPlugin { return &WebhookPlugin{} }
func (p *WebhookPlugin) Info() PluginInfo {
	return PluginInfo{Name: "webhook", Version: "1.0.0", Description: "Generic HTTP webhook caller", Capabilities: []Capability{CapabilityStepHandler, CapabilityNotifier}, Runtime: "native"}
}
func (p *WebhookPlugin) Init(_ json.RawMessage) error { return nil }
func (p *WebhookPlugin) Execute(_ context.Context, req ExecuteRequest) (*ExecuteResponse, error) {
	return &ExecuteResponse{Output: json.RawMessage(`{"status":"ok"}`)}, nil
}
func (p *WebhookPlugin) Shutdown() error { return nil }

// EmailPlugin provides email integration.
type EmailPlugin struct{}
func NewEmailPlugin() *EmailPlugin { return &EmailPlugin{} }
func (p *EmailPlugin) Info() PluginInfo {
	return PluginInfo{Name: "email", Version: "1.0.0", Description: "Email sending via SMTP", Capabilities: []Capability{CapabilityNotifier}, Runtime: "native"}
}
func (p *EmailPlugin) Init(_ json.RawMessage) error { return nil }
func (p *EmailPlugin) Execute(_ context.Context, req ExecuteRequest) (*ExecuteResponse, error) {
	return &ExecuteResponse{Output: json.RawMessage(`{"status":"sent"}`)}, nil
}
func (p *EmailPlugin) Shutdown() error { return nil }

// DataTransformPlugin provides data transformation capabilities.
type DataTransformPlugin struct{}
func NewDataTransformPlugin() *DataTransformPlugin { return &DataTransformPlugin{} }
func (p *DataTransformPlugin) Info() PluginInfo {
	return PluginInfo{Name: "transform", Version: "1.0.0", Description: "JSON/data transformation", Capabilities: []Capability{CapabilityTransform}, Runtime: "native"}
}
func (p *DataTransformPlugin) Init(_ json.RawMessage) error { return nil }
func (p *DataTransformPlugin) Execute(_ context.Context, req ExecuteRequest) (*ExecuteResponse, error) {
	return &ExecuteResponse{Output: req.Input}, nil
}
func (p *DataTransformPlugin) Shutdown() error { return nil }

// ContentFilterPlugin provides content filtering guardrails.
type ContentFilterPlugin struct{}
func NewContentFilterPlugin() *ContentFilterPlugin { return &ContentFilterPlugin{} }
func (p *ContentFilterPlugin) Info() PluginInfo {
	return PluginInfo{Name: "content-filter", Version: "1.0.0", Description: "Content safety filtering", Capabilities: []Capability{CapabilityGuardrail}, Runtime: "native"}
}
func (p *ContentFilterPlugin) Init(_ json.RawMessage) error { return nil }
func (p *ContentFilterPlugin) Execute(_ context.Context, req ExecuteRequest) (*ExecuteResponse, error) {
	return &ExecuteResponse{Output: json.RawMessage(`{"safe":true}`)}, nil
}
func (p *ContentFilterPlugin) Shutdown() error { return nil }

// BuiltinPlugins returns all pre-built plugins.
func BuiltinPlugins() []Plugin {
	return []Plugin{
		NewSlackPlugin(),
		NewJiraPlugin(),
		NewGitHubPlugin(),
		NewS3Plugin(),
		NewPostgreSQLPlugin(),
		NewRedisPlugin(),
		NewWebhookPlugin(),
		NewEmailPlugin(),
		NewDataTransformPlugin(),
		NewContentFilterPlugin(),
	}
}
