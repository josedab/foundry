package handlers

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"html/template"

	"github.com/foundry-ai/foundry/internal/configutil"
	"github.com/foundry-ai/foundry/internal/model"
)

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
