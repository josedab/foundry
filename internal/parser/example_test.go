package parser_test

import (
	"fmt"

	"github.com/foundry-ai/foundry/internal/parser"
)

func ExampleParse() {
	yaml := []byte(`
name: hello-world
version: "1.0"
steps:
  - id: greet
    type: inference
    handler: gpt-4o
    config:
      system_prompt: "Say hello"
`)

	wf, err := parser.Parse(yaml)
	if err != nil {
		fmt.Printf("error: %v\n", err)
		return
	}
	fmt.Println(wf.Name)
	fmt.Println(len(wf.Steps))
	// Output:
	// hello-world
	// 1
}

func ExampleParse_withDependencies() {
	yaml := []byte(`
name: pipeline
version: "1.0"
cost_budget: 2.50
steps:
  - id: fetch
    type: io
    handler: http.get
  - id: process
    type: inference
    handler: gpt-4o
    dependencies: [fetch]
`)

	wf, err := parser.Parse(yaml)
	if err != nil {
		fmt.Printf("error: %v\n", err)
		return
	}
	fmt.Println(wf.Name)
	fmt.Println(wf.CostBudget)
	fmt.Println(wf.Steps[1].Dependencies[0])
	// Output:
	// pipeline
	// 2.5
	// fetch
}
