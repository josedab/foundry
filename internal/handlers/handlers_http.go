package handlers

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/foundry-ai/foundry/internal/configutil"
	"github.com/foundry-ai/foundry/internal/model"
)

// --- HTTP Handlers ---

func httpRequestHandler(ctx context.Context, step model.Step, input []byte) ([]byte, float64, error) {
	method := strings.ToUpper(configutil.String(step.Config, "method", "GET"))
	url := configutil.String(step.Config, "url", "")
	if url == "" {
		return nil, 0, fmt.Errorf("http.request: url is required")
	}
	if err := validateURL(url); err != nil {
		return nil, 0, fmt.Errorf("http.request: %w", err)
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

func flattenHeaders(h http.Header) map[string]string {
	result := make(map[string]string, len(h))
	for k, v := range h {
		result[k] = strings.Join(v, ", ")
	}
	return result
}
