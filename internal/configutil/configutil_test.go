package configutil

import (
	"testing"
)

func TestString(t *testing.T) {
	tests := []struct {
		name   string
		config map[string]interface{}
		key    string
		def    string
		want   string
	}{
		{"present", map[string]interface{}{"k": "v"}, "k", "d", "v"},
		{"missing", map[string]interface{}{}, "k", "d", "d"},
		{"nil map", nil, "k", "d", "d"},
		{"wrong type", map[string]interface{}{"k": 42}, "k", "d", "d"},
		{"empty string", map[string]interface{}{"k": ""}, "k", "d", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := String(tt.config, tt.key, tt.def)
			if got != tt.want {
				t.Errorf("String() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestFloat(t *testing.T) {
	tests := []struct {
		name   string
		config map[string]interface{}
		key    string
		def    float64
		want   float64
	}{
		{"float64 value", map[string]interface{}{"k": 3.14}, "k", 0, 3.14},
		{"int value", map[string]interface{}{"k": 7}, "k", 0, 7.0},
		{"missing", map[string]interface{}{}, "k", 1.5, 1.5},
		{"nil map", nil, "k", 2.0, 2.0},
		{"wrong type", map[string]interface{}{"k": "not a number"}, "k", 9.9, 9.9},
		{"zero value", map[string]interface{}{"k": 0.0}, "k", 5.0, 0.0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := Float(tt.config, tt.key, tt.def)
			if got != tt.want {
				t.Errorf("Float() = %f, want %f", got, tt.want)
			}
		})
	}
}

func TestInt(t *testing.T) {
	tests := []struct {
		name   string
		config map[string]interface{}
		key    string
		def    int
		want   int
	}{
		{"int value", map[string]interface{}{"k": 42}, "k", 0, 42},
		{"float64 value", map[string]interface{}{"k": 3.0}, "k", 0, 3},
		{"missing", map[string]interface{}{}, "k", 10, 10},
		{"nil map", nil, "k", 5, 5},
		{"wrong type", map[string]interface{}{"k": "string"}, "k", 7, 7},
		{"zero value", map[string]interface{}{"k": 0}, "k", 99, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := Int(tt.config, tt.key, tt.def)
			if got != tt.want {
				t.Errorf("Int() = %d, want %d", got, tt.want)
			}
		})
	}
}

func TestBool(t *testing.T) {
	tests := []struct {
		name   string
		config map[string]interface{}
		key    string
		def    bool
		want   bool
	}{
		{"true", map[string]interface{}{"k": true}, "k", false, true},
		{"false", map[string]interface{}{"k": false}, "k", true, false},
		{"missing", map[string]interface{}{}, "k", true, true},
		{"nil map", nil, "k", false, false},
		{"wrong type", map[string]interface{}{"k": "true"}, "k", false, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := Bool(tt.config, tt.key, tt.def)
			if got != tt.want {
				t.Errorf("Bool() = %v, want %v", got, tt.want)
			}
		})
	}
}
