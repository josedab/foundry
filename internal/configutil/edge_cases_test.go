package configutil

import (
	"testing"
)

// --- StringMap Tests ---

func TestStringMap_Present(t *testing.T) {
	config := map[string]interface{}{
		"headers": map[string]interface{}{
			"Content-Type": "application/json",
			"X-Custom":     "value",
		},
	}
	got := StringMap(config, "headers")
	if len(got) != 2 {
		t.Errorf("expected 2 entries, got %d", len(got))
	}
	if got["Content-Type"] != "application/json" {
		t.Errorf("expected application/json, got %s", got["Content-Type"])
	}
}

func TestStringMap_StringStringMap(t *testing.T) {
	config := map[string]interface{}{
		"labels": map[string]string{"env": "prod", "team": "ml"},
	}
	got := StringMap(config, "labels")
	if got["env"] != "prod" || got["team"] != "ml" {
		t.Errorf("unexpected values: %v", got)
	}
}

func TestStringMap_Missing(t *testing.T) {
	config := map[string]interface{}{}
	got := StringMap(config, "nonexistent")
	if len(got) != 0 {
		t.Errorf("expected empty map, got %v", got)
	}
}

func TestStringMap_NilConfig(t *testing.T) {
	got := StringMap(nil, "key")
	if len(got) != 0 {
		t.Errorf("expected empty map for nil config, got %v", got)
	}
}

func TestStringMap_WrongType(t *testing.T) {
	config := map[string]interface{}{
		"key": "not a map",
	}
	got := StringMap(config, "key")
	if len(got) != 0 {
		t.Errorf("expected empty map for wrong type, got %v", got)
	}
}

func TestStringMap_NonStringValues(t *testing.T) {
	config := map[string]interface{}{
		"mixed": map[string]interface{}{
			"number": 42,
			"bool":   true,
			"nil":    nil,
			"float":  3.14,
		},
	}
	got := StringMap(config, "mixed")
	if len(got) != 4 {
		t.Errorf("expected 4 entries, got %d", len(got))
	}
	if got["number"] != "42" {
		t.Errorf("expected 42 as string, got %s", got["number"])
	}
	if got["bool"] != "true" {
		t.Errorf("expected true as string, got %s", got["bool"])
	}
	if got["nil"] != "<nil>" {
		t.Errorf("expected <nil> as string, got %s", got["nil"])
	}
}

// --- Additional type mismatch edge cases ---

func TestString_BoolValue(t *testing.T) {
	config := map[string]interface{}{"k": true}
	got := String(config, "k", "default")
	if got != "default" {
		t.Errorf("expected default for bool value, got %s", got)
	}
}

func TestString_NilValue(t *testing.T) {
	config := map[string]interface{}{"k": nil}
	got := String(config, "k", "default")
	if got != "default" {
		t.Errorf("expected default for nil value, got %s", got)
	}
}

func TestInt_BoolValue(t *testing.T) {
	config := map[string]interface{}{"k": true}
	got := Int(config, "k", 42)
	if got != 42 {
		t.Errorf("expected 42 for bool value, got %d", got)
	}
}

func TestInt_LargeFloat(t *testing.T) {
	config := map[string]interface{}{"k": 1e10}
	got := Int(config, "k", 0)
	if got != 10000000000 {
		t.Errorf("expected 10000000000, got %d", got)
	}
}

func TestFloat_BoolValue(t *testing.T) {
	config := map[string]interface{}{"k": true}
	got := Float(config, "k", 1.5)
	if got != 1.5 {
		t.Errorf("expected 1.5 for bool value, got %f", got)
	}
}

func TestBool_IntValue(t *testing.T) {
	config := map[string]interface{}{"k": 1}
	got := Bool(config, "k", true)
	if got != true {
		t.Errorf("expected true (default) for int value, got %v", got)
	}
}
