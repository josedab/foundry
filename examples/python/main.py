#!/usr/bin/env python3
"""
Minimal example of using the Foundry Python SDK to build,
deploy, and run a workflow against a local Foundry server.

Usage:
    # Start Foundry server first
    make run

    # In another terminal
    pip install -e sdks/python
    python examples/python/main.py
"""

import sys
import time

from foundry_sdk import FoundryClient, WorkflowBuilder, FoundryAPIError


def main() -> None:
    # Build a workflow using the builder API
    wf = (
        WorkflowBuilder("support-agent", "1.0")
        .description("AI-powered customer support agent")
        .cost_budget(0.50, "suspend")
        .add_step(
            {
                "id": "classify",
                "type": "inference",
                "handler": "openai.chat",
                "config": {
                    "model": "gpt-4o-mini",
                    "system_prompt": "Classify the support ticket: {input.text}",
                },
                "outputs": ["category", "confidence"],
            }
        )
        .add_step(
            {
                "id": "respond",
                "type": "inference",
                "handler": "openai.chat",
                "depends_on": ["classify"],
                "config": {
                    "model": "gpt-4o-mini",
                    "system_prompt": "Generate a support response for category: {classify.category}",
                },
                "outputs": ["response"],
            }
        )
    )

    # Print the generated YAML
    yaml_def = wf.build_yaml()
    print("Generated YAML:")
    print(yaml_def)

    # Connect to a running Foundry server
    client = FoundryClient(base_url="http://localhost:8080")

    try:
        # Check server health
        client.health()
        print("✓ Server is healthy")

        # Deploy the workflow
        deployed = client.create_workflow(yaml_def)
        print(f"✓ Workflow deployed: {deployed.name} (ID: {deployed.id})")

        # Start an execution
        execution = client.run_workflow(
            deployed.id,
            {"text": "I can't access my account after changing my password"},
        )
        print(f"✓ Execution started: {execution.id} (status: {execution.status})")

        # Poll for completion
        result = client.wait_for_completion(execution.id, timeout=10.0, poll_interval=1.0)
        print(f"✓ Execution completed: {result.status} (cost: ${result.total_cost:.4f})")

    except FoundryAPIError as e:
        print(f"API error ({e.status_code}): {e.message}", file=sys.stderr)
        sys.exit(1)
    except Exception as e:
        print(f"Error: {e}", file=sys.stderr)
        sys.exit(1)


if __name__ == "__main__":
    main()
