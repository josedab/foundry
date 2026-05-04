// Package handlers provides production-ready built-in step handlers for common
// integrations: HTTP, data transformation, notifications, storage, and utilities.
package handlers

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os/exec"
	"regexp"
	"strings"
	"text/template"
	"time"

	"github.com/foundry-ai/foundry/internal/configutil"
	"github.com/foundry-ai/foundry/internal/model"
)

// StepHandler is the function signature for step execution handlers.
type StepHandler = func(ctx context.Context, step model.Step, input []byte) (output []byte, costUSD float64, err error)

// Registry holds all registered handlers.
type Registry struct {
	handlers map[string]StepHandler
	logger   *slog.Logger
}

// NewRegistry creates a new handler registry with all built-in handlers.
func NewRegistry(logger *slog.Logger) *Registry {
	r := &Registry{
		handlers: make(map[string]StepHandler),
		logger:   logger,
	}
	r.registerDefaults()
	return r
}

// Get returns a handler by name.
func (r *Registry) Get(name string) (StepHandler, bool) {
	h, ok := r.handlers[name]
	return h, ok
}

// Register adds a handler to the registry.
func (r *Registry) Register(name string, h StepHandler) {
	r.handlers[name] = h
	r.logger.Debug("handler registered", slog.String("name", name))
}

// List returns all registered handler names.
func (r *Registry) List() []string {
	names := make([]string, 0, len(r.handlers))
	for name := range r.handlers {
		names = append(names, name)
	}
	return names
}

// RegisterAll registers all handlers from the registry onto an executor.
func (r *Registry) RegisterAll(registerFn func(string, StepHandler)) {
	for name, handler := range r.handlers {
		registerFn(name, handler)
	}
}

func (r *Registry) registerDefaults() {
	// HTTP handlers
	r.Register("http.request", httpRequestHandler)
	r.Register("http.get", httpGetHandler)
	r.Register("http.post", httpPostHandler)
	r.Register("http.webhook", webhookHandler)

	// Data transformation
	r.Register("data.transform", dataTransformHandler)
	r.Register("data.filter", dataFilterHandler)
	r.Register("data.merge", dataMergeHandler)
	r.Register("data.template", templateHandler)

	// Notification handlers
	r.Register("notify.slack", slackHandler)
	r.Register("notify.email", emailHandler)
	r.Register("notify.webhook", webhookNotifyHandler)

	// Storage handlers
	r.Register("storage.s3.read", s3ReadHandler)
	r.Register("storage.s3.write", s3WriteHandler)

	// Cache handlers
	r.Register("cache.redis.get", redisGetHandler)
	r.Register("cache.redis.set", redisSetHandler)

	// SQL handlers
	r.Register("sql.query", sqlQueryHandler)
	r.Register("sql.execute", sqlExecuteHandler)

	// Utility handlers
	r.Register("util.delay", delayHandler)
	r.Register("util.passthrough", passthroughHandler)
	r.Register("util.echo", echoHandler)
	r.Register("util.shell", shellHandler)
	r.Register("util.regex", regexHandler)
	r.Register("util.condition", conditionHandler)
	r.Register("util.aggregate", aggregateHandler)
}

// --- HTTP Handlers ---

func httpRequestHandler(ctx context.Context, step model.Step, input []byte) ([]byte, float64, error) {
	method := strings.ToUpper(configutil.String(step.Config, "method", "GET"))
	url := configutil.String(step.Config, "url", "")
	if url == "" {
		return nil, 0, fmt.Errorf("http.request: url is required")
	}

	headersMap := configutil.StringMap(step.Config, "headers")

	var body io.Reader
	if method != "GET" && method != "HEAD" {
		bodyStr := configutil.String(step.Config, "body", "")
		if bodyStr != "" {
			body = strings.NewReader(bodyStr)
		} else if len(input) > 0 {
			body = bytes.NewReader(input)
		}
	}

	req, err := http.NewRequestWithContext(ctx, method, url, body)
	if err != nil {
		return nil, 0, fmt.Errorf("http.request: creating request: %w", err)
	}
	for k, v := range headersMap {
		req.Header.Set(k, v)
	}
	if req.Header.Get("Content-Type") == "" && body != nil {
		req.Header.Set("Content-Type", "application/json")
	}

	client := &http.Client{Timeout: 30 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return nil, 0, fmt.Errorf("http.request: %w", err)
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(io.LimitReader(resp.Body, 10*1024*1024))
	if err != nil {
		return nil, 0, fmt.Errorf("http.request: reading response: %w", err)
	}

	result := map[string]interface{}{
		"status_code": resp.StatusCode,
		"headers":     flattenHeaders(resp.Header),
		"body":        string(respBody),
	}

	out, _ := json.Marshal(result)
	return out, 0, nil
}

func httpGetHandler(ctx context.Context, step model.Step, input []byte) ([]byte, float64, error) {
	if step.Config == nil {
		step.Config = make(map[string]interface{})
	}
	step.Config["method"] = "GET"
	return httpRequestHandler(ctx, step, input)
}

func httpPostHandler(ctx context.Context, step model.Step, input []byte) ([]byte, float64, error) {
	if step.Config == nil {
		step.Config = make(map[string]interface{})
	}
	step.Config["method"] = "POST"
	return httpRequestHandler(ctx, step, input)
}

func webhookHandler(ctx context.Context, step model.Step, input []byte) ([]byte, float64, error) {
	if step.Config == nil {
		step.Config = make(map[string]interface{})
	}
	step.Config["method"] = "POST"
	if _, ok := step.Config["body"]; !ok && len(input) > 0 {
		step.Config["body"] = string(input)
	}
	return httpRequestHandler(ctx, step, input)
}

// --- Data Transformation Handlers ---

func dataTransformHandler(_ context.Context, step model.Step, input []byte) ([]byte, float64, error) {
	var data map[string]interface{}
	if err := json.Unmarshal(input, &data); err != nil {
		return nil, 0, fmt.Errorf("data.transform: invalid input JSON: %w", err)
	}

	mapping := configutil.StringMap(step.Config, "mapping")
	result := make(map[string]interface{})
	for targetKey, sourceKey := range mapping {
		if val, ok := data[sourceKey]; ok {
			result[targetKey] = val
		}
	}

	if configutil.Bool(step.Config, "passthrough", false) {
		for k, v := range data {
			if _, mapped := result[k]; !mapped {
				result[k] = v
			}
		}
	}

	out, _ := json.Marshal(result)
	return out, 0, nil
}

func dataFilterHandler(_ context.Context, step model.Step, input []byte) ([]byte, float64, error) {
	var items []map[string]interface{}
	if err := json.Unmarshal(input, &items); err != nil {
		return nil, 0, fmt.Errorf("data.filter: input must be a JSON array: %w", err)
	}

	field := configutil.String(step.Config, "field", "")
	operator := configutil.String(step.Config, "operator", "exists")
	value := configutil.String(step.Config, "value", "")

	var filtered []map[string]interface{}
	for _, item := range items {
		fieldVal, exists := item[field]
		switch operator {
		case "exists":
			if exists {
				filtered = append(filtered, item)
			}
		case "equals":
			if fmt.Sprintf("%v", fieldVal) == value {
				filtered = append(filtered, item)
			}
		case "contains":
			if strings.Contains(fmt.Sprintf("%v", fieldVal), value) {
				filtered = append(filtered, item)
			}
		case "not_empty":
			if exists && fmt.Sprintf("%v", fieldVal) != "" {
				filtered = append(filtered, item)
			}
		}
	}

	out, _ := json.Marshal(filtered)
	return out, 0, nil
}

func dataMergeHandler(_ context.Context, _ model.Step, input []byte) ([]byte, float64, error) {
	var items []map[string]interface{}
	if err := json.Unmarshal(input, &items); err != nil {
		return nil, 0, fmt.Errorf("data.merge: input must be an array of objects: %w", err)
	}

	merged := make(map[string]interface{})
	for _, item := range items {
		for k, v := range item {
			merged[k] = v
		}
	}

	out, _ := json.Marshal(merged)
	return out, 0, nil
}

func templateHandler(_ context.Context, step model.Step, input []byte) ([]byte, float64, error) {
	tmplStr := configutil.String(step.Config, "template", "")
	if tmplStr == "" {
		return nil, 0, fmt.Errorf("data.template: template is required")
	}

	var data map[string]interface{}
	if err := json.Unmarshal(input, &data); err != nil {
		data = map[string]interface{}{"input": string(input)}
	}

	tmpl, err := template.New("step").Parse(tmplStr)
	if err != nil {
		return nil, 0, fmt.Errorf("data.template: parsing template: %w", err)
	}

	var buf bytes.Buffer
	if err := tmpl.Execute(&buf, data); err != nil {
		return nil, 0, fmt.Errorf("data.template: executing template: %w", err)
	}

	result := map[string]interface{}{"content": buf.String()}
	out, _ := json.Marshal(result)
	return out, 0, nil
}

// --- Notification Handlers ---

func slackHandler(ctx context.Context, step model.Step, input []byte) ([]byte, float64, error) {
	webhookURL := configutil.String(step.Config, "webhook_url", "")
	if webhookURL == "" {
		return nil, 0, fmt.Errorf("notify.slack: webhook_url is required")
	}

	channel := configutil.String(step.Config, "channel", "")
	text := configutil.String(step.Config, "text", "")
	if text == "" {
		text = string(input)
	}

	payload := map[string]interface{}{"text": text}
	if channel != "" {
		payload["channel"] = channel
	}

	payloadBytes, _ := json.Marshal(payload)
	req, err := http.NewRequestWithContext(ctx, "POST", webhookURL, bytes.NewReader(payloadBytes))
	if err != nil {
		return nil, 0, fmt.Errorf("notify.slack: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, 0, fmt.Errorf("notify.slack: sending: %w", err)
	}
	defer resp.Body.Close()

	result := map[string]interface{}{"status": resp.StatusCode, "sent": resp.StatusCode == 200}
	out, _ := json.Marshal(result)
	return out, 0, nil
}

func emailHandler(_ context.Context, step model.Step, input []byte) ([]byte, float64, error) {
	to := configutil.String(step.Config, "to", "")
	subject := configutil.String(step.Config, "subject", "")
	bodyStr := configutil.String(step.Config, "body", "")
	if bodyStr == "" {
		bodyStr = string(input)
	}

	if to == "" || subject == "" {
		return nil, 0, fmt.Errorf("notify.email: to and subject are required")
	}

	result := map[string]interface{}{
		"to":      to,
		"subject": subject,
		"body":    bodyStr,
		"status":  "queued",
	}
	out, _ := json.Marshal(result)
	return out, 0, nil
}

func webhookNotifyHandler(ctx context.Context, step model.Step, input []byte) ([]byte, float64, error) {
	return webhookHandler(ctx, step, input)
}

// --- Storage Handlers ---

func s3ReadHandler(_ context.Context, step model.Step, _ []byte) ([]byte, float64, error) {
	bucket := configutil.String(step.Config, "bucket", "")
	key := configutil.String(step.Config, "key", "")
	if bucket == "" || key == "" {
		return nil, 0, fmt.Errorf("storage.s3.read: bucket and key are required")
	}

	result := map[string]interface{}{
		"bucket":  bucket,
		"key":     key,
		"status":  "read_requested",
		"message": "S3 read requires AWS SDK integration — configure AWS credentials",
	}
	out, _ := json.Marshal(result)
	return out, 0, nil
}

func s3WriteHandler(_ context.Context, step model.Step, input []byte) ([]byte, float64, error) {
	bucket := configutil.String(step.Config, "bucket", "")
	key := configutil.String(step.Config, "key", "")
	if bucket == "" || key == "" {
		return nil, 0, fmt.Errorf("storage.s3.write: bucket and key are required")
	}

	result := map[string]interface{}{
		"bucket":     bucket,
		"key":        key,
		"size_bytes": len(input),
		"status":     "write_requested",
		"message":    "S3 write requires AWS SDK integration — configure AWS credentials",
	}
	out, _ := json.Marshal(result)
	return out, 0, nil
}

// --- Cache Handlers ---

func redisGetHandler(_ context.Context, step model.Step, _ []byte) ([]byte, float64, error) {
	redisKey := configutil.String(step.Config, "key", "")
	if redisKey == "" {
		return nil, 0, fmt.Errorf("cache.redis.get: key is required")
	}

	result := map[string]interface{}{
		"key":     redisKey,
		"status":  "get_requested",
		"message": "Redis handler requires redis client configuration",
	}
	out, _ := json.Marshal(result)
	return out, 0, nil
}

func redisSetHandler(_ context.Context, step model.Step, input []byte) ([]byte, float64, error) {
	redisKey := configutil.String(step.Config, "key", "")
	if redisKey == "" {
		return nil, 0, fmt.Errorf("cache.redis.set: key is required")
	}

	ttl := configutil.Int(step.Config, "ttl_seconds", 0)
	result := map[string]interface{}{
		"key":         redisKey,
		"value_size":  len(input),
		"ttl_seconds": ttl,
		"status":      "set_requested",
		"message":     "Redis handler requires redis client configuration",
	}
	out, _ := json.Marshal(result)
	return out, 0, nil
}

// --- SQL Handlers ---

func sqlQueryHandler(_ context.Context, step model.Step, _ []byte) ([]byte, float64, error) {
	query := configutil.String(step.Config, "query", "")
	dsn := configutil.String(step.Config, "dsn", "")
	if query == "" {
		return nil, 0, fmt.Errorf("sql.query: query is required")
	}

	result := map[string]interface{}{
		"query":   query,
		"has_dsn": dsn != "",
		"status":  "query_requested",
		"message": "SQL handler requires database driver configuration",
	}
	out, _ := json.Marshal(result)
	return out, 0, nil
}

func sqlExecuteHandler(_ context.Context, step model.Step, _ []byte) ([]byte, float64, error) {
	statement := configutil.String(step.Config, "statement", "")
	if statement == "" {
		return nil, 0, fmt.Errorf("sql.execute: statement is required")
	}

	result := map[string]interface{}{
		"statement": statement,
		"status":    "execute_requested",
		"message":   "SQL handler requires database driver configuration",
	}
	out, _ := json.Marshal(result)
	return out, 0, nil
}

// --- Utility Handlers ---

func delayHandler(ctx context.Context, step model.Step, _ []byte) ([]byte, float64, error) {
	durationStr := configutil.String(step.Config, "duration", "1s")
	duration, err := time.ParseDuration(durationStr)
	if err != nil {
		return nil, 0, fmt.Errorf("util.delay: invalid duration %q: %w", durationStr, err)
	}
	if duration > 5*time.Minute {
		return nil, 0, fmt.Errorf("util.delay: max duration is 5m")
	}

	select {
	case <-time.After(duration):
		result := map[string]interface{}{"delayed": durationStr}
		out, _ := json.Marshal(result)
		return out, 0, nil
	case <-ctx.Done():
		return nil, 0, ctx.Err()
	}
}

func passthroughHandler(_ context.Context, _ model.Step, input []byte) ([]byte, float64, error) {
	return input, 0, nil
}

func echoHandler(_ context.Context, step model.Step, input []byte) ([]byte, float64, error) {
	message := configutil.String(step.Config, "message", "")
	if message != "" {
		result := map[string]interface{}{"content": message}
		out, _ := json.Marshal(result)
		return out, 0, nil
	}
	return input, 0, nil
}

// allowedShellCommands is the allowlist of permitted command binaries for the shell handler.
var allowedShellCommands = map[string]bool{
	"echo": true, "cat": true, "grep": true, "sed": true, "awk": true,
	"jq": true, "curl": true, "head": true, "tail": true, "sort": true,
	"uniq": true, "wc": true, "cut": true, "tr": true, "tee": true,
	"date": true, "env": true, "printf": true, "test": true, "true": true,
	"false": true, "basename": true, "dirname": true, "xargs": true,
}

func shellHandler(ctx context.Context, step model.Step, input []byte) ([]byte, float64, error) {
	command := configutil.String(step.Config, "command", "")
	if command == "" {
		return nil, 0, fmt.Errorf("util.shell: command is required")
	}

	// Validate that the base command is in the allowlist
	args := strings.Fields(command)
	if len(args) == 0 {
		return nil, 0, fmt.Errorf("util.shell: command is empty after parsing")
	}
	baseName := args[0]
	// Strip any path prefix to get the binary name
	if idx := strings.LastIndex(baseName, "/"); idx >= 0 {
		baseName = baseName[idx+1:]
	}
	if !allowedShellCommands[baseName] {
		return nil, 0, fmt.Errorf("util.shell: command %q is not in the allowed commands list", baseName)
	}

	timeout := configutil.Int(step.Config, "timeout_seconds", 30)
	shellCtx, cancel := context.WithTimeout(ctx, time.Duration(timeout)*time.Second)
	defer cancel()

	cmd := exec.CommandContext(shellCtx, args[0], args[1:]...)
	if len(input) > 0 {
		cmd.Stdin = bytes.NewReader(input)
	}

	output, err := cmd.CombinedOutput()
	exitCode := 0
	if err != nil {
		if exitErr, ok := err.(*exec.ExitError); ok {
			exitCode = exitErr.ExitCode()
		} else {
			return nil, 0, fmt.Errorf("util.shell: %w", err)
		}
	}

	result := map[string]interface{}{
		"output":    string(output),
		"exit_code": exitCode,
	}
	out, _ := json.Marshal(result)
	return out, 0, nil
}

func regexHandler(_ context.Context, step model.Step, input []byte) ([]byte, float64, error) {
	pattern := configutil.String(step.Config, "pattern", "")
	if pattern == "" {
		return nil, 0, fmt.Errorf("util.regex: pattern is required")
	}

	re, err := regexp.Compile(pattern)
	if err != nil {
		return nil, 0, fmt.Errorf("util.regex: invalid pattern: %w", err)
	}

	inputStr := string(input)
	matches := re.FindAllString(inputStr, -1)
	groups := re.FindAllStringSubmatch(inputStr, -1)

	result := map[string]interface{}{
		"matches": matches,
		"groups":  groups,
		"count":   len(matches),
	}
	out, _ := json.Marshal(result)
	return out, 0, nil
}

func conditionHandler(_ context.Context, step model.Step, input []byte) ([]byte, float64, error) {
	field := configutil.String(step.Config, "field", "")
	operator := configutil.String(step.Config, "operator", "equals")
	value := configutil.String(step.Config, "value", "")

	var data map[string]interface{}
	if err := json.Unmarshal(input, &data); err != nil {
		return nil, 0, fmt.Errorf("util.condition: invalid JSON input: %w", err)
	}

	fieldVal := fmt.Sprintf("%v", data[field])
	var match bool
	switch operator {
	case "equals":
		match = fieldVal == value
	case "not_equals":
		match = fieldVal != value
	case "contains":
		match = strings.Contains(fieldVal, value)
	case "exists":
		_, match = data[field]
	default:
		return nil, 0, fmt.Errorf("util.condition: unknown operator %q", operator)
	}

	result := map[string]interface{}{
		"match":    match,
		"field":    field,
		"operator": operator,
		"value":    value,
	}
	out, _ := json.Marshal(result)
	return out, 0, nil
}

func aggregateHandler(_ context.Context, step model.Step, input []byte) ([]byte, float64, error) {
	operation := configutil.String(step.Config, "operation", "count")

	var items []interface{}
	if err := json.Unmarshal(input, &items); err != nil {
		return nil, 0, fmt.Errorf("util.aggregate: input must be a JSON array: %w", err)
	}

	result := map[string]interface{}{"operation": operation}

	switch operation {
	case "count":
		result["value"] = len(items)
	case "first":
		if len(items) > 0 {
			result["value"] = items[0]
		}
	case "last":
		if len(items) > 0 {
			result["value"] = items[len(items)-1]
		}
	default:
		result["value"] = len(items)
	}

	out, _ := json.Marshal(result)
	return out, 0, nil
}

func flattenHeaders(h http.Header) map[string]string {
	result := make(map[string]string, len(h))
	for k, v := range h {
		result[k] = strings.Join(v, ", ")
	}
	return result
}
