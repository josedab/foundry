package webhooks

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"log/slog"
	"os"
	"testing"
)

func testInboundLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError}))
}

func TestRegisterEndpoint(t *testing.T) {
	m := NewInboundWebhookManager(testInboundLogger())

	ep := &InboundEndpoint{
		Path:           "/hooks/github",
		TargetWorkflow: "ci-pipeline",
	}
	if err := m.RegisterEndpoint(ep); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if ep.ID == "" {
		t.Fatal("expected ID to be set")
	}
	if ep.Auth != InboundAuthNone {
		t.Fatalf("expected auth=none, got %s", ep.Auth)
	}
	if !ep.Active {
		t.Fatal("expected endpoint to be active")
	}

	endpoints := m.ListEndpoints()
	if len(endpoints) != 1 {
		t.Fatalf("expected 1 endpoint, got %d", len(endpoints))
	}
}

func TestRegisterEndpointValidation(t *testing.T) {
	m := NewInboundWebhookManager(testInboundLogger())

	if err := m.RegisterEndpoint(&InboundEndpoint{TargetWorkflow: "wf"}); err == nil {
		t.Fatal("expected error for missing path")
	}
	if err := m.RegisterEndpoint(&InboundEndpoint{Path: "/test"}); err == nil {
		t.Fatal("expected error for missing target_workflow")
	}
}

func TestRegisterEndpointDuplicatePath(t *testing.T) {
	m := NewInboundWebhookManager(testInboundLogger())

	m.RegisterEndpoint(&InboundEndpoint{Path: "/hooks/a", TargetWorkflow: "wf1"})
	err := m.RegisterEndpoint(&InboundEndpoint{Path: "/hooks/a", TargetWorkflow: "wf2"})
	if err == nil {
		t.Fatal("expected error for duplicate path")
	}
}

func TestRemoveEndpoint(t *testing.T) {
	m := NewInboundWebhookManager(testInboundLogger())

	ep := &InboundEndpoint{Path: "/hooks/rm", TargetWorkflow: "wf"}
	m.RegisterEndpoint(ep)

	if err := m.RemoveEndpoint(ep.ID); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(m.ListEndpoints()) != 0 {
		t.Fatal("expected 0 endpoints after removal")
	}

	if err := m.RemoveEndpoint("nonexistent"); err == nil {
		t.Fatal("expected error for missing endpoint")
	}
}

func TestGetEndpointByPath(t *testing.T) {
	m := NewInboundWebhookManager(testInboundLogger())

	ep := &InboundEndpoint{Path: "/hooks/bypath", TargetWorkflow: "wf"}
	m.RegisterEndpoint(ep)

	found, err := m.GetEndpointByPath("/hooks/bypath")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if found.ID != ep.ID {
		t.Fatalf("expected ID %s, got %s", ep.ID, found.ID)
	}

	_, err = m.GetEndpointByPath("/nonexistent")
	if err == nil {
		t.Fatal("expected error for missing path")
	}
}

func TestHandleRequestNoAuth(t *testing.T) {
	m := NewInboundWebhookManager(testInboundLogger())

	triggered := false
	m.SetTriggerHandler(func(_ context.Context, workflowID string, payload json.RawMessage) error {
		triggered = true
		if workflowID != "my-workflow" {
			t.Fatalf("expected workflow my-workflow, got %s", workflowID)
		}
		return nil
	})

	m.RegisterEndpoint(&InboundEndpoint{
		Path:           "/hooks/test",
		TargetWorkflow: "my-workflow",
		Auth:           InboundAuthNone,
	})

	req, err := m.HandleRequest(context.Background(), "/hooks/test", json.RawMessage(`{"key":"value"}`), nil, "1.2.3.4")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if req.Status != "triggered" {
		t.Fatalf("expected status=triggered, got %s", req.Status)
	}
	if !triggered {
		t.Fatal("trigger handler was not called")
	}
}

func TestHandleRequestAPIKeyAuth(t *testing.T) {
	m := NewInboundWebhookManager(testInboundLogger())
	m.SetTriggerHandler(func(context.Context, string, json.RawMessage) error { return nil })

	m.RegisterEndpoint(&InboundEndpoint{
		Path:           "/hooks/apikey",
		TargetWorkflow: "wf",
		Auth:           InboundAuthAPIKey,
		Secret:         "my-secret-key",
	})

	// Missing key
	_, err := m.HandleRequest(context.Background(), "/hooks/apikey", json.RawMessage(`{}`), nil, "")
	if err == nil {
		t.Fatal("expected auth error for missing API key")
	}

	// Wrong key
	_, err = m.HandleRequest(context.Background(), "/hooks/apikey", json.RawMessage(`{}`), map[string]string{"x-api-key": "wrong"}, "")
	if err == nil {
		t.Fatal("expected auth error for wrong API key")
	}

	// Correct key
	req, err := m.HandleRequest(context.Background(), "/hooks/apikey", json.RawMessage(`{}`), map[string]string{"x-api-key": "my-secret-key"}, "")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if req.Status != "triggered" {
		t.Fatalf("expected status=triggered, got %s", req.Status)
	}
}

func TestHandleRequestHMACAuth(t *testing.T) {
	m := NewInboundWebhookManager(testInboundLogger())
	m.SetTriggerHandler(func(context.Context, string, json.RawMessage) error { return nil })

	secret := "hmac-secret"
	m.RegisterEndpoint(&InboundEndpoint{
		Path:           "/hooks/hmac",
		TargetWorkflow: "wf",
		Auth:           InboundAuthHMAC,
		Secret:         secret,
	})

	payload := json.RawMessage(`{"data":"test"}`)
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(payload)
	sig := "sha256=" + hex.EncodeToString(mac.Sum(nil))

	req, err := m.HandleRequest(context.Background(), "/hooks/hmac", payload, map[string]string{"x-foundry-signature": sig}, "")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if req.Status != "triggered" {
		t.Fatalf("expected status=triggered, got %s", req.Status)
	}

	// Invalid signature
	_, err = m.HandleRequest(context.Background(), "/hooks/hmac", payload, map[string]string{"x-foundry-signature": "sha256=invalid"}, "")
	if err == nil {
		t.Fatal("expected auth error for invalid HMAC")
	}
}

func TestHandleRequestBearerAuth(t *testing.T) {
	m := NewInboundWebhookManager(testInboundLogger())
	m.SetTriggerHandler(func(context.Context, string, json.RawMessage) error { return nil })

	m.RegisterEndpoint(&InboundEndpoint{
		Path:           "/hooks/bearer",
		TargetWorkflow: "wf",
		Auth:           InboundAuthBearer,
		Secret:         "my-token",
	})

	req, err := m.HandleRequest(context.Background(), "/hooks/bearer", json.RawMessage(`{}`), map[string]string{"authorization": "Bearer my-token"}, "")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if req.Status != "triggered" {
		t.Fatalf("expected status=triggered, got %s", req.Status)
	}

	_, err = m.HandleRequest(context.Background(), "/hooks/bearer", json.RawMessage(`{}`), map[string]string{"authorization": "Bearer wrong"}, "")
	if err == nil {
		t.Fatal("expected auth error for wrong bearer token")
	}
}

func TestHandleRequestInactiveEndpoint(t *testing.T) {
	m := NewInboundWebhookManager(testInboundLogger())

	ep := &InboundEndpoint{
		Path:           "/hooks/inactive",
		TargetWorkflow: "wf",
	}
	m.RegisterEndpoint(ep)

	// Deactivate
	m.mu.Lock()
	m.endpoints[ep.ID].Active = false
	m.mu.Unlock()

	_, err := m.HandleRequest(context.Background(), "/hooks/inactive", json.RawMessage(`{}`), nil, "")
	if err == nil {
		t.Fatal("expected error for inactive endpoint")
	}
}

func TestHandleRequestTransform(t *testing.T) {
	m := NewInboundWebhookManager(testInboundLogger())

	var received json.RawMessage
	m.SetTriggerHandler(func(_ context.Context, _ string, payload json.RawMessage) error {
		received = payload
		return nil
	})

	m.RegisterEndpoint(&InboundEndpoint{
		Path:           "/hooks/transform",
		TargetWorkflow: "wf",
		Transform:      "nested",
	})

	payload := json.RawMessage(`{"nested":{"inner":"value"},"other":"data"}`)
	_, err := m.HandleRequest(context.Background(), "/hooks/transform", payload, nil, "")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	var parsed map[string]interface{}
	if err := json.Unmarshal(received, &parsed); err != nil {
		t.Fatalf("failed to parse transformed payload: %v", err)
	}
	if parsed["inner"] != "value" {
		t.Fatalf("expected inner=value, got %v", parsed["inner"])
	}
}

func TestHandleRequestNotFound(t *testing.T) {
	m := NewInboundWebhookManager(testInboundLogger())

	_, err := m.HandleRequest(context.Background(), "/nonexistent", json.RawMessage(`{}`), nil, "")
	if err == nil {
		t.Fatal("expected error for nonexistent path")
	}
}

func TestRequestLog(t *testing.T) {
	m := NewInboundWebhookManager(testInboundLogger())
	m.SetTriggerHandler(func(context.Context, string, json.RawMessage) error { return nil })

	ep := &InboundEndpoint{Path: "/hooks/log", TargetWorkflow: "wf"}
	m.RegisterEndpoint(ep)

	m.HandleRequest(context.Background(), "/hooks/log", json.RawMessage(`{"a":1}`), nil, "10.0.0.1")
	m.HandleRequest(context.Background(), "/hooks/log", json.RawMessage(`{"b":2}`), nil, "10.0.0.2")

	log := m.GetRequestLog()
	if len(log) != 2 {
		t.Fatalf("expected 2 log entries, got %d", len(log))
	}

	byEndpoint := m.GetRequestsByEndpoint(ep.ID)
	if len(byEndpoint) != 2 {
		t.Fatalf("expected 2 entries for endpoint, got %d", len(byEndpoint))
	}

	empty := m.GetRequestsByEndpoint("nonexistent")
	if len(empty) != 0 {
		t.Fatalf("expected 0 entries for nonexistent endpoint, got %d", len(empty))
	}
}
