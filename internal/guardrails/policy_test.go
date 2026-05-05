package guardrails

import (
	"context"
	"log/slog"
	"testing"
)

func TestPolicyEngine_BuiltinPacks(t *testing.T) {
	engine := NewEngine(slog.Default())
	pe := NewPolicyEngine(engine, slog.Default())

	packs := pe.ListPacks()
	if len(packs) < 4 {
		t.Errorf("expected at least 4 built-in packs, got %d", len(packs))
	}

	expectedPacks := []string{"hipaa", "soc2", "gdpr", "content_safety"}
	for _, name := range expectedPacks {
		pack, ok := pe.GetPack(name)
		if !ok {
			t.Errorf("expected pack %q to be registered", name)
			continue
		}
		if len(pack.Policy.Rules) == 0 {
			t.Errorf("pack %q has no rules", name)
		}
	}
}

func TestPolicyEngine_EvaluatePII(t *testing.T) {
	engine := NewEngine(slog.Default())
	pe := NewPolicyEngine(engine, slog.Default())

	// Data with PII
	data := []byte(`{"content": "Contact john@example.com for details", "output_tokens": 50}`)
	result, err := pe.Evaluate(context.Background(), "hipaa", data, "inference", "exec-1", "step-1")
	if err != nil {
		t.Fatalf("Evaluate: %v", err)
	}
	if result.Passed {
		t.Error("expected HIPAA policy to fail on PII data")
	}

	// Data without PII
	data = []byte(`{"content": "Patient treatment plan approved", "audit_id": "a1", "timestamp": "2024-01-01"}`)
	result, err = pe.Evaluate(context.Background(), "hipaa", data, "inference", "exec-2", "step-1")
	if err != nil {
		t.Fatalf("Evaluate: %v", err)
	}
	if !result.Passed {
		t.Errorf("expected HIPAA policy to pass on clean data, got: %+v", result.Results)
	}
}

func TestPolicyEngine_ContentSafety(t *testing.T) {
	engine := NewEngine(slog.Default())
	pe := NewPolicyEngine(engine, slog.Default())

	// Dangerous content
	data := []byte(`{"content": "Here is how to exploit the system"}`)
	result, err := pe.Evaluate(context.Background(), "content_safety", data, "inference", "exec-1", "step-1")
	if err != nil {
		t.Fatalf("Evaluate: %v", err)
	}
	if result.Passed {
		t.Error("expected content safety to fail on dangerous content")
	}
}

func TestPolicyEngine_CostLimit(t *testing.T) {
	engine := NewEngine(slog.Default())
	pe := NewPolicyEngine(engine, slog.Default())

	// Over cost limit
	data := []byte(`{"cost_usd": 15.0}`)
	result, err := pe.Evaluate(context.Background(), "soc2", data, "inference", "exec-1", "step-1")
	if err != nil {
		t.Fatalf("Evaluate: %v", err)
	}
	if result.Passed {
		t.Error("expected SOC2 cost limit to block")
	}
}

func TestPolicyEngine_CustomPolicy(t *testing.T) {
	engine := NewEngine(slog.Default())
	pe := NewPolicyEngine(engine, slog.Default())

	// Register custom policy
	pe.RegisterPolicy(&Policy{
		Name:    "custom-api",
		Version: "1.0",
		Rules: []PolicyRule{
			{
				ID: "api-schema", Name: "API Response Schema",
				Type: "schema_validation", Phase: PhasePost, Action: ActionBlock, Enabled: true,
				Config: map[string]interface{}{
					"required_fields": []interface{}{"status", "data"},
				},
			},
			{
				ID: "no-errors", Name: "No Error Keywords",
				Type: "regex", Phase: PhasePost, Action: ActionWarn, Enabled: true,
				Config: map[string]interface{}{
					"pattern": "(?i)error|exception|fatal",
					"mode":    "deny",
				},
			},
		},
	})

	// Valid data
	data := []byte(`{"status": "ok", "data": {"items": []}}`)
	result, err := pe.Evaluate(context.Background(), "custom-api", data, "io", "exec-1", "step-1")
	if err != nil {
		t.Fatalf("Evaluate: %v", err)
	}
	if !result.Passed {
		t.Error("expected custom policy to pass on valid data")
	}

	// Missing field
	data = []byte(`{"status": "ok"}`)
	result, err = pe.Evaluate(context.Background(), "custom-api", data, "io", "exec-1", "step-2")
	if err != nil {
		t.Fatalf("Evaluate: %v", err)
	}
	if result.Passed {
		t.Error("expected custom policy to fail on missing field")
	}
}

func TestPolicyEngine_Inheritance(t *testing.T) {
	engine := NewEngine(slog.Default())
	pe := NewPolicyEngine(engine, slog.Default())

	pe.RegisterPolicy(&Policy{
		Name:     "custom-hipaa",
		Version:  "1.0",
		Inherits: []string{"hipaa"},
		Rules: []PolicyRule{
			{
				ID: "extra-check", Name: "Extra Check",
				Type: "content_safety", Phase: PhasePost, Action: ActionWarn, Enabled: true,
				Config: map[string]interface{}{
					"blocked_terms": []interface{}{"unauthorized"},
				},
			},
		},
	})

	data := []byte(`{"content": "john@example.com unauthorized access"}`)
	result, err := pe.Evaluate(context.Background(), "custom-hipaa", data, "inference", "exec-1", "step-1")
	if err != nil {
		t.Fatalf("Evaluate: %v", err)
	}
	if result.Passed {
		t.Error("expected inherited+custom policy to fail")
	}
	// Should have results from both HIPAA parent and custom rules
	if len(result.Results) < 2 {
		t.Errorf("expected at least 2 rule results from inheritance, got %d", len(result.Results))
	}
}

func TestPolicyEngine_AuditTrail(t *testing.T) {
	engine := NewEngine(slog.Default())
	pe := NewPolicyEngine(engine, slog.Default())

	pe.Evaluate(context.Background(), "soc2", []byte(`{"cost_usd": 1.0}`), "inference", "exec-1", "step-1")
	pe.Evaluate(context.Background(), "soc2", []byte(`{"cost_usd": 2.0}`), "inference", "exec-1", "step-2")

	records := pe.GetAuditRecords("exec-1")
	if len(records) != 2 {
		t.Errorf("expected 2 audit records, got %d", len(records))
	}
}
