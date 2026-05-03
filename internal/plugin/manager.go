// Package plugin provides a WASM-based plugin architecture for extending
// Foundry with third-party integrations without compromising core stability.
//
// Plugins are sandboxed WASM modules that implement a simple host-guest ABI:
//   - Guest exports: plugin_init, plugin_execute, plugin_info
//   - Host provides: log, get_config, set_output
//
// Since pure Go WASM runtimes add heavy dependencies, this package provides
// a plugin manager with a native Go fallback interface so plugins can be
// loaded as either WASM modules (future) or native Go implementations.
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

// Capability declares what a plugin can do.
type Capability string

const (
	CapabilityStepHandler Capability = "step_handler"
	CapabilityGuardrail   Capability = "guardrail"
	CapabilityTransform   Capability = "transform"
	CapabilityNotifier    Capability = "notifier"
)

// PluginInfo describes a plugin's metadata.
type PluginInfo struct {
	ID           string       `json:"id"`
	Name         string       `json:"name"`
	Version      string       `json:"version"`
	Description  string       `json:"description,omitempty"`
	Author       string       `json:"author,omitempty"`
	Capabilities []Capability `json:"capabilities"`
	Runtime      string       `json:"runtime"` // "native" or "wasm"
}

// ExecuteRequest is passed to a plugin when executing.
type ExecuteRequest struct {
	Action string          `json:"action"`
	Config json.RawMessage `json:"config,omitempty"`
	Input  json.RawMessage `json:"input,omitempty"`
}

// ExecuteResponse is returned by a plugin after execution.
type ExecuteResponse struct {
	Output  json.RawMessage `json:"output,omitempty"`
	CostUSD float64         `json:"cost_usd"`
	Error   string          `json:"error,omitempty"`
}

// Plugin is the interface that all plugins must implement.
type Plugin interface {
	Info() PluginInfo
	Init(config json.RawMessage) error
	Execute(ctx context.Context, req ExecuteRequest) (*ExecuteResponse, error)
	Shutdown() error
}

// pluginEntry tracks a loaded plugin with its state.
type pluginEntry struct {
	plugin    Plugin
	info      PluginInfo
	loadedAt  time.Time
	status    string // loaded, running, stopped, error
	lastError string
}

// Manager manages plugin lifecycle, isolation, and dispatch.
type Manager struct {
	mu      sync.RWMutex
	plugins map[string]*pluginEntry // id → entry
	byName  map[string]string       // name → id
	logger  *slog.Logger

	// Resource limits per plugin execution
	MaxExecTimeout time.Duration
	MaxMemoryMB    int
}

// NewManager creates a new plugin manager.
func NewManager(logger *slog.Logger) *Manager {
	return &Manager{
		plugins:        make(map[string]*pluginEntry),
		byName:         make(map[string]string),
		logger:         logger,
		MaxExecTimeout: 30 * time.Second,
		MaxMemoryMB:    128,
	}
}

// Register loads and registers a plugin.
func (m *Manager) Register(p Plugin, config json.RawMessage) error {
	info := p.Info()
	if info.Name == "" {
		return fmt.Errorf("plugin name is required")
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	if _, exists := m.byName[info.Name]; exists {
		return fmt.Errorf("plugin %q already registered", info.Name)
	}

	if info.ID == "" {
		info.ID = uuid.New().String()
	}

	if err := p.Init(config); err != nil {
		entry := &pluginEntry{
			plugin:    p,
			info:      info,
			loadedAt:  time.Now().UTC(),
			status:    "error",
			lastError: err.Error(),
		}
		m.plugins[info.ID] = entry
		return fmt.Errorf("initializing plugin %q: %w", info.Name, err)
	}

	entry := &pluginEntry{
		plugin:   p,
		info:     info,
		loadedAt: time.Now().UTC(),
		status:   "loaded",
	}
	m.plugins[info.ID] = entry
	m.byName[info.Name] = info.ID

	m.logger.Info("plugin registered",
		slog.String("name", info.Name),
		slog.String("version", info.Version),
		slog.String("runtime", info.Runtime))
	return nil
}

// Unregister stops and removes a plugin.
func (m *Manager) Unregister(id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	entry, ok := m.plugins[id]
	if !ok {
		return fmt.Errorf("plugin %s not found", id)
	}

	if err := entry.plugin.Shutdown(); err != nil {
		m.logger.Warn("plugin shutdown error",
			slog.String("plugin", entry.info.Name),
			slog.String("error", err.Error()))
	}

	delete(m.byName, entry.info.Name)
	delete(m.plugins, id)
	return nil
}

// Execute runs a plugin action with resource limits and isolation.
func (m *Manager) Execute(ctx context.Context, pluginID string, req ExecuteRequest) (*ExecuteResponse, error) {
	m.mu.RLock()
	entry, ok := m.plugins[pluginID]
	if !ok {
		m.mu.RUnlock()
		return nil, fmt.Errorf("plugin %s not found", pluginID)
	}
	if entry.status == "error" || entry.status == "stopped" {
		lastErr := entry.lastError
		status := entry.status
		m.mu.RUnlock()
		return nil, fmt.Errorf("plugin %s is in %s state: %s", pluginID, status, lastErr)
	}
	pluginRef := entry.plugin
	pluginName := entry.info.Name
	m.mu.RUnlock()

	// Apply execution timeout
	execCtx, cancel := context.WithTimeout(ctx, m.MaxExecTimeout)
	defer cancel()

	type result struct {
		resp *ExecuteResponse
		err  error
	}
	ch := make(chan result, 1)

	go func() {
		defer func() {
			if r := recover(); r != nil {
				m.mu.Lock()
				entry.status = "error"
				entry.lastError = fmt.Sprintf("panic: %v", r)
				m.mu.Unlock()
				select {
				case ch <- result{nil, fmt.Errorf("plugin panicked: %v", r)}:
				case <-execCtx.Done():
				}
			}
		}()
		resp, err := pluginRef.Execute(execCtx, req)
		select {
		case ch <- result{resp, err}:
		case <-execCtx.Done():
		}
	}()

	select {
	case <-execCtx.Done():
		return nil, fmt.Errorf("plugin execution timed out after %v", m.MaxExecTimeout)
	case r := <-ch:
		if r.err != nil {
			m.logger.Warn("plugin execution error",
				slog.String("plugin", pluginName),
				slog.String("error", r.err.Error()))
		}
		return r.resp, r.err
	}
}

// ExecuteByName finds a plugin by name and executes.
func (m *Manager) ExecuteByName(ctx context.Context, name string, req ExecuteRequest) (*ExecuteResponse, error) {
	m.mu.RLock()
	id, ok := m.byName[name]
	m.mu.RUnlock()
	if !ok {
		return nil, fmt.Errorf("plugin %q not found", name)
	}
	return m.Execute(ctx, id, req)
}

// Get returns plugin info by ID.
func (m *Manager) Get(id string) (*PluginInfo, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	entry, ok := m.plugins[id]
	if !ok {
		return nil, fmt.Errorf("plugin %s not found", id)
	}
	return &entry.info, nil
}

// List returns all registered plugins.
func (m *Manager) List() []PluginInfo {
	m.mu.RLock()
	defer m.mu.RUnlock()
	result := make([]PluginInfo, 0, len(m.plugins))
	for _, entry := range m.plugins {
		result = append(result, entry.info)
	}
	return result
}

// ListByCapability returns plugins that have a specific capability.
func (m *Manager) ListByCapability(cap Capability) []PluginInfo {
	m.mu.RLock()
	defer m.mu.RUnlock()
	var result []PluginInfo
	for _, entry := range m.plugins {
		for _, c := range entry.info.Capabilities {
			if c == cap {
				result = append(result, entry.info)
				break
			}
		}
	}
	return result
}

// ShutdownAll gracefully shuts down all plugins.
func (m *Manager) ShutdownAll() {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, entry := range m.plugins {
		if err := entry.plugin.Shutdown(); err != nil {
			m.logger.Warn("plugin shutdown error",
				slog.String("plugin", entry.info.Name),
				slog.String("error", err.Error()))
		}
		entry.status = "stopped"
	}
}
