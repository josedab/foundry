package parser

import "testing"

// FuzzParse exercises the YAML parser with arbitrary inputs to discover
// panics, infinite loops, or unexpected crashes on malformed data.
func FuzzParse(f *testing.F) {
	// Seed corpus with valid workflows
	f.Add([]byte(`name: simple
version: "1.0"
steps:
  - id: step1
    type: inference
    handler: openai.chat
`))

	f.Add([]byte(`name: multi-step
version: "2.0"
cost_budget: 5.0
steps:
  - id: a
    type: io
    handler: http.get
  - id: b
    type: inference
    handler: openai.chat
    dependencies:
      - a
`))

	// Seed with edge cases
	f.Add([]byte(``))
	f.Add([]byte(`{}`))
	f.Add([]byte(`null`))
	f.Add([]byte(`name: x`))
	f.Add([]byte("name: test\nversion: \"1.0\"\nsteps: []"))
	f.Add([]byte("---\nname: test\nversion: \"1.0\"\nsteps:\n  - id: s\n    type: inference\n    handler: h\n    timeout: invalid"))
	f.Add([]byte("name: test\nversion: \"1.0\"\nsteps:\n  - id: a\n    type: cpu\n    handler: h\n    dependencies: [b]\n  - id: b\n    type: cpu\n    handler: h\n    dependencies: [a]"))

	// Seed with nested config
	f.Add([]byte(`name: guardrails
version: "1.0"
steps:
  - id: step1
    type: inference
    handler: openai.chat
    config:
      model: gpt-4o
      temperature: 0.7
    guardrails:
      pre:
        - type: content_filter
          severity: block
      post:
        - type: pii_detection
          severity: warn
    cost_model:
      estimated_cost_usd: 0.01
      max_cost_usd: 0.10
    retry_policy:
      max_attempts: 3
      initial_interval: 1s
      max_interval: 10s
      backoff_factor: 2.0
`))

	f.Fuzz(func(t *testing.T, data []byte) {
		// Parse should never panic regardless of input.
		// Errors are expected and acceptable; panics are not.
		_, _ = Parse(data)
	})
}
