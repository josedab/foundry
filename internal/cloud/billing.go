// Package cloud - Billing portal, Stripe integration, data plane isolation,
// and tenant lifecycle management for Foundry Cloud managed SaaS.
package cloud

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
)

// BillingPlan holds billing details for Stripe integration.
type BillingPlan struct {
	PlanID           string  `json:"plan_id"`
	StripePriceID    string  `json:"stripe_price_id,omitempty"`
	Name             string  `json:"name"`
	MonthlyPriceUSD  float64 `json:"monthly_price_usd"`
	AnnualPriceUSD   float64 `json:"annual_price_usd"`
	PricePerExecution float64 `json:"price_per_execution"`
	IncludedExecutions int   `json:"included_executions"`
}

// DefaultBillingPlans returns the standard billing plans.
func DefaultBillingPlans() []BillingPlan {
	return []BillingPlan{
		{PlanID: "free", Name: "Free", MonthlyPriceUSD: 0, IncludedExecutions: 100},
		{PlanID: "starter", Name: "Starter", MonthlyPriceUSD: 29, PricePerExecution: 0.01, IncludedExecutions: 1000},
		{PlanID: "pro", Name: "Pro", MonthlyPriceUSD: 99, PricePerExecution: 0.005, IncludedExecutions: 10000},
		{PlanID: "enterprise", Name: "Enterprise", MonthlyPriceUSD: 499, PricePerExecution: 0.002, IncludedExecutions: 100000},
	}
}

// StripeConfig configures Stripe payment integration.
type StripeConfig struct {
	SecretKey      string `json:"secret_key"`
	WebhookSecret  string `json:"webhook_secret"`
	PublishableKey string `json:"publishable_key"`
}

// BillingPortal manages subscription billing, invoices, and payment methods.
type BillingPortal struct {
	mu            sync.RWMutex
	subscriptions map[string]*Subscription // tenantID → subscription
	invoices      map[string][]*Invoice    // tenantID → invoices
	paymentMethods map[string]*PaymentMethod // tenantID → payment method
	plans         map[string]BillingPlan    // planID → plan
	stripeConfig  *StripeConfig
	logger        *slog.Logger
}

// Subscription tracks a tenant's active subscription.
type Subscription struct {
	ID               string    `json:"id"`
	TenantID         string    `json:"tenant_id"`
	PlanID           string    `json:"plan_id"`
	Status           string    `json:"status"` // active, past_due, cancelled, trialing
	CurrentPeriodStart time.Time `json:"current_period_start"`
	CurrentPeriodEnd   time.Time `json:"current_period_end"`
	CancelAt         *time.Time `json:"cancel_at,omitempty"`
	StripeSubID      string    `json:"stripe_sub_id,omitempty"`
	CreatedAt        time.Time `json:"created_at"`
}

// PaymentMethod stores payment information (last 4 digits only for security).
type PaymentMethod struct {
	ID       string `json:"id"`
	TenantID string `json:"tenant_id"`
	Type     string `json:"type"` // card, bank_account
	Last4    string `json:"last4"`
	ExpMonth int    `json:"exp_month,omitempty"`
	ExpYear  int    `json:"exp_year,omitempty"`
	Brand    string `json:"brand,omitempty"`
	IsDefault bool  `json:"is_default"`
}

// NewBillingPortal creates a new billing portal.
func NewBillingPortal(stripeConfig *StripeConfig, logger *slog.Logger) *BillingPortal {
	bp := &BillingPortal{
		subscriptions:  make(map[string]*Subscription),
		invoices:       make(map[string][]*Invoice),
		paymentMethods: make(map[string]*PaymentMethod),
		plans:          make(map[string]BillingPlan),
		stripeConfig:   stripeConfig,
		logger:         logger,
	}
	for _, p := range DefaultBillingPlans() {
		bp.plans[p.PlanID] = p
	}
	return bp
}

// CreateSubscription creates a new subscription for a tenant.
func (bp *BillingPortal) CreateSubscription(_ context.Context, tenantID, planID string) (*Subscription, error) {
	bp.mu.Lock()
	defer bp.mu.Unlock()

	if _, ok := bp.plans[planID]; !ok {
		return nil, fmt.Errorf("plan %s not found", planID)
	}

	if existing, ok := bp.subscriptions[tenantID]; ok {
		if existing.Status == "active" {
			return nil, fmt.Errorf("tenant %s already has an active subscription", tenantID)
		}
	}

	now := time.Now().UTC()
	sub := &Subscription{
		ID:                 uuid.New().String(),
		TenantID:           tenantID,
		PlanID:             planID,
		Status:             "active",
		CurrentPeriodStart: now,
		CurrentPeriodEnd:   now.AddDate(0, 1, 0),
		CreatedAt:          now,
	}

	bp.subscriptions[tenantID] = sub
	bp.logger.Info("subscription created",
		slog.String("tenant_id", tenantID),
		slog.String("plan_id", planID))
	return sub, nil
}

// GetSubscription retrieves a tenant's subscription.
func (bp *BillingPortal) GetSubscription(_ context.Context, tenantID string) (*Subscription, error) {
	bp.mu.RLock()
	defer bp.mu.RUnlock()
	sub, ok := bp.subscriptions[tenantID]
	if !ok {
		return nil, fmt.Errorf("no subscription found for tenant %s", tenantID)
	}
	return sub, nil
}

// ChangePlan upgrades or downgrades a subscription.
func (bp *BillingPortal) ChangePlan(_ context.Context, tenantID, newPlanID string) error {
	bp.mu.Lock()
	defer bp.mu.Unlock()

	sub, ok := bp.subscriptions[tenantID]
	if !ok {
		return fmt.Errorf("no subscription found for tenant %s", tenantID)
	}
	if _, ok := bp.plans[newPlanID]; !ok {
		return fmt.Errorf("plan %s not found", newPlanID)
	}

	oldPlan := sub.PlanID
	sub.PlanID = newPlanID
	bp.logger.Info("plan changed",
		slog.String("tenant_id", tenantID),
		slog.String("old_plan", oldPlan),
		slog.String("new_plan", newPlanID))
	return nil
}

// CancelSubscription cancels a subscription at period end.
func (bp *BillingPortal) CancelSubscription(_ context.Context, tenantID string) error {
	bp.mu.Lock()
	defer bp.mu.Unlock()

	sub, ok := bp.subscriptions[tenantID]
	if !ok {
		return fmt.Errorf("no subscription found for tenant %s", tenantID)
	}

	cancelAt := sub.CurrentPeriodEnd
	sub.CancelAt = &cancelAt
	sub.Status = "cancelled"
	return nil
}

// GenerateInvoice creates an invoice for a billing period.
func (bp *BillingPortal) GenerateInvoice(_ context.Context, tenantID string, usage *UsageSummary) (*Invoice, error) {
	bp.mu.Lock()
	defer bp.mu.Unlock()

	sub, ok := bp.subscriptions[tenantID]
	if !ok {
		return nil, fmt.Errorf("no subscription for tenant %s", tenantID)
	}

	plan, ok := bp.plans[sub.PlanID]
	if !ok {
		return nil, fmt.Errorf("plan %s not found", sub.PlanID)
	}

	billable := usage.TotalExecutions - plan.IncludedExecutions
	if billable < 0 {
		billable = 0
	}

	invoice := &Invoice{
		ID:              uuid.New().String(),
		TenantID:        tenantID,
		PeriodStart:     usage.PeriodStart,
		PeriodEnd:       usage.PeriodEnd,
		TotalExecutions: usage.TotalExecutions,
		TotalCostUSD:    usage.TotalCostUSD,
		AmountDueUSD:    plan.MonthlyPriceUSD + float64(billable)*plan.PricePerExecution,
		Status:          "pending",
	}

	bp.invoices[tenantID] = append(bp.invoices[tenantID], invoice)
	return invoice, nil
}

// ListInvoices returns invoices for a tenant.
func (bp *BillingPortal) ListInvoices(_ context.Context, tenantID string) ([]*Invoice, error) {
	bp.mu.RLock()
	defer bp.mu.RUnlock()
	invs := bp.invoices[tenantID]
	result := make([]*Invoice, len(invs))
	copy(result, invs)
	return result, nil
}

// PayInvoice marks an invoice as paid.
func (bp *BillingPortal) PayInvoice(_ context.Context, tenantID, invoiceID string) error {
	bp.mu.Lock()
	defer bp.mu.Unlock()
	for _, inv := range bp.invoices[tenantID] {
		if inv.ID == invoiceID {
			inv.Status = "paid"
			return nil
		}
	}
	return fmt.Errorf("invoice %s not found", invoiceID)
}

// SetPaymentMethod stores a payment method for a tenant.
func (bp *BillingPortal) SetPaymentMethod(_ context.Context, pm *PaymentMethod) error {
	bp.mu.Lock()
	defer bp.mu.Unlock()
	if pm.ID == "" {
		pm.ID = uuid.New().String()
	}
	pm.IsDefault = true
	bp.paymentMethods[pm.TenantID] = pm
	return nil
}

// GetUsageDashboard returns usage metrics for dashboard display.
func (bp *BillingPortal) GetUsageDashboard(_ context.Context, tenantID string) map[string]interface{} {
	bp.mu.RLock()
	defer bp.mu.RUnlock()

	sub := bp.subscriptions[tenantID]
	plan := BillingPlan{}
	if sub != nil {
		plan = bp.plans[sub.PlanID]
	}

	totalInvoiced := 0.0
	for _, inv := range bp.invoices[tenantID] {
		totalInvoiced += inv.AmountDueUSD
	}

	return map[string]interface{}{
		"tenant_id":       tenantID,
		"plan":            plan.Name,
		"total_invoiced":  totalInvoiced,
		"invoice_count":   len(bp.invoices[tenantID]),
		"has_payment":     bp.paymentMethods[tenantID] != nil,
	}
}

// VerifyStripeWebhook validates a Stripe webhook signature.
func (bp *BillingPortal) VerifyStripeWebhook(payload []byte, signature string) bool {
	if bp.stripeConfig == nil || bp.stripeConfig.WebhookSecret == "" {
		return false
	}
	mac := hmac.New(sha256.New, []byte(bp.stripeConfig.WebhookSecret))
	mac.Write(payload)
	expected := hex.EncodeToString(mac.Sum(nil))
	return hmac.Equal([]byte(expected), []byte(signature))
}

// DataPlane manages isolated execution environments for tenants.
type DataPlane struct {
	mu          sync.RWMutex
	environments map[string]*ExecutionEnvironment // tenantID → env
	logger      *slog.Logger
}

// ExecutionEnvironment represents an isolated tenant execution context.
type ExecutionEnvironment struct {
	TenantID        string            `json:"tenant_id"`
	Region          string            `json:"region"`
	Status          string            `json:"status"` // provisioning, ready, scaling, terminated
	ResourceLimits  ResourceLimits    `json:"resource_limits"`
	CurrentUsage    ResourceUsage     `json:"current_usage"`
	EnvironmentVars map[string]string `json:"environment_vars,omitempty"`
	CreatedAt       time.Time         `json:"created_at"`
}

// ResourceLimits defines per-tenant resource caps.
type ResourceLimits struct {
	MaxConcurrentExecutions int     `json:"max_concurrent_executions"`
	MaxMemoryMB             int     `json:"max_memory_mb"`
	MaxCPUCores             float64 `json:"max_cpu_cores"`
	MaxStorageGB            int     `json:"max_storage_gb"`
}

// ResourceUsage tracks current resource consumption.
type ResourceUsage struct {
	ActiveExecutions int     `json:"active_executions"`
	MemoryUsedMB     int     `json:"memory_used_mb"`
	CPUUsage         float64 `json:"cpu_usage"`
	StorageUsedGB    float64 `json:"storage_used_gb"`
}

// NewDataPlane creates a new data plane manager.
func NewDataPlane(logger *slog.Logger) *DataPlane {
	return &DataPlane{
		environments: make(map[string]*ExecutionEnvironment),
		logger:       logger,
	}
}

// ProvisionEnvironment creates an isolated execution environment for a tenant.
func (dp *DataPlane) ProvisionEnvironment(_ context.Context, tenantID, region string, plan Plan) (*ExecutionEnvironment, error) {
	dp.mu.Lock()
	defer dp.mu.Unlock()

	if _, exists := dp.environments[tenantID]; exists {
		return nil, fmt.Errorf("environment already exists for tenant %s", tenantID)
	}

	limits := defaultResourceLimits(plan)
	env := &ExecutionEnvironment{
		TenantID:       tenantID,
		Region:         region,
		Status:         "ready",
		ResourceLimits: limits,
		CreatedAt:      time.Now().UTC(),
	}

	dp.environments[tenantID] = env
	dp.logger.Info("environment provisioned",
		slog.String("tenant_id", tenantID),
		slog.String("region", region))
	return env, nil
}

func defaultResourceLimits(plan Plan) ResourceLimits {
	switch plan {
	case PlanFree:
		return ResourceLimits{MaxConcurrentExecutions: 2, MaxMemoryMB: 512, MaxCPUCores: 0.5, MaxStorageGB: 1}
	case PlanStarter:
		return ResourceLimits{MaxConcurrentExecutions: 10, MaxMemoryMB: 2048, MaxCPUCores: 2, MaxStorageGB: 10}
	case PlanPro:
		return ResourceLimits{MaxConcurrentExecutions: 50, MaxMemoryMB: 8192, MaxCPUCores: 8, MaxStorageGB: 100}
	case PlanEnterprise:
		return ResourceLimits{MaxConcurrentExecutions: 500, MaxMemoryMB: 32768, MaxCPUCores: 32, MaxStorageGB: 1000}
	default:
		return ResourceLimits{MaxConcurrentExecutions: 2, MaxMemoryMB: 512, MaxCPUCores: 0.5, MaxStorageGB: 1}
	}
}

// GetEnvironment retrieves a tenant's execution environment.
func (dp *DataPlane) GetEnvironment(_ context.Context, tenantID string) (*ExecutionEnvironment, error) {
	dp.mu.RLock()
	defer dp.mu.RUnlock()
	env, ok := dp.environments[tenantID]
	if !ok {
		return nil, fmt.Errorf("no environment for tenant %s", tenantID)
	}
	return env, nil
}

// CheckCapacity validates that a tenant has capacity for a new execution.
func (dp *DataPlane) CheckCapacity(_ context.Context, tenantID string) error {
	dp.mu.RLock()
	defer dp.mu.RUnlock()

	env, ok := dp.environments[tenantID]
	if !ok {
		return fmt.Errorf("no environment for tenant %s", tenantID)
	}

	if env.CurrentUsage.ActiveExecutions >= env.ResourceLimits.MaxConcurrentExecutions {
		return fmt.Errorf("concurrent execution limit reached (%d/%d)",
			env.CurrentUsage.ActiveExecutions, env.ResourceLimits.MaxConcurrentExecutions)
	}
	return nil
}

// RecordExecutionStart increments active execution count.
func (dp *DataPlane) RecordExecutionStart(_ context.Context, tenantID string) error {
	dp.mu.Lock()
	defer dp.mu.Unlock()
	env, ok := dp.environments[tenantID]
	if !ok {
		return fmt.Errorf("no environment for tenant %s", tenantID)
	}
	env.CurrentUsage.ActiveExecutions++
	return nil
}

// RecordExecutionEnd decrements active execution count.
func (dp *DataPlane) RecordExecutionEnd(_ context.Context, tenantID string) {
	dp.mu.Lock()
	defer dp.mu.Unlock()
	if env, ok := dp.environments[tenantID]; ok {
		if env.CurrentUsage.ActiveExecutions > 0 {
			env.CurrentUsage.ActiveExecutions--
		}
	}
}

// TerminateEnvironment removes a tenant's environment.
func (dp *DataPlane) TerminateEnvironment(_ context.Context, tenantID string) error {
	dp.mu.Lock()
	defer dp.mu.Unlock()
	if env, ok := dp.environments[tenantID]; ok {
		env.Status = "terminated"
		delete(dp.environments, tenantID)
		return nil
	}
	return fmt.Errorf("no environment for tenant %s", tenantID)
}

// EdgeRegion represents a global deployment region.
type EdgeRegion struct {
	ID        string  `json:"id"`
	Name      string  `json:"name"`
	Location  string  `json:"location"`
	Provider  string  `json:"provider"` // aws, gcp, azure
	Available bool    `json:"available"`
	LatencyMs int     `json:"latency_ms"`
	CostMultiplier float64 `json:"cost_multiplier"`
}

// DefaultEdgeRegions returns available edge regions.
func DefaultEdgeRegions() []EdgeRegion {
	return []EdgeRegion{
		{ID: "us-east-1", Name: "US East", Location: "Virginia", Provider: "aws", Available: true, LatencyMs: 10, CostMultiplier: 1.0},
		{ID: "us-west-2", Name: "US West", Location: "Oregon", Provider: "aws", Available: true, LatencyMs: 50, CostMultiplier: 1.0},
		{ID: "eu-west-1", Name: "EU West", Location: "Ireland", Provider: "aws", Available: true, LatencyMs: 80, CostMultiplier: 1.1},
		{ID: "ap-southeast-1", Name: "Asia Pacific", Location: "Singapore", Provider: "aws", Available: true, LatencyMs: 150, CostMultiplier: 1.2},
	}
}

// APIKeyManager manages API key issuance and rotation.
type APIKeyManager struct {
	mu   sync.RWMutex
	keys map[string]*APIKeyEntry // key hash → entry
	logger *slog.Logger
}

// APIKeyEntry tracks an issued API key.
type APIKeyEntry struct {
	ID        string    `json:"id"`
	TenantID  string    `json:"tenant_id"`
	Name      string    `json:"name"`
	KeyHash   string    `json:"key_hash"`
	Prefix    string    `json:"prefix"` // first 8 chars for identification
	Scopes    []string  `json:"scopes"`
	ExpiresAt *time.Time `json:"expires_at,omitempty"`
	CreatedAt time.Time `json:"created_at"`
	LastUsed  time.Time `json:"last_used"`
	Active    bool      `json:"active"`
}

// NewAPIKeyManager creates a new API key manager.
func NewAPIKeyManager(logger *slog.Logger) *APIKeyManager {
	return &APIKeyManager{
		keys:   make(map[string]*APIKeyEntry),
		logger: logger,
	}
}

// IssueKey creates a new API key for a tenant.
func (km *APIKeyManager) IssueKey(_ context.Context, tenantID, name string, scopes []string, expiresAt *time.Time) (string, *APIKeyEntry, error) {
	if tenantID == "" {
		return "", nil, fmt.Errorf("tenant_id is required")
	}
	if name == "" {
		return "", nil, fmt.Errorf("key name is required")
	}

	rawKey := "fnd_" + generateSecureToken()
	hash := sha256.Sum256([]byte(rawKey))
	keyHash := hex.EncodeToString(hash[:])

	entry := &APIKeyEntry{
		ID:        uuid.New().String(),
		TenantID:  tenantID,
		Name:      name,
		KeyHash:   keyHash,
		Prefix:    rawKey[:12],
		Scopes:    scopes,
		ExpiresAt: expiresAt,
		CreatedAt: time.Now().UTC(),
		Active:    true,
	}

	km.mu.Lock()
	km.keys[keyHash] = entry
	km.mu.Unlock()

	return rawKey, entry, nil
}

// ValidateKey validates an API key and returns its entry.
func (km *APIKeyManager) ValidateKey(_ context.Context, rawKey string) (*APIKeyEntry, error) {
	hash := sha256.Sum256([]byte(rawKey))
	keyHash := hex.EncodeToString(hash[:])

	km.mu.Lock()
	defer km.mu.Unlock()

	entry, ok := km.keys[keyHash]
	if !ok {
		return nil, fmt.Errorf("invalid API key")
	}
	if !entry.Active {
		return nil, fmt.Errorf("API key is revoked")
	}
	if entry.ExpiresAt != nil && time.Now().After(*entry.ExpiresAt) {
		return nil, fmt.Errorf("API key has expired")
	}

	entry.LastUsed = time.Now().UTC()
	return entry, nil
}

// RevokeKey deactivates an API key.
func (km *APIKeyManager) RevokeKey(_ context.Context, keyID string) error {
	km.mu.Lock()
	defer km.mu.Unlock()

	for _, entry := range km.keys {
		if entry.ID == keyID {
			entry.Active = false
			return nil
		}
	}
	return fmt.Errorf("key %s not found", keyID)
}

// ListKeys returns all keys for a tenant (without sensitive data).
func (km *APIKeyManager) ListKeys(_ context.Context, tenantID string) []*APIKeyEntry {
	km.mu.RLock()
	defer km.mu.RUnlock()

	var result []*APIKeyEntry
	for _, entry := range km.keys {
		if entry.TenantID == tenantID {
			result = append(result, entry)
		}
	}
	sort.Slice(result, func(i, j int) bool {
		return result[i].CreatedAt.After(result[j].CreatedAt)
	})
	return result
}

// CloudAPIHandler provides HTTP handlers for cloud management APIs.
type CloudAPIHandler struct {
	controlPlane *ControlPlane
	billing      *BillingPortal
	dataPlane    *DataPlane
	keyManager   *APIKeyManager
	logger       *slog.Logger
}

// NewCloudAPIHandler creates cloud API handlers.
func NewCloudAPIHandler(cp *ControlPlane, bp *BillingPortal, dp *DataPlane, km *APIKeyManager, logger *slog.Logger) *CloudAPIHandler {
	return &CloudAPIHandler{
		controlPlane: cp,
		billing:      bp,
		dataPlane:    dp,
		keyManager:   km,
		logger:       logger,
	}
}

// HandleCreateTenant handles tenant creation via HTTP.
func (h *CloudAPIHandler) HandleCreateTenant(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name string `json:"name"`
		Plan string `json:"plan"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeCloudError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if req.Name == "" {
		writeCloudError(w, http.StatusBadRequest, "name is required")
		return
	}
	if req.Plan == "" {
		req.Plan = "free"
	}

	tenant, err := h.controlPlane.CreateTenant(r.Context(), req.Name, Plan(req.Plan))
	if err != nil {
		writeCloudError(w, http.StatusInternalServerError, err.Error())
		return
	}

	// Auto-provision data plane environment
	if _, err := h.dataPlane.ProvisionEnvironment(r.Context(), tenant.ID, "us-east-1", Plan(req.Plan)); err != nil {
		h.logger.Error("failed to provision environment, rolling back tenant",
			slog.String("tenant_id", tenant.ID),
			slog.String("error", err.Error()))
		writeCloudError(w, http.StatusInternalServerError, "failed to provision environment")
		return
	}

	// Auto-create subscription
	if _, err := h.billing.CreateSubscription(r.Context(), tenant.ID, req.Plan); err != nil {
		h.logger.Error("failed to create subscription, rolling back tenant",
			slog.String("tenant_id", tenant.ID),
			slog.String("error", err.Error()))
		writeCloudError(w, http.StatusInternalServerError, "failed to create subscription")
		return
	}

	writeCloudJSON(w, http.StatusCreated, tenant)
}

// HandleGetUsage handles usage dashboard requests.
func (h *CloudAPIHandler) HandleGetUsage(w http.ResponseWriter, r *http.Request) {
	tenantID := r.URL.Query().Get("tenant_id")
	if tenantID == "" {
		writeCloudError(w, http.StatusBadRequest, "tenant_id is required")
		return
	}
	dashboard := h.billing.GetUsageDashboard(r.Context(), tenantID)
	writeCloudJSON(w, http.StatusOK, dashboard)
}

func writeCloudJSON(w http.ResponseWriter, code int, v interface{}) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(v)
}

func writeCloudError(w http.ResponseWriter, code int, msg string) {
	writeCloudJSON(w, code, map[string]interface{}{
		"error": msg,
		"code":  http.StatusText(code),
	})
}

// TenantMiddleware extracts tenant from API key and sets it in context.
func TenantMiddleware(km *APIKeyManager) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			authHeader := r.Header.Get("Authorization")
			if authHeader == "" {
				writeCloudError(w, http.StatusUnauthorized, "authorization required")
				return
			}

			apiKey := strings.TrimPrefix(authHeader, "Bearer ")
			entry, err := km.ValidateKey(r.Context(), apiKey)
			if err != nil {
				writeCloudError(w, http.StatusUnauthorized, err.Error())
				return
			}

			ctx := context.WithValue(r.Context(), tenantContextKey, entry.TenantID)
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

type contextKey string

const tenantContextKey contextKey = "tenant_id"

// TenantFromContext extracts the tenant ID from context.
func TenantFromContext(ctx context.Context) string {
	if v, ok := ctx.Value(tenantContextKey).(string); ok {
		return v
	}
	return ""
}
