package events

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"sync"
)

// QueueConsumer is the interface for message queue consumers.
type QueueConsumer interface {
	Start(ctx context.Context) error
	Stop() error
	Name() string
}

// QueueType identifies a message queue backend.
type QueueType string

const (
	QueueTypeKafka  QueueType = "kafka"
	QueueTypeSQS    QueueType = "sqs"
	QueueTypePubSub QueueType = "pubsub"
)

// QueueConfig holds common configuration for a queue consumer.
type QueueConfig struct {
	Type             QueueType `json:"type"`
	ConnectionString string    `json:"connection_string"`
	Topic            string    `json:"topic"`
	Queue            string    `json:"queue"`
	ConsumerGroup    string    `json:"consumer_group"`
}

// KafkaConsumerConfig holds Kafka-specific consumer configuration.
type KafkaConsumerConfig struct {
	Brokers       []string `json:"brokers"`
	Topic         string   `json:"topic"`
	ConsumerGroup string   `json:"consumer_group"`
	AutoCommit    bool     `json:"auto_commit"`
}

// SQSConsumerConfig holds AWS SQS-specific consumer configuration.
type SQSConsumerConfig struct {
	QueueURL          string `json:"queue_url"`
	Region            string `json:"region"`
	MaxMessages       int    `json:"max_messages"`
	WaitTimeSeconds   int    `json:"wait_time_seconds"`
	VisibilityTimeout int    `json:"visibility_timeout"`
}

// PubSubConsumerConfig holds Google Cloud Pub/Sub-specific consumer configuration.
type PubSubConsumerConfig struct {
	ProjectID      string `json:"project_id"`
	SubscriptionID string `json:"subscription_id"`
	MaxOutstanding int    `json:"max_outstanding"`
}

// SimulatedQueueConsumer is a queue consumer for testing that accepts events via a channel.
type SimulatedQueueConsumer struct {
	mu      sync.Mutex
	name    string
	handler func(payload json.RawMessage) error
	input   chan json.RawMessage
	cancel  context.CancelFunc
	stopped bool
	logger  *slog.Logger
}

// NewSimulatedQueueConsumer creates a SimulatedQueueConsumer for testing.
func NewSimulatedQueueConsumer(name string, handler func(payload json.RawMessage) error) *SimulatedQueueConsumer {
	return &SimulatedQueueConsumer{
		name:    name,
		handler: handler,
		input:   make(chan json.RawMessage, 256),
		logger:  slog.Default(),
	}
}

// Name returns the consumer name.
func (s *SimulatedQueueConsumer) Name() string {
	return s.name
}

// Start begins consuming events from the input channel.
func (s *SimulatedQueueConsumer) Start(ctx context.Context) error {
	ctx, cancel := context.WithCancel(ctx)
	s.mu.Lock()
	s.cancel = cancel
	s.stopped = false
	s.mu.Unlock()

	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case msg, ok := <-s.input:
				if !ok {
					return
				}
				if s.handler != nil {
					if err := s.handler(msg); err != nil {
						s.logger.Warn("event handler error",
							slog.String("consumer", s.name),
							slog.String("error", err.Error()))
					}
				}
			}
		}
	}()
	return nil
}

// Stop stops the consumer.
func (s *SimulatedQueueConsumer) Stop() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cancel != nil {
		s.cancel()
	}
	s.stopped = true
	return nil
}

// Send sends a test event to the simulated consumer.
func (s *SimulatedQueueConsumer) Send(payload json.RawMessage) {
	s.input <- payload
}

// Input returns the input channel for direct access.
func (s *SimulatedQueueConsumer) Input() chan<- json.RawMessage {
	return s.input
}

// NewQueueConsumer creates a QueueConsumer from configuration. Only the simulated
// consumer is available without external dependencies.
func NewQueueConsumer(config QueueConfig, handler func(payload json.RawMessage) error) (QueueConsumer, error) {
	switch config.Type {
	case QueueTypeKafka:
		return nil, fmt.Errorf("kafka consumer requires external dependency: not included in core build")
	case QueueTypeSQS:
		return nil, fmt.Errorf("sqs consumer requires external dependency: not included in core build")
	case QueueTypePubSub:
		return nil, fmt.Errorf("pubsub consumer requires external dependency: not included in core build")
	default:
		return nil, fmt.Errorf("unsupported queue type: %s", config.Type)
	}
}
