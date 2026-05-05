package handlers

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"regexp"
	"strings"
	"time"

	"github.com/foundry-ai/foundry/internal/configutil"
	"github.com/foundry-ai/foundry/internal/model"
)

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
	// Force use of bare command name to prevent path-based allowlist bypass
	args[0] = baseName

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
