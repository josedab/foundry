// Package idempotency provides exactly-once execution semantics through
// idempotency keys, write-ahead logging, and crash recovery.
package idempotency

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"sync"
	"time"
)

// State represents the execution state of an idempotent operation.
type State string

const (
	StatePending   State = "pending"
	StateExecuting State = "executing"
	StateCompleted State = "completed"
	StateFailed    State = "failed"
)

// Record tracks the state of an idempotent operation.
type Record struct {
	Key         string    `json:"key"`
	ExecutionID string    `json:"execution_id"`
	StepID      string    `json:"step_id"`
	State       State     `json:"state"`
	Result      []byte    `json:"result,omitempty"`
	Error       string    `json:"error,omitempty"`
	CostUSD     float64   `json:"cost_usd"`
	CreatedAt   time.Time `json:"created_at"`
	ExpiresAt   time.Time `json:"expires_at"`
}

// Store persists idempotency records.
type Store interface {
	Get(ctx context.Context, key string) (*Record, error)
	Put(ctx context.Context, record *Record) error
	Update(ctx context.Context, record *Record) error
	Delete(ctx context.Context, key string) error
	CleanExpired(ctx context.Context) (int, error)
}

// KeyGenerator creates deterministic idempotency keys.
type KeyGenerator struct{}

// Generate creates a deterministic idempotency key from execution context.
func (kg *KeyGenerator) Generate(executionID, stepID string, attempt int, input []byte) string {
	h := sha256.New()
	h.Write([]byte(executionID))
	h.Write([]byte(":"))
	h.Write([]byte(stepID))
	h.Write([]byte(":"))
	h.Write([]byte(fmt.Sprintf("%d", attempt)))
	if len(input) > 0 {
		h.Write([]byte(":"))
		h.Write(input)
	}
	return fmt.Sprintf("%x", h.Sum(nil))
}

// Guard wraps step execution with idempotency guarantees.
type Guard struct {
	store  Store
	keyGen *KeyGenerator
	ttl    time.Duration
	logger *slog.Logger
}

// NewGuard creates a new idempotency guard.
func NewGuard(store Store, ttl time.Duration, logger *slog.Logger) *Guard {
	if ttl == 0 {
		ttl = 24 * time.Hour
	}
	if logger == nil {
		logger = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	return &Guard{
		store:  store,
		keyGen: &KeyGenerator{},
		ttl:    ttl,
		logger: logger,
	}
}

// ExecutionFunc is the function to execute with idempotency protection.
type ExecutionFunc func(ctx context.Context) (result []byte, costUSD float64, err error)

// Execute runs the function with exactly-once semantics. If a previous execution
// with the same key completed successfully, its result is returned without re-execution.
func (g *Guard) Execute(ctx context.Context, executionID, stepID string, attempt int, input []byte, fn ExecutionFunc) ([]byte, float64, error) {
	key := g.keyGen.Generate(executionID, stepID, attempt, input)

	// Check for existing record
	existing, err := g.store.Get(ctx, key)
	if err == nil && existing != nil {
		switch existing.State {
		case StateCompleted:
			g.logger.Debug("idempotent hit: returning cached result",
				slog.String("key", key[:16]),
				slog.String("step_id", stepID))
			return existing.Result, existing.CostUSD, nil
		case StateExecuting:
			// Another execution is in progress — wait or fail
			return nil, 0, fmt.Errorf("step %s is already executing (idempotency key: %s)", stepID, key[:16])
		case StateFailed:
			// Previous attempt failed — allow retry
			g.logger.Debug("previous attempt failed, allowing retry",
				slog.String("key", key[:16]))
		}
	}

	// Create pending record
	now := time.Now().UTC()
	record := &Record{
		Key:         key,
		ExecutionID: executionID,
		StepID:      stepID,
		State:       StateExecuting,
		CreatedAt:   now,
		ExpiresAt:   now.Add(g.ttl),
	}

	if err := g.store.Put(ctx, record); err != nil {
		return nil, 0, fmt.Errorf("recording idempotency key: %w", err)
	}

	// Execute the function
	result, costUSD, execErr := fn(ctx)

	// Update record with result
	if execErr != nil {
		record.State = StateFailed
		record.Error = execErr.Error()
	} else {
		record.State = StateCompleted
		record.Result = result
		record.CostUSD = costUSD
	}

	if err := g.store.Update(ctx, record); err != nil {
		g.logger.Error("failed to update idempotency record",
			slog.String("key", key[:16]),
			slog.String("error", err.Error()))
	}

	return result, costUSD, execErr
}

// StartEviction periodically cleans up expired idempotency records.
func (g *Guard) StartEviction(ctx context.Context) {
	go func() {
		ticker := time.NewTicker(10 * time.Minute)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				cleaned, err := g.store.CleanExpired(ctx)
				if err != nil {
					g.logger.Error("idempotency eviction error", slog.String("error", err.Error()))
				} else if cleaned > 0 {
					g.logger.Info("evicted expired idempotency records", slog.Int("count", cleaned))
				}
			}
		}
	}()
}

// WALEntry represents a write-ahead log entry for crash recovery.
type WALEntry struct {
	ID          string    `json:"id"`
	ExecutionID string    `json:"execution_id"`
	StepID      string    `json:"step_id"`
	Operation   string    `json:"operation"` // start, complete, fail
	Data        []byte    `json:"data,omitempty"`
	Timestamp   time.Time `json:"timestamp"`
}

// Journal provides write-ahead logging for crash recovery.
type Journal struct {
	mu      sync.Mutex
	entries []WALEntry
	logger  *slog.Logger
}

// NewJournal creates a new WAL journal.
func NewJournal(logger *slog.Logger) *Journal {
	if logger == nil {
		logger = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	return &Journal{
		logger: logger,
	}
}

// LogStart records the beginning of a step execution.
func (j *Journal) LogStart(executionID, stepID string) string {
	j.mu.Lock()
	defer j.mu.Unlock()

	entry := WALEntry{
		ID:          fmt.Sprintf("%s:%s:%d", executionID, stepID, time.Now().UnixNano()),
		ExecutionID: executionID,
		StepID:      stepID,
		Operation:   "start",
		Timestamp:   time.Now().UTC(),
	}
	j.entries = append(j.entries, entry)
	return entry.ID
}

// LogComplete records successful completion.
func (j *Journal) LogComplete(walID string, result []byte) {
	j.mu.Lock()
	defer j.mu.Unlock()

	j.entries = append(j.entries, WALEntry{
		ID:        walID,
		Operation: "complete",
		Data:      result,
		Timestamp: time.Now().UTC(),
	})
}

// LogFail records a failure.
func (j *Journal) LogFail(walID string, err error) {
	j.mu.Lock()
	defer j.mu.Unlock()

	errData, _ := json.Marshal(map[string]string{"error": err.Error()})
	j.entries = append(j.entries, WALEntry{
		ID:        walID,
		Operation: "fail",
		Data:      errData,
		Timestamp: time.Now().UTC(),
	})
}

// RecoverIncomplete returns entries that were started but not completed or failed.
func (j *Journal) RecoverIncomplete() []WALEntry {
	j.mu.Lock()
	defer j.mu.Unlock()

	completed := make(map[string]bool)
	started := make(map[string]WALEntry)

	for _, e := range j.entries {
		switch e.Operation {
		case "start":
			started[e.ID] = e
		case "complete", "fail":
			completed[e.ID] = true
		}
	}

	var incomplete []WALEntry
	for id, entry := range started {
		if !completed[id] {
			incomplete = append(incomplete, entry)
		}
	}
	return incomplete
}

// InMemoryStore provides an in-memory idempotency store for development.
type InMemoryStore struct {
	mu      sync.RWMutex
	records map[string]*Record
}

// NewInMemoryStore creates a new in-memory idempotency store.
func NewInMemoryStore() *InMemoryStore {
	return &InMemoryStore{
		records: make(map[string]*Record),
	}
}

func (s *InMemoryStore) Get(_ context.Context, key string) (*Record, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	r, ok := s.records[key]
	if !ok {
		return nil, fmt.Errorf("not found")
	}
	return r, nil
}

func (s *InMemoryStore) Put(_ context.Context, record *Record) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.records[record.Key] = record
	return nil
}

func (s *InMemoryStore) Update(_ context.Context, record *Record) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.records[record.Key] = record
	return nil
}

func (s *InMemoryStore) Delete(_ context.Context, key string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.records, key)
	return nil
}

func (s *InMemoryStore) CleanExpired(_ context.Context) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	cleaned := 0
	for key, r := range s.records {
		if now.After(r.ExpiresAt) {
			delete(s.records, key)
			cleaned++
		}
	}
	return cleaned, nil
}
