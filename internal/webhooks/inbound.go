package webhooks

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/google/uuid"
)

// InboundAuth represents the authentication method for an inbound webhook endpoint.
type InboundAuth string

const (
	InboundAuthNone   InboundAuth = "none"
	InboundAuthAPIKey InboundAuth = "api_key"
	InboundAuthHMAC   InboundAuth = "hmac"
	InboundAuthBearer InboundAuth = "bearer"
)

// InboundEndpoint is a configured inbound webhook endpoint that triggers workflows.
type InboundEndpoint struct {
	ID             string      `json:"id"`
	Path           string      `json:"path"`
	Auth           InboundAuth `json:"auth"`
	Secret         string      `json:"-"`
	TargetWorkflow string      `json:"target_workflow"`
	Description    string      `json:"description,omitempty"`
	Transform      string      `json:"transform,omitempty"` // JSONPath expression for payload transformation
	Active         bool        `json:"active"`
	CreatedAt      time.Time   `json:"created_at"`
}

// InboundRequest represents a received webhook request with payload validation.
type InboundRequest struct {
	ID         string          `json:"id"`
	EndpointID string          `json:"endpoint_id"`
	Payload    json.RawMessage `json:"payload"`
	Headers    map[string]string `json:"headers,omitempty"`
	SourceIP   string          `json:"source_ip,omitempty"`
	Status     string          `json:"status"` // "received", "validated", "rejected", "triggered"
	Error      string          `json:"error,omitempty"`
	ReceivedAt time.Time       `json:"received_at"`
}

// InboundWebhookManager manages inbound webhook endpoints that trigger workflows.
type InboundWebhookManager struct {
	mu        sync.RWMutex
	endpoints map[string]*InboundEndpoint // id → endpoint
	pathIndex map[string]string           // path → endpoint id
	requests  []InboundRequest
	logger    *slog.Logger
	onTrigger func(ctx context.Context, workflowID string, payload json.RawMessage) error
}

// NewInboundWebhookManager creates a new inbound webhook manager.
func NewInboundWebhookManager(logger *slog.Logger) *InboundWebhookManager {
	return &InboundWebhookManager{
		endpoints: make(map[string]*InboundEndpoint),
		pathIndex: make(map[string]string),
		requests:  make([]InboundRequest, 0),
		logger:    logger,
	}
}

// SetTriggerHandler sets the callback invoked when an inbound webhook triggers a workflow.
func (m *InboundWebhookManager) SetTriggerHandler(fn func(ctx context.Context, workflowID string, payload json.RawMessage) error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.onTrigger = fn
}

// RegisterEndpoint registers a new inbound webhook endpoint.
func (m *InboundWebhookManager) RegisterEndpoint(endpoint *InboundEndpoint) error {
	if endpoint.Path == "" {
		return fmt.Errorf("registering inbound endpoint: path is required")
	}
	if endpoint.TargetWorkflow == "" {
		return fmt.Errorf("registering inbound endpoint: target_workflow is required")
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	if existingID, ok := m.pathIndex[endpoint.Path]; ok {
		return fmt.Errorf("registering inbound endpoint: path %q already registered by endpoint %s", endpoint.Path, existingID)
	}

	if endpoint.ID == "" {
		endpoint.ID = uuid.New().String()
	}
	if endpoint.Auth == "" {
		endpoint.Auth = InboundAuthNone
	}
	endpoint.Active = true
	endpoint.CreatedAt = time.Now().UTC()

	m.endpoints[endpoint.ID] = endpoint
	m.pathIndex[endpoint.Path] = endpoint.ID

	m.logger.Info("inbound endpoint registered",
		slog.String("id", endpoint.ID),
		slog.String("path", endpoint.Path),
		slog.String("workflow", endpoint.TargetWorkflow))
	return nil
}

// RemoveEndpoint removes an inbound webhook endpoint.
func (m *InboundWebhookManager) RemoveEndpoint(id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	ep, ok := m.endpoints[id]
	if !ok {
		return fmt.Errorf("removing inbound endpoint: endpoint %s not found", id)
	}

	delete(m.pathIndex, ep.Path)
	delete(m.endpoints, id)

	m.logger.Info("inbound endpoint removed",
		slog.String("id", id),
		slog.String("path", ep.Path))
	return nil
}

// GetEndpoint returns an inbound endpoint by ID.
func (m *InboundWebhookManager) GetEndpoint(id string) (*InboundEndpoint, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	ep, ok := m.endpoints[id]
	if !ok {
		return nil, fmt.Errorf("getting inbound endpoint: endpoint %s not found", id)
	}
	return ep, nil
}

// GetEndpointByPath returns an inbound endpoint by its URL path.
func (m *InboundWebhookManager) GetEndpointByPath(path string) (*InboundEndpoint, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	id, ok := m.pathIndex[path]
	if !ok {
		return nil, fmt.Errorf("getting inbound endpoint: no endpoint at path %q", path)
	}
	return m.endpoints[id], nil
}

// ListEndpoints returns all registered inbound endpoints.
func (m *InboundWebhookManager) ListEndpoints() []*InboundEndpoint {
	m.mu.RLock()
	defer m.mu.RUnlock()

	result := make([]*InboundEndpoint, 0, len(m.endpoints))
	for _, ep := range m.endpoints {
		result = append(result, ep)
	}
	return result
}

// CreateEndpoint is a convenience wrapper that builds and registers an InboundEndpoint.
func (m *InboundWebhookManager) CreateEndpoint(path, targetWorkflow string, auth InboundAuth, secret string) (*InboundEndpoint, error) {
	ep := &InboundEndpoint{
		Path:           path,
		Auth:           auth,
		Secret:         secret,
		TargetWorkflow: targetWorkflow,
		Active:         true,
	}
	if err := m.RegisterEndpoint(ep); err != nil {
		return nil, err
	}
	return ep, nil
}

// HandleRequest processes an incoming webhook request, validates auth, and triggers the workflow.
func (m *InboundWebhookManager) HandleRequest(ctx context.Context, path string, payload json.RawMessage, headers map[string]string, sourceIP string) (*InboundRequest, error) {
	ep, err := m.GetEndpointByPath(path)
	if err != nil {
		return nil, fmt.Errorf("handling inbound request: %w", err)
	}

	req := &InboundRequest{
		ID:         uuid.New().String(),
		EndpointID: ep.ID,
		Payload:    payload,
		Headers:    headers,
		SourceIP:   sourceIP,
		Status:     "received",
		ReceivedAt: time.Now().UTC(),
	}

	if !ep.Active {
		req.Status = "rejected"
		req.Error = "endpoint is inactive"
		m.recordRequest(req)
		return req, fmt.Errorf("handling inbound request: endpoint %s is inactive", ep.ID)
	}

	if err := m.authenticateRequest(ep, payload, headers); err != nil {
		req.Status = "rejected"
		req.Error = err.Error()
		m.recordRequest(req)
		m.logger.Warn("inbound request authentication failed",
			slog.String("endpoint_id", ep.ID),
			slog.String("path", path),
			slog.String("source_ip", sourceIP),
			slog.String("error", err.Error()))
		return req, fmt.Errorf("handling inbound request: %w", err)
	}

	req.Status = "validated"

	transformed := payload
	if ep.Transform != "" {
		transformed, err = m.transformPayload(payload, ep.Transform)
		if err != nil {
			req.Status = "rejected"
			req.Error = err.Error()
			m.recordRequest(req)
			return req, fmt.Errorf("handling inbound request: %w", err)
		}
	}

	m.mu.RLock()
	trigger := m.onTrigger
	m.mu.RUnlock()

	if trigger != nil {
		if err := trigger(ctx, ep.TargetWorkflow, transformed); err != nil {
			req.Status = "rejected"
			req.Error = err.Error()
			m.recordRequest(req)
			return req, fmt.Errorf("handling inbound request: triggering workflow: %w", err)
		}
	}

	req.Status = "triggered"
	m.recordRequest(req)

	m.logger.Info("inbound webhook triggered workflow",
		slog.String("endpoint_id", ep.ID),
		slog.String("workflow", ep.TargetWorkflow),
		slog.String("request_id", req.ID))
	return req, nil
}

// authenticateRequest validates the request against the endpoint's auth config.
func (m *InboundWebhookManager) authenticateRequest(ep *InboundEndpoint, payload json.RawMessage, headers map[string]string) error {
	switch ep.Auth {
	case InboundAuthNone:
		return nil
	case InboundAuthAPIKey:
		key := headers["x-api-key"]
		if key == "" {
			return fmt.Errorf("authentication failed: missing x-api-key header")
		}
		if subtle.ConstantTimeCompare([]byte(key), []byte(ep.Secret)) != 1 {
			return fmt.Errorf("authentication failed: invalid API key")
		}
		return nil
	case InboundAuthHMAC:
		sig := headers["x-foundry-signature"]
		if sig == "" {
			return fmt.Errorf("authentication failed: missing x-foundry-signature header")
		}
		mac := hmac.New(sha256.New, []byte(ep.Secret))
		mac.Write(payload)
		expected := "sha256=" + hex.EncodeToString(mac.Sum(nil))
		if !hmac.Equal([]byte(expected), []byte(sig)) {
			return fmt.Errorf("authentication failed: invalid HMAC signature")
		}
		return nil
	case InboundAuthBearer:
		token := headers["authorization"]
		if token == "" {
			return fmt.Errorf("authentication failed: missing authorization header")
		}
		expected := "Bearer " + ep.Secret
		if subtle.ConstantTimeCompare([]byte(token), []byte(expected)) != 1 {
			return fmt.Errorf("authentication failed: invalid bearer token")
		}
		return nil
	default:
		return fmt.Errorf("authentication failed: unknown auth method %q", ep.Auth)
	}
}

// transformPayload applies a simple JSONPath-like key extraction to the payload.
func (m *InboundWebhookManager) transformPayload(payload json.RawMessage, transform string) (json.RawMessage, error) {
	var data map[string]json.RawMessage
	if err := json.Unmarshal(payload, &data); err != nil {
		return nil, fmt.Errorf("transforming payload: %w", err)
	}
	if val, ok := data[transform]; ok {
		return val, nil
	}
	// If the key isn't found, return original payload unchanged
	return payload, nil
}

const maxRequestLogSize = 10000

// recordRequest appends a request to the audit log, capping at maxRequestLogSize entries.
func (m *InboundWebhookManager) recordRequest(req *InboundRequest) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.requests) >= maxRequestLogSize {
		// Drop the oldest entry to make room
		m.requests = m.requests[1:]
	}
	m.requests = append(m.requests, *req)
}

// GetRequestLog returns the audit log of inbound requests.
func (m *InboundWebhookManager) GetRequestLog() []InboundRequest {
	m.mu.RLock()
	defer m.mu.RUnlock()

	result := make([]InboundRequest, len(m.requests))
	copy(result, m.requests)
	return result
}

// GetRequestsByEndpoint returns requests filtered by endpoint ID.
func (m *InboundWebhookManager) GetRequestsByEndpoint(endpointID string) []InboundRequest {
	m.mu.RLock()
	defer m.mu.RUnlock()

	var result []InboundRequest
	for _, r := range m.requests {
		if r.EndpointID == endpointID {
			result = append(result, r)
		}
	}
	return result
}
