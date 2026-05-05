// Package choreography implements event-driven communication between independent
// workflows with saga pattern support, typed event schemas, correlation IDs,
// durable at-least-once delivery, and topic-based routing.
package choreography

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/google/uuid"
)

// EventSchema defines a typed event with a topic and payload schema.
type EventSchema struct {
	Topic       string            `json:"topic" yaml:"topic"`
	Version     string            `json:"version" yaml:"version"`
	Description string            `json:"description,omitempty" yaml:"description,omitempty"`
	PayloadType string            `json:"payload_type" yaml:"payload_type"` // json_schema reference
	Tags        map[string]string `json:"tags,omitempty" yaml:"tags,omitempty"`
}

// WorkflowEvent represents a typed event emitted or received by a workflow.
type WorkflowEvent struct {
	ID            string          `json:"id"`
	Topic         string          `json:"topic"`
	CorrelationID string          `json:"correlation_id"`
	SourceWorkflow string         `json:"source_workflow"`
	SourceExecution string        `json:"source_execution,omitempty"`
	SourceStep    string          `json:"source_step,omitempty"`
	Payload       json.RawMessage `json:"payload"`
	Metadata      map[string]string `json:"metadata,omitempty"`
	CreatedAt     time.Time       `json:"created_at"`
	DeliveredAt   *time.Time      `json:"delivered_at,omitempty"`
	Attempt       int             `json:"attempt"`
	Status        DeliveryStatus  `json:"status"`
}

// DeliveryStatus tracks event delivery state.
type DeliveryStatus string

const (
	DeliveryPending   DeliveryStatus = "pending"
	DeliveryDelivered DeliveryStatus = "delivered"
	DeliveryFailed    DeliveryStatus = "failed"
	DeliveryExpired   DeliveryStatus = "expired"
)

// Subscription represents a workflow's interest in a topic.
type Subscription struct {
	ID           string `json:"id"`
	WorkflowID   string `json:"workflow_id"`
	Topic        string `json:"topic"`
	Filter       string `json:"filter,omitempty"` // JSONPath filter on payload
	TargetStepID string `json:"target_step_id,omitempty"`
	Active       bool   `json:"active"`
}

// SagaDefinition describes a saga with compensation steps.
type SagaDefinition struct {
	ID              string          `json:"id" yaml:"id"`
	Name            string          `json:"name" yaml:"name"`
	Steps           []SagaStep      `json:"steps" yaml:"steps"`
	CompensateOnFailure bool        `json:"compensate_on_failure" yaml:"compensate_on_failure"`
	Timeout         time.Duration   `json:"timeout,omitempty" yaml:"timeout,omitempty"`
}

// SagaStep is one step in a saga with an optional compensation action.
type SagaStep struct {
	StepID         string `json:"step_id" yaml:"step_id"`
	Action         string `json:"action" yaml:"action"`
	CompensateAction string `json:"compensate_action,omitempty" yaml:"compensate_action,omitempty"`
	Topic          string `json:"topic" yaml:"topic"`
	CompensateTopic string `json:"compensate_topic,omitempty" yaml:"compensate_topic,omitempty"`
}

// SagaExecution tracks an active saga instance.
type SagaExecution struct {
	ID            string          `json:"id"`
	SagaID        string          `json:"saga_id"`
	CorrelationID string          `json:"correlation_id"`
	Status        SagaStatus      `json:"status"`
	CurrentStep   int             `json:"current_step"`
	CompletedSteps []string       `json:"completed_steps"`
	FailedStep    string          `json:"failed_step,omitempty"`
	Error         string          `json:"error,omitempty"`
	StartedAt     time.Time       `json:"started_at"`
	CompletedAt   *time.Time      `json:"completed_at,omitempty"`
}

// SagaStatus represents the state of a saga execution.
type SagaStatus string

const (
	SagaRunning      SagaStatus = "running"
	SagaCompleted    SagaStatus = "completed"
	SagaFailed       SagaStatus = "failed"
	SagaCompensating SagaStatus = "compensating"
	SagaCompensated  SagaStatus = "compensated"
)

// Store provides persistence for choreography events.
type Store interface {
	SaveEvent(ctx context.Context, event *WorkflowEvent) error
	GetEvent(ctx context.Context, id string) (*WorkflowEvent, error)
	ListPendingEvents(ctx context.Context, topic string, limit int) ([]*WorkflowEvent, error)
	UpdateEventStatus(ctx context.Context, id string, status DeliveryStatus) error
	SaveSubscription(ctx context.Context, sub *Subscription) error
	GetSubscriptions(ctx context.Context, topic string) ([]*Subscription, error)
	DeleteSubscription(ctx context.Context, id string) error
	SaveSagaExecution(ctx context.Context, saga *SagaExecution) error
	GetSagaExecution(ctx context.Context, id string) (*SagaExecution, error)
	UpdateSagaExecution(ctx context.Context, saga *SagaExecution) error
}

// Router handles topic-based event routing with durable at-least-once delivery.
type Router struct {
	mu          sync.RWMutex
	store       Store
	handlers    map[string][]EventHandler // topic → handlers
	schemas     map[string]*EventSchema
	sagas       map[string]*SagaDefinition
	logger      *slog.Logger
	maxRetries  int
	retryDelay  time.Duration
}

// EventHandler processes a delivered event.
type EventHandler func(ctx context.Context, event *WorkflowEvent) error

// NewRouter creates a new event choreography router.
func NewRouter(store Store, logger *slog.Logger) *Router {
	return &Router{
		store:      store,
		handlers:   make(map[string][]EventHandler),
		schemas:    make(map[string]*EventSchema),
		sagas:      make(map[string]*SagaDefinition),
		logger:     logger,
		maxRetries: 3,
		retryDelay: 5 * time.Second,
	}
}

// RegisterSchema registers a typed event schema for a topic.
func (r *Router) RegisterSchema(schema EventSchema) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.schemas[schema.Topic] = &schema
}

// RegisterSaga registers a saga definition.
func (r *Router) RegisterSaga(saga SagaDefinition) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.sagas[saga.ID] = &saga
}

// Subscribe registers a handler for a topic.
func (r *Router) Subscribe(topic string, handler EventHandler) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.handlers[topic] = append(r.handlers[topic], handler)
}

// Emit publishes a new event to a topic.
func (r *Router) Emit(ctx context.Context, topic string, payload json.RawMessage, opts ...EmitOption) (*WorkflowEvent, error) {
	r.mu.RLock()
	_, hasSchema := r.schemas[topic]
	r.mu.RUnlock()

	if !hasSchema {
		r.logger.Warn("emitting event to topic without registered schema", slog.String("topic", topic))
	}

	event := &WorkflowEvent{
		ID:            uuid.New().String(),
		Topic:         topic,
		CorrelationID: uuid.New().String(),
		Payload:       payload,
		CreatedAt:     time.Now().UTC(),
		Status:        DeliveryPending,
		Attempt:       0,
	}

	for _, opt := range opts {
		opt(event)
	}

	if err := r.store.SaveEvent(ctx, event); err != nil {
		return nil, fmt.Errorf("saving event: %w", err)
	}

	// Use a detached context so delivery continues after the caller returns
	go r.deliver(context.WithoutCancel(ctx), event)

	return event, nil
}

// EmitOption configures an emitted event.
type EmitOption func(*WorkflowEvent)

// WithCorrelationID sets the correlation ID for event tracking across workflows.
func WithCorrelationID(id string) EmitOption {
	return func(e *WorkflowEvent) { e.CorrelationID = id }
}

// WithSource sets the source workflow and execution information.
func WithSource(workflowID, executionID, stepID string) EmitOption {
	return func(e *WorkflowEvent) {
		e.SourceWorkflow = workflowID
		e.SourceExecution = executionID
		e.SourceStep = stepID
	}
}

// WithMetadata sets additional metadata on the event.
func WithMetadata(meta map[string]string) EmitOption {
	return func(e *WorkflowEvent) { e.Metadata = meta }
}

func (r *Router) deliver(ctx context.Context, event *WorkflowEvent) {
	r.mu.RLock()
	handlers := r.handlers[event.Topic]
	r.mu.RUnlock()

	for _, handler := range handlers {
		for attempt := 0; attempt <= r.maxRetries; attempt++ {
			event.Attempt = attempt + 1
			err := handler(ctx, event)
			if err == nil {
				now := time.Now().UTC()
				event.DeliveredAt = &now
				event.Status = DeliveryDelivered
				if err := r.store.UpdateEventStatus(ctx, event.ID, DeliveryDelivered); err != nil {
					r.logger.Warn("failed to update event status to delivered",
						slog.String("event_id", event.ID),
						slog.String("error", err.Error()))
				}
				return
			}
			r.logger.Warn("event delivery failed, retrying",
				slog.String("event_id", event.ID),
				slog.String("topic", event.Topic),
				slog.Int("attempt", attempt+1),
				slog.String("error", err.Error()))
			if attempt < r.maxRetries {
				time.Sleep(r.retryDelay * time.Duration(attempt+1))
			}
		}
	}

	if len(handlers) > 0 {
		event.Status = DeliveryFailed
		if err := r.store.UpdateEventStatus(ctx, event.ID, DeliveryFailed); err != nil {
			r.logger.Warn("failed to update event status to failed",
				slog.String("event_id", event.ID),
				slog.String("error", err.Error()))
		}
	}
}

// StartSaga initiates a saga execution.
func (r *Router) StartSaga(ctx context.Context, sagaID, correlationID string) (*SagaExecution, error) {
	r.mu.RLock()
	saga, ok := r.sagas[sagaID]
	r.mu.RUnlock()
	if !ok {
		return nil, fmt.Errorf("saga %q not found", sagaID)
	}
	if len(saga.Steps) == 0 {
		return nil, fmt.Errorf("saga %q has no steps", sagaID)
	}

	exec := &SagaExecution{
		ID:            uuid.New().String(),
		SagaID:        sagaID,
		CorrelationID: correlationID,
		Status:        SagaRunning,
		CurrentStep:   0,
		StartedAt:     time.Now().UTC(),
	}
	if err := r.store.SaveSagaExecution(ctx, exec); err != nil {
		return nil, fmt.Errorf("saving saga execution: %w", err)
	}

	// Execute first step
	step := saga.Steps[0]
	_, err := r.Emit(ctx, step.Topic, nil,
		WithCorrelationID(correlationID),
		WithMetadata(map[string]string{"saga_id": sagaID, "saga_exec_id": exec.ID}),
	)
	if err != nil {
		return nil, fmt.Errorf("emitting saga step event: %w", err)
	}

	return exec, nil
}

// CompensateSaga runs compensation steps for a failed saga.
func (r *Router) CompensateSaga(ctx context.Context, execID string) error {
	exec, err := r.store.GetSagaExecution(ctx, execID)
	if err != nil {
		return fmt.Errorf("saga execution not found: %w", err)
	}

	r.mu.RLock()
	saga, ok := r.sagas[exec.SagaID]
	r.mu.RUnlock()
	if !ok {
		return fmt.Errorf("saga definition %q not found", exec.SagaID)
	}

	exec.Status = SagaCompensating
	if err := r.store.UpdateSagaExecution(ctx, exec); err != nil {
		r.logger.Warn("failed to update saga execution status to compensating",
			slog.String("saga_exec_id", execID),
			slog.String("error", err.Error()))
	}

	// Run compensation steps in reverse order
	for i := len(exec.CompletedSteps) - 1; i >= 0; i-- {
		stepID := exec.CompletedSteps[i]
		for _, sagaStep := range saga.Steps {
			if sagaStep.StepID == stepID && sagaStep.CompensateTopic != "" {
				_, err := r.Emit(ctx, sagaStep.CompensateTopic, nil,
					WithCorrelationID(exec.CorrelationID),
					WithMetadata(map[string]string{"saga_id": exec.SagaID, "compensation": "true"}),
				)
				if err != nil {
					r.logger.Error("compensation failed",
						slog.String("saga_exec_id", execID),
						slog.String("step_id", stepID),
						slog.String("error", err.Error()))
				}
			}
		}
	}

	exec.Status = SagaCompensated
	now := time.Now().UTC()
	exec.CompletedAt = &now
	return r.store.UpdateSagaExecution(ctx, exec)
}

// InMemoryStore provides an in-memory choreography store for development.
type InMemoryStore struct {
	mu            sync.RWMutex
	events        map[string]*WorkflowEvent
	subscriptions map[string]*Subscription
	sagas         map[string]*SagaExecution
}

// NewInMemoryStore creates a new in-memory choreography store.
func NewInMemoryStore() *InMemoryStore {
	return &InMemoryStore{
		events:        make(map[string]*WorkflowEvent),
		subscriptions: make(map[string]*Subscription),
		sagas:         make(map[string]*SagaExecution),
	}
}

func (s *InMemoryStore) SaveEvent(_ context.Context, event *WorkflowEvent) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.events[event.ID] = event
	return nil
}

func (s *InMemoryStore) GetEvent(_ context.Context, id string) (*WorkflowEvent, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	e, ok := s.events[id]
	if !ok {
		return nil, fmt.Errorf("event %q not found", id)
	}
	return e, nil
}

func (s *InMemoryStore) ListPendingEvents(_ context.Context, topic string, limit int) ([]*WorkflowEvent, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var result []*WorkflowEvent
	for _, e := range s.events {
		if e.Topic == topic && e.Status == DeliveryPending {
			result = append(result, e)
			if len(result) >= limit {
				break
			}
		}
	}
	return result, nil
}

func (s *InMemoryStore) UpdateEventStatus(_ context.Context, id string, status DeliveryStatus) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	e, ok := s.events[id]
	if !ok {
		return fmt.Errorf("event %q not found", id)
	}
	e.Status = status
	return nil
}

func (s *InMemoryStore) SaveSubscription(_ context.Context, sub *Subscription) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.subscriptions[sub.ID] = sub
	return nil
}

func (s *InMemoryStore) GetSubscriptions(_ context.Context, topic string) ([]*Subscription, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var result []*Subscription
	for _, sub := range s.subscriptions {
		if sub.Topic == topic && sub.Active {
			result = append(result, sub)
		}
	}
	return result, nil
}

func (s *InMemoryStore) DeleteSubscription(_ context.Context, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.subscriptions, id)
	return nil
}

func (s *InMemoryStore) SaveSagaExecution(_ context.Context, saga *SagaExecution) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sagas[saga.ID] = saga
	return nil
}

func (s *InMemoryStore) GetSagaExecution(_ context.Context, id string) (*SagaExecution, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	saga, ok := s.sagas[id]
	if !ok {
		return nil, fmt.Errorf("saga execution %q not found", id)
	}
	return saga, nil
}

func (s *InMemoryStore) UpdateSagaExecution(_ context.Context, saga *SagaExecution) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sagas[saga.ID] = saga
	return nil
}
