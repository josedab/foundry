package handlers

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/foundry-ai/foundry/internal/model"
)

func TestMain(m *testing.M) {
	skipURLValidation = true
	os.Exit(m.Run())
}

func newTestRegistry() *Registry {
	return NewRegistry(slog.Default())
}

func makeStep(handler string, config map[string]interface{}) model.Step {
	return model.Step{
		ID:      "test-step",
		Name:    "Test Step",
		Handler: handler,
		Config:  config,
	}
}

// --- Registry ---

func TestNewRegistryHasDefaults(t *testing.T) {
	r := newTestRegistry()
	expected := []string{
		"http.request", "http.get", "http.post", "http.webhook",
		"data.transform", "data.filter", "data.merge", "data.template",
		"notify.slack", "notify.email", "notify.webhook",
		"storage.s3.read", "storage.s3.write",
		"cache.redis.get", "cache.redis.set",
		"sql.query", "sql.execute",
		"util.delay", "util.passthrough", "util.echo", "util.shell",
		"util.regex", "util.condition", "util.aggregate",
	}
	for _, name := range expected {
		if _, ok := r.Get(name); !ok {
			t.Errorf("expected handler %q to be registered", name)
		}
	}
}

func TestRegistryList(t *testing.T) {
	r := newTestRegistry()
	names := r.List()
	if len(names) < 20 {
		t.Errorf("expected at least 20 handlers, got %d", len(names))
	}
}

func TestRegistryGetNotFound(t *testing.T) {
	r := newTestRegistry()
	_, ok := r.Get("nonexistent.handler")
	if ok {
		t.Error("expected not found for nonexistent handler")
	}
}

func TestRegistryCustomHandler(t *testing.T) {
	r := newTestRegistry()
	r.Register("custom.test", func(_ context.Context, _ model.Step, input []byte) ([]byte, float64, error) {
		return []byte("custom"), 0, nil
	})
	h, ok := r.Get("custom.test")
	if !ok {
		t.Fatal("expected custom handler")
	}
	out, _, _ := h(context.Background(), model.Step{}, nil)
	if string(out) != "custom" {
		t.Errorf("expected 'custom', got %q", string(out))
	}
}

func TestRegistryRegisterAll(t *testing.T) {
	r := newTestRegistry()
	count := 0
	r.RegisterAll(func(name string, h StepHandler) {
		count++
	})
	if count < 20 {
		t.Errorf("expected at least 20 handlers registered, got %d", count)
	}
}

// --- HTTP Handlers ---

func TestHTTPRequestHandler(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Test", "yes")
		w.WriteHeader(200)
		fmt.Fprint(w, `{"result":"ok"}`)
	}))
	defer ts.Close()

	r := newTestRegistry()
	h, _ := r.Get("http.request")
	step := makeStep("http.request", map[string]interface{}{
		"url":    ts.URL,
		"method": "GET",
	})
	out, _, err := h(context.Background(), step, nil)
	if err != nil {
		t.Fatal(err)
	}
	var result map[string]interface{}
	json.Unmarshal(out, &result)
	if result["status_code"].(float64) != 200 {
		t.Errorf("expected status 200, got %v", result["status_code"])
	}
}

func TestHTTPRequestMissingURL(t *testing.T) {
	r := newTestRegistry()
	h, _ := r.Get("http.request")
	step := makeStep("http.request", map[string]interface{}{
		"method": "GET",
	})
	_, _, err := h(context.Background(), step, nil)
	if err == nil {
		t.Error("expected error for missing URL")
	}
}

func TestHTTPRequestPostWithBody(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(201)
		fmt.Fprint(w, "created")
	}))
	defer ts.Close()

	r := newTestRegistry()
	h, _ := r.Get("http.request")
	step := makeStep("http.request", map[string]interface{}{
		"url":    ts.URL,
		"method": "POST",
		"body":   `{"data":"test"}`,
	})
	out, _, err := h(context.Background(), step, nil)
	if err != nil {
		t.Fatal(err)
	}
	var result map[string]interface{}
	json.Unmarshal(out, &result)
	if result["status_code"].(float64) != 201 {
		t.Errorf("expected 201, got %v", result["status_code"])
	}
}

func TestHTTPRequestPostWithInput(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(200)
		fmt.Fprint(w, "ok")
	}))
	defer ts.Close()

	r := newTestRegistry()
	h, _ := r.Get("http.request")
	step := makeStep("http.request", map[string]interface{}{
		"url":    ts.URL,
		"method": "POST",
	})
	_, _, err := h(context.Background(), step, []byte(`{"input":"data"}`))
	if err != nil {
		t.Fatal(err)
	}
}

func TestHTTPRequestWithHeaders(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Custom") != "value" {
			w.WriteHeader(400)
			return
		}
		w.WriteHeader(200)
		fmt.Fprint(w, "ok")
	}))
	defer ts.Close()

	r := newTestRegistry()
	h, _ := r.Get("http.request")
	step := makeStep("http.request", map[string]interface{}{
		"url":    ts.URL,
		"method": "GET",
		"headers": map[string]interface{}{
			"X-Custom": "value",
		},
	})
	out, _, err := h(context.Background(), step, nil)
	if err != nil {
		t.Fatal(err)
	}
	var result map[string]interface{}
	json.Unmarshal(out, &result)
	if result["status_code"].(float64) != 200 {
		t.Errorf("expected 200 with custom header")
	}
}

func TestHTTPGetHandler(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" {
			t.Errorf("expected GET, got %s", r.Method)
		}
		w.WriteHeader(200)
		fmt.Fprint(w, "ok")
	}))
	defer ts.Close()

	r := newTestRegistry()
	h, _ := r.Get("http.get")
	step := makeStep("http.get", map[string]interface{}{"url": ts.URL})
	_, _, err := h(context.Background(), step, nil)
	if err != nil {
		t.Fatal(err)
	}
}

func TestHTTPPostHandler(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" {
			t.Errorf("expected POST, got %s", r.Method)
		}
		w.WriteHeader(200)
		fmt.Fprint(w, "ok")
	}))
	defer ts.Close()

	r := newTestRegistry()
	h, _ := r.Get("http.post")
	step := makeStep("http.post", map[string]interface{}{"url": ts.URL})
	_, _, err := h(context.Background(), step, nil)
	if err != nil {
		t.Fatal(err)
	}
}

func TestHTTPGetNilConfig(t *testing.T) {
	r := newTestRegistry()
	h, _ := r.Get("http.get")
	step := model.Step{ID: "s1", Config: nil}
	_, _, err := h(context.Background(), step, nil)
	if err == nil {
		t.Error("expected error for nil config (missing url)")
	}
}

func TestWebhookHandler(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(200)
		fmt.Fprint(w, "ok")
	}))
	defer ts.Close()

	r := newTestRegistry()
	h, _ := r.Get("http.webhook")
	step := makeStep("http.webhook", map[string]interface{}{"url": ts.URL})
	_, _, err := h(context.Background(), step, []byte(`{"event":"test"}`))
	if err != nil {
		t.Fatal(err)
	}
}

func TestWebhookHandlerNilConfig(t *testing.T) {
	r := newTestRegistry()
	h, _ := r.Get("http.webhook")
	step := model.Step{ID: "s1", Config: nil}
	_, _, err := h(context.Background(), step, []byte("data"))
	if err == nil {
		t.Error("expected error for nil config")
	}
}

// --- Data Handlers ---

func TestDataTransformHandler(t *testing.T) {
	r := newTestRegistry()
	h, _ := r.Get("data.transform")
	step := makeStep("data.transform", map[string]interface{}{
		"mapping": map[string]interface{}{
			"output_name": "input_name",
		},
	})
	input := []byte(`{"input_name":"hello","other":"world"}`)
	out, _, err := h(context.Background(), step, input)
	if err != nil {
		t.Fatal(err)
	}
	var result map[string]interface{}
	json.Unmarshal(out, &result)
	if result["output_name"] != "hello" {
		t.Errorf("expected mapped value 'hello', got %v", result["output_name"])
	}
	if _, ok := result["other"]; ok {
		t.Error("unmapped fields should not appear without passthrough")
	}
}

func TestDataTransformPassthrough(t *testing.T) {
	r := newTestRegistry()
	h, _ := r.Get("data.transform")
	step := makeStep("data.transform", map[string]interface{}{
		"mapping":     map[string]interface{}{"out": "in"},
		"passthrough": true,
	})
	input := []byte(`{"in":"val","extra":"data"}`)
	out, _, err := h(context.Background(), step, input)
	if err != nil {
		t.Fatal(err)
	}
	var result map[string]interface{}
	json.Unmarshal(out, &result)
	if result["extra"] != "data" {
		t.Error("expected passthrough field")
	}
}

func TestDataTransformInvalidJSON(t *testing.T) {
	r := newTestRegistry()
	h, _ := r.Get("data.transform")
	step := makeStep("data.transform", nil)
	_, _, err := h(context.Background(), step, []byte("not json"))
	if err == nil {
		t.Error("expected error for invalid JSON")
	}
}

func TestDataFilterExists(t *testing.T) {
	r := newTestRegistry()
	h, _ := r.Get("data.filter")
	step := makeStep("data.filter", map[string]interface{}{
		"field":    "status",
		"operator": "exists",
	})
	input := []byte(`[{"status":"active"},{"name":"no-status"}]`)
	out, _, err := h(context.Background(), step, input)
	if err != nil {
		t.Fatal(err)
	}
	var result []map[string]interface{}
	json.Unmarshal(out, &result)
	if len(result) != 1 {
		t.Errorf("expected 1 filtered item, got %d", len(result))
	}
}

func TestDataFilterEquals(t *testing.T) {
	r := newTestRegistry()
	h, _ := r.Get("data.filter")
	step := makeStep("data.filter", map[string]interface{}{
		"field":    "status",
		"operator": "equals",
		"value":    "active",
	})
	input := []byte(`[{"status":"active"},{"status":"inactive"}]`)
	out, _, err := h(context.Background(), step, input)
	if err != nil {
		t.Fatal(err)
	}
	var result []map[string]interface{}
	json.Unmarshal(out, &result)
	if len(result) != 1 {
		t.Errorf("expected 1 item, got %d", len(result))
	}
}

func TestDataFilterContains(t *testing.T) {
	r := newTestRegistry()
	h, _ := r.Get("data.filter")
	step := makeStep("data.filter", map[string]interface{}{
		"field":    "name",
		"operator": "contains",
		"value":    "test",
	})
	input := []byte(`[{"name":"test-item"},{"name":"other"}]`)
	out, _, err := h(context.Background(), step, input)
	if err != nil {
		t.Fatal(err)
	}
	var result []map[string]interface{}
	json.Unmarshal(out, &result)
	if len(result) != 1 {
		t.Errorf("expected 1 item, got %d", len(result))
	}
}

func TestDataFilterNotEmpty(t *testing.T) {
	r := newTestRegistry()
	h, _ := r.Get("data.filter")
	step := makeStep("data.filter", map[string]interface{}{
		"field":    "value",
		"operator": "not_empty",
	})
	input := []byte(`[{"value":"data"},{"value":""},{"other":"x"}]`)
	out, _, err := h(context.Background(), step, input)
	if err != nil {
		t.Fatal(err)
	}
	var result []map[string]interface{}
	json.Unmarshal(out, &result)
	if len(result) != 1 {
		t.Errorf("expected 1 item with non-empty value, got %d", len(result))
	}
}

func TestDataFilterInvalidJSON(t *testing.T) {
	r := newTestRegistry()
	h, _ := r.Get("data.filter")
	step := makeStep("data.filter", nil)
	_, _, err := h(context.Background(), step, []byte("not json"))
	if err == nil {
		t.Error("expected error for invalid JSON")
	}
}

func TestDataFilterEmptyArray(t *testing.T) {
	r := newTestRegistry()
	h, _ := r.Get("data.filter")
	step := makeStep("data.filter", map[string]interface{}{
		"field":    "x",
		"operator": "exists",
	})
	out, _, err := h(context.Background(), step, []byte(`[]`))
	if err != nil {
		t.Fatal(err)
	}
	var result []map[string]interface{}
	json.Unmarshal(out, &result)
	if len(result) != 0 {
		t.Errorf("expected 0 items, got %d", len(result))
	}
}

func TestDataMergeHandler(t *testing.T) {
	r := newTestRegistry()
	h, _ := r.Get("data.merge")
	input := []byte(`[{"a":1},{"b":2},{"c":3}]`)
	out, _, err := h(context.Background(), model.Step{}, input)
	if err != nil {
		t.Fatal(err)
	}
	var result map[string]interface{}
	json.Unmarshal(out, &result)
	if len(result) != 3 {
		t.Errorf("expected 3 keys merged, got %d", len(result))
	}
}

func TestDataMergeInvalidJSON(t *testing.T) {
	r := newTestRegistry()
	h, _ := r.Get("data.merge")
	_, _, err := h(context.Background(), model.Step{}, []byte("not json"))
	if err == nil {
		t.Error("expected error for invalid JSON")
	}
}

func TestDataMergeEmpty(t *testing.T) {
	r := newTestRegistry()
	h, _ := r.Get("data.merge")
	out, _, err := h(context.Background(), model.Step{}, []byte(`[]`))
	if err != nil {
		t.Fatal(err)
	}
	var result map[string]interface{}
	json.Unmarshal(out, &result)
	if len(result) != 0 {
		t.Errorf("expected empty merged result, got %d keys", len(result))
	}
}

func TestTemplateHandler(t *testing.T) {
	r := newTestRegistry()
	h, _ := r.Get("data.template")
	step := makeStep("data.template", map[string]interface{}{
		"template": "Hello, {{.name}}!",
	})
	input := []byte(`{"name":"World"}`)
	out, _, err := h(context.Background(), step, input)
	if err != nil {
		t.Fatal(err)
	}
	var result map[string]interface{}
	json.Unmarshal(out, &result)
	if result["content"] != "Hello, World!" {
		t.Errorf("expected 'Hello, World!', got %v", result["content"])
	}
}

func TestTemplateHandlerMissingTemplate(t *testing.T) {
	r := newTestRegistry()
	h, _ := r.Get("data.template")
	step := makeStep("data.template", map[string]interface{}{})
	_, _, err := h(context.Background(), step, []byte(`{}`))
	if err == nil {
		t.Error("expected error for missing template")
	}
}

func TestTemplateHandlerNonJSONInput(t *testing.T) {
	r := newTestRegistry()
	h, _ := r.Get("data.template")
	step := makeStep("data.template", map[string]interface{}{
		"template": "Got: {{.input}}",
	})
	out, _, err := h(context.Background(), step, []byte("plain text"))
	if err != nil {
		t.Fatal(err)
	}
	var result map[string]interface{}
	json.Unmarshal(out, &result)
	if result["content"] != "Got: plain text" {
		t.Errorf("expected fallback input handling, got %v", result["content"])
	}
}

// --- Notification Handlers ---

func TestSlackHandlerMissingWebhook(t *testing.T) {
	r := newTestRegistry()
	h, _ := r.Get("notify.slack")
	step := makeStep("notify.slack", map[string]interface{}{})
	_, _, err := h(context.Background(), step, nil)
	if err == nil {
		t.Error("expected error for missing webhook_url")
	}
}

func TestSlackHandlerSuccess(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(200)
	}))
	defer ts.Close()

	r := newTestRegistry()
	h, _ := r.Get("notify.slack")
	step := makeStep("notify.slack", map[string]interface{}{
		"webhook_url": ts.URL,
		"text":        "test message",
		"channel":     "#test",
	})
	out, _, err := h(context.Background(), step, nil)
	if err != nil {
		t.Fatal(err)
	}
	var result map[string]interface{}
	json.Unmarshal(out, &result)
	if result["sent"] != true {
		t.Error("expected sent=true")
	}
}

func TestEmailHandler(t *testing.T) {
	r := newTestRegistry()
	h, _ := r.Get("notify.email")
	step := makeStep("notify.email", map[string]interface{}{
		"to":      "user@example.com",
		"subject": "Test",
		"body":    "Hello",
	})
	out, _, err := h(context.Background(), step, nil)
	if err != nil {
		t.Fatal(err)
	}
	var result map[string]interface{}
	json.Unmarshal(out, &result)
	if result["status"] != "queued" {
		t.Errorf("expected status queued, got %v", result["status"])
	}
}

func TestEmailHandlerMissingFields(t *testing.T) {
	r := newTestRegistry()
	h, _ := r.Get("notify.email")
	step := makeStep("notify.email", map[string]interface{}{
		"to": "user@example.com",
	})
	_, _, err := h(context.Background(), step, nil)
	if err == nil {
		t.Error("expected error for missing subject")
	}
}

func TestEmailHandlerInputAsBody(t *testing.T) {
	r := newTestRegistry()
	h, _ := r.Get("notify.email")
	step := makeStep("notify.email", map[string]interface{}{
		"to":      "user@example.com",
		"subject": "Test",
	})
	out, _, err := h(context.Background(), step, []byte("input body"))
	if err != nil {
		t.Fatal(err)
	}
	var result map[string]interface{}
	json.Unmarshal(out, &result)
	if result["body"] != "input body" {
		t.Errorf("expected input as body, got %v", result["body"])
	}
}

// --- Storage Handlers ---

func TestS3ReadMissingParams(t *testing.T) {
	r := newTestRegistry()
	h, _ := r.Get("storage.s3.read")
	step := makeStep("storage.s3.read", map[string]interface{}{"bucket": "b"})
	_, _, err := h(context.Background(), step, nil)
	if err == nil {
		t.Error("expected error for missing key")
	}
}

func TestS3ReadSuccess(t *testing.T) {
	r := newTestRegistry()
	h, _ := r.Get("storage.s3.read")
	step := makeStep("storage.s3.read", map[string]interface{}{
		"bucket": "my-bucket",
		"key":    "my-key",
	})
	out, _, err := h(context.Background(), step, nil)
	if err != nil {
		t.Fatal(err)
	}
	var result map[string]interface{}
	json.Unmarshal(out, &result)
	if result["status"] != "read_requested" {
		t.Errorf("expected read_requested status")
	}
}

func TestS3WriteMissingParams(t *testing.T) {
	r := newTestRegistry()
	h, _ := r.Get("storage.s3.write")
	step := makeStep("storage.s3.write", map[string]interface{}{"bucket": "b"})
	_, _, err := h(context.Background(), step, nil)
	if err == nil {
		t.Error("expected error for missing key")
	}
}

func TestS3WriteSuccess(t *testing.T) {
	r := newTestRegistry()
	h, _ := r.Get("storage.s3.write")
	step := makeStep("storage.s3.write", map[string]interface{}{
		"bucket": "my-bucket",
		"key":    "my-key",
	})
	out, _, err := h(context.Background(), step, []byte("data"))
	if err != nil {
		t.Fatal(err)
	}
	var result map[string]interface{}
	json.Unmarshal(out, &result)
	if result["size_bytes"].(float64) != 4 {
		t.Errorf("expected size 4, got %v", result["size_bytes"])
	}
}

// --- Cache Handlers ---

func TestRedisGetMissingKey(t *testing.T) {
	r := newTestRegistry()
	h, _ := r.Get("cache.redis.get")
	step := makeStep("cache.redis.get", map[string]interface{}{})
	_, _, err := h(context.Background(), step, nil)
	if err == nil {
		t.Error("expected error for missing key")
	}
}

func TestRedisGetSuccess(t *testing.T) {
	r := newTestRegistry()
	h, _ := r.Get("cache.redis.get")
	step := makeStep("cache.redis.get", map[string]interface{}{"key": "mykey"})
	out, _, err := h(context.Background(), step, nil)
	if err != nil {
		t.Fatal(err)
	}
	var result map[string]interface{}
	json.Unmarshal(out, &result)
	if result["key"] != "mykey" {
		t.Errorf("expected key mykey, got %v", result["key"])
	}
}

func TestRedisSetMissingKey(t *testing.T) {
	r := newTestRegistry()
	h, _ := r.Get("cache.redis.set")
	step := makeStep("cache.redis.set", map[string]interface{}{})
	_, _, err := h(context.Background(), step, nil)
	if err == nil {
		t.Error("expected error for missing key")
	}
}

func TestRedisSetSuccess(t *testing.T) {
	r := newTestRegistry()
	h, _ := r.Get("cache.redis.set")
	step := makeStep("cache.redis.set", map[string]interface{}{
		"key":         "mykey",
		"ttl_seconds": 300,
	})
	out, _, err := h(context.Background(), step, []byte("value"))
	if err != nil {
		t.Fatal(err)
	}
	var result map[string]interface{}
	json.Unmarshal(out, &result)
	if result["ttl_seconds"].(float64) != 300 {
		t.Errorf("expected ttl 300, got %v", result["ttl_seconds"])
	}
}

// --- SQL Handlers ---

func TestSQLQueryMissingQuery(t *testing.T) {
	r := newTestRegistry()
	h, _ := r.Get("sql.query")
	step := makeStep("sql.query", map[string]interface{}{})
	_, _, err := h(context.Background(), step, nil)
	if err == nil {
		t.Error("expected error for missing query")
	}
}

func TestSQLQuerySuccess(t *testing.T) {
	r := newTestRegistry()
	h, _ := r.Get("sql.query")
	step := makeStep("sql.query", map[string]interface{}{
		"query": "SELECT * FROM users",
		"dsn":   "postgres://localhost/db",
	})
	out, _, err := h(context.Background(), step, nil)
	if err != nil {
		t.Fatal(err)
	}
	var result map[string]interface{}
	json.Unmarshal(out, &result)
	if result["has_dsn"] != true {
		t.Error("expected has_dsn=true")
	}
}

func TestSQLExecuteMissingStatement(t *testing.T) {
	r := newTestRegistry()
	h, _ := r.Get("sql.execute")
	step := makeStep("sql.execute", map[string]interface{}{})
	_, _, err := h(context.Background(), step, nil)
	if err == nil {
		t.Error("expected error for missing statement")
	}
}

func TestSQLExecuteSuccess(t *testing.T) {
	r := newTestRegistry()
	h, _ := r.Get("sql.execute")
	step := makeStep("sql.execute", map[string]interface{}{
		"statement": "INSERT INTO users VALUES (1)",
	})
	out, _, err := h(context.Background(), step, nil)
	if err != nil {
		t.Fatal(err)
	}
	var result map[string]interface{}
	json.Unmarshal(out, &result)
	if result["status"] != "execute_requested" {
		t.Errorf("expected execute_requested")
	}
}

// --- Utility Handlers ---

func TestDelayHandler(t *testing.T) {
	r := newTestRegistry()
	h, _ := r.Get("util.delay")
	step := makeStep("util.delay", map[string]interface{}{
		"duration": "10ms",
	})
	start := time.Now()
	out, _, err := h(context.Background(), step, nil)
	if err != nil {
		t.Fatal(err)
	}
	if time.Since(start) < 10*time.Millisecond {
		t.Error("expected at least 10ms delay")
	}
	var result map[string]interface{}
	json.Unmarshal(out, &result)
	if result["delayed"] != "10ms" {
		t.Errorf("expected delayed=10ms, got %v", result["delayed"])
	}
}

func TestDelayHandlerInvalidDuration(t *testing.T) {
	r := newTestRegistry()
	h, _ := r.Get("util.delay")
	step := makeStep("util.delay", map[string]interface{}{"duration": "not-a-duration"})
	_, _, err := h(context.Background(), step, nil)
	if err == nil {
		t.Error("expected error for invalid duration")
	}
}

func TestDelayHandlerExceedsMax(t *testing.T) {
	r := newTestRegistry()
	h, _ := r.Get("util.delay")
	step := makeStep("util.delay", map[string]interface{}{"duration": "10m"})
	_, _, err := h(context.Background(), step, nil)
	if err == nil {
		t.Error("expected error for duration > 5m")
	}
}

func TestDelayHandlerCancelled(t *testing.T) {
	r := newTestRegistry()
	h, _ := r.Get("util.delay")
	step := makeStep("util.delay", map[string]interface{}{"duration": "1h"})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, _, err := h(ctx, step, nil)
	if err == nil {
		t.Error("expected error for cancelled context")
	}
}

func TestPassthroughHandler(t *testing.T) {
	r := newTestRegistry()
	h, _ := r.Get("util.passthrough")
	input := []byte("pass me through")
	out, cost, err := h(context.Background(), model.Step{}, input)
	if err != nil {
		t.Fatal(err)
	}
	if string(out) != "pass me through" {
		t.Errorf("expected input passthrough, got %q", string(out))
	}
	if cost != 0 {
		t.Errorf("expected 0 cost, got %v", cost)
	}
}

func TestEchoHandlerWithMessage(t *testing.T) {
	r := newTestRegistry()
	h, _ := r.Get("util.echo")
	step := makeStep("util.echo", map[string]interface{}{"message": "hello"})
	out, _, err := h(context.Background(), step, nil)
	if err != nil {
		t.Fatal(err)
	}
	var result map[string]interface{}
	json.Unmarshal(out, &result)
	if result["content"] != "hello" {
		t.Errorf("expected 'hello', got %v", result["content"])
	}
}

func TestEchoHandlerNoMessage(t *testing.T) {
	r := newTestRegistry()
	h, _ := r.Get("util.echo")
	step := makeStep("util.echo", map[string]interface{}{})
	input := []byte("echo input")
	out, _, err := h(context.Background(), step, input)
	if err != nil {
		t.Fatal(err)
	}
	if string(out) != "echo input" {
		t.Errorf("expected input echo, got %q", string(out))
	}
}

func TestShellHandler(t *testing.T) {
	r := newTestRegistry()
	h, _ := r.Get("util.shell")
	step := makeStep("util.shell", map[string]interface{}{
		"command": "echo hello",
	})
	out, _, err := h(context.Background(), step, nil)
	if err != nil {
		t.Fatal(err)
	}
	var result map[string]interface{}
	json.Unmarshal(out, &result)
	if result["exit_code"].(float64) != 0 {
		t.Errorf("expected exit code 0, got %v", result["exit_code"])
	}
}

func TestShellHandlerMissingCommand(t *testing.T) {
	r := newTestRegistry()
	h, _ := r.Get("util.shell")
	step := makeStep("util.shell", map[string]interface{}{})
	_, _, err := h(context.Background(), step, nil)
	if err == nil {
		t.Error("expected error for missing command")
	}
}

func TestShellHandlerNonZeroExit(t *testing.T) {
	r := newTestRegistry()
	h, _ := r.Get("util.shell")
	step := makeStep("util.shell", map[string]interface{}{
		"command": "false",
	})
	out, _, err := h(context.Background(), step, nil)
	if err != nil {
		t.Fatal(err) // non-zero exit should not return error
	}
	var result map[string]interface{}
	json.Unmarshal(out, &result)
	if result["exit_code"].(float64) != 1 {
		t.Errorf("expected exit code 1, got %v", result["exit_code"])
	}
}

func TestShellHandlerWithInput(t *testing.T) {
	r := newTestRegistry()
	h, _ := r.Get("util.shell")
	step := makeStep("util.shell", map[string]interface{}{
		"command": "cat",
	})
	out, _, err := h(context.Background(), step, []byte("stdin data"))
	if err != nil {
		t.Fatal(err)
	}
	var result map[string]interface{}
	json.Unmarshal(out, &result)
	if result["output"] != "stdin data" {
		t.Errorf("expected stdin passthrough, got %v", result["output"])
	}
}

func TestRegexHandler(t *testing.T) {
	r := newTestRegistry()
	h, _ := r.Get("util.regex")
	step := makeStep("util.regex", map[string]interface{}{
		"pattern": `\d+`,
	})
	out, _, err := h(context.Background(), step, []byte("abc 123 def 456"))
	if err != nil {
		t.Fatal(err)
	}
	var result map[string]interface{}
	json.Unmarshal(out, &result)
	if result["count"].(float64) != 2 {
		t.Errorf("expected 2 matches, got %v", result["count"])
	}
}

func TestRegexHandlerMissingPattern(t *testing.T) {
	r := newTestRegistry()
	h, _ := r.Get("util.regex")
	step := makeStep("util.regex", map[string]interface{}{})
	_, _, err := h(context.Background(), step, []byte("text"))
	if err == nil {
		t.Error("expected error for missing pattern")
	}
}

func TestRegexHandlerInvalidPattern(t *testing.T) {
	r := newTestRegistry()
	h, _ := r.Get("util.regex")
	step := makeStep("util.regex", map[string]interface{}{"pattern": "[invalid"})
	_, _, err := h(context.Background(), step, []byte("text"))
	if err == nil {
		t.Error("expected error for invalid pattern")
	}
}

func TestRegexHandlerNoMatches(t *testing.T) {
	r := newTestRegistry()
	h, _ := r.Get("util.regex")
	step := makeStep("util.regex", map[string]interface{}{"pattern": `\d+`})
	out, _, err := h(context.Background(), step, []byte("no numbers here"))
	if err != nil {
		t.Fatal(err)
	}
	var result map[string]interface{}
	json.Unmarshal(out, &result)
	if result["count"].(float64) != 0 {
		t.Errorf("expected 0 matches, got %v", result["count"])
	}
}

// --- Condition Handler ---

func TestConditionHandlerEquals(t *testing.T) {
	r := newTestRegistry()
	h, _ := r.Get("util.condition")
	step := makeStep("util.condition", map[string]interface{}{
		"field":    "status",
		"operator": "equals",
		"value":    "active",
	})
	out, _, err := h(context.Background(), step, []byte(`{"status":"active"}`))
	if err != nil {
		t.Fatal(err)
	}
	var result map[string]interface{}
	json.Unmarshal(out, &result)
	if result["match"] != true {
		t.Error("expected match=true")
	}
}

func TestConditionHandlerNotEquals(t *testing.T) {
	r := newTestRegistry()
	h, _ := r.Get("util.condition")
	step := makeStep("util.condition", map[string]interface{}{
		"field":    "status",
		"operator": "not_equals",
		"value":    "active",
	})
	out, _, err := h(context.Background(), step, []byte(`{"status":"inactive"}`))
	if err != nil {
		t.Fatal(err)
	}
	var result map[string]interface{}
	json.Unmarshal(out, &result)
	if result["match"] != true {
		t.Error("expected match=true for not_equals")
	}
}

func TestConditionHandlerContains(t *testing.T) {
	r := newTestRegistry()
	h, _ := r.Get("util.condition")
	step := makeStep("util.condition", map[string]interface{}{
		"field":    "message",
		"operator": "contains",
		"value":    "error",
	})
	out, _, err := h(context.Background(), step, []byte(`{"message":"an error occurred"}`))
	if err != nil {
		t.Fatal(err)
	}
	var result map[string]interface{}
	json.Unmarshal(out, &result)
	if result["match"] != true {
		t.Error("expected match=true for contains")
	}
}

func TestConditionHandlerExists(t *testing.T) {
	r := newTestRegistry()
	h, _ := r.Get("util.condition")
	step := makeStep("util.condition", map[string]interface{}{
		"field":    "key",
		"operator": "exists",
	})
	out, _, err := h(context.Background(), step, []byte(`{"key":"value"}`))
	if err != nil {
		t.Fatal(err)
	}
	var result map[string]interface{}
	json.Unmarshal(out, &result)
	if result["match"] != true {
		t.Error("expected match=true for exists")
	}
}

func TestConditionHandlerUnknownOperator(t *testing.T) {
	r := newTestRegistry()
	h, _ := r.Get("util.condition")
	step := makeStep("util.condition", map[string]interface{}{
		"field":    "key",
		"operator": "unknown_op",
	})
	_, _, err := h(context.Background(), step, []byte(`{"key":"value"}`))
	if err == nil {
		t.Error("expected error for unknown operator")
	}
}

func TestConditionHandlerInvalidJSON(t *testing.T) {
	r := newTestRegistry()
	h, _ := r.Get("util.condition")
	step := makeStep("util.condition", map[string]interface{}{})
	_, _, err := h(context.Background(), step, []byte("not json"))
	if err == nil {
		t.Error("expected error for invalid JSON")
	}
}

// --- Aggregate Handler ---

func TestAggregateCount(t *testing.T) {
	r := newTestRegistry()
	h, _ := r.Get("util.aggregate")
	step := makeStep("util.aggregate", map[string]interface{}{
		"operation": "count",
	})
	out, _, err := h(context.Background(), step, []byte(`[1,2,3,4,5]`))
	if err != nil {
		t.Fatal(err)
	}
	var result map[string]interface{}
	json.Unmarshal(out, &result)
	if result["value"].(float64) != 5 {
		t.Errorf("expected count 5, got %v", result["value"])
	}
}

func TestAggregateFirst(t *testing.T) {
	r := newTestRegistry()
	h, _ := r.Get("util.aggregate")
	step := makeStep("util.aggregate", map[string]interface{}{
		"operation": "first",
	})
	out, _, err := h(context.Background(), step, []byte(`["a","b","c"]`))
	if err != nil {
		t.Fatal(err)
	}
	var result map[string]interface{}
	json.Unmarshal(out, &result)
	if result["value"] != "a" {
		t.Errorf("expected first 'a', got %v", result["value"])
	}
}

func TestAggregateLast(t *testing.T) {
	r := newTestRegistry()
	h, _ := r.Get("util.aggregate")
	step := makeStep("util.aggregate", map[string]interface{}{
		"operation": "last",
	})
	out, _, err := h(context.Background(), step, []byte(`["a","b","c"]`))
	if err != nil {
		t.Fatal(err)
	}
	var result map[string]interface{}
	json.Unmarshal(out, &result)
	if result["value"] != "c" {
		t.Errorf("expected last 'c', got %v", result["value"])
	}
}

func TestAggregateInvalidJSON(t *testing.T) {
	r := newTestRegistry()
	h, _ := r.Get("util.aggregate")
	step := makeStep("util.aggregate", map[string]interface{}{})
	_, _, err := h(context.Background(), step, []byte("not json"))
	if err == nil {
		t.Error("expected error for invalid JSON")
	}
}

func TestAggregateDefaultOperation(t *testing.T) {
	r := newTestRegistry()
	h, _ := r.Get("util.aggregate")
	step := makeStep("util.aggregate", map[string]interface{}{
		"operation": "unsupported",
	})
	out, _, err := h(context.Background(), step, []byte(`[1,2]`))
	if err != nil {
		t.Fatal(err)
	}
	var result map[string]interface{}
	json.Unmarshal(out, &result)
	if result["value"].(float64) != 2 {
		t.Errorf("expected fallback count 2, got %v", result["value"])
	}
}
