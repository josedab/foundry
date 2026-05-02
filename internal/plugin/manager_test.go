package plugin

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"testing"
	"time"
)

// mockPlugin implements Plugin for testing.
type mockPlugin struct {
	name   string
	initOK bool
	result json.RawMessage
}

func (p *mockPlugin) Info() PluginInfo {
	return PluginInfo{
		Name:         p.name,
		Version:      "1.0",
		Capabilities: []Capability{CapabilityStepHandler},
		Runtime:      "native",
	}
}

func (p *mockPlugin) Init(config json.RawMessage) error {
	if !p.initOK {
		return fmt.Errorf("init failed")
	}
	return nil
}

func (p *mockPlugin) Execute(ctx context.Context, req ExecuteRequest) (*ExecuteResponse, error) {
	return &ExecuteResponse{
		Output:  p.result,
		CostUSD: 0.001,
	}, nil
}

func (p *mockPlugin) Shutdown() error { return nil }

// panicPlugin panics on execute.
type panicPlugin struct{ mockPlugin }

func (p *panicPlugin) Execute(ctx context.Context, req ExecuteRequest) (*ExecuteResponse, error) {
	panic("test panic")
}

// slowPlugin takes too long.
type slowPlugin struct{ mockPlugin }

func (p *slowPlugin) Execute(ctx context.Context, req ExecuteRequest) (*ExecuteResponse, error) {
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-time.After(10 * time.Second):
		return &ExecuteResponse{}, nil
	}
}

func TestRegisterAndExecute(t *testing.T) {
	m := NewManager(slog.Default())
	p := &mockPlugin{name: "test-plugin", initOK: true, result: json.RawMessage(`{"ok": true}`)}

	if err := m.Register(p, nil); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	plugins := m.List()
	if len(plugins) != 1 {
		t.Fatalf("expected 1 plugin, got %d", len(plugins))
	}

	resp, err := m.ExecuteByName(context.Background(), "test-plugin", ExecuteRequest{Action: "run"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if resp.CostUSD != 0.001 {
		t.Fatalf("unexpected cost: %f", resp.CostUSD)
	}
}

func TestRegisterDuplicate(t *testing.T) {
	m := NewManager(slog.Default())
	p := &mockPlugin{name: "dup", initOK: true}
	_ = m.Register(p, nil)
	if err := m.Register(p, nil); err == nil {
		t.Fatal("expected error for duplicate registration")
	}
}

func TestRegisterInitFailure(t *testing.T) {
	m := NewManager(slog.Default())
	p := &mockPlugin{name: "bad", initOK: false}
	if err := m.Register(p, nil); err == nil {
		t.Fatal("expected error for init failure")
	}
}

func TestPanicRecovery(t *testing.T) {
	m := NewManager(slog.Default())
	p := &panicPlugin{mockPlugin{name: "panicker", initOK: true}}
	_ = m.Register(p, nil)

	_, err := m.ExecuteByName(context.Background(), "panicker", ExecuteRequest{})
	if err == nil {
		t.Fatal("expected error from panic")
	}
}

func TestExecuteTimeout(t *testing.T) {
	m := NewManager(slog.Default())
	m.MaxExecTimeout = 100 * time.Millisecond
	p := &slowPlugin{mockPlugin{name: "slow", initOK: true}}
	_ = m.Register(p, nil)

	_, err := m.ExecuteByName(context.Background(), "slow", ExecuteRequest{})
	if err == nil {
		t.Fatal("expected timeout error")
	}
}

func TestUnregister(t *testing.T) {
	m := NewManager(slog.Default())
	p := &mockPlugin{name: "removable", initOK: true}
	_ = m.Register(p, nil)

	plugins := m.List()
	id := plugins[0].ID
	if err := m.Unregister(id); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(m.List()) != 0 {
		t.Fatal("expected 0 plugins after unregister")
	}
}

func TestListByCapability(t *testing.T) {
	m := NewManager(slog.Default())
	p := &mockPlugin{name: "handler", initOK: true}
	_ = m.Register(p, nil)

	handlers := m.ListByCapability(CapabilityStepHandler)
	if len(handlers) != 1 {
		t.Fatalf("expected 1, got %d", len(handlers))
	}
	notifiers := m.ListByCapability(CapabilityNotifier)
	if len(notifiers) != 0 {
		t.Fatalf("expected 0, got %d", len(notifiers))
	}
}
