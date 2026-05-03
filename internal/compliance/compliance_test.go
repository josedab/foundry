package compliance

import (
	"context"
	"io"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"
)

func testLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

// --- PIIDetector Tests ---

func TestPIIDetector_Scan_AllPatterns(t *testing.T) {
	t.Parallel()
	d := NewPIIDetector(testLogger())

	tests := []struct {
		name    string
		data    string
		piiType PIIType
	}{
		{"email", "contact user@example.com for info", PIIEmail},
		{"phone", "call me at 555-123-4567", PIIPhone},
		{"ssn", "my SSN is 123-45-6789", PIISSNType},
		{"credit_card", "card 4111 1111 1111 1111", PIICreditCard},
		{"ip_address", "server at 192.168.1.100", PIIIPAddress},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			detections := d.Scan("exec-1", "step-1", "input", []byte(tt.data))
			if len(detections) == 0 {
				t.Fatalf("expected PII detection for %s, got none", tt.piiType)
			}
			found := false
			for _, det := range detections {
				if det.Type == tt.piiType {
					found = true
					if det.ExecutionID != "exec-1" {
						t.Errorf("expected execution_id exec-1, got %s", det.ExecutionID)
					}
					if det.Classification != ClassRestricted {
						t.Errorf("expected classification restricted, got %s", det.Classification)
					}
				}
			}
			if !found {
				t.Errorf("expected detection of type %s", tt.piiType)
			}
		})
	}
}

func TestPIIDetector_Scan_EmptyData(t *testing.T) {
	d := NewPIIDetector(testLogger())
	if got := d.Scan("e", "s", "input", nil); got != nil {
		t.Errorf("expected nil for empty data, got %v", got)
	}
	if got := d.Scan("e", "s", "input", []byte{}); got != nil {
		t.Errorf("expected nil for empty byte slice, got %v", got)
	}
}

func TestPIIDetector_Scan_NoMatch(t *testing.T) {
	d := NewPIIDetector(testLogger())
	detections := d.Scan("e", "s", "input", []byte("hello world no pii here"))
	if len(detections) != 0 {
		t.Errorf("expected no detections, got %d", len(detections))
	}
}

func TestPIIDetector_Redact(t *testing.T) {
	d := NewPIIDetector(testLogger())

	input := []byte("Email: user@test.com, SSN: 123-45-6789")
	redacted := d.Redact(input)
	result := string(redacted)

	if strings.Contains(result, "user@test.com") {
		t.Error("email should be redacted")
	}
	if strings.Contains(result, "123-45-6789") {
		t.Error("SSN should be redacted")
	}
	if !strings.Contains(result, "***REDACTED***") {
		t.Error("expected redaction replacement")
	}
}

func TestPIIDetector_Redact_Empty(t *testing.T) {
	d := NewPIIDetector(testLogger())
	if got := d.Redact(nil); got != nil {
		t.Errorf("expected nil for nil input, got %v", got)
	}
	if got := d.Redact([]byte{}); len(got) != 0 {
		t.Errorf("expected empty for empty input, got %v", got)
	}
}

func TestPIIDetector_SetRedactionRule_Remove(t *testing.T) {
	d := NewPIIDetector(testLogger())
	d.SetRedactionRule(RedactionRule{
		ID:      "email",
		PIIType: PIIEmail,
		Action:  "remove",
		Enabled: true,
	})

	input := []byte("contact user@test.com please")
	redacted := string(d.Redact(input))
	if strings.Contains(redacted, "user@test.com") {
		t.Error("email should be removed")
	}
	if strings.Contains(redacted, "***REDACTED***") {
		t.Error("should remove not mask")
	}
}

// --- GovernanceEngine Tests ---

func TestGovernanceEngine_EnableProfile(t *testing.T) {
	eng := NewGovernanceEngine(testLogger())

	tests := []struct {
		name      string
		profileID string
		wantErr   bool
	}{
		{"soc2", "soc2", false},
		{"hipaa", "hipaa", false},
		{"gdpr", "gdpr", false},
		{"unknown", "pci-dss", true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := eng.EnableProfile(tt.profileID)
			if (err != nil) != tt.wantErr {
				t.Errorf("EnableProfile(%q) error = %v, wantErr %v", tt.profileID, err, tt.wantErr)
			}
		})
	}

	// Verify enabled
	profiles := eng.ListProfiles()
	for _, p := range profiles {
		if p.Standard == "soc2" && !p.Enabled {
			t.Error("soc2 should be enabled")
		}
	}
}

func TestGovernanceEngine_ApprovalGateLifecycle(t *testing.T) {
	eng := NewGovernanceEngine(testLogger())

	// Create gate
	gate, err := eng.CreateApprovalGate(ApprovalGate{
		WorkflowID: "wf-1",
		StepID:     "step-1",
	})
	if err != nil {
		t.Fatal(err)
	}
	if gate.Status != ApprovalPending {
		t.Errorf("expected pending, got %s", gate.Status)
	}

	// Approve
	if err := eng.ApproveGate(gate.ID, "admin"); err != nil {
		t.Fatal(err)
	}

	// Double-approve should fail
	if err := eng.ApproveGate(gate.ID, "admin"); err == nil {
		t.Error("expected error on double-approve")
	}
}

func TestGovernanceEngine_ApprovalGate_Deny(t *testing.T) {
	eng := NewGovernanceEngine(testLogger())

	gate, err := eng.CreateApprovalGate(ApprovalGate{
		WorkflowID: "wf-1",
		StepID:     "step-1",
	})
	if err != nil {
		t.Fatal(err)
	}

	if err := eng.DenyGate(gate.ID, "admin"); err != nil {
		t.Fatal(err)
	}
}

func TestGovernanceEngine_ApprovalGate_ValidationError(t *testing.T) {
	eng := NewGovernanceEngine(testLogger())
	_, err := eng.CreateApprovalGate(ApprovalGate{})
	if err == nil {
		t.Error("expected validation error for empty workflow/step")
	}
}

func TestGovernanceEngine_ApproveGate_NotFound(t *testing.T) {
	eng := NewGovernanceEngine(testLogger())
	if err := eng.ApproveGate("nonexistent", "admin"); err == nil {
		t.Error("expected error for nonexistent gate")
	}
}

func TestGovernanceEngine_DenyGate_NotFound(t *testing.T) {
	eng := NewGovernanceEngine(testLogger())
	if err := eng.DenyGate("nonexistent", "admin"); err == nil {
		t.Error("expected error for nonexistent gate")
	}
}

func TestGovernanceEngine_CheckCostApproval(t *testing.T) {
	eng := NewGovernanceEngine(testLogger())
	eng.SetCostThreshold("ns-1", 10.0)

	if !eng.CheckCostApproval("ns-1", 5.0) {
		t.Error("cost below threshold should be approved")
	}
	if !eng.CheckCostApproval("ns-1", 10.0) {
		t.Error("cost at threshold should be approved")
	}
	if eng.CheckCostApproval("ns-1", 15.0) {
		t.Error("cost above threshold should not be approved")
	}
	// No threshold set → auto-approve
	if !eng.CheckCostApproval("ns-unknown", 1000.0) {
		t.Error("no threshold set should auto-approve")
	}
}

func TestGovernanceEngine_RecordAuditEntry_Rotation(t *testing.T) {
	eng := NewGovernanceEngine(testLogger())
	// Directly test rotation logic: pre-fill with entries near the limit
	eng.mu.Lock()
	eng.auditTrail = make([]AuditTrailEntry, 100000)
	eng.mu.Unlock()

	eng.RecordAuditEntry(AuditTrailEntry{
		Actor:  "test",
		Action: "overflow",
	})

	eng.mu.RLock()
	count := len(eng.auditTrail)
	eng.mu.RUnlock()

	if count > 100000 {
		t.Errorf("expected audit trail to be capped at 100000, got %d", count)
	}
}

func TestGovernanceEngine_RecordAuditEntry_ComplianceTags(t *testing.T) {
	eng := NewGovernanceEngine(testLogger())
	_ = eng.EnableProfile("soc2")

	eng.RecordAuditEntry(AuditTrailEntry{
		Actor:  "admin",
		Action: "read",
	})

	entries := eng.QueryAuditTrail("", "", time.Time{}, 10)
	if len(entries) == 0 {
		t.Fatal("expected at least one entry")
	}
	found := false
	for _, s := range entries[0].Compliance {
		if s == "soc2" {
			found = true
		}
	}
	if !found {
		t.Error("expected soc2 compliance tag on entry")
	}
}

func TestGovernanceEngine_QueryAuditTrail_Filters(t *testing.T) {
	eng := NewGovernanceEngine(testLogger())
	now := time.Now().UTC()

	eng.RecordAuditEntry(AuditTrailEntry{
		Actor: "a", Action: "create", Namespace: "ns1", ResourceType: "workflow", Timestamp: now,
	})
	eng.RecordAuditEntry(AuditTrailEntry{
		Actor: "b", Action: "delete", Namespace: "ns2", ResourceType: "execution", Timestamp: now,
	})

	// Filter by namespace
	results := eng.QueryAuditTrail("ns1", "", time.Time{}, 10)
	if len(results) != 1 {
		t.Errorf("expected 1 result for ns1, got %d", len(results))
	}

	// Filter by resource type
	results = eng.QueryAuditTrail("", "execution", time.Time{}, 10)
	if len(results) != 1 {
		t.Errorf("expected 1 result for execution type, got %d", len(results))
	}

	// Filter by time (future) should return nothing
	results = eng.QueryAuditTrail("", "", now.Add(time.Hour), 10)
	if len(results) != 0 {
		t.Errorf("expected 0 results for future time, got %d", len(results))
	}
}

func TestGovernanceEngine_ScanStepData(t *testing.T) {
	eng := NewGovernanceEngine(testLogger())
	detections := eng.ScanStepData(context.Background(), "exec-1", "step-1",
		[]byte("user@test.com"), []byte("SSN: 123-45-6789"))
	if len(detections) < 2 {
		t.Errorf("expected at least 2 detections (input+output), got %d", len(detections))
	}
}

func TestGovernanceEngine_ScanStepData_Concurrent(t *testing.T) {
	eng := NewGovernanceEngine(testLogger())
	var wg sync.WaitGroup
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			eng.ScanStepData(context.Background(), "exec-1", "step-1",
				[]byte("user@test.com"), []byte("clean data"))
		}()
	}
	wg.Wait()
}

func TestGovernanceEngine_Dashboard(t *testing.T) {
	eng := NewGovernanceEngine(testLogger())
	_ = eng.EnableProfile("soc2")
	eng.SetCostThreshold("ns1", 5.0)

	dashboard := eng.GovernanceDashboard()
	if dashboard["compliance_profiles"].(int) != 1 {
		t.Errorf("expected 1 enabled profile, got %v", dashboard["compliance_profiles"])
	}
	if dashboard["cost_thresholds"].(int) != 1 {
		t.Errorf("expected 1 cost threshold, got %v", dashboard["cost_thresholds"])
	}
}
