// Package namespace provides multi-tenant namespace isolation with
// per-namespace API keys, rate limits, resource quotas, and usage metering.
package namespace

import (
	"context"
	"crypto/subtle"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/google/uuid"
)

// Namespace represents an isolated tenant namespace.
type Namespace struct {
	ID                  string    `json:"id"`
	Name                string    `json:"name"`
	APIKey              string    `json:"api_key,omitempty"`
	MaxConcurrentExecs  int       `json:"max_concurrent_execs"`
	MaxCostBudget       float64   `json:"max_cost_budget"`
	MaxWorkflows        int       `json:"max_workflows"`
	RateLimitRPM        int       `json:"rate_limit_rpm"`
	Enabled             bool      `json:"enabled"`
	CreatedAt           time.Time `json:"created_at"`
	UpdatedAt           time.Time `json:"updated_at"`
}

// Usage tracks resource usage for a namespace.
type Usage struct {
	NamespaceID      string  `json:"namespace_id"`
	ActiveExecutions int     `json:"active_executions"`
	TotalWorkflows   int     `json:"total_workflows"`
	TotalCost        float64 `json:"total_cost"`
	RequestsThisMin  int     `json:"requests_this_minute"`
}

// Store defines persistence for namespaces.
type Store interface {
	Create(ctx context.Context, ns *Namespace) error
	Get(ctx context.Context, id string) (*Namespace, error)
	GetByName(ctx context.Context, name string) (*Namespace, error)
	GetByAPIKey(ctx context.Context, apiKey string) (*Namespace, error)
	Update(ctx context.Context, ns *Namespace) error
	Delete(ctx context.Context, id string) error
	List(ctx context.Context) ([]*Namespace, error)
}

// QuotaChecker enforces resource limits per namespace.
type QuotaChecker struct {
	store   Store
	mu      sync.RWMutex
	usage   map[string]*Usage // namespace ID → current usage
	logger  *slog.Logger
}

// NewQuotaChecker creates a new quota checker.
func NewQuotaChecker(store Store, logger *slog.Logger) *QuotaChecker {
	return &QuotaChecker{
		store:  store,
		usage:  make(map[string]*Usage),
		logger: logger,
	}
}

// CheckWorkflowQuota verifies a namespace can create another workflow.
func (q *QuotaChecker) CheckWorkflowQuota(ctx context.Context, namespaceID string) error {
	ns, err := q.store.Get(ctx, namespaceID)
	if err != nil {
		return fmt.Errorf("namespace not found: %w", err)
	}
	if !ns.Enabled {
		return fmt.Errorf("namespace %q is disabled", ns.Name)
	}

	q.mu.Lock()
	defer q.mu.Unlock()
	usage := q.usage[namespaceID]
	if usage != nil && usage.TotalWorkflows >= ns.MaxWorkflows {
		return fmt.Errorf("namespace %q workflow limit reached (%d/%d)", ns.Name, usage.TotalWorkflows, ns.MaxWorkflows)
	}
	if usage == nil {
		q.usage[namespaceID] = &Usage{NamespaceID: namespaceID}
	}
	q.usage[namespaceID].TotalWorkflows++
	return nil
}

// CheckExecutionQuota verifies a namespace can start another execution.
func (q *QuotaChecker) CheckExecutionQuota(ctx context.Context, namespaceID string) error {
	ns, err := q.store.Get(ctx, namespaceID)
	if err != nil {
		return fmt.Errorf("namespace not found: %w", err)
	}
	if !ns.Enabled {
		return fmt.Errorf("namespace %q is disabled", ns.Name)
	}

	q.mu.Lock()
	defer q.mu.Unlock()
	usage := q.usage[namespaceID]
	if usage != nil && usage.ActiveExecutions >= ns.MaxConcurrentExecs {
		return fmt.Errorf("namespace %q concurrent execution limit reached (%d/%d)", ns.Name, usage.ActiveExecutions, ns.MaxConcurrentExecs)
	}
	if usage == nil {
		q.usage[namespaceID] = &Usage{NamespaceID: namespaceID}
	}
	q.usage[namespaceID].ActiveExecutions++
	return nil
}

// CheckCostQuota verifies a namespace hasn't exceeded its cost budget.
func (q *QuotaChecker) CheckCostQuota(ctx context.Context, namespaceID string, additionalCost float64) error {
	ns, err := q.store.Get(ctx, namespaceID)
	if err != nil {
		return fmt.Errorf("namespace not found: %w", err)
	}

	q.mu.Lock()
	defer q.mu.Unlock()
	usage := q.usage[namespaceID]
	var totalCost float64
	if usage != nil {
		totalCost = usage.TotalCost
	}
	if usage != nil && (totalCost+additionalCost) > ns.MaxCostBudget {
		return fmt.Errorf("namespace %q cost budget exceeded (%.2f + %.2f > %.2f)",
			ns.Name, totalCost, additionalCost, ns.MaxCostBudget)
	}
	if usage == nil {
		q.usage[namespaceID] = &Usage{NamespaceID: namespaceID}
	}
	q.usage[namespaceID].TotalCost += additionalCost
	return nil
}

// CheckRateLimit verifies a namespace hasn't exceeded its rate limit.
func (q *QuotaChecker) CheckRateLimit(ctx context.Context, namespaceID string) error {
	ns, err := q.store.Get(ctx, namespaceID)
	if err != nil {
		return fmt.Errorf("namespace not found: %w", err)
	}

	q.mu.Lock()
	defer q.mu.Unlock()
	usage := q.usage[namespaceID]
	if usage != nil && usage.RequestsThisMin >= ns.RateLimitRPM {
		return fmt.Errorf("namespace %q rate limit exceeded (%d/%d RPM)", ns.Name, usage.RequestsThisMin, ns.RateLimitRPM)
	}
	if usage == nil {
		q.usage[namespaceID] = &Usage{NamespaceID: namespaceID}
	}
	q.usage[namespaceID].RequestsThisMin++
	return nil
}

// RecordRequest records an API request for rate limiting.
func (q *QuotaChecker) RecordRequest(namespaceID string) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.usage[namespaceID] == nil {
		q.usage[namespaceID] = &Usage{NamespaceID: namespaceID}
	}
	q.usage[namespaceID].RequestsThisMin++
}

// RecordWorkflowCreated increments the workflow count.
func (q *QuotaChecker) RecordWorkflowCreated(namespaceID string) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.usage[namespaceID] == nil {
		q.usage[namespaceID] = &Usage{NamespaceID: namespaceID}
	}
	q.usage[namespaceID].TotalWorkflows++
}

// RecordExecutionStarted increments active executions.
func (q *QuotaChecker) RecordExecutionStarted(namespaceID string) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.usage[namespaceID] == nil {
		q.usage[namespaceID] = &Usage{NamespaceID: namespaceID}
	}
	q.usage[namespaceID].ActiveExecutions++
}

// RecordExecutionCompleted decrements active executions.
func (q *QuotaChecker) RecordExecutionCompleted(namespaceID string) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.usage[namespaceID] == nil {
		return
	}
	if q.usage[namespaceID].ActiveExecutions > 0 {
		q.usage[namespaceID].ActiveExecutions--
	}
}

// RecordCost adds cost to namespace usage.
func (q *QuotaChecker) RecordCost(namespaceID string, cost float64) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.usage[namespaceID] == nil {
		q.usage[namespaceID] = &Usage{NamespaceID: namespaceID}
	}
	q.usage[namespaceID].TotalCost += cost
}

// GetUsage returns current usage for a namespace.
func (q *QuotaChecker) GetUsage(namespaceID string) *Usage {
	q.mu.RLock()
	defer q.mu.RUnlock()
	if u, ok := q.usage[namespaceID]; ok {
		cp := *u
		return &cp
	}
	return &Usage{NamespaceID: namespaceID}
}

// ResetRateLimits resets per-minute request counters (called every minute).
func (q *QuotaChecker) ResetRateLimits() {
	q.mu.Lock()
	defer q.mu.Unlock()
	for _, u := range q.usage {
		u.RequestsThisMin = 0
	}
}

// StartRateLimitReset starts a background goroutine that resets rate limits every minute.
func (q *QuotaChecker) StartRateLimitReset(ctx context.Context) {
	go func() {
		ticker := time.NewTicker(time.Minute)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				q.ResetRateLimits()
			}
		}
	}()
}

// Manager provides CRUD operations for namespaces.
type Manager struct {
	store  Store
	logger *slog.Logger
}

// NewManager creates a namespace manager.
func NewManager(store Store, logger *slog.Logger) *Manager {
	return &Manager{store: store, logger: logger}
}

// Create creates a new namespace with default quotas.
func (m *Manager) Create(ctx context.Context, name string) (*Namespace, error) {
	if name == "" {
		return nil, fmt.Errorf("namespace name is required")
	}

	// Check for duplicate
	existing, _ := m.store.GetByName(ctx, name)
	if existing != nil {
		return nil, fmt.Errorf("namespace %q already exists", name)
	}

	ns := &Namespace{
		ID:                 uuid.New().String(),
		Name:               name,
		APIKey:             generateAPIKey(),
		MaxConcurrentExecs: 10,
		MaxCostBudget:      100.0,
		MaxWorkflows:       100,
		RateLimitRPM:       60,
		Enabled:            true,
		CreatedAt:          time.Now().UTC(),
		UpdatedAt:          time.Now().UTC(),
	}

	if err := m.store.Create(ctx, ns); err != nil {
		return nil, fmt.Errorf("creating namespace: %w", err)
	}

	m.logger.Info("namespace created",
		slog.String("id", ns.ID),
		slog.String("name", ns.Name))

	return ns, nil
}

// Get retrieves a namespace by ID.
func (m *Manager) Get(ctx context.Context, id string) (*Namespace, error) {
	return m.store.Get(ctx, id)
}

// Update updates namespace configuration.
func (m *Manager) Update(ctx context.Context, ns *Namespace) error {
	ns.UpdatedAt = time.Now().UTC()
	return m.store.Update(ctx, ns)
}

// Delete removes a namespace.
func (m *Manager) Delete(ctx context.Context, id string) error {
	return m.store.Delete(ctx, id)
}

// List returns all namespaces.
func (m *Manager) List(ctx context.Context) ([]*Namespace, error) {
	return m.store.List(ctx)
}

func generateAPIKey() string {
	return "fnd_" + uuid.New().String()
}

// InMemoryNamespaceStore implements Store for testing.
type InMemoryNamespaceStore struct {
	mu         sync.RWMutex
	namespaces map[string]*Namespace
}

// NewInMemoryNamespaceStore creates an in-memory namespace store.
func NewInMemoryNamespaceStore() *InMemoryNamespaceStore {
	return &InMemoryNamespaceStore{
		namespaces: make(map[string]*Namespace),
	}
}

func (s *InMemoryNamespaceStore) Create(_ context.Context, ns *Namespace) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.namespaces[ns.ID] = ns
	return nil
}

func (s *InMemoryNamespaceStore) Get(_ context.Context, id string) (*Namespace, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	ns, ok := s.namespaces[id]
	if !ok {
		return nil, fmt.Errorf("namespace %s not found", id)
	}
	return ns, nil
}

func (s *InMemoryNamespaceStore) GetByName(_ context.Context, name string) (*Namespace, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, ns := range s.namespaces {
		if ns.Name == name {
			return ns, nil
		}
	}
	return nil, fmt.Errorf("namespace %q not found", name)
}

func (s *InMemoryNamespaceStore) GetByAPIKey(_ context.Context, apiKey string) (*Namespace, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, ns := range s.namespaces {
		if subtle.ConstantTimeCompare([]byte(ns.APIKey), []byte(apiKey)) == 1 {
			return ns, nil
		}
	}
	return nil, fmt.Errorf("namespace not found for API key")
}

func (s *InMemoryNamespaceStore) Update(_ context.Context, ns *Namespace) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.namespaces[ns.ID] = ns
	return nil
}

func (s *InMemoryNamespaceStore) Delete(_ context.Context, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.namespaces, id)
	return nil
}

func (s *InMemoryNamespaceStore) List(_ context.Context) ([]*Namespace, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	result := make([]*Namespace, 0, len(s.namespaces))
	for _, ns := range s.namespaces {
		result = append(result, ns)
	}
	return result, nil
}
