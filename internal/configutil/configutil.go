// Package configutil provides type-safe helpers for extracting values from
// map[string]interface{} config maps, logging warnings on type mismatches
// instead of silently returning zero values.
package configutil

import (
	"fmt"
	"log/slog"
)

// String extracts a string value from a config map.
// Returns def if the key is missing. Logs a warning if the value is present
// but not a string.
func String(config map[string]interface{}, key, def string) string {
	v, ok := config[key]
	if !ok {
		return def
	}
	s, ok := v.(string)
	if !ok {
		slog.Warn("config type mismatch: expected string",
			slog.String("key", key), slog.Any("value", v))
		return def
	}
	return s
}

// Float extracts a float64 value from a config map.
// Returns def if the key is missing. Accepts both float64 and int values.
// Logs a warning on type mismatch.
func Float(config map[string]interface{}, key string, def float64) float64 {
	v, ok := config[key]
	if !ok {
		return def
	}
	switch n := v.(type) {
	case float64:
		return n
	case int:
		return float64(n)
	default:
		slog.Warn("config type mismatch: expected number",
			slog.String("key", key), slog.Any("value", v))
		return def
	}
}

// Int extracts an int value from a config map.
// Returns def if the key is missing. Accepts both float64 and int values.
// Logs a warning on type mismatch.
func Int(config map[string]interface{}, key string, def int) int {
	v, ok := config[key]
	if !ok {
		return def
	}
	switch n := v.(type) {
	case float64:
		return int(n)
	case int:
		return n
	default:
		slog.Warn("config type mismatch: expected number",
			slog.String("key", key), slog.Any("value", v))
		return def
	}
}

// Bool extracts a bool value from a config map.
// Returns def if the key is missing. Logs a warning on type mismatch.
func Bool(config map[string]interface{}, key string, def bool) bool {
	v, ok := config[key]
	if !ok {
		return def
	}
	b, ok := v.(bool)
	if !ok {
		slog.Warn("config type mismatch: expected bool",
			slog.String("key", key), slog.Any("value", v))
		return def
	}
	return b
}

// StringMap extracts a map[string]string from a config map.
// Accepts map[string]interface{} (converts values to strings) or map[string]string.
// Returns an empty map if the key is missing or has the wrong type.
func StringMap(config map[string]interface{}, key string) map[string]string {
	v, ok := config[key]
	if !ok {
		return map[string]string{}
	}
	switch m := v.(type) {
	case map[string]string:
		return m
	case map[string]interface{}:
		result := make(map[string]string, len(m))
		for k, val := range m {
			result[k] = fmt.Sprintf("%v", val)
		}
		return result
	default:
		slog.Warn("config type mismatch: expected map",
			slog.String("key", key), slog.Any("value", v))
		return map[string]string{}
	}
}
