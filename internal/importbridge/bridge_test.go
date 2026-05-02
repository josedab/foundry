package importbridge

import (
	"strings"
	"testing"
)

func TestImportTemporal(t *testing.T) {
	input := `
name: order-processing
activities:
  - name: validate-order
    type: cpu
    task_queue: validation
    timeout: "30s"
  - name: charge-payment
    type: io
    task_queue: payments
    dependencies: [validate-order]
  - name: send-notification
    type: io
    task_queue: notifications
    dependencies: [charge-payment]
`
	result, err := Import(FormatTemporal, []byte(input))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.StepCount != 3 {
		t.Fatalf("expected 3 steps, got %d", result.StepCount)
	}
	if !strings.Contains(result.FoundryYAML, "validate_order") {
		t.Fatal("expected sanitized step ID in output")
	}
	if result.Source != "temporal" {
		t.Fatalf("expected temporal source, got %s", result.Source)
	}
}

func TestImportAirflow(t *testing.T) {
	input := `
dag_id: etl-pipeline
description: Daily ETL pipeline
tasks:
  - task_id: extract
    operator: PythonOperator
    timeout: 300
  - task_id: transform
    operator: PythonOperator
    upstream: [extract]
  - task_id: load
    operator: HttpOperator
    upstream: [transform]
    params:
      url: https://api.example.com/load
`
	result, err := Import(FormatAirflow, []byte(input))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.StepCount != 3 {
		t.Fatalf("expected 3 steps, got %d", result.StepCount)
	}
	if !strings.Contains(result.FoundryYAML, "etl-pipeline") {
		t.Fatal("expected workflow name in output")
	}
}

func TestImportArgo(t *testing.T) {
	input := `
metadata:
  name: ci-pipeline
spec:
  templates:
    - name: build
      container:
        image: golang:1.22
        command: ["go", "build"]
    - name: test
      container:
        image: golang:1.22
        command: ["go", "test"]
      dependencies: [build]
`
	result, err := Import(FormatArgo, []byte(input))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.StepCount != 2 {
		t.Fatalf("expected 2 steps, got %d", result.StepCount)
	}
}

func TestImportGitHubActions(t *testing.T) {
	input := `
name: CI
jobs:
  build:
    name: Build
    steps:
      - name: Checkout
        uses: actions/checkout@v4
      - name: Build
        run: go build
  test:
    name: Test
    needs: build
    steps:
      - name: Test
        run: go test
`
	result, err := Import(FormatGitHubActions, []byte(input))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.StepCount != 2 {
		t.Fatalf("expected 2 steps, got %d", result.StepCount)
	}
}

func TestImportUnsupported(t *testing.T) {
	_, err := Import("jenkins", []byte("{}"))
	if err == nil {
		t.Fatal("expected error for unsupported format")
	}
}

func TestImportInvalidYAML(t *testing.T) {
	_, err := Import(FormatTemporal, []byte(":::invalid"))
	if err == nil {
		t.Fatal("expected error for invalid input")
	}
}

func TestSupportedFormats(t *testing.T) {
	formats := SupportedFormats()
	if len(formats) != 4 {
		t.Fatalf("expected 4 formats, got %d", len(formats))
	}
}

func TestSanitizeID(t *testing.T) {
	tests := []struct{ in, want string }{
		{"Hello World", "hello_world"},
		{"my-step", "my_step"},
		{"UPPER", "upper"},
	}
	for _, tc := range tests {
		got := sanitizeID(tc.in)
		if got != tc.want {
			t.Errorf("sanitizeID(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}
