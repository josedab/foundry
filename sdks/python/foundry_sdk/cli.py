"""Foundry CLI - command-line interface for the Foundry workflow orchestrator."""

from __future__ import annotations

import json
import sys
from typing import Optional

import click
import yaml

from foundry_sdk.client import FoundryClient, FoundryAPIError


def _get_client(ctx: click.Context) -> FoundryClient:
    return FoundryClient(
        base_url=ctx.obj["base_url"],
        api_key=ctx.obj.get("api_key"),
    )


@click.group()
@click.option("--base-url", "-u", default="http://localhost:8080", envvar="FOUNDRY_URL", help="Foundry server URL")
@click.option("--api-key", "-k", default=None, envvar="FOUNDRY_API_KEY", help="API key for authentication")
@click.pass_context
def cli(ctx: click.Context, base_url: str, api_key: Optional[str]) -> None:
    """Foundry CLI - manage workflows and executions."""
    ctx.ensure_object(dict)
    ctx.obj["base_url"] = base_url
    ctx.obj["api_key"] = api_key


@cli.command()
@click.argument("file", type=click.Path(exists=True))
@click.pass_context
def deploy(ctx: click.Context, file: str) -> None:
    """Deploy a workflow from a YAML file."""
    client = _get_client(ctx)
    try:
        with open(file) as f:
            definition = f.read()
        # Validate YAML
        yaml.safe_load(definition)
        wf = client.create_workflow(definition)
        click.echo(f"✓ Deployed workflow: {wf.name} (ID: {wf.id})")
    except FoundryAPIError as e:
        click.echo(f"✗ Error: {e.message}", err=True)
        sys.exit(1)
    except yaml.YAMLError as e:
        click.echo(f"✗ Invalid YAML: {e}", err=True)
        sys.exit(1)
    finally:
        client.close()


@cli.command()
@click.argument("workflow_id")
@click.option("--input", "-i", "input_data", default=None, help="JSON input data")
@click.option("--wait/--no-wait", default=False, help="Wait for completion")
@click.option("--timeout", "-t", default=300.0, help="Wait timeout in seconds")
@click.pass_context
def run(ctx: click.Context, workflow_id: str, input_data: Optional[str], wait: bool, timeout: float) -> None:
    """Run a workflow execution."""
    client = _get_client(ctx)
    try:
        parsed_input = json.loads(input_data) if input_data else None
        execution = client.run_workflow(workflow_id, parsed_input)
        click.echo(f"✓ Started execution: {execution.id} (status: {execution.status})")

        if wait:
            click.echo("Waiting for completion...")
            result = client.wait_for_completion(execution.id, timeout=timeout)
            click.echo(f"✓ Execution {result.status}: cost=${result.total_cost:.4f}")
            if result.steps:
                for step in result.steps:
                    click.echo(f"  {step.step_id}: {step.status} (cost=${step.actual_cost:.4f})")
    except FoundryAPIError as e:
        click.echo(f"✗ Error: {e.message}", err=True)
        sys.exit(1)
    except TimeoutError as e:
        click.echo(f"✗ Timeout: {e}", err=True)
        sys.exit(1)
    finally:
        client.close()


@cli.command()
@click.argument("execution_id")
@click.pass_context
def status(ctx: click.Context, execution_id: str) -> None:
    """Get execution status."""
    client = _get_client(ctx)
    try:
        execution = client.get_execution(execution_id)
        click.echo(f"Execution: {execution.id}")
        click.echo(f"  Workflow: {execution.workflow_id}")
        click.echo(f"  Status:   {execution.status}")
        click.echo(f"  Cost:     ${execution.total_cost:.4f}")
        if execution.steps:
            click.echo("  Steps:")
            for step in execution.steps:
                click.echo(f"    {step.step_id}: {step.status} (attempt {step.attempt}, cost=${step.actual_cost:.4f})")
                if step.error_message:
                    click.echo(f"      Error: {step.error_message}")
    except FoundryAPIError as e:
        click.echo(f"✗ Error: {e.message}", err=True)
        sys.exit(1)
    finally:
        client.close()


@cli.command()
@click.argument("execution_id")
@click.option("--step", "-s", default=None, help="Filter by step ID")
@click.pass_context
def logs(ctx: click.Context, execution_id: str, step: Optional[str]) -> None:
    """View execution logs/output."""
    client = _get_client(ctx)
    try:
        execution = client.get_execution(execution_id)
        for se in execution.steps:
            if step and se.step_id != step:
                continue
            click.echo(f"--- Step: {se.step_id} ({se.status}) ---")
            if se.output:
                if isinstance(se.output, str):
                    click.echo(se.output)
                else:
                    click.echo(json.dumps(se.output, indent=2))
            if se.error_message:
                click.echo(f"ERROR: {se.error_message}")
            click.echo()
    except FoundryAPIError as e:
        click.echo(f"✗ Error: {e.message}", err=True)
        sys.exit(1)
    finally:
        client.close()


@cli.command("list")
@click.option("--workflows/--executions", "show_workflows", default=True, help="List workflows or executions")
@click.option("--limit", default=20, help="Number of items")
@click.pass_context
def list_items(ctx: click.Context, show_workflows: bool, limit: int) -> None:
    """List workflows or executions."""
    client = _get_client(ctx)
    try:
        if show_workflows:
            items = client.list_workflows(limit=limit)
            for wf in items:
                click.echo(f"  {wf.id}  {wf.name} (v{wf.version})")
        else:
            items = client.list_executions(limit=limit)
            for ex in items:
                click.echo(f"  {ex.id}  {ex.status}  cost=${ex.total_cost:.4f}")
    except FoundryAPIError as e:
        click.echo(f"✗ Error: {e.message}", err=True)
        sys.exit(1)
    finally:
        client.close()


@cli.command()
@click.pass_context
def health(ctx: click.Context) -> None:
    """Check server health."""
    client = _get_client(ctx)
    try:
        result = client.health()
        click.echo(f"Status: {result.get('status', 'unknown')}")
        click.echo(f"DB:     {result.get('db', 'unknown')}")
    except Exception as e:
        click.echo(f"✗ Server unreachable: {e}", err=True)
        sys.exit(1)
    finally:
        client.close()


@cli.command()
@click.argument("file", type=click.Path(exists=True))
def validate(file: str) -> None:
    """Validate a workflow YAML file without deploying."""
    try:
        with open(file) as f:
            content = f.read()
        data = yaml.safe_load(content)
        errors = []
        if not isinstance(data, dict):
            errors.append("Root must be a YAML mapping")
        else:
            if not data.get("name"):
                errors.append("Missing required field: name")
            if not data.get("steps"):
                errors.append("Missing required field: steps")
            elif isinstance(data["steps"], list):
                seen_ids = set()
                for i, step in enumerate(data["steps"]):
                    if not isinstance(step, dict):
                        errors.append(f"Step {i}: must be a mapping")
                        continue
                    step_id = step.get("id", "")
                    if not step_id:
                        errors.append(f"Step {i}: missing 'id'")
                    elif step_id in seen_ids:
                        errors.append(f"Step {i}: duplicate id '{step_id}'")
                    seen_ids.add(step_id)
                    if not step.get("handler"):
                        errors.append(f"Step '{step_id}': missing 'handler'")
                    for dep in step.get("dependencies", []):
                        if dep not in seen_ids:
                            errors.append(f"Step '{step_id}': dependency '{dep}' not defined before this step")
        if errors:
            click.echo("✗ Validation failed:")
            for err in errors:
                click.echo(f"  - {err}")
            sys.exit(1)
        else:
            click.echo(f"✓ Valid workflow: {data.get('name', 'unnamed')} ({len(data.get('steps', []))} steps)")
    except yaml.YAMLError as e:
        click.echo(f"✗ Invalid YAML: {e}", err=True)
        sys.exit(1)


@cli.command()
@click.argument("execution_id")
@click.pass_context
def cancel(ctx: click.Context, execution_id: str) -> None:
    """Cancel a running execution."""
    client = _get_client(ctx)
    try:
        client.cancel_execution(execution_id)
        click.echo(f"✓ Cancelled execution: {execution_id}")
    except FoundryAPIError as e:
        click.echo(f"✗ Error: {e.message}", err=True)
        sys.exit(1)
    finally:
        client.close()


@cli.command()
@click.argument("workflow_id")
@click.option("--limit", default=10, help="Number of executions to analyze")
@click.pass_context
def cost(ctx: click.Context, workflow_id: str, limit: int) -> None:
    """Show cost analysis for a workflow's recent executions."""
    client = _get_client(ctx)
    try:
        executions = client.list_executions(workflow_id=workflow_id, limit=limit)
        if not executions:
            click.echo("No executions found.")
            return
        total = sum(e.total_cost for e in executions)
        avg = total / len(executions) if executions else 0
        click.echo(f"Cost Analysis for Workflow: {workflow_id}")
        click.echo(f"  Executions analyzed: {len(executions)}")
        click.echo(f"  Total cost:          ${total:.4f}")
        click.echo(f"  Average cost:        ${avg:.4f}")
        click.echo(f"  Min cost:            ${min(e.total_cost for e in executions):.4f}")
        click.echo(f"  Max cost:            ${max(e.total_cost for e in executions):.4f}")
    except FoundryAPIError as e:
        click.echo(f"✗ Error: {e.message}", err=True)
        sys.exit(1)
    finally:
        client.close()


@cli.command()
def version() -> None:
    """Show SDK version."""
    from foundry_sdk import __version__
    click.echo(f"Foundry SDK v{__version__}")


if __name__ == "__main__":
    cli()
