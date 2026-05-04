package cloud

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/google/uuid"
)

// BillingPlan holds billing details for Stripe integration.
type BillingPlan struct {
	PlanID             string  `json:"plan_id"`
	StripePriceID      string  `json:"stripe_price_id,omitempty"`
	Name               string  `json:"name"`
	MonthlyPriceUSD    float64 `json:"monthly_price_usd"`
	AnnualPriceUSD     float64 `json:"annual_price_usd"`
	PricePerExecution  float64 `json:"price_per_execution"`
	IncludedExecutions int     `json:"included_executions"`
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
	mu             sync.RWMutex
	subscriptions  map[string]*Subscription   // tenantID → subscription
	invoices       map[string][]*Invoice       // tenantID → invoices
	paymentMethods map[string]*PaymentMethod   // tenantID → payment method
	plans          map[string]BillingPlan       // planID → plan
	stripeConfig   *StripeConfig
	logger         *slog.Logger
}

// Subscription tracks a tenant's active subscription.
type Subscription struct {
	ID                 string     `json:"id"`
	TenantID           string     `json:"tenant_id"`
	PlanID             string     `json:"plan_id"`
	Status             string     `json:"status"` // active, past_due, cancelled, trialing
	CurrentPeriodStart time.Time  `json:"current_period_start"`
	CurrentPeriodEnd   time.Time  `json:"current_period_end"`
	CancelAt           *time.Time `json:"cancel_at,omitempty"`
	StripeSubID        string     `json:"stripe_sub_id,omitempty"`
	CreatedAt          time.Time  `json:"created_at"`
}

// PaymentMethod stores payment information (last 4 digits only for security).
type PaymentMethod struct {
	ID        string `json:"id"`
	TenantID  string `json:"tenant_id"`
	Type      string `json:"type"` // card, bank_account
	Last4     string `json:"last4"`
	ExpMonth  int    `json:"exp_month,omitempty"`
	ExpYear   int    `json:"exp_year,omitempty"`
	Brand     string `json:"brand,omitempty"`
	IsDefault bool   `json:"is_default"`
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
		"tenant_id":      tenantID,
		"plan":           plan.Name,
		"total_invoiced": totalInvoiced,
		"invoice_count":  len(bp.invoices[tenantID]),
		"has_payment":    bp.paymentMethods[tenantID] != nil,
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
