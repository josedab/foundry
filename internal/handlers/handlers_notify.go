package handlers

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"

	"github.com/foundry-ai/foundry/internal/configutil"
	"github.com/foundry-ai/foundry/internal/model"
)

// --- Notification Handlers ---

func slackHandler(ctx context.Context, step model.Step, input []byte) ([]byte, float64, error) {
	webhookURL := configutil.String(step.Config, "webhook_url", "")
	if webhookURL == "" {
		return nil, 0, fmt.Errorf("notify.slack: webhook_url is required")
	}
	if err := validateURL(webhookURL); err != nil {
		return nil, 0, fmt.Errorf("notify.slack: %w", err)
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
