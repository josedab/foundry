package llm_test

import (
	"fmt"

	"github.com/foundry-ai/foundry/internal/llm"
)

func ExampleNewRegistry() {
	registry := llm.NewRegistry(nil)
	fmt.Printf("registry: %T\n", registry)
	// Output: registry: *llm.Registry
}
