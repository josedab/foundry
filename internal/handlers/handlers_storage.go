package handlers

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/foundry-ai/foundry/internal/configutil"
	"github.com/foundry-ai/foundry/internal/model"
)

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
