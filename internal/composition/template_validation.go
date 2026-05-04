package composition

import (
	"fmt"
	"regexp"
)

// resolveParams validates and resolves parameter values by applying defaults
// and checking required params.
func resolveParams(paramDefs []TemplateParam, defaults map[string]interface{}, provided map[string]interface{}) (map[string]interface{}, error) {
	resolved := make(map[string]interface{})

	// Apply defaults first
	for k, v := range defaults {
		resolved[k] = v
	}

	// Apply param-level defaults
	for _, p := range paramDefs {
		if p.Default != nil {
			if _, ok := resolved[p.Name]; !ok {
				resolved[p.Name] = p.Default
			}
		}
	}

	// Apply provided values (override defaults)
	for k, v := range provided {
		resolved[k] = v
	}

	// Validate required params are present
	for _, p := range paramDefs {
		if p.Required {
			if _, ok := resolved[p.Name]; !ok {
				return nil, fmt.Errorf("required parameter %q is missing", p.Name)
			}
		}
	}

	// Validate param values
	for _, p := range paramDefs {
		val, ok := resolved[p.Name]
		if !ok || p.Validation == nil {
			continue
		}
		if err := validateParamValue(p.Name, val, p.Validation); err != nil {
			return nil, err
		}
	}

	return resolved, nil
}

// validateParamValue checks a parameter value against its validation rules.
func validateParamValue(name string, value interface{}, v *ParamValidation) error {
	if len(v.Enum) > 0 {
		strVal := fmt.Sprintf("%v", value)
		found := false
		for _, e := range v.Enum {
			if e == strVal {
				found = true
				break
			}
		}
		if !found {
			return fmt.Errorf("parameter %q value %q not in allowed values %v", name, strVal, v.Enum)
		}
	}

	if v.Pattern != "" {
		strVal := fmt.Sprintf("%v", value)
		matched, err := regexp.MatchString(v.Pattern, strVal)
		if err != nil {
			return fmt.Errorf("invalid validation pattern for %q: %w", name, err)
		}
		if !matched {
			return fmt.Errorf("parameter %q value %q does not match pattern %q", name, strVal, v.Pattern)
		}
	}

	if v.MinValue != nil || v.MaxValue != nil {
		numVal, ok := toFloat64(value)
		if !ok {
			return fmt.Errorf("parameter %q must be numeric for min/max validation", name)
		}
		if v.MinValue != nil && numVal < *v.MinValue {
			return fmt.Errorf("parameter %q value %v is below minimum %v", name, numVal, *v.MinValue)
		}
		if v.MaxValue != nil && numVal > *v.MaxValue {
			return fmt.Errorf("parameter %q value %v exceeds maximum %v", name, numVal, *v.MaxValue)
		}
	}

	return nil
}

// toFloat64 converts a numeric value to float64.
func toFloat64(v interface{}) (float64, bool) {
	switch n := v.(type) {
	case float64:
		return n, true
	case float32:
		return float64(n), true
	case int:
		return float64(n), true
	case int64:
		return float64(n), true
	default:
		return 0, false
	}
}

// paramRefPattern matches ${param_name} references in strings.
var paramRefPattern = regexp.MustCompile(`\$\{([a-zA-Z_][a-zA-Z0-9_]*)\}`)

// substituteParams replaces ${param} references in a config map with resolved values.
func substituteParams(config map[string]interface{}, params map[string]interface{}) map[string]interface{} {
	if config == nil {
		return nil
	}
	result := make(map[string]interface{}, len(config))
	for k, v := range config {
		result[k] = substituteValue(v, params)
	}
	return result
}

// substituteValue recursively substitutes parameter references in a value.
func substituteValue(v interface{}, params map[string]interface{}) interface{} {
	switch val := v.(type) {
	case string:
		return paramRefPattern.ReplaceAllStringFunc(val, func(match string) string {
			name := paramRefPattern.FindStringSubmatch(match)[1]
			if pv, ok := params[name]; ok {
				return fmt.Sprintf("%v", pv)
			}
			return match
		})
	case map[string]interface{}:
		return substituteParams(val, params)
	case []interface{}:
		result := make([]interface{}, len(val))
		for i, item := range val {
			result[i] = substituteValue(item, params)
		}
		return result
	default:
		return v
	}
}
