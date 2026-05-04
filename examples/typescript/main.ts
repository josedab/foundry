/**
 * Minimal example of using the Foundry TypeScript SDK to build,
 * deploy, and run a workflow against a local Foundry server.
 *
 * Usage:
 *   # Start Foundry server first
 *   make run
 *
 *   # In another terminal
 *   cd examples/typescript
 *   npx tsx main.ts
 */

import { FoundryClient, WorkflowBuilder } from "../../sdks/typescript/src";

async function main(): Promise<void> {
  // Build a workflow using the builder API
  const wf = new WorkflowBuilder("support-agent", "1.0")
    .description("AI-powered customer support agent")
    .costBudget(0.5, "suspend")
    .addStep({
      id: "classify",
      type: "inference",
      handler: "openai.chat",
      config: {
        model: "gpt-4o-mini",
        system_prompt: "Classify the support ticket: {input.text}",
      },
      outputs: ["category", "confidence"],
    })
    .addStep({
      id: "respond",
      type: "inference",
      handler: "openai.chat",
      depends_on: ["classify"],
      config: {
        model: "gpt-4o-mini",
        system_prompt:
          "Generate a support response for category: {classify.category}",
      },
      outputs: ["response"],
    });

  // Print the generated YAML
  const yamlDef = wf.buildYaml();
  console.log("Generated YAML:");
  console.log(yamlDef);

  // Connect to a running Foundry server
  const client = new FoundryClient("http://localhost:8080");

  try {
    // Check server health
    await client.health();
    console.log("✓ Server is healthy");

    // Deploy the workflow
    const deployed = await client.createWorkflow(yamlDef);
    console.log(`✓ Workflow deployed: ${deployed.name} (ID: ${deployed.id})`);

    // Start an execution
    const execution = await client.runWorkflow(deployed.id, {
      text: "I can't access my account after changing my password",
    });
    console.log(
      `✓ Execution started: ${execution.id} (status: ${execution.status})`
    );

    // Poll for completion
    const result = await client.waitForCompletion(execution.id, 10_000, 1_000);
    console.log(
      `✓ Execution completed: ${result.status} (cost: $${result.totalCost.toFixed(4)})`
    );
  } catch (err) {
    console.error("Error:", err);
    process.exit(1);
  }
}

main();
