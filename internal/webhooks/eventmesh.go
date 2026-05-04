package webhooks

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/google/uuid"
)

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
