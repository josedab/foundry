package cloud

import (
	"context"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/google/uuid"
)

// UsageType categorizes metered usage events.
type UsageType string

const (
	UsageTypeAPICalls    UsageType = "api_calls"
	UsageTypeComputeTime UsageType = "compute_time"
	UsageTypeLLMTokens   UsageType = "llm_tokens"
)

// MeterEvent represents a single metered usage event.
type MeterEvent struct {
	ID        string    `json:"id"`
	TenantID  string    `json:"tenant_id"`
	Type      UsageType `json:"type"`
	Quantity  int64     `json:"quantity"`
	Metadata  string    `json:"metadata,omitempty"`
	Timestamp time.Time `json:"timestamp"`
}

// UsageMeter tracks real-time usage per tenant.
type UsageMeter struct {
	TenantID       string             `json:"tenant_id"`
	CurrentPeriod  time.Time          `json:"current_period"`
	Counters       map[UsageType]int64 `json:"counters"`
	LastUpdated    time.Time          `json:"last_updated"`
}

// OverageAlert is emitted when a tenant exceeds plan limits.
type OverageAlert struct {
	ID        string    `json:"id"`
	TenantID  string    `json:"tenant_id"`
	Type      UsageType `json:"type"`
	Limit     int64     `json:"limit"`
	Current   int64     `json:"current"`
	Percent   float64   `json:"percent"`
	Timestamp time.Time `json:"timestamp"`
}

// BillingPeriodSummary aggregates usage for a billing period.
type BillingPeriodSummary struct {
	TenantID        string             `json:"tenant_id"`
	PeriodStart     time.Time          `json:"period_start"`
	PeriodEnd       time.Time          `json:"period_end"`
	Usage           map[UsageType]int64 `json:"usage"`
	OverageCharges  float64            `json:"overage_charges"`
	TotalCharges    float64            `json:"total_charges"`
}

// MeteringEngine tracks API calls, compute time, LLM token usage, and
// enforces rate limits per plan tier.
type MeteringEngine struct {
	mu       sync.RWMutex
	events   map[string][]MeterEvent   // tenantID → events
	meters   map[string]*UsageMeter    // tenantID → meter
	alerts   map[string][]OverageAlert // tenantID → alerts
	tenants  map[string]Plan           // tenantID → plan (cache)
	logger   *slog.Logger
}

// NewMeteringEngine creates a new metering engine.
func NewMeteringEngine(logger *slog.Logger) *MeteringEngine {
	return &MeteringEngine{
		events:  make(map[string][]MeterEvent),
		meters:  make(map[string]*UsageMeter),
		alerts:  make(map[string][]OverageAlert),
		tenants: make(map[string]Plan),
		logger:  logger,
	}
}

// RegisterTenant registers a tenant's plan for rate limiting.
func (me *MeteringEngine) RegisterTenant(_ context.Context, tenantID string, plan Plan) {
	me.mu.Lock()
	defer me.mu.Unlock()
	me.tenants[tenantID] = plan
	if _, ok := me.meters[tenantID]; !ok {
		me.meters[tenantID] = &UsageMeter{
			TenantID:      tenantID,
			CurrentPeriod: time.Now().UTC().Truncate(24 * time.Hour),
			Counters:      make(map[UsageType]int64),
			LastUpdated:   time.Now().UTC(),
		}
	}
}

// RecordEvent records a metered usage event for a tenant.
func (me *MeteringEngine) RecordEvent(_ context.Context, tenantID string, usageType UsageType, quantity int64, metadata string) (*MeterEvent, error) {
	me.mu.Lock()
	defer me.mu.Unlock()

	if quantity <= 0 {
		return nil, fmt.Errorf("metering: quantity must be positive, got %d", quantity)
	}

	event := MeterEvent{
		ID:        uuid.New().String(),
		TenantID:  tenantID,
		Type:      usageType,
		Quantity:  quantity,
		Metadata:  metadata,
		Timestamp: time.Now().UTC(),
	}
	me.events[tenantID] = append(me.events[tenantID], event)

	// Update real-time meter
	meter := me.getOrCreateMeterLocked(tenantID)
	meter.Counters[usageType] += quantity
	meter.LastUpdated = time.Now().UTC()

	me.logger.Info("usage recorded",
		slog.String("tenant_id", tenantID),
		slog.String("type", string(usageType)),
		slog.Int64("quantity", quantity))

	return &event, nil
}

// CheckRateLimit validates that a tenant has not exceeded their plan's rate limit
// for the given usage type. Returns an error if the limit is exceeded.
func (me *MeteringEngine) CheckRateLimit(_ context.Context, tenantID string, usageType UsageType) error {
	me.mu.RLock()
	defer me.mu.RUnlock()

	plan, ok := me.tenants[tenantID]
	if !ok {
		return fmt.Errorf("metering: tenant %s not registered", tenantID)
	}

	limit := me.planLimitForType(plan, usageType)
	if limit < 0 {
		return nil // unlimited
	}

	meter, ok := me.meters[tenantID]
	if !ok {
		return nil // no usage yet
	}

	current := meter.Counters[usageType]
	if current >= limit {
		return fmt.Errorf("metering: rate limit exceeded for %s (%d/%d)", usageType, current, limit)
	}
	return nil
}

// GetCurrentUsage returns the real-time usage meter for a tenant.
func (me *MeteringEngine) GetCurrentUsage(_ context.Context, tenantID string) (*UsageMeter, error) {
	me.mu.RLock()
	defer me.mu.RUnlock()
	meter, ok := me.meters[tenantID]
	if !ok {
		return nil, fmt.Errorf("metering: no usage data for tenant %s", tenantID)
	}
	// Return a copy
	cp := &UsageMeter{
		TenantID:      meter.TenantID,
		CurrentPeriod: meter.CurrentPeriod,
		Counters:      make(map[UsageType]int64),
		LastUpdated:   meter.LastUpdated,
	}
	for k, v := range meter.Counters {
		cp.Counters[k] = v
	}
	return cp, nil
}

// DetectOverages checks if any tenant has exceeded their plan limits and
// generates overage alerts. Returns new alerts.
func (me *MeteringEngine) DetectOverages(_ context.Context, tenantID string) ([]OverageAlert, error) {
	me.mu.Lock()
	defer me.mu.Unlock()

	plan, ok := me.tenants[tenantID]
	if !ok {
		return nil, fmt.Errorf("metering: tenant %s not registered", tenantID)
	}

	meter, ok := me.meters[tenantID]
	if !ok {
		return nil, nil
	}

	var newAlerts []OverageAlert
	for _, usageType := range []UsageType{UsageTypeAPICalls, UsageTypeComputeTime, UsageTypeLLMTokens} {
		limit := me.planLimitForType(plan, usageType)
		if limit < 0 {
			continue // unlimited
		}
		current := meter.Counters[usageType]
		if current <= 0 || limit <= 0 {
			continue
		}
		percent := float64(current) / float64(limit) * 100
		if percent >= 80 {
			alert := OverageAlert{
				ID:        uuid.New().String(),
				TenantID:  tenantID,
				Type:      usageType,
				Limit:     limit,
				Current:   current,
				Percent:   percent,
				Timestamp: time.Now().UTC(),
			}
			newAlerts = append(newAlerts, alert)
			me.alerts[tenantID] = append(me.alerts[tenantID], alert)
			me.logger.Warn("overage detected",
				slog.String("tenant_id", tenantID),
				slog.String("type", string(usageType)),
				slog.Float64("percent", percent))
		}
	}
	return newAlerts, nil
}

// GetAlerts returns all overage alerts for a tenant.
func (me *MeteringEngine) GetAlerts(_ context.Context, tenantID string) []OverageAlert {
	me.mu.RLock()
	defer me.mu.RUnlock()
	alerts := me.alerts[tenantID]
	result := make([]OverageAlert, len(alerts))
	copy(result, alerts)
	return result
}

// AggregateBillingPeriod calculates usage totals and charges for a billing period.
func (me *MeteringEngine) AggregateBillingPeriod(_ context.Context, tenantID string, periodStart, periodEnd time.Time) (*BillingPeriodSummary, error) {
	me.mu.RLock()
	defer me.mu.RUnlock()

	plan, ok := me.tenants[tenantID]
	if !ok {
		return nil, fmt.Errorf("metering: tenant %s not registered", tenantID)
	}

	usage := make(map[UsageType]int64)
	for _, event := range me.events[tenantID] {
		if event.Timestamp.Before(periodStart) || event.Timestamp.After(periodEnd) {
			continue
		}
		usage[event.Type] += event.Quantity
	}

	limits := DefaultPlanLimits(plan)
	overageCharges := 0.0

	// Calculate API call overages
	apiCalls := usage[UsageTypeAPICalls]
	included := int64(limits.IncludedExecutions)
	if apiCalls > included && included >= 0 {
		overage := apiCalls - included
		overageCharges += float64(overage) * limits.PricePerExecution
	}

	// Calculate compute time overages (charged per second over budget)
	computeTime := usage[UsageTypeComputeTime]
	computeLimit := me.planLimitForType(plan, UsageTypeComputeTime)
	if computeLimit > 0 && computeTime > computeLimit {
		overage := computeTime - computeLimit
		overageCharges += float64(overage) * 0.001 // $0.001 per compute second
	}

	// Calculate LLM token overages
	tokens := usage[UsageTypeLLMTokens]
	tokenLimit := me.planLimitForType(plan, UsageTypeLLMTokens)
	if tokenLimit > 0 && tokens > tokenLimit {
		overage := tokens - tokenLimit
		overageCharges += float64(overage) * 0.00001 // $0.00001 per token
	}

	return &BillingPeriodSummary{
		TenantID:       tenantID,
		PeriodStart:    periodStart,
		PeriodEnd:      periodEnd,
		Usage:          usage,
		OverageCharges: overageCharges,
		TotalCharges:   overageCharges,
	}, nil
}

// ResetMeter resets the usage counters for a tenant (e.g., at billing period start).
func (me *MeteringEngine) ResetMeter(_ context.Context, tenantID string) {
	me.mu.Lock()
	defer me.mu.Unlock()
	me.meters[tenantID] = &UsageMeter{
		TenantID:      tenantID,
		CurrentPeriod: time.Now().UTC().Truncate(24 * time.Hour),
		Counters:      make(map[UsageType]int64),
		LastUpdated:   time.Now().UTC(),
	}
}

func (me *MeteringEngine) getOrCreateMeterLocked(tenantID string) *UsageMeter {
	meter, ok := me.meters[tenantID]
	if !ok {
		meter = &UsageMeter{
			TenantID:      tenantID,
			CurrentPeriod: time.Now().UTC().Truncate(24 * time.Hour),
			Counters:      make(map[UsageType]int64),
			LastUpdated:   time.Now().UTC(),
		}
		me.meters[tenantID] = meter
	}
	return meter
}

// planLimitForType returns the daily limit for a usage type based on plan.
func (me *MeteringEngine) planLimitForType(plan Plan, usageType UsageType) int64 {
	limits := DefaultPlanLimits(plan)
	switch usageType {
	case UsageTypeAPICalls:
		return int64(limits.MaxExecutionsPerDay)
	case UsageTypeComputeTime:
		// Compute time limits (seconds per day)
		switch plan {
		case PlanFree:
			return 3600 // 1 hour
		case PlanStarter:
			return 36000 // 10 hours
		case PlanPro:
			return 360000 // 100 hours
		case PlanEnterprise:
			return -1 // unlimited
		}
	case UsageTypeLLMTokens:
		// LLM token limits per day
		switch plan {
		case PlanFree:
			return 10000
		case PlanStarter:
			return 100000
		case PlanPro:
			return 1000000
		case PlanEnterprise:
			return -1 // unlimited
		}
	}
	return int64(limits.MaxExecutionsPerDay)
}
