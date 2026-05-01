// Package main demonstrates using the Foundry Go SDK to build,
// deploy, and run a workflow against a local Foundry server.
//
// Usage:
//
//	# Start Foundry server first
//	make run
//
//	# In another terminal
//	go run ./examples/sdk/
package main

import (
	"context"
	"fmt"
	"log"
	"time"

	"github.com/foundry-ai/foundry/pkg/sdk"
)

func main() {
	// Build a workflow programmatically using the builder API
	wf := sdk.NewWorkflow("support-agent", "1.0").
		WithDescription("AI-powered customer support agent").
		WithCostBudget(0.50, "suspend").
		WithTimeout("30s").
		AddStep(
			sdk.NewModelCall("classify").
				Model("gpt-4o-mini").
				Prompt("Classify the support ticket: {input.text}").
				Outputs("category", "confidence"),
		).
		AddStep(
			sdk.NewToolCall("retrieve").
				Tool("knowledge_base_search").
				Input("query", "{classify.category}").
				DependsOn("classify").
				ResourceClass("io"),
		).
		AddStep(
			sdk.NewCondition("needs_escalation").
				Expression("classify.confidence < 0.5").
				DependsOn("classify"),
		).
		AddStep(
			sdk.NewHumanGate("escalate").
				Prompt("Low confidence classification — please review").
				Timeout("300s").
				DependsOn("needs_escalation").
				When("needs_escalation.result == true"),
		)

	// Print the generated YAML
	fmt.Println("Generated YAML:")
	fmt.Println(wf.ToYAML())

	// Connect to a running Foundry server
	client := sdk.NewClient("http://localhost:8080")
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	// Check server health
	if err := client.Health(ctx); err != nil {
		log.Fatalf("Server not healthy: %v", err)
	}
	fmt.Println("✓ Server is healthy")

	// Deploy the workflow
	deployed, err := client.DeployWorkflow(ctx, wf.ToYAML())
	if err != nil {
		log.Fatalf("Failed to deploy workflow: %v", err)
	}
	fmt.Printf("✓ Workflow deployed: %s (ID: %s)\n", deployed.Name, deployed.ID)

	// Start an execution
	exec, err := client.StartExecution(ctx, deployed.ID, map[string]interface{}{
		"text": "I can't access my account after changing my password",
	})
	if err != nil {
		log.Fatalf("Failed to start execution: %v", err)
	}
	fmt.Printf("✓ Execution started: %s (status: %s)\n", exec.ID, exec.Status)

	// Poll for completion (with a short timeout for the example)
	pollCtx, pollCancel := context.WithTimeout(ctx, 10*time.Second)
	defer pollCancel()

	result, err := client.WaitForCompletion(pollCtx, exec.ID, 1*time.Second)
	if err != nil {
		fmt.Printf("⏳ Execution still running (poll timed out): %v\n", err)
		return
	}
	fmt.Printf("✓ Execution completed: %s (cost: $%.4f)\n", result.Status, result.TotalCost)
}
