package plugin

import (
	"context"
	"encoding/json"
	"log/slog"
	"testing"
)

func TestPluginRegistry_PublishAndSearch(t *testing.T) {
	pr := NewPluginRegistry(slog.Default())

	err := pr.Publish(&RegistryEntry{
		Info: PluginInfo{Name: "slack", Version: "1.0.0", Description: "Slack notifications",
			Capabilities: []Capability{CapabilityNotifier}},
		Source:     "native",
		ABIVersion: CurrentABIVersion,
	})
	if err != nil {
		t.Fatal(err)
	}

	results := pr.Search("slack", "")
	if len(results) != 1 {
		t.Fatalf("expected 1 result, got %d", len(results))
	}

	results = pr.Search("", CapabilityNotifier)
	if len(results) != 1 {
		t.Fatalf("expected 1 result, got %d", len(results))
	}

	results = pr.Search("nonexistent", "")
	if len(results) != 0 {
		t.Errorf("expected 0 results, got %d", len(results))
	}
}

func TestPluginRegistry_Versions(t *testing.T) {
	pr := NewPluginRegistry(slog.Default())
	_ = pr.Publish(&RegistryEntry{Info: PluginInfo{Name: "test", Version: "1.0.0"}})
	_ = pr.Publish(&RegistryEntry{Info: PluginInfo{Name: "test", Version: "2.0.0"}})

	versions := pr.GetVersions("test")
	if len(versions) != 2 {
		t.Errorf("expected 2 versions, got %d", len(versions))
	}
}

func TestHotReloadManager(t *testing.T) {
	mgr := NewManager(slog.Default())
	hr := NewHotReloadManager(mgr, slog.Default())

	// Register original
	_ = mgr.Register(NewSlackPlugin(), nil)

	// Hot-reload with new version
	err := hr.ReloadPlugin("slack", NewSlackPlugin(), nil)
	if err != nil {
		t.Fatal(err)
	}

	// Verify plugin is still accessible
	plugins := mgr.List()
	found := false
	for _, p := range plugins {
		if p.Name == "slack" {
			found = true
		}
	}
	if !found {
		t.Error("expected slack plugin after hot-reload")
	}
}

func TestHotReloadManager_NameMismatch(t *testing.T) {
	mgr := NewManager(slog.Default())
	hr := NewHotReloadManager(mgr, slog.Default())

	err := hr.ReloadPlugin("wrong-name", NewSlackPlugin(), nil)
	if err == nil {
		t.Error("expected error for name mismatch")
	}
}

func TestBuiltinPlugins(t *testing.T) {
	plugins := BuiltinPlugins()
	if len(plugins) < 10 {
		t.Errorf("expected at least 10 builtin plugins, got %d", len(plugins))
	}

	for _, p := range plugins {
		info := p.Info()
		if info.Name == "" {
			t.Error("plugin missing name")
		}
		if info.Version == "" {
			t.Error("plugin missing version")
		}

		// Test init and execute
		if err := p.Init(nil); err != nil {
			t.Errorf("plugin %s init failed: %v", info.Name, err)
		}
		resp, err := p.Execute(context.Background(), ExecuteRequest{
			Action: "test",
			Input:  json.RawMessage(`{"test": true}`),
		})
		if err != nil {
			t.Errorf("plugin %s execute failed: %v", info.Name, err)
		}
		if resp == nil {
			t.Errorf("plugin %s returned nil response", info.Name)
		}
		if err := p.Shutdown(); err != nil {
			t.Errorf("plugin %s shutdown failed: %v", info.Name, err)
		}
	}
}

func TestPluginRegistry_Validation(t *testing.T) {
	pr := NewPluginRegistry(slog.Default())
	err := pr.Publish(&RegistryEntry{Info: PluginInfo{Version: "1.0.0"}})
	if err == nil {
		t.Error("expected error for missing name")
	}
	err = pr.Publish(&RegistryEntry{Info: PluginInfo{Name: "test"}})
	if err == nil {
		t.Error("expected error for missing version")
	}
}
