package guardrails

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"
)

// Policy is a declarative guardrail policy definition.
type Policy struct {
	Name        string       `yaml:"name" json:"name"`
	Version     string       `yaml:"version" json:"version"`
	Description string       `yaml:"description,omitempty" json:"description,omitempty"`
	Inherits    []string     `yaml:"inherits,omitempty" json:"inherits,omitempty"`
	Rules       []PolicyRule `yaml:"rules" json:"rules"`
}

// PolicyRule defines a single guardrail rule.
type PolicyRule struct {
	ID          string                 `yaml:"id" json:"id"`
	Name        string                 `yaml:"name" json:"name"`
	Type        string                 `yaml:"type" json:"type"` // pii_check, schema_validation, cost_limit, content_safety, regex, custom
	Phase       Phase                  `yaml:"phase" json:"phase"` // pre, post
	Action      PolicyAction           `yaml:"action" json:"action"` // block, warn, log
	Enabled     bool                   `yaml:"enabled" json:"enabled"`
	StepTypes   []string               `yaml:"step_types,omitempty" json:"step_types,omitempty"`
	Config      map[string]interface{} `yaml:"config,omitempty" json:"config,omitempty"`
	Description string                 `yaml:"description,omitempty" json:"description,omitempty"`
}

// PolicyAction defines what to do when a rule is triggered.
type PolicyAction string

const (
	ActionBlock PolicyAction = "block"
	ActionWarn  PolicyAction = "warn"
	ActionLog   PolicyAction = "log"
)

// PolicyEvalResult is the result of evaluating a policy.
type PolicyEvalResult struct {
	PolicyName string             `json:"policy_name"`
	Passed     bool               `json:"passed"`
	Results    []RuleEvalResult   `json:"results"`
	Timestamp  time.Time          `json:"timestamp"`
}

// RuleEvalResult is the result of evaluating a single rule.
type RuleEvalResult struct {
	RuleID    string       `json:"rule_id"`
	RuleName  string       `json:"rule_name"`
	Passed    bool         `json:"passed"`
	Action    PolicyAction `json:"action"`
	Messages  []string     `json:"messages,omitempty"`
}

// AuditRecord records policy evaluation for compliance.
type AuditRecord struct {
	ID          string           `json:"id"`
	ExecutionID string           `json:"execution_id"`
	StepID      string           `json:"step_id"`
	PolicyName  string           `json:"policy_name"`
	Result      PolicyEvalResult `json:"result"`
	DataHash    string           `json:"data_hash,omitempty"`
	Timestamp   time.Time        `json:"timestamp"`
}

// PolicyEngine evaluates declarative policies against step data.
type PolicyEngine struct {
	mu       sync.RWMutex
	policies map[string]*Policy
	packs    map[string]*PolicyPack
	audit    []AuditRecord
	engine   *Engine
	logger   *slog.Logger
}

// NewPolicyEngine creates a new policy engine.
func NewPolicyEngine(engine *Engine, logger *slog.Logger) *PolicyEngine {
	pe := &PolicyEngine{
		policies: make(map[string]*Policy),
		packs:    make(map[string]*PolicyPack),
		engine:   engine,
		logger:   logger,
	}
	pe.RegisterBuiltinPacks()
	return pe
}

// RegisterPolicy adds a policy to the engine.
func (pe *PolicyEngine) RegisterPolicy(policy *Policy) {
	pe.mu.Lock()
	defer pe.mu.Unlock()
	pe.policies[policy.Name] = policy
}

// GetPolicy returns a policy by name.
func (pe *PolicyEngine) GetPolicy(name string) (*Policy, bool) {
	pe.mu.RLock()
	defer pe.mu.RUnlock()
	p, ok := pe.policies[name]
	return p, ok
}

// ListPolicies returns all registered policies.
func (pe *PolicyEngine) ListPolicies() []*Policy {
	pe.mu.RLock()
	defer pe.mu.RUnlock()
	result := make([]*Policy, 0, len(pe.policies))
	for _, p := range pe.policies {
		result = append(result, p)
	}
	return result
}

// Evaluate runs a policy against step data.
func (pe *PolicyEngine) Evaluate(ctx context.Context, policyName string, data []byte, stepType, executionID, stepID string) (*PolicyEvalResult, error) {
	pe.mu.RLock()
	policy, ok := pe.policies[policyName]
	pe.mu.RUnlock()

	if !ok {
		return nil, fmt.Errorf("policy %q not found", policyName)
	}

	result := &PolicyEvalResult{
		PolicyName: policyName,
		Passed:     true,
		Timestamp:  time.Now().UTC(),
	}

	// Process inherited policies first
	for _, parentName := range policy.Inherits {
		parentResult, err := pe.Evaluate(ctx, parentName, data, stepType, executionID, stepID)
		if err != nil {
			pe.logger.Warn("inherited policy evaluation failed",
				slog.String("parent", parentName), slog.String("error", err.Error()))
			continue
		}
		result.Results = append(result.Results, parentResult.Results...)
		if !parentResult.Passed {
			result.Passed = false
		}
	}

	for _, rule := range policy.Rules {
		if !rule.Enabled {
			continue
		}

		// Filter by step type
		if len(rule.StepTypes) > 0 {
			matched := false
			for _, st := range rule.StepTypes {
				if st == stepType {
					matched = true
					break
				}
			}
			if !matched {
				continue
			}
		}

		ruleResult := pe.evaluateRule(ctx, rule, data)
		result.Results = append(result.Results, ruleResult)

		if !ruleResult.Passed && ruleResult.Action == ActionBlock {
			result.Passed = false
		}
	}

	// Record audit entry
	pe.mu.Lock()
	pe.audit = append(pe.audit, AuditRecord{
		ExecutionID: executionID,
		StepID:      stepID,
		PolicyName:  policyName,
		Result:      *result,
		Timestamp:   time.Now().UTC(),
	})
	if len(pe.audit) > 10000 {
		pe.audit = pe.audit[len(pe.audit)-10000:]
	}
	pe.mu.Unlock()

	return result, nil
}

func (pe *PolicyEngine) evaluateRule(_ context.Context, rule PolicyRule, data []byte) RuleEvalResult {
	result := RuleEvalResult{
		RuleID:   rule.ID,
		RuleName: rule.Name,
		Passed:   true,
		Action:   rule.Action,
	}

	content := string(data)

	switch rule.Type {
	case "pii_check":
		patterns := defaultPIIPatterns()
		for name, pattern := range patterns {
			if pattern.MatchString(content) {
				result.Passed = false
				result.Messages = append(result.Messages, fmt.Sprintf("PII detected: %s", name))
			}
		}

	case "content_safety":
		blockedTerms := getStringSlice(rule.Config, "blocked_terms")
		for _, term := range blockedTerms {
			if strings.Contains(strings.ToLower(content), strings.ToLower(term)) {
				result.Passed = false
				result.Messages = append(result.Messages, fmt.Sprintf("blocked content: %q", term))
			}
		}

	case "cost_limit":
		maxCost := getFloat(rule.Config, "max_cost_usd")
		if maxCost > 0 {
			var obj map[string]interface{}
			if err := json.Unmarshal(data, &obj); err == nil {
				if cost, ok := obj["cost_usd"].(float64); ok && cost > maxCost {
					result.Passed = false
					result.Messages = append(result.Messages, fmt.Sprintf("cost $%.4f exceeds limit $%.4f", cost, maxCost))
				}
			}
		}

	case "schema_validation":
		requiredFields := getStringSlice(rule.Config, "required_fields")
		if len(requiredFields) > 0 {
			var obj map[string]interface{}
			if err := json.Unmarshal(data, &obj); err != nil {
				result.Passed = false
				result.Messages = append(result.Messages, "output is not valid JSON")
			} else {
				for _, field := range requiredFields {
					if _, ok := obj[field]; !ok {
						result.Passed = false
						result.Messages = append(result.Messages, fmt.Sprintf("missing required field: %s", field))
					}
				}
			}
		}

	case "max_tokens":
		maxTokens := getFloat(rule.Config, "max_tokens")
		if maxTokens > 0 {
			var obj map[string]interface{}
			if err := json.Unmarshal(data, &obj); err == nil {
				if tokens, ok := obj["output_tokens"].(float64); ok && tokens > maxTokens {
					result.Passed = false
					result.Messages = append(result.Messages, fmt.Sprintf("output tokens %.0f exceeds limit %.0f", tokens, maxTokens))
				}
			}
		}

	case "regex":
		pattern := getString(rule.Config, "pattern")
		if pattern != "" {
			re, err := regexp.Compile(pattern)
			if err != nil {
				result.Messages = append(result.Messages, fmt.Sprintf("invalid regex: %v", err))
			} else {
				mode := getString(rule.Config, "mode")
				if mode == "deny" {
					if re.MatchString(content) {
						result.Passed = false
						result.Messages = append(result.Messages, fmt.Sprintf("content matches denied pattern: %s", pattern))
					}
				} else {
					if !re.MatchString(content) {
						result.Passed = false
						result.Messages = append(result.Messages, fmt.Sprintf("content does not match required pattern: %s", pattern))
					}
				}
			}
		}

	default:
		// Check registered guardrails in the engine
		if pe.engine != nil {
			hookConfig := HookConfig{
				Type:     rule.Type,
				Severity: Severity(rule.Action),
				Config:   rule.Config,
			}
			violations, _ := pe.engine.RunHooks(context.Background(), []HookConfig{hookConfig}, data, "", "", PhasePre)
			if len(violations) > 0 {
				result.Passed = false
				for _, v := range violations {
					result.Messages = append(result.Messages, v.Message)
				}
			}
		}
	}

	return result
}

func defaultPIIPatterns() map[string]*regexp.Regexp {
	return map[string]*regexp.Regexp{
		"email": regexp.MustCompile(`[a-zA-Z0-9._%+-]+@[a-zA-Z0-9.-]+\.[a-zA-Z]{2,}`),
		"phone": regexp.MustCompile(`\b\d{3}[-.]?\d{3}[-.]?\d{4}\b`),
		"ssn":   regexp.MustCompile(`\b\d{3}-\d{2}-\d{4}\b`),
		"credit_card": regexp.MustCompile(`\b\d{4}[-\s]?\d{4}[-\s]?\d{4}[-\s]?\d{4}\b`),
	}
}

// PolicyPack is a pre-built collection of rules for a compliance framework.
type PolicyPack struct {
	Name        string   `json:"name"`
	Version     string   `json:"version"`
	Framework   string   `json:"framework"` // hipaa, soc2, gdpr, content_safety
	Description string   `json:"description"`
	Policy      Policy   `json:"policy"`
}

// RegisterBuiltinPacks registers pre-built policy packs.
func (pe *PolicyEngine) RegisterBuiltinPacks() {
	packs := []PolicyPack{
		{
			Name: "hipaa", Version: "1.0", Framework: "hipaa",
			Description: "HIPAA compliance guardrails for healthcare data",
			Policy: Policy{
				Name: "hipaa", Version: "1.0",
				Rules: []PolicyRule{
					{ID: "hipaa-pii", Name: "PHI Detection", Type: "pii_check", Phase: PhasePost, Action: ActionBlock, Enabled: true,
						Description: "Detect Protected Health Information in outputs"},
					{ID: "hipaa-schema", Name: "Audit Fields", Type: "schema_validation", Phase: PhasePost, Action: ActionWarn, Enabled: true,
						Config: map[string]interface{}{"required_fields": []interface{}{"audit_id", "timestamp"}},
						Description: "Ensure audit fields are present"},
				},
			},
		},
		{
			Name: "soc2", Version: "1.0", Framework: "soc2",
			Description: "SOC 2 compliance guardrails",
			Policy: Policy{
				Name: "soc2", Version: "1.0",
				Rules: []PolicyRule{
					{ID: "soc2-pii", Name: "PII Detection", Type: "pii_check", Phase: PhasePost, Action: ActionWarn, Enabled: true},
					{ID: "soc2-cost", Name: "Cost Limit", Type: "cost_limit", Phase: PhasePre, Action: ActionBlock, Enabled: true,
						Config: map[string]interface{}{"max_cost_usd": 10.0},
						Description: "Prevent excessive costs per step"},
				},
			},
		},
		{
			Name: "gdpr", Version: "1.0", Framework: "gdpr",
			Description: "GDPR compliance guardrails for EU data protection",
			Policy: Policy{
				Name: "gdpr", Version: "1.0",
				Rules: []PolicyRule{
					{ID: "gdpr-pii", Name: "Personal Data Detection", Type: "pii_check", Phase: PhasePost, Action: ActionBlock, Enabled: true,
						Description: "Block outputs containing personal data"},
					{ID: "gdpr-consent", Name: "Consent Check", Type: "schema_validation", Phase: PhasePre, Action: ActionWarn, Enabled: true,
						Config: map[string]interface{}{"required_fields": []interface{}{"consent_verified"}},
						Description: "Verify consent before processing"},
				},
			},
		},
		{
			Name: "content_safety", Version: "1.0", Framework: "content_safety",
			Description: "Content safety guardrails for LLM outputs",
			Policy: Policy{
				Name: "content_safety", Version: "1.0",
				Rules: []PolicyRule{
					{ID: "cs-blocked", Name: "Blocked Content", Type: "content_safety", Phase: PhasePost, Action: ActionBlock, Enabled: true,
						Config: map[string]interface{}{
							"blocked_terms": []interface{}{"hack", "exploit", "malware", "jailbreak"},
						},
						Description: "Block dangerous content in outputs"},
					{ID: "cs-length", Name: "Max Output Length", Type: "max_tokens", Phase: PhasePost, Action: ActionWarn, Enabled: true,
						Config: map[string]interface{}{"max_tokens": 10000.0},
						Description: "Warn on excessively long outputs"},
				},
			},
		},
	}

	for _, pack := range packs {
		pe.mu.Lock()
		pe.packs[pack.Name] = &pack
		pe.policies[pack.Policy.Name] = &pack.Policy
		pe.mu.Unlock()
	}
}

// GetPack returns a policy pack by name.
func (pe *PolicyEngine) GetPack(name string) (*PolicyPack, bool) {
	pe.mu.RLock()
	defer pe.mu.RUnlock()
	pack, ok := pe.packs[name]
	return pack, ok
}

// ListPacks returns all registered policy packs.
func (pe *PolicyEngine) ListPacks() []*PolicyPack {
	pe.mu.RLock()
	defer pe.mu.RUnlock()
	result := make([]*PolicyPack, 0, len(pe.packs))
	for _, p := range pe.packs {
		result = append(result, p)
	}
	return result
}

// GetAuditRecords returns audit records for an execution.
func (pe *PolicyEngine) GetAuditRecords(executionID string) []AuditRecord {
	pe.mu.RLock()
	defer pe.mu.RUnlock()
	var result []AuditRecord
	for _, r := range pe.audit {
		if executionID == "" || r.ExecutionID == executionID {
			result = append(result, r)
		}
	}
	return result
}

// Helper functions for config access.
func getStringSlice(config map[string]interface{}, key string) []string {
	if config == nil {
		return nil
	}
	val, ok := config[key]
	if !ok {
		return nil
	}
	switch v := val.(type) {
	case []string:
		return v
	case []interface{}:
		result := make([]string, 0, len(v))
		for _, item := range v {
			if s, ok := item.(string); ok {
				result = append(result, s)
			}
		}
		return result
	}
	return nil
}

func getFloat(config map[string]interface{}, key string) float64 {
	if config == nil {
		return 0
	}
	if v, ok := config[key].(float64); ok {
		return v
	}
	return 0
}

func getString(config map[string]interface{}, key string) string {
	if config == nil {
		return ""
	}
	if v, ok := config[key].(string); ok {
		return v
	}
	return ""
}

// PolicyAPIHandler provides HTTP handlers for policy management.
type PolicyAPIHandler struct {
	engine *PolicyEngine
	logger *slog.Logger
}

// NewPolicyAPIHandler creates policy API handlers.
func NewPolicyAPIHandler(engine *PolicyEngine, logger *slog.Logger) *PolicyAPIHandler {
	return &PolicyAPIHandler{engine: engine, logger: logger}
}

// HandleListPolicies returns all policies.
func (h *PolicyAPIHandler) HandleListPolicies(w http.ResponseWriter, _ *http.Request) {
	policies := h.engine.ListPolicies()
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(policies) //nolint:errcheck
}

// HandleListPacks returns all policy packs.
func (h *PolicyAPIHandler) HandleListPacks(w http.ResponseWriter, _ *http.Request) {
	packs := h.engine.ListPacks()
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(packs) //nolint:errcheck
}

// HandleEvaluatePolicy evaluates data against a policy.
func (h *PolicyAPIHandler) HandleEvaluatePolicy(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	var req struct {
		PolicyName  string          `json:"policy_name"`
		Data        json.RawMessage `json:"data"`
		StepType    string          `json:"step_type"`
		ExecutionID string          `json:"execution_id"`
		StepID      string          `json:"step_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "invalid request", http.StatusBadRequest)
		return
	}
	result, err := h.engine.Evaluate(r.Context(), req.PolicyName, req.Data, req.StepType, req.ExecutionID, req.StepID)
	if err != nil {
		http.Error(w, "policy not found", http.StatusNotFound)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(result) //nolint:errcheck
}

// HandleGetAudit returns audit records.
func (h *PolicyAPIHandler) HandleGetAudit(w http.ResponseWriter, r *http.Request) {
	executionID := r.URL.Query().Get("execution_id")
	records := h.engine.GetAuditRecords(executionID)
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(records) //nolint:errcheck
}
