// Package ensemble provides multi-model consensus by running the same prompt
// through N LLM providers in parallel and aggregating via configurable strategies.
package ensemble

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/foundry-ai/foundry/internal/llm"
)

// Strategy defines how responses from multiple models are aggregated.
type Strategy string

const (
	StrategyMajorityVote Strategy = "majority_vote"
	StrategyWeighted     Strategy = "weighted"
	StrategyJudge        Strategy = "judge"
)

// EnsembleConfig configures multi-model consensus for a step.
type EnsembleConfig struct {
	Models   []ModelWeight `yaml:"models" json:"models"`
	Strategy Strategy      `yaml:"strategy" json:"strategy"`
	// JudgeModel is used only when Strategy == StrategyJudge.
	JudgeModel string `yaml:"judge_model,omitempty" json:"judge_model,omitempty"`
	// Timeout per individual model call.
	Timeout time.Duration `yaml:"timeout,omitempty" json:"timeout,omitempty"`
}

// ModelWeight assigns an optional weight to a model for weighted aggregation.
type ModelWeight struct {
	Model  string  `yaml:"model" json:"model"`
	Weight float64 `yaml:"weight,omitempty" json:"weight,omitempty"`
}

// ModelResponse holds a single model's response with metadata.
type ModelResponse struct {
	Model    string  `json:"model"`
	Content  string  `json:"content"`
	CostUSD  float64 `json:"cost_usd"`
	Latency  float64 `json:"latency_seconds"`
	Error    string  `json:"error,omitempty"`
	Provider string  `json:"provider"`
}

// Result is the aggregated ensemble output.
type Result struct {
	Consensus  string          `json:"consensus"`
	Strategy   Strategy        `json:"strategy"`
	Responses  []ModelResponse `json:"responses"`
	TotalCost  float64         `json:"total_cost"`
	Confidence float64         `json:"confidence"`
}

// Executor runs ensemble inference across multiple models.
type Executor struct {
	registry *llm.Registry
	logger   *slog.Logger
}

// NewExecutor creates a new ensemble executor.
func NewExecutor(registry *llm.Registry, logger *slog.Logger) *Executor {
	return &Executor{registry: registry, logger: logger}
}

// Run executes the prompt across all configured models in parallel and aggregates.
func (e *Executor) Run(ctx context.Context, config *EnsembleConfig, messages []llm.Message, maxTokens int, temperature float64) (*Result, error) {
	if len(config.Models) == 0 {
		return nil, fmt.Errorf("ensemble requires at least one model")
	}
	if config.Strategy == "" {
		config.Strategy = StrategyMajorityVote
	}

	responses := e.fanOut(ctx, config, messages, maxTokens, temperature)

	var successful []ModelResponse
	for _, r := range responses {
		if r.Error == "" {
			successful = append(successful, r)
		}
	}
	if len(successful) == 0 {
		return nil, fmt.Errorf("all %d models failed", len(responses))
	}

	consensus, confidence, err := e.aggregate(ctx, config, successful, messages)
	if err != nil {
		return nil, fmt.Errorf("aggregation failed: %w", err)
	}

	totalCost := 0.0
	for _, r := range responses {
		totalCost += r.CostUSD
	}

	return &Result{
		Consensus:  consensus,
		Strategy:   config.Strategy,
		Responses:  responses,
		TotalCost:  totalCost,
		Confidence: confidence,
	}, nil
}

// fanOut calls all models in parallel using goroutines.
func (e *Executor) fanOut(ctx context.Context, config *EnsembleConfig, messages []llm.Message, maxTokens int, temperature float64) []ModelResponse {
	var wg sync.WaitGroup
	results := make([]ModelResponse, len(config.Models))

	for i, mw := range config.Models {
		wg.Add(1)
		go func(idx int, mw ModelWeight) {
			defer wg.Done()

			callCtx := ctx
			if config.Timeout > 0 {
				var cancel context.CancelFunc
				callCtx, cancel = context.WithTimeout(ctx, config.Timeout)
				defer cancel()
			}

			req := &llm.Request{
				Model:       mw.Model,
				Messages:    messages,
				MaxTokens:   maxTokens,
				Temperature: temperature,
			}

			resp, err := e.registry.Call(callCtx, req)
			if err != nil {
				results[idx] = ModelResponse{
					Model: mw.Model,
					Error: err.Error(),
				}
				e.logger.Warn("ensemble model call failed",
					slog.String("model", mw.Model),
					slog.String("error", err.Error()))
				return
			}

			results[idx] = ModelResponse{
				Model:    mw.Model,
				Content:  resp.Content,
				CostUSD:  resp.CostUSD,
				Latency:  resp.Latency,
				Provider: resp.Provider,
			}
		}(i, mw)
	}

	wg.Wait()
	return results
}

// aggregate combines responses using the configured strategy.
func (e *Executor) aggregate(ctx context.Context, config *EnsembleConfig, responses []ModelResponse, originalMessages []llm.Message) (string, float64, error) {
	switch config.Strategy {
	case StrategyMajorityVote:
		return majorityVote(responses)
	case StrategyWeighted:
		return weightedVote(config, responses)
	case StrategyJudge:
		return e.judgeVote(ctx, config, responses, originalMessages)
	default:
		return "", 0, fmt.Errorf("unknown ensemble strategy: %s", config.Strategy)
	}
}

// majorityVote picks the most common response (normalized by trimming whitespace).
func majorityVote(responses []ModelResponse) (string, float64, error) {
	votes := make(map[string][]ModelResponse)
	for _, r := range responses {
		key := strings.TrimSpace(r.Content)
		votes[key] = append(votes[key], r)
	}

	// If all responses are unique, pick the first one with low confidence
	if len(votes) == len(responses) {
		return responses[0].Content, 1.0 / float64(len(responses)), nil
	}

	// Find the majority
	var bestKey string
	bestCount := 0
	for key, group := range votes {
		if len(group) > bestCount {
			bestKey = key
			bestCount = len(group)
		}
	}

	confidence := float64(bestCount) / float64(len(responses))
	return bestKey, confidence, nil
}

// weightedVote scores responses by model weight and picks the highest weighted group.
func weightedVote(config *EnsembleConfig, responses []ModelResponse) (string, float64, error) {
	weightMap := make(map[string]float64)
	for _, mw := range config.Models {
		w := mw.Weight
		if w <= 0 {
			w = 1.0
		}
		weightMap[mw.Model] = w
	}

	type scored struct {
		content string
		weight  float64
	}

	groups := make(map[string]*scored)
	totalWeight := 0.0
	for _, r := range responses {
		w := weightMap[r.Model]
		if w <= 0 {
			w = 1.0
		}
		totalWeight += w
		key := strings.TrimSpace(r.Content)
		if g, ok := groups[key]; ok {
			g.weight += w
		} else {
			groups[key] = &scored{content: r.Content, weight: w}
		}
	}

	var best *scored
	for _, g := range groups {
		if best == nil || g.weight > best.weight {
			best = g
		}
	}

	if best == nil {
		return responses[0].Content, 0, nil
	}

	confidence := best.weight / totalWeight
	return best.content, confidence, nil
}

// judgeVote uses an LLM-as-judge to pick the best response.
func (e *Executor) judgeVote(ctx context.Context, config *EnsembleConfig, responses []ModelResponse, originalMessages []llm.Message) (string, float64, error) {
	judgeModel := config.JudgeModel
	if judgeModel == "" {
		return "", 0, fmt.Errorf("judge strategy requires judge_model to be set")
	}

	// Build the judge prompt
	var sb strings.Builder
	sb.WriteString("You are an expert judge evaluating multiple AI responses to the same prompt.\n\n")
	sb.WriteString("Original prompt:\n")
	for _, m := range originalMessages {
		sb.WriteString(fmt.Sprintf("[%s]: %s\n", m.Role, m.Content))
	}
	sb.WriteString("\nCandidate responses:\n")

	sort.Slice(responses, func(i, j int) bool {
		return responses[i].Model < responses[j].Model
	})

	for i, r := range responses {
		sb.WriteString(fmt.Sprintf("\n--- Response %d (from %s) ---\n%s\n", i+1, r.Model, r.Content))
	}

	sb.WriteString("\nSelect the best response. Reply ONLY with a JSON object: {\"best\": <1-based index>, \"confidence\": <0.0-1.0>, \"reasoning\": \"...\"}")

	req := &llm.Request{
		Model:       judgeModel,
		Messages:    []llm.Message{{Role: "user", Content: sb.String()}},
		MaxTokens:   512,
		Temperature: 0.1,
	}

	resp, err := e.registry.Call(ctx, req)
	if err != nil {
		// Fallback to majority vote if judge fails
		e.logger.Warn("judge model failed, falling back to majority vote",
			slog.String("error", err.Error()))
		return majorityVote(responses)
	}

	var judgment struct {
		Best       int     `json:"best"`
		Confidence float64 `json:"confidence"`
	}
	if err := json.Unmarshal([]byte(resp.Content), &judgment); err != nil {
		// Try to extract from response if not clean JSON
		e.logger.Warn("judge response not valid JSON, falling back to majority vote",
			slog.String("response", resp.Content))
		return majorityVote(responses)
	}

	idx := judgment.Best - 1
	if idx < 0 || idx >= len(responses) {
		return majorityVote(responses)
	}

	return responses[idx].Content, judgment.Confidence, nil
}

// MakeStepHandler creates an engine.StepHandler for ensemble inference.
func (e *Executor) MakeStepHandler() func(ctx context.Context, config map[string]interface{}, input []byte) (*Result, error) {
	return func(ctx context.Context, config map[string]interface{}, input []byte) (*Result, error) {
		ensembleCfg, err := ParseConfig(config)
		if err != nil {
			return nil, fmt.Errorf("parsing ensemble config: %w", err)
		}

		var messages []llm.Message

		prompt, _ := config["prompt"].(string)
		systemPrompt, _ := config["system_prompt"].(string)
		if systemPrompt != "" {
			messages = append(messages, llm.Message{Role: "system", Content: systemPrompt})
		}
		if prompt != "" {
			messages = append(messages, llm.Message{Role: "user", Content: prompt})
		}
		if len(input) > 0 {
			var inputData map[string]interface{}
			if err := json.Unmarshal(input, &inputData); err == nil {
				if content, ok := inputData["content"].(string); ok {
					messages = append(messages, llm.Message{Role: "user", Content: content})
				}
			} else {
				messages = append(messages, llm.Message{Role: "user", Content: string(input)})
			}
		}

		if len(messages) == 0 {
			return nil, fmt.Errorf("no messages to send")
		}

		maxTokens := 1024
		if mt, ok := config["max_tokens"].(float64); ok {
			maxTokens = int(mt)
		}
		temp := 0.7
		if t, ok := config["temperature"].(float64); ok {
			temp = t
		}

		return e.Run(ctx, ensembleCfg, messages, maxTokens, temp)
	}
}

// ParseConfig extracts EnsembleConfig from a step's config map.
func ParseConfig(config map[string]interface{}) (*EnsembleConfig, error) {
	ec := &EnsembleConfig{}

	strategyStr, _ := config["strategy"].(string)
	if strategyStr == "" {
		strategyStr = string(StrategyMajorityVote)
	}
	ec.Strategy = Strategy(strategyStr)

	ec.JudgeModel, _ = config["judge_model"].(string)

	if timeoutStr, ok := config["timeout"].(string); ok {
		d, err := time.ParseDuration(timeoutStr)
		if err == nil {
			ec.Timeout = d
		}
	}

	modelsRaw, ok := config["models"]
	if !ok {
		return nil, fmt.Errorf("ensemble config requires 'models' list")
	}

	modelsList, ok := modelsRaw.([]interface{})
	if !ok {
		return nil, fmt.Errorf("'models' must be a list")
	}

	for _, item := range modelsList {
		switch v := item.(type) {
		case string:
			ec.Models = append(ec.Models, ModelWeight{Model: v, Weight: 1.0})
		case map[string]interface{}:
			mw := ModelWeight{Weight: 1.0}
			if m, ok := v["model"].(string); ok {
				mw.Model = m
			}
			if w, ok := v["weight"].(float64); ok {
				mw.Weight = w
			}
			if mw.Model == "" {
				return nil, fmt.Errorf("model name is required in models list")
			}
			ec.Models = append(ec.Models, mw)
		default:
			return nil, fmt.Errorf("invalid model entry type")
		}
	}

	if len(ec.Models) == 0 {
		return nil, fmt.Errorf("at least one model is required")
	}

	return ec, nil
}

// Validate checks the ensemble config for correctness.
func (c *EnsembleConfig) Validate() error {
	if len(c.Models) == 0 {
		return fmt.Errorf("at least one model is required")
	}
	switch c.Strategy {
	case StrategyMajorityVote, StrategyWeighted, StrategyJudge:
	default:
		return fmt.Errorf("unknown strategy: %s (must be majority_vote, weighted, or judge)", c.Strategy)
	}
	if c.Strategy == StrategyJudge && c.JudgeModel == "" {
		return fmt.Errorf("judge strategy requires judge_model")
	}
	for _, m := range c.Models {
		if m.Model == "" {
			return fmt.Errorf("model name cannot be empty")
		}
		if m.Weight < 0 {
			return fmt.Errorf("model weight cannot be negative")
		}
	}
	return nil
}
