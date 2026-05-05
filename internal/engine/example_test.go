package engine_test

import (
	"fmt"

	"github.com/foundry-ai/foundry/internal/engine"
	"github.com/foundry-ai/foundry/internal/model"
)

func ExampleLatencyClass() {
	fmt.Println(engine.LatencyClass(model.StepTypeInference))
	fmt.Println(engine.LatencyClass(model.StepTypeIO))
	fmt.Println(engine.LatencyClass(model.StepTypeCPU))
	// Output:
	// inference
	// io
	// cpu
}
