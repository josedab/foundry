package importbridge

import (
	"testing"
)

func TestMapTemporalType_AllCases(t *testing.T) {
	tests := []struct {
		input string
		want  string
	}{
		{"llm", "inference"},
		{"ai", "inference"},
		{"inference", "inference"},
		{"http", "io"},
		{"api", "io"},
		{"io", "io"},
		{"compute", "cpu"},
		{"cpu", "cpu"},
		{"transform", "cpu"},
		{"approval", "human_approval"},
		{"human", "human_approval"},
		{"unknown_type", "cpu"},  // default
		{"", "cpu"},              // empty defaults to cpu
		{"LLM", "inference"},     // case insensitive
		{"HTTP", "io"},           // case insensitive
		{"APPROVAL", "human_approval"},
	}
	for _, tt := range tests {
		t.Run(tt.input, func(t *testing.T) {
			got := mapTemporalType(tt.input)
			if got != tt.want {
				t.Errorf("mapTemporalType(%q) = %q, want %q", tt.input, got, tt.want)
			}
		})
	}
}

func TestMapAirflowOperator_AllCases(t *testing.T) {
	tests := []struct {
		operator   string
		wantType   string
		wantHandler string
	}{
		{"PythonOperator", "cpu", "python.execute"},
		{"PythonVirtualenvOperator", "cpu", "python.execute"},
		{"HttpOperator", "io", "http.request"},
		{"SimpleHttpOperator", "io", "http.request"},
		{"ApiOperator", "io", "http.request"},
		{"BashOperator", "cpu", "shell.execute"},
		{"ShellOperator", "cpu", "shell.execute"},
		{"EmailOperator", "io", "notify.send"},
		{"SlackOperator", "io", "notify.send"},
		{"UnknownOperator", "cpu", ""},
		{"", "cpu", ""},
	}
	for _, tt := range tests {
		t.Run(tt.operator, func(t *testing.T) {
			gotType, gotHandler := mapAirflowOperator(tt.operator)
			if gotType != tt.wantType {
				t.Errorf("type = %q, want %q", gotType, tt.wantType)
			}
			if gotHandler != tt.wantHandler {
				t.Errorf("handler = %q, want %q", gotHandler, tt.wantHandler)
			}
		})
	}
}

func TestParseNeeds_AllCases(t *testing.T) {
	t.Run("nil", func(t *testing.T) {
		result := parseNeeds(nil)
		if result != nil {
			t.Errorf("expected nil, got %v", result)
		}
	})

	t.Run("string", func(t *testing.T) {
		result := parseNeeds("build")
		if len(result) != 1 || result[0] != "build" {
			t.Errorf("expected [build], got %v", result)
		}
	})

	t.Run("[]interface{} with strings", func(t *testing.T) {
		input := []interface{}{"build", "test"}
		result := parseNeeds(input)
		if len(result) != 2 {
			t.Fatalf("expected 2 items, got %d", len(result))
		}
		if result[0] != "build" || result[1] != "test" {
			t.Errorf("got %v", result)
		}
	})

	t.Run("[]interface{} with non-strings", func(t *testing.T) {
		input := []interface{}{"build", 42, true}
		result := parseNeeds(input)
		if len(result) != 1 || result[0] != "build" {
			t.Errorf("expected [build], got %v", result)
		}
	})

	t.Run("unsupported type", func(t *testing.T) {
		result := parseNeeds(42)
		if result != nil {
			t.Errorf("expected nil for int, got %v", result)
		}
	})
}

func TestTryUnmarshal_YAMLFirst(t *testing.T) {
	var tw temporalWorkflow
	yamlData := []byte("name: test-wf\nactivities: []")
	err := tryUnmarshal(yamlData, &tw)
	if err != nil {
		t.Fatalf("YAML unmarshal failed: %v", err)
	}
	if tw.Name != "test-wf" {
		t.Errorf("name = %q", tw.Name)
	}
}

func TestTryUnmarshal_JSONFallback(t *testing.T) {
	var tw temporalWorkflow
	jsonData := []byte(`{"name": "test-json", "activities": []}`)
	err := tryUnmarshal(jsonData, &tw)
	if err != nil {
		t.Fatalf("JSON fallback failed: %v", err)
	}
	if tw.Name != "test-json" {
		t.Errorf("name = %q", tw.Name)
	}
}

func TestTryUnmarshal_Invalid(t *testing.T) {
	var tw temporalWorkflow
	err := tryUnmarshal([]byte("<<<not valid>>>"), &tw)
	if err == nil {
		t.Error("expected error for invalid data")
	}
}

func TestMarshalResult_EmptySteps(t *testing.T) {
	wf := foundryWorkflow{
		Name:    "empty",
		Version: "1.0",
		Steps:   nil,
	}
	result, err := marshalResult(wf, FormatTemporal, nil)
	if err != nil {
		t.Fatal(err)
	}
	if result.StepCount != 0 {
		t.Errorf("step count = %d, want 0", result.StepCount)
	}
	if result.FoundryYAML == "" {
		t.Error("expected non-empty YAML")
	}
}

func TestMarshalResult_WithWarnings(t *testing.T) {
	wf := foundryWorkflow{
		Name:    "test",
		Version: "1.0",
		Steps:   []foundryStep{{ID: "s1", Type: "cpu"}},
	}
	warnings := []string{"warning1", "warning2"}
	result, err := marshalResult(wf, FormatAirflow, warnings)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Warnings) != 2 {
		t.Errorf("warnings = %d, want 2", len(result.Warnings))
	}
	if result.Source != "airflow" {
		t.Errorf("source = %q", result.Source)
	}
}

func TestImportTemporal_MissingName(t *testing.T) {
	_, err := Import(FormatTemporal, []byte(`activities: [{name: "s1"}]`))
	if err == nil {
		t.Error("expected error for missing name")
	}
}

func TestImportAirflow_MissingDagID(t *testing.T) {
	_, err := Import(FormatAirflow, []byte(`tasks: [{task_id: "t1"}]`))
	if err == nil {
		t.Error("expected error for missing dag_id")
	}
}

func TestImportArgo_MissingName(t *testing.T) {
	_, err := Import(FormatArgo, []byte(`spec: {templates: []}`))
	if err == nil {
		t.Error("expected error for missing name")
	}
}

func TestImportGitHubActions_MissingName(t *testing.T) {
	_, err := Import(FormatGitHubActions, []byte(`jobs: {}`))
	if err == nil {
		t.Error("expected error for missing name")
	}
}
