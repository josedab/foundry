package webhooks

import (
	"encoding/json"
	"log/slog"
	"os"
	"sort"
	"testing"
	"time"
)

func testMeshLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError}))
}

// --- SchemaRegistry Tests ---

func TestSchemaRegistration(t *testing.T) {
	r := NewSchemaRegistry(testMeshLogger())

	schema := &EventSchema{
		Name:   "user.event",
		Fields: map[string]string{"name": "string", "age": "number"},
	}
	if err := r.RegisterSchema(schema); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if schema.Version != 1 {
		t.Fatalf("expected version 1, got %d", schema.Version)
	}
	if schema.ID == "" {
		t.Fatal("expected ID to be set")
	}

	// Update version
	schema2 := &EventSchema{
		Name:   "user.event",
		Fields: map[string]string{"name": "string", "age": "number", "email": "string"},
	}
	r.RegisterSchema(schema2)
	if schema2.Version != 2 {
		t.Fatalf("expected version 2, got %d", schema2.Version)
	}
}

func TestSchemaRegistrationValidation(t *testing.T) {
	r := NewSchemaRegistry(testMeshLogger())

	if err := r.RegisterSchema(&EventSchema{Fields: map[string]string{"a": "string"}}); err == nil {
		t.Fatal("expected error for missing name")
	}
	if err := r.RegisterSchema(&EventSchema{Name: "test"}); err == nil {
		t.Fatal("expected error for missing fields")
	}
}

func TestSchemaValidation(t *testing.T) {
	r := NewSchemaRegistry(testMeshLogger())
	r.RegisterSchema(&EventSchema{
		Name:     "order",
		Fields:   map[string]string{"product": "string", "quantity": "number", "express": "boolean"},
		Required: []string{"product", "quantity"},
	})

	// Valid
	if err := r.ValidateEvent("order", json.RawMessage(`{"product":"widget","quantity":5,"express":true}`)); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// Missing required field
	if err := r.ValidateEvent("order", json.RawMessage(`{"product":"widget"}`)); err == nil {
		t.Fatal("expected error for missing required field")
	}

	// Wrong type
	if err := r.ValidateEvent("order", json.RawMessage(`{"product":123,"quantity":5}`)); err == nil {
		t.Fatal("expected error for wrong type")
	}

	// Schema not found
	if err := r.ValidateEvent("nonexistent", json.RawMessage(`{}`)); err == nil {
		t.Fatal("expected error for missing schema")
	}

	// Invalid JSON
	if err := r.ValidateEvent("order", json.RawMessage(`not json`)); err == nil {
		t.Fatal("expected error for invalid JSON")
	}
}

func TestSchemaTypeChecks(t *testing.T) {
	r := NewSchemaRegistry(testMeshLogger())
	r.RegisterSchema(&EventSchema{
		Name: "types",
		Fields: map[string]string{
			"s": "string",
			"n": "number",
			"b": "boolean",
			"o": "object",
			"a": "array",
		},
	})

	valid := `{"s":"hello","n":42,"b":true,"o":{"k":"v"},"a":[1,2]}`
	if err := r.ValidateEvent("types", json.RawMessage(valid)); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// object field with wrong type
	if err := r.ValidateEvent("types", json.RawMessage(`{"o":"not_object"}`)); err == nil {
		t.Fatal("expected error for object type mismatch")
	}

	// array field with wrong type
	if err := r.ValidateEvent("types", json.RawMessage(`{"a":"not_array"}`)); err == nil {
		t.Fatal("expected error for array type mismatch")
	}
}

func TestListSchemas(t *testing.T) {
	r := NewSchemaRegistry(testMeshLogger())
	r.RegisterSchema(&EventSchema{Name: "a", Fields: map[string]string{"x": "string"}})
	r.RegisterSchema(&EventSchema{Name: "b", Fields: map[string]string{"y": "number"}})

	schemas := r.ListSchemas()
	if len(schemas) != 2 {
		t.Fatalf("expected 2 schemas, got %d", len(schemas))
	}
}

// --- Topic Tests ---

func TestCreateAndDeleteTopic(t *testing.T) {
	mesh := NewEventMesh(testMeshLogger())

	if err := mesh.CreateTopic("orders", ""); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	topics := mesh.ListTopics()
	if len(topics) != 1 || topics[0] != "orders" {
		t.Fatalf("expected [orders], got %v", topics)
	}

	// Duplicate
	if err := mesh.CreateTopic("orders", ""); err == nil {
		t.Fatal("expected error for duplicate topic")
	}

	if err := mesh.DeleteTopic("orders"); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(mesh.ListTopics()) != 0 {
		t.Fatal("expected 0 topics after deletion")
	}

	if err := mesh.DeleteTopic("nonexistent"); err == nil {
		t.Fatal("expected error for deleting nonexistent topic")
	}
}

func TestCreateTopicValidation(t *testing.T) {
	mesh := NewEventMesh(testMeshLogger())
	if err := mesh.CreateTopic("", ""); err == nil {
		t.Fatal("expected error for empty topic name")
	}
}

func TestGetTopic(t *testing.T) {
	mesh := NewEventMesh(testMeshLogger())
	mesh.CreateTopic("events", "")

	topic, err := mesh.GetTopic("events")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if topic.Name != "events" {
		t.Fatalf("expected name=events, got %s", topic.Name)
	}

	_, err = mesh.GetTopic("missing")
	if err == nil {
		t.Fatal("expected error for missing topic")
	}
}

// --- Pub/Sub Tests ---

func TestPublishAndSubscribe(t *testing.T) {
	mesh := NewEventMesh(testMeshLogger())
	mesh.CreateTopic("notifications", "")

	ch, subID, err := mesh.Subscribe("notifications", "")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if subID == "" {
		t.Fatal("expected subscription ID")
	}

	data := json.RawMessage(`{"msg":"hello"}`)
	if err := mesh.Publish("notifications", "notify.email", data); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	select {
	case event := <-ch:
		if event.TopicName != "notifications" {
			t.Fatalf("expected topic=notifications, got %s", event.TopicName)
		}
		if event.EventType != "notify.email" {
			t.Fatalf("expected event_type=notify.email, got %s", event.EventType)
		}
	case <-time.After(time.Second):
		t.Fatal("timeout waiting for event")
	}
}

func TestSubscribeWithFilter(t *testing.T) {
	mesh := NewEventMesh(testMeshLogger())
	mesh.CreateTopic("events", "")

	chFiltered, _, _ := mesh.Subscribe("events", "order.")
	chAll, _, _ := mesh.Subscribe("events", "")

	mesh.Publish("events", "order.created", json.RawMessage(`{}`))
	mesh.Publish("events", "user.signup", json.RawMessage(`{}`))

	// Filtered subscriber should get only order events
	select {
	case event := <-chFiltered:
		if event.EventType != "order.created" {
			t.Fatalf("expected order.created, got %s", event.EventType)
		}
	case <-time.After(time.Second):
		t.Fatal("timeout waiting for filtered event")
	}

	// Should not receive user.signup
	select {
	case event := <-chFiltered:
		t.Fatalf("unexpected event on filtered channel: %s", event.EventType)
	case <-time.After(50 * time.Millisecond):
		// expected
	}

	// All subscriber should get both events
	received := 0
	for i := 0; i < 2; i++ {
		select {
		case <-chAll:
			received++
		case <-time.After(time.Second):
			t.Fatal("timeout waiting for event on all channel")
		}
	}
	if received != 2 {
		t.Fatalf("expected 2 events on all channel, got %d", received)
	}
}

func TestPublishToNonexistentTopic(t *testing.T) {
	mesh := NewEventMesh(testMeshLogger())
	if err := mesh.Publish("missing", "event", json.RawMessage(`{}`)); err == nil {
		t.Fatal("expected error for publishing to nonexistent topic")
	}
}

func TestSubscribeToNonexistentTopic(t *testing.T) {
	mesh := NewEventMesh(testMeshLogger())
	_, _, err := mesh.Subscribe("missing", "")
	if err == nil {
		t.Fatal("expected error for subscribing to nonexistent topic")
	}
}

func TestUnsubscribe(t *testing.T) {
	mesh := NewEventMesh(testMeshLogger())
	mesh.CreateTopic("t", "")

	ch, subID, _ := mesh.Subscribe("t", "")

	if err := mesh.Unsubscribe("t", subID); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// Channel should be closed
	select {
	case _, ok := <-ch:
		if ok {
			t.Fatal("expected channel to be closed")
		}
	case <-time.After(100 * time.Millisecond):
		t.Fatal("expected closed channel to return immediately")
	}

	if err := mesh.Unsubscribe("t", "nonexistent"); err == nil {
		t.Fatal("expected error for nonexistent subscription")
	}
	if err := mesh.Unsubscribe("missing", "id"); err == nil {
		t.Fatal("expected error for nonexistent topic")
	}
}

func TestDeleteTopicClosesSubscribers(t *testing.T) {
	mesh := NewEventMesh(testMeshLogger())
	mesh.CreateTopic("closing", "")

	ch, _, _ := mesh.Subscribe("closing", "")
	mesh.DeleteTopic("closing")

	select {
	case _, ok := <-ch:
		if ok {
			t.Fatal("expected channel to be closed after topic deletion")
		}
	case <-time.After(100 * time.Millisecond):
		t.Fatal("expected closed channel to return immediately")
	}
}

// --- Schema + Topic Integration ---

func TestPublishWithSchemaValidation(t *testing.T) {
	mesh := NewEventMesh(testMeshLogger())

	mesh.RegisterSchema(&EventSchema{
		Name:     "order.schema",
		Fields:   map[string]string{"product": "string", "qty": "number"},
		Required: []string{"product"},
	})

	mesh.CreateTopic("orders", "order.schema")
	mesh.Subscribe("orders", "")

	// Valid payload
	if err := mesh.Publish("orders", "order.created", json.RawMessage(`{"product":"widget","qty":3}`)); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// Missing required field
	if err := mesh.Publish("orders", "order.created", json.RawMessage(`{"qty":3}`)); err == nil {
		t.Fatal("expected schema validation error")
	}

	// Wrong type
	if err := mesh.Publish("orders", "order.created", json.RawMessage(`{"product":123}`)); err == nil {
		t.Fatal("expected schema validation error for wrong type")
	}
}

// --- Dead Letter Queue Tests ---

func TestDeadLetterQueue(t *testing.T) {
	dlq := NewDeadLetterQueue(testMeshLogger())

	event := &TopicEvent{
		ID:        "evt-1",
		TopicName: "orders",
		EventType: "order.created",
		Data:      json.RawMessage(`{}`),
		Timestamp: time.Now().UTC(),
	}

	dlq.Add(event, "subscriber channel full")

	if dlq.Len() != 1 {
		t.Fatalf("expected 1 entry, got %d", dlq.Len())
	}

	entries := dlq.List()
	if entries[0].Reason != "subscriber channel full" {
		t.Fatalf("expected reason 'subscriber channel full', got %s", entries[0].Reason)
	}

	// Remove by ID
	if err := dlq.Remove(entries[0].ID); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if dlq.Len() != 0 {
		t.Fatal("expected 0 entries after removal")
	}

	// Remove nonexistent
	if err := dlq.Remove("nonexistent"); err == nil {
		t.Fatal("expected error for removing nonexistent entry")
	}
}

func TestDeadLetterQueuePurge(t *testing.T) {
	dlq := NewDeadLetterQueue(testMeshLogger())

	for i := 0; i < 5; i++ {
		dlq.Add(&TopicEvent{ID: "e", TopicName: "t"}, "reason")
	}

	purged := dlq.Purge()
	if purged != 5 {
		t.Fatalf("expected 5 purged, got %d", purged)
	}
	if dlq.Len() != 0 {
		t.Fatal("expected 0 entries after purge")
	}
}

func TestDLQOnFullSubscriber(t *testing.T) {
	mesh := NewEventMesh(testMeshLogger())
	mesh.bufSize = 1
	mesh.CreateTopic("small", "")

	ch, _, _ := mesh.Subscribe("small", "")

	// Fill the subscriber channel
	mesh.Publish("small", "e1", json.RawMessage(`{}`))

	// This should overflow to DLQ
	mesh.Publish("small", "e2", json.RawMessage(`{}`))

	if mesh.GetDLQ().Len() != 1 {
		t.Fatalf("expected 1 DLQ entry, got %d", mesh.GetDLQ().Len())
	}

	// Drain subscriber channel to allow retry
	<-ch

	retried := mesh.RetryDLQ()
	if retried != 1 {
		t.Fatalf("expected 1 retried, got %d", retried)
	}
	if mesh.GetDLQ().Len() != 0 {
		t.Fatalf("expected 0 DLQ entries after retry, got %d", mesh.GetDLQ().Len())
	}
}

func TestPurgeDLQ(t *testing.T) {
	mesh := NewEventMesh(testMeshLogger())
	mesh.dlq.Add(&TopicEvent{ID: "e1", TopicName: "t"}, "test")
	mesh.dlq.Add(&TopicEvent{ID: "e2", TopicName: "t"}, "test")

	purged := mesh.PurgeDLQ()
	if purged != 2 {
		t.Fatalf("expected 2 purged, got %d", purged)
	}
}

// --- EventMesh convenience methods ---

func TestEventMeshRegisterSchema(t *testing.T) {
	mesh := NewEventMesh(testMeshLogger())

	err := mesh.RegisterSchema(&EventSchema{
		Name:   "test.schema",
		Fields: map[string]string{"key": "string"},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	err = mesh.ValidateEvent("test.schema", json.RawMessage(`{"key":"value"}`))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestEventMeshSchemaRegistry(t *testing.T) {
	mesh := NewEventMesh(testMeshLogger())
	reg := mesh.SchemaRegistry()
	if reg == nil {
		t.Fatal("expected non-nil schema registry")
	}
}

func TestMultipleTopics(t *testing.T) {
	mesh := NewEventMesh(testMeshLogger())
	mesh.CreateTopic("alpha", "")
	mesh.CreateTopic("beta", "")
	mesh.CreateTopic("gamma", "")

	topics := mesh.ListTopics()
	sort.Strings(topics)
	if len(topics) != 3 {
		t.Fatalf("expected 3 topics, got %d", len(topics))
	}
	if topics[0] != "alpha" || topics[1] != "beta" || topics[2] != "gamma" {
		t.Fatalf("unexpected topics: %v", topics)
	}
}
