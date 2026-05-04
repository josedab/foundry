package handlers

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/foundry-ai/foundry/internal/configutil"
	"github.com/foundry-ai/foundry/internal/model"
)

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
