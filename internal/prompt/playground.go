package prompt

import (
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
)

// LLMCallback is a function that invokes a model and returns the response, cost, and any error.
type LLMCallback func(model, prompt string) (response string, cost float64, err error)

// PlaygroundService provides live testing of prompts against configured models.
type PlaygroundService struct {
	ide         *IDE
	mu          sync.RWMutex
	llmCallback LLMCallback
	sessions    map[string]*PlaygroundSession
}

// LiveTestRequest describes a single prompt test against a model.
type LiveTestRequest struct {
	Content     string            `json:"content"`
	Model       string            `json:"model"`
	Variables   map[string]string `json:"variables,omitempty"`
	MaxTokens   int               `json:"max_tokens,omitempty"`
	Temperature float64           `json:"temperature,omitempty"`
}

// LiveTestResult is the outcome of a live test.
type LiveTestResult struct {
	RenderedPrompt string  `json:"rendered_prompt"`
	ModelResponse  string  `json:"model_response"`
	LatencyMs      float64 `json:"latency_ms"`
	CostUSD        float64 `json:"cost_usd"`
	InputTokens    int     `json:"input_tokens"`
	OutputTokens   int     `json:"output_tokens"`
	Model          string  `json:"model"`
}

// PlaygroundSession tracks multiple test runs in a session.
type PlaygroundSession struct {
	ID        string           `json:"id"`
	History   []LiveTestResult `json:"history"`
	CreatedAt time.Time        `json:"created_at"`
}

// NewPlaygroundService creates a new playground service wrapping the given IDE.
func NewPlaygroundService(ide *IDE) *PlaygroundService {
	return &PlaygroundService{
		ide:      ide,
		sessions: make(map[string]*PlaygroundSession),
	}
}

// IDE returns the underlying prompt IDE.
func (ps *PlaygroundService) IDE() *IDE {
	return ps.ide
}

// SetLLMCallback sets the callback used to invoke real LLM models.
func (ps *PlaygroundService) SetLLMCallback(fn LLMCallback) {
	ps.mu.Lock()
	defer ps.mu.Unlock()
	ps.llmCallback = fn
}

// LiveTest renders a prompt with variables and optionally calls an LLM.
func (ps *PlaygroundService) LiveTest(req LiveTestRequest) (*LiveTestResult, error) {
	if req.Content == "" {
		return nil, fmt.Errorf("content is required")
	}
	if req.Model == "" {
		return nil, fmt.Errorf("model is required")
	}

	// Render variables.
	rendered := req.Content
	for k, v := range req.Variables {
		rendered = strings.ReplaceAll(rendered, "{{"+k+"}}", v)
	}

	start := time.Now()

	ps.mu.RLock()
	cb := ps.llmCallback
	ps.mu.RUnlock()

	var response string
	var costUSD float64
	var outputTokens int

	if cb != nil {
		resp, cost, err := cb(req.Model, rendered)
		if err != nil {
			return nil, fmt.Errorf("LLM invocation failed: %w", err)
		}
		response = resp
		costUSD = cost
		outputTokens = len(strings.Fields(resp))
	} else {
		response = fmt.Sprintf("[mock] Response from %s for prompt (%d chars)", req.Model, len(rendered))
		outputTokens = len(strings.Fields(response))
	}

	latency := float64(time.Since(start).Milliseconds())
	inputTokens := len(strings.Fields(rendered))

	return &LiveTestResult{
		RenderedPrompt: rendered,
		ModelResponse:  response,
		LatencyMs:      latency,
		CostUSD:        costUSD,
		InputTokens:    inputTokens,
		OutputTokens:   outputTokens,
		Model:          req.Model,
	}, nil
}

// CompareModels tests the same prompt across multiple models.
func (ps *PlaygroundService) CompareModels(content string, variables map[string]string, models []string) ([]LiveTestResult, error) {
	if len(models) == 0 {
		return nil, fmt.Errorf("at least one model is required")
	}

	results := make([]LiveTestResult, 0, len(models))
	for _, model := range models {
		result, err := ps.LiveTest(LiveTestRequest{
			Content:   content,
			Model:     model,
			Variables: variables,
		})
		if err != nil {
			return nil, fmt.Errorf("model %s: %w", model, err)
		}
		results = append(results, *result)
	}
	return results, nil
}

// CreatePlaygroundSession creates a new playground session for tracking test runs.
func (ps *PlaygroundService) CreatePlaygroundSession() *PlaygroundSession {
	ps.mu.Lock()
	defer ps.mu.Unlock()

	sess := &PlaygroundSession{
		ID:        uuid.New().String(),
		History:   []LiveTestResult{},
		CreatedAt: time.Now().UTC(),
	}
	ps.sessions[sess.ID] = sess
	return sess
}

// GetPlaygroundSession retrieves a playground session by ID.
func (ps *PlaygroundService) GetPlaygroundSession(id string) (*PlaygroundSession, error) {
	ps.mu.RLock()
	defer ps.mu.RUnlock()

	sess, ok := ps.sessions[id]
	if !ok {
		return nil, fmt.Errorf("playground session %s not found", id)
	}
	return sess, nil
}

// RecordTestResult appends a test result to a playground session.
func (ps *PlaygroundService) RecordTestResult(sessionID string, result LiveTestResult) error {
	ps.mu.Lock()
	defer ps.mu.Unlock()

	sess, ok := ps.sessions[sessionID]
	if !ok {
		return fmt.Errorf("playground session %s not found", sessionID)
	}
	sess.History = append(sess.History, result)
	return nil
}
