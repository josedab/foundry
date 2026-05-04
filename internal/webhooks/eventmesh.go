package webhooks

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
)

// EventSchema is a versioned schema for validating events on a topic.
type EventSchema struct {
	ID          string            `json:"id"`
	Name        string            `json:"name"`
	Version     int               `json:"version"`
	Fields      map[string]string `json:"fields"` // field name → type ("string", "number", "boolean", "object", "array")
	Required    []string          `json:"required,omitempty"`
	Description string            `json:"description,omitempty"`
	CreatedAt   time.Time         `json:"created_at"`
}

// SchemaRegistry registers and validates event schemas.
type SchemaRegistry struct {
	mu      sync.RWMutex
	schemas map[string]*EventSchema // name → latest schema
	logger  *slog.Logger
}

// NewSchemaRegistry creates a new schema registry.
func NewSchemaRegistry(logger *slog.Logger) *SchemaRegistry {
	return &SchemaRegistry{
		schemas: make(map[string]*EventSchema),
		logger:  logger,
	}
}

// RegisterSchema registers or updates an event schema.
func (r *SchemaRegistry) RegisterSchema(schema *EventSchema) error {
	if schema.Name == "" {
		return fmt.Errorf("registering schema: name is required")
	}
	if len(schema.Fields) == 0 {
		return fmt.Errorf("registering schema: at least one field is required")
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	if schema.ID == "" {
		schema.ID = uuid.New().String()
	}
	if existing, ok := r.schemas[schema.Name]; ok {
		schema.Version = existing.Version + 1
	} else if schema.Version == 0 {
		schema.Version = 1
	}
	schema.CreatedAt = time.Now().UTC()

	r.schemas[schema.Name] = schema
	r.logger.Info("schema registered",
		slog.String("name", schema.Name),
		slog.Int("version", schema.Version))
	return nil
}

// GetSchema returns a schema by name.
func (r *SchemaRegistry) GetSchema(name string) (*EventSchema, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()

	schema, ok := r.schemas[name]
	if !ok {
		return nil, fmt.Errorf("getting schema: schema %q not found", name)
	}
	return schema, nil
}

// ListSchemas returns all registered schemas.
func (r *SchemaRegistry) ListSchemas() []*EventSchema {
	r.mu.RLock()
	defer r.mu.RUnlock()

	result := make([]*EventSchema, 0, len(r.schemas))
	for _, s := range r.schemas {
		result = append(result, s)
	}
	return result
}

// ValidateEvent validates an event payload against the named schema.
func (r *SchemaRegistry) ValidateEvent(schemaName string, data json.RawMessage) error {
	schema, err := r.GetSchema(schemaName)
	if err != nil {
		return fmt.Errorf("validating event: %w", err)
	}

	var parsed map[string]interface{}
	if err := json.Unmarshal(data, &parsed); err != nil {
		return fmt.Errorf("validating event: invalid JSON: %w", err)
	}

	for _, req := range schema.Required {
		if _, ok := parsed[req]; !ok {
			return fmt.Errorf("validating event: missing required field %q", req)
		}
	}

	for field, expectedType := range schema.Fields {
		val, ok := parsed[field]
		if !ok {
			continue
		}
		if err := checkType(field, val, expectedType); err != nil {
			return fmt.Errorf("validating event: %w", err)
		}
	}

	return nil
}

// checkType validates that a value matches the expected type string.
func checkType(field string, val interface{}, expectedType string) error {
	switch expectedType {
	case "string":
		if _, ok := val.(string); !ok {
			return fmt.Errorf("field %q: expected string", field)
		}
	case "number":
		if _, ok := val.(float64); !ok {
			return fmt.Errorf("field %q: expected number", field)
		}
	case "boolean":
		if _, ok := val.(bool); !ok {
			return fmt.Errorf("field %q: expected boolean", field)
		}
	case "object":
		if _, ok := val.(map[string]interface{}); !ok {
			return fmt.Errorf("field %q: expected object", field)
		}
	case "array":
		if _, ok := val.([]interface{}); !ok {
			return fmt.Errorf("field %q: expected array", field)
		}
	}
	return nil
}

// TopicSubscription is a subscription to a topic with an optional event type filter.
type TopicSubscription struct {
	ID        string `json:"id"`
	TopicName string `json:"topic_name"`
	Filter    string `json:"filter,omitempty"` // event type prefix filter
	ch        chan *TopicEvent
}

// TopicEvent is an event published to a topic.
type TopicEvent struct {
	ID        string          `json:"id"`
	TopicName string          `json:"topic_name"`
	EventType string          `json:"event_type"`
	Data      json.RawMessage `json:"data"`
	Timestamp time.Time       `json:"timestamp"`
}

// Topic is a named topic with subscribers and an optional schema.
type Topic struct {
	Name        string             `json:"name"`
	SchemaName  string             `json:"schema_name,omitempty"`
	Subscribers []*TopicSubscription `json:"-"`
	CreatedAt   time.Time          `json:"created_at"`
}

// DLQEntry is an entry in the dead letter queue with failure reason.
type DLQEntry struct {
	ID        string      `json:"id"`
	Event     *TopicEvent `json:"event"`
	Reason    string      `json:"reason"`
	Retries   int         `json:"retries"`
	CreatedAt time.Time   `json:"created_at"`
}

// DeadLetterQueue stores failed or undeliverable events for retry.
type DeadLetterQueue struct {
	mu      sync.RWMutex
	entries []*DLQEntry
	logger  *slog.Logger
}

// NewDeadLetterQueue creates a new dead letter queue.
func NewDeadLetterQueue(logger *slog.Logger) *DeadLetterQueue {
	return &DeadLetterQueue{
		entries: make([]*DLQEntry, 0),
		logger:  logger,
	}
}

// Add adds a failed event to the dead letter queue.
func (d *DeadLetterQueue) Add(event *TopicEvent, reason string) {
	d.mu.Lock()
	defer d.mu.Unlock()

	entry := &DLQEntry{
		ID:        uuid.New().String(),
		Event:     event,
		Reason:    reason,
		Retries:   0,
		CreatedAt: time.Now().UTC(),
	}
	d.entries = append(d.entries, entry)
	d.logger.Warn("event added to dead letter queue",
		slog.String("event_id", event.ID),
		slog.String("topic", event.TopicName),
		slog.String("reason", reason))
}

// List returns all entries in the dead letter queue.
func (d *DeadLetterQueue) List() []*DLQEntry {
	d.mu.RLock()
	defer d.mu.RUnlock()

	result := make([]*DLQEntry, len(d.entries))
	copy(result, d.entries)
	return result
}

// Len returns the number of entries in the dead letter queue.
func (d *DeadLetterQueue) Len() int {
	d.mu.RLock()
	defer d.mu.RUnlock()
	return len(d.entries)
}

// Remove removes an entry from the dead letter queue by ID.
func (d *DeadLetterQueue) Remove(id string) error {
	d.mu.Lock()
	defer d.mu.Unlock()

	for i, entry := range d.entries {
		if entry.ID == id {
			d.entries = append(d.entries[:i], d.entries[i+1:]...)
			return nil
		}
	}
	return fmt.Errorf("removing DLQ entry: entry %s not found", id)
}

// Purge removes all entries from the dead letter queue.
func (d *DeadLetterQueue) Purge() int {
	d.mu.Lock()
	defer d.mu.Unlock()

	count := len(d.entries)
	d.entries = make([]*DLQEntry, 0)
	d.logger.Info("dead letter queue purged", slog.Int("removed", count))
	return count
}

// EventMesh is the core event mesh with topic-based routing, schema validation, and dead letter queue.
type EventMesh struct {
	mu       sync.RWMutex
	topics   map[string]*Topic
	dlq      *DeadLetterQueue
	registry *SchemaRegistry
	logger   *slog.Logger
	bufSize  int
}

// NewEventMesh creates a new event mesh.
func NewEventMesh(logger *slog.Logger) *EventMesh {
	return &EventMesh{
		topics:   make(map[string]*Topic),
		dlq:      NewDeadLetterQueue(logger),
		registry: NewSchemaRegistry(logger),
		logger:   logger,
		bufSize:  256,
	}
}

// SchemaRegistry returns the mesh's schema registry.
func (m *EventMesh) SchemaRegistry() *SchemaRegistry {
	return m.registry
}

// CreateTopic creates a new topic. An optional schema name can be set for validation.
func (m *EventMesh) CreateTopic(name, schemaName string) error {
	if name == "" {
		return fmt.Errorf("creating topic: name is required")
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	if _, ok := m.topics[name]; ok {
		return fmt.Errorf("creating topic: topic %q already exists", name)
	}

	m.topics[name] = &Topic{
		Name:        name,
		SchemaName:  schemaName,
		Subscribers: make([]*TopicSubscription, 0),
		CreatedAt:   time.Now().UTC(),
	}

	m.logger.Info("topic created",
		slog.String("name", name),
		slog.String("schema", schemaName))
	return nil
}

// DeleteTopic removes a topic and closes all subscriber channels.
func (m *EventMesh) DeleteTopic(name string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	topic, ok := m.topics[name]
	if !ok {
		return fmt.Errorf("deleting topic: topic %q not found", name)
	}

	for _, sub := range topic.Subscribers {
		close(sub.ch)
	}

	delete(m.topics, name)
	m.logger.Info("topic deleted", slog.String("name", name))
	return nil
}

// ListTopics returns all topic names.
func (m *EventMesh) ListTopics() []string {
	m.mu.RLock()
	defer m.mu.RUnlock()

	names := make([]string, 0, len(m.topics))
	for name := range m.topics {
		names = append(names, name)
	}
	return names
}

// GetTopic returns a topic by name.
func (m *EventMesh) GetTopic(name string) (*Topic, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	topic, ok := m.topics[name]
	if !ok {
		return nil, fmt.Errorf("getting topic: topic %q not found", name)
	}
	return topic, nil
}

// Subscribe creates a subscription to a topic with an optional event type filter.
// Returns a channel that receives events and a subscription ID.
func (m *EventMesh) Subscribe(topicName, filter string) (chan *TopicEvent, string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	topic, ok := m.topics[topicName]
	if !ok {
		return nil, "", fmt.Errorf("subscribing to topic: topic %q not found", topicName)
	}

	sub := &TopicSubscription{
		ID:        uuid.New().String(),
		TopicName: topicName,
		Filter:    filter,
		ch:        make(chan *TopicEvent, m.bufSize),
	}

	topic.Subscribers = append(topic.Subscribers, sub)
	m.logger.Debug("subscription created",
		slog.String("topic", topicName),
		slog.String("subscription_id", sub.ID),
		slog.String("filter", filter))
	return sub.ch, sub.ID, nil
}

// Unsubscribe removes a subscription from a topic.
func (m *EventMesh) Unsubscribe(topicName, subscriptionID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	topic, ok := m.topics[topicName]
	if !ok {
		return fmt.Errorf("unsubscribing: topic %q not found", topicName)
	}

	for i, sub := range topic.Subscribers {
		if sub.ID == subscriptionID {
			close(sub.ch)
			topic.Subscribers = append(topic.Subscribers[:i], topic.Subscribers[i+1:]...)
			m.logger.Debug("subscription removed",
				slog.String("topic", topicName),
				slog.String("subscription_id", subscriptionID))
			return nil
		}
	}
	return fmt.Errorf("unsubscribing: subscription %s not found on topic %q", subscriptionID, topicName)
}

// Publish publishes an event to a topic, validating against the topic's schema if set.
// Events that fail delivery are sent to the dead letter queue.
func (m *EventMesh) Publish(topicName, eventType string, data json.RawMessage) error {
	m.mu.RLock()
	topic, ok := m.topics[topicName]
	if !ok {
		m.mu.RUnlock()
		return fmt.Errorf("publishing to topic: topic %q not found", topicName)
	}

	// Schema validation
	if topic.SchemaName != "" {
		if err := m.registry.ValidateEvent(topic.SchemaName, data); err != nil {
			m.mu.RUnlock()
			return fmt.Errorf("publishing to topic: %w", err)
		}
	}

	event := &TopicEvent{
		ID:        uuid.New().String(),
		TopicName: topicName,
		EventType: eventType,
		Data:      data,
		Timestamp: time.Now().UTC(),
	}

	// Copy subscribers under read lock
	subs := make([]*TopicSubscription, len(topic.Subscribers))
	copy(subs, topic.Subscribers)
	m.mu.RUnlock()

	delivered := 0
	for _, sub := range subs {
		if sub.Filter != "" && !strings.HasPrefix(eventType, sub.Filter) {
			continue
		}
		select {
		case sub.ch <- event:
			delivered++
		default:
			m.dlq.Add(event, fmt.Sprintf("subscriber %s channel full", sub.ID))
		}
	}

	m.logger.Debug("event published",
		slog.String("topic", topicName),
		slog.String("event_type", eventType),
		slog.String("event_id", event.ID),
		slog.Int("delivered", delivered))
	return nil
}

// RegisterSchema registers an event schema in the mesh's schema registry.
func (m *EventMesh) RegisterSchema(schema *EventSchema) error {
	return m.registry.RegisterSchema(schema)
}

// ValidateEvent validates event data against a named schema.
func (m *EventMesh) ValidateEvent(schemaName string, data json.RawMessage) error {
	return m.registry.ValidateEvent(schemaName, data)
}

// GetDLQ returns the dead letter queue.
func (m *EventMesh) GetDLQ() *DeadLetterQueue {
	return m.dlq
}

// RetryDLQ attempts to re-publish all entries in the dead letter queue.
// Returns the number of successfully retried events.
func (m *EventMesh) RetryDLQ() int {
	entries := m.dlq.List()
	retried := 0

	for _, entry := range entries {
		entry.Retries++
		err := m.Publish(entry.Event.TopicName, entry.Event.EventType, entry.Event.Data)
		if err != nil {
			m.logger.Warn("DLQ retry failed",
				slog.String("entry_id", entry.ID),
				slog.String("error", err.Error()))
			continue
		}
		if err := m.dlq.Remove(entry.ID); err != nil {
			m.logger.Warn("DLQ entry removal failed after retry",
				slog.String("entry_id", entry.ID),
				slog.String("error", err.Error()))
			continue
		}
		retried++
	}

	m.logger.Info("DLQ retry completed",
		slog.Int("retried", retried),
		slog.Int("total", len(entries)))
	return retried
}

// PurgeDLQ removes all entries from the dead letter queue.
func (m *EventMesh) PurgeDLQ() int {
	return m.dlq.Purge()
}
