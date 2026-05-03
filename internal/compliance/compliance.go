// Package compliance provides PII detection, data classification, retention
// policies, regulatory audit trails (SOC 2, HIPAA, GDPR), and configurable
// data redaction rules for workflow step inputs and outputs.
package compliance

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"regexp"
	"sync"
	"time"

	"github.com/google/uuid"
)

// DataClassification labels data sensitivity levels.
type DataClassification string

const (
	ClassPublic        DataClassification = "public"
	ClassInternal      DataClassification = "internal"
	ClassConfidential  DataClassification = "confidential"
	ClassRestricted    DataClassification = "restricted"
)

// PIIType classifies types of personally identifiable information.
type PIIType string

const (
	PIIEmail       PIIType = "email"
	PIIPhone       PIIType = "phone"
	PIISSNType     PIIType = "ssn"
	PIICreditCard  PIIType = "credit_card"
	PIIIPAddress   PIIType = "ip_address"
	PIIName        PIIType = "name"
	PIIAddress     PIIType = "address"
	PIIDateOfBirth PIIType = "date_of_birth"
)

// PIIDetection represents a detected PII instance.
type PIIDetection struct {
	ID             string         `json:"id"`
	ExecutionID    string         `json:"execution_id"`
	StepID         string         `json:"step_id"`
	Type           PIIType        `json:"type"`
	Field          string         `json:"field"`
	Location       string         `json:"location"` // input, output
	Classification DataClassification `json:"classification"`
	Redacted       bool           `json:"redacted"`
	DetectedAt     time.Time      `json:"detected_at"`
}

// RedactionRule configures how PII is redacted.
type RedactionRule struct {
	ID          string  `json:"id"`
	PIIType     PIIType `json:"pii_type"`
	Action      string  `json:"action"` // mask, remove, hash, tokenize
	Replacement string  `json:"replacement,omitempty"`
	Enabled     bool    `json:"enabled"`
}

// RetentionPolicy defines data retention rules per namespace.
type RetentionPolicy struct {
	ID             string             `json:"id"`
	NamespaceID    string             `json:"namespace_id"`
	DataClass      DataClassification `json:"data_classification"`
	RetentionDays  int                `json:"retention_days"`
	AutoPurge      bool               `json:"auto_purge"`
	ArchiveEnabled bool               `json:"archive_enabled"`
}

// ComplianceProfile defines regulatory compliance requirements.
type ComplianceProfile struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Standard    string   `json:"standard"` // soc2, hipaa, gdpr
	Description string   `json:"description"`
	Rules       []string `json:"rules"`
	Enabled     bool     `json:"enabled"`
}

// ApprovalGate requires human approval before certain workflow actions.
type ApprovalGate struct {
	ID             string            `json:"id"`
	WorkflowID     string            `json:"workflow_id"`
	StepID         string            `json:"step_id"`
	RequiredRole   string            `json:"required_role"`
	CostThreshold  float64           `json:"cost_threshold,omitempty"`
	Approvers      []string          `json:"approvers"`
	Status         ApprovalStatus    `json:"status"`
	ApprovedBy     string            `json:"approved_by,omitempty"`
	ApprovedAt     *time.Time        `json:"approved_at,omitempty"`
	CreatedAt      time.Time         `json:"created_at"`
}

// ApprovalStatus tracks the state of an approval gate.
type ApprovalStatus string

const (
	ApprovalPending  ApprovalStatus = "pending"
	ApprovalApproved ApprovalStatus = "approved"
	ApprovalDenied   ApprovalStatus = "denied"
	ApprovalExpired  ApprovalStatus = "expired"
)

// AuditTrailEntry records a compliance-relevant event.
type AuditTrailEntry struct {
	ID            string          `json:"id"`
	Timestamp     time.Time       `json:"timestamp"`
	Actor         string          `json:"actor"`
	Action        string          `json:"action"`
	ResourceType  string          `json:"resource_type"`
	ResourceID    string          `json:"resource_id"`
	Namespace     string          `json:"namespace"`
	Details       json.RawMessage `json:"details,omitempty"`
	IPAddress     string          `json:"ip_address,omitempty"`
	Compliance    []string        `json:"compliance_standards,omitempty"`
	Classification DataClassification `json:"classification"`
}

// PIIDetector scans data for personally identifiable information.
type PIIDetector struct {
	mu       sync.RWMutex
	patterns map[PIIType]*regexp.Regexp
	rules    map[PIIType]*RedactionRule
	logger   *slog.Logger
}

// NewPIIDetector creates a PII detector with built-in patterns.
func NewPIIDetector(logger *slog.Logger) *PIIDetector {
	d := &PIIDetector{
		patterns: make(map[PIIType]*regexp.Regexp),
		rules:    make(map[PIIType]*RedactionRule),
		logger:   logger,
	}
	d.patterns[PIIEmail] = regexp.MustCompile(`[a-zA-Z0-9._%+-]+@[a-zA-Z0-9.-]+\.[a-zA-Z]{2,}`)
	d.patterns[PIIPhone] = regexp.MustCompile(`(\+?1[-.\s]?)?\(?\d{3}\)?[-.\s]?\d{3}[-.\s]?\d{4}`)
	d.patterns[PIISSNType] = regexp.MustCompile(`\b\d{3}-\d{2}-\d{4}\b`)
	d.patterns[PIICreditCard] = regexp.MustCompile(`\b(?:\d{4}[-\s]?){3}\d{4}\b`)
	d.patterns[PIIIPAddress] = regexp.MustCompile(`\b(?:\d{1,3}\.){3}\d{1,3}\b`)

	// Default redaction rules
	for _, piiType := range []PIIType{PIIEmail, PIIPhone, PIISSNType, PIICreditCard, PIIIPAddress} {
		d.rules[piiType] = &RedactionRule{
			ID:          string(piiType),
			PIIType:     piiType,
			Action:      "mask",
			Replacement: "***REDACTED***",
			Enabled:     true,
		}
	}

	return d
}

// Scan checks data for PII and returns detections.
func (d *PIIDetector) Scan(executionID, stepID, location string, data []byte) []PIIDetection {
	if len(data) == 0 {
		return nil
	}

	text := string(data)
	var detections []PIIDetection

	d.mu.RLock()
	defer d.mu.RUnlock()

	for piiType, pattern := range d.patterns {
		matches := pattern.FindAllStringIndex(text, -1)
		for range matches {
			detections = append(detections, PIIDetection{
				ID:             uuid.New().String(),
				ExecutionID:    executionID,
				StepID:         stepID,
				Type:           piiType,
				Location:       location,
				Classification: ClassRestricted,
				DetectedAt:     time.Now().UTC(),
			})
		}
	}

	return detections
}

// Redact applies redaction rules to data and returns the redacted version.
func (d *PIIDetector) Redact(data []byte) []byte {
	if len(data) == 0 {
		return data
	}

	text := string(data)

	d.mu.RLock()
	defer d.mu.RUnlock()

	for piiType, pattern := range d.patterns {
		rule, ok := d.rules[piiType]
		if !ok || !rule.Enabled {
			continue
		}
		switch rule.Action {
		case "mask":
			text = pattern.ReplaceAllString(text, rule.Replacement)
		case "remove":
			text = pattern.ReplaceAllString(text, "")
		}
	}

	return []byte(text)
}

// SetRedactionRule adds or updates a redaction rule.
func (d *PIIDetector) SetRedactionRule(rule RedactionRule) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.rules[rule.PIIType] = &rule
}

// GovernanceEngine manages compliance policies, approval gates, and audit trails.
type GovernanceEngine struct {
	mu              sync.RWMutex
	detector        *PIIDetector
	profiles        map[string]*ComplianceProfile
	retentionPolicies map[string]*RetentionPolicy // namespace → policy
	approvalGates   map[string]*ApprovalGate
	auditTrail      []AuditTrailEntry
	costThresholds  map[string]float64 // namespace → max cost before approval
	logger          *slog.Logger
}

// NewGovernanceEngine creates a new governance engine.
func NewGovernanceEngine(logger *slog.Logger) *GovernanceEngine {
	eng := &GovernanceEngine{
		detector:          NewPIIDetector(logger),
		profiles:          make(map[string]*ComplianceProfile),
		retentionPolicies: make(map[string]*RetentionPolicy),
		approvalGates:     make(map[string]*ApprovalGate),
		costThresholds:    make(map[string]float64),
		logger:            logger,
	}
	eng.registerDefaultProfiles()
	return eng
}

func (g *GovernanceEngine) registerDefaultProfiles() {
	g.profiles["soc2"] = &ComplianceProfile{
		ID:       "soc2",
		Name:     "SOC 2 Type II",
		Standard: "soc2",
		Description: "Service Organization Control 2 compliance",
		Rules:    []string{"audit_all_access", "encrypt_at_rest", "access_control", "change_management"},
		Enabled:  false,
	}
	g.profiles["hipaa"] = &ComplianceProfile{
		ID:       "hipaa",
		Name:     "HIPAA",
		Standard: "hipaa",
		Description: "Health Insurance Portability and Accountability Act",
		Rules:    []string{"phi_detection", "access_logging", "encryption", "minimum_necessary", "breach_notification"},
		Enabled:  false,
	}
	g.profiles["gdpr"] = &ComplianceProfile{
		ID:       "gdpr",
		Name:     "GDPR",
		Standard: "gdpr",
		Description: "General Data Protection Regulation",
		Rules:    []string{"consent_tracking", "right_to_erasure", "data_minimization", "breach_notification_72h", "dpia"},
		Enabled:  false,
	}
}

// EnableProfile enables a compliance profile.
func (g *GovernanceEngine) EnableProfile(profileID string) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	p, ok := g.profiles[profileID]
	if !ok {
		return fmt.Errorf("compliance profile %q not found", profileID)
	}
	p.Enabled = true
	g.logger.Info("compliance profile enabled", slog.String("profile", profileID))
	return nil
}

// ListProfiles returns all compliance profiles.
func (g *GovernanceEngine) ListProfiles() []*ComplianceProfile {
	g.mu.RLock()
	defer g.mu.RUnlock()
	var result []*ComplianceProfile
	for _, p := range g.profiles {
		result = append(result, p)
	}
	return result
}

// SetRetentionPolicy sets a retention policy for a namespace.
func (g *GovernanceEngine) SetRetentionPolicy(policy RetentionPolicy) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if policy.ID == "" {
		policy.ID = uuid.New().String()
	}
	g.retentionPolicies[policy.NamespaceID] = &policy
}

// GetRetentionPolicy returns the retention policy for a namespace.
func (g *GovernanceEngine) GetRetentionPolicy(namespaceID string) *RetentionPolicy {
	g.mu.RLock()
	defer g.mu.RUnlock()
	return g.retentionPolicies[namespaceID]
}

// SetCostThreshold sets the cost approval threshold for a namespace.
func (g *GovernanceEngine) SetCostThreshold(namespaceID string, threshold float64) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.costThresholds[namespaceID] = threshold
}

// CheckCostApproval checks if a cost exceeds the approval threshold.
func (g *GovernanceEngine) CheckCostApproval(namespaceID string, cost float64) bool {
	g.mu.RLock()
	defer g.mu.RUnlock()
	threshold, ok := g.costThresholds[namespaceID]
	if !ok {
		return true // no threshold set, auto-approve
	}
	return cost <= threshold
}

// CreateApprovalGate creates an approval gate for a workflow step.
func (g *GovernanceEngine) CreateApprovalGate(gate ApprovalGate) (*ApprovalGate, error) {
	if gate.WorkflowID == "" || gate.StepID == "" {
		return nil, fmt.Errorf("workflow_id and step_id are required")
	}
	if gate.ID == "" {
		gate.ID = uuid.New().String()
	}
	gate.Status = ApprovalPending
	gate.CreatedAt = time.Now().UTC()

	g.mu.Lock()
	defer g.mu.Unlock()
	g.approvalGates[gate.ID] = &gate
	return &gate, nil
}

// ApproveGate approves an approval gate.
func (g *GovernanceEngine) ApproveGate(gateID, approver string) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	gate, ok := g.approvalGates[gateID]
	if !ok {
		return fmt.Errorf("approval gate %q not found", gateID)
	}
	if gate.Status != ApprovalPending {
		return fmt.Errorf("gate is not pending (status: %s)", gate.Status)
	}
	now := time.Now().UTC()
	gate.Status = ApprovalApproved
	gate.ApprovedBy = approver
	gate.ApprovedAt = &now
	return nil
}

// DenyGate denies an approval gate.
func (g *GovernanceEngine) DenyGate(gateID, denier string) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	gate, ok := g.approvalGates[gateID]
	if !ok {
		return fmt.Errorf("approval gate %q not found", gateID)
	}
	gate.Status = ApprovalDenied
	gate.ApprovedBy = denier
	now := time.Now().UTC()
	gate.ApprovedAt = &now
	return nil
}

// ScanStepData scans step input/output for PII and records detections.
func (g *GovernanceEngine) ScanStepData(ctx context.Context, executionID, stepID string, input, output []byte) []PIIDetection {
	var all []PIIDetection
	all = append(all, g.detector.Scan(executionID, stepID, "input", input)...)
	all = append(all, g.detector.Scan(executionID, stepID, "output", output)...)

	if len(all) > 0 {
		g.logger.Warn("PII detected in step data",
			slog.String("execution_id", executionID),
			slog.String("step_id", stepID),
			slog.Int("detections", len(all)))
	}

	return all
}

// RedactData applies redaction rules to data.
func (g *GovernanceEngine) RedactData(data []byte) []byte {
	return g.detector.Redact(data)
}

// RecordAuditEntry adds an entry to the audit trail.
func (g *GovernanceEngine) RecordAuditEntry(entry AuditTrailEntry) {
	if entry.ID == "" {
		entry.ID = uuid.New().String()
	}
	if entry.Timestamp.IsZero() {
		entry.Timestamp = time.Now().UTC()
	}

	// Tag with applicable compliance standards
	g.mu.RLock()
	for _, p := range g.profiles {
		if p.Enabled {
			entry.Compliance = append(entry.Compliance, p.Standard)
		}
	}
	g.mu.RUnlock()

	g.mu.Lock()
	g.auditTrail = append(g.auditTrail, entry)
	// Keep last 100k entries
	if len(g.auditTrail) > 100000 {
		g.auditTrail = g.auditTrail[len(g.auditTrail)-100000:]
	}
	g.mu.Unlock()
}

// QueryAuditTrail returns audit entries matching filters.
func (g *GovernanceEngine) QueryAuditTrail(namespace, resourceType string, since time.Time, limit int) []AuditTrailEntry {
	g.mu.RLock()
	defer g.mu.RUnlock()

	if limit <= 0 {
		limit = 100
	}

	var result []AuditTrailEntry
	for i := len(g.auditTrail) - 1; i >= 0 && len(result) < limit; i-- {
		entry := g.auditTrail[i]
		if !since.IsZero() && entry.Timestamp.Before(since) {
			continue
		}
		if namespace != "" && entry.Namespace != namespace {
			continue
		}
		if resourceType != "" && entry.ResourceType != resourceType {
			continue
		}
		result = append(result, entry)
	}
	return result
}

// GovernanceDashboard returns a summary of compliance status.
func (g *GovernanceEngine) GovernanceDashboard() map[string]interface{} {
	g.mu.RLock()
	defer g.mu.RUnlock()

	enabledProfiles := 0
	for _, p := range g.profiles {
		if p.Enabled {
			enabledProfiles++
		}
	}

	pendingApprovals := 0
	for _, gate := range g.approvalGates {
		if gate.Status == ApprovalPending {
			pendingApprovals++
		}
	}

	return map[string]interface{}{
		"compliance_profiles":  enabledProfiles,
		"retention_policies":   len(g.retentionPolicies),
		"pending_approvals":    pendingApprovals,
		"total_audit_entries":  len(g.auditTrail),
		"cost_thresholds":      len(g.costThresholds),
	}
}
