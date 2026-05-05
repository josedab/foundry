"""Decorator-based DSL for defining Foundry workflows in Python.

Usage:
    import foundry_sdk.decorators as foundry

    @foundry.workflow(name="my-pipeline", version="1.0", cost_budget=5.0)
    class MyPipeline:

        @foundry.step(type="inference", handler="openai/chat",
                      config={"model": "gpt-4o"})
        def classify(self, input_data: str) -> str:
            '''Classify the input text.'''
            return input_data

        @foundry.step(type="cpu", handler="internal/transform",
                      dependencies=["classify"])
        def process(self, classified: str) -> dict:
            '''Process the classified result.'''
            return {"result": classified}

    # Generate YAML
    yaml_def = MyPipeline.to_yaml()

    # Deploy to Foundry
    MyPipeline.deploy(client)
"""

from __future__ import annotations

import inspect
import functools
from dataclasses import dataclass, field
from typing import Any, Callable, Optional, Type

import yaml


@dataclass
class StepDefinition:
    """Metadata for a decorated step function."""
    func_name: str
    step_id: str
    name: str
    type: str
    handler: str
    dependencies: list[str] = field(default_factory=list)
    config: dict[str, Any] = field(default_factory=dict)
    timeout: str = ""
    cost_model: Optional[dict[str, float]] = None
    retry_policy: Optional[dict[str, Any]] = None
    func: Optional[Callable] = None


@dataclass
class WorkflowDefinition:
    """Metadata for a decorated workflow class."""
    name: str
    version: str
    description: str = ""
    cost_budget: float = 0.0
    cache_enabled: bool = False
    cache_similarity_threshold: float = 0.95
    steps: list[StepDefinition] = field(default_factory=list)


def step(
    type: str = "inference",
    handler: str = "",
    dependencies: Optional[list[str]] = None,
    config: Optional[dict[str, Any]] = None,
    timeout: str = "",
    cost_model: Optional[dict[str, float]] = None,
    retry_policy: Optional[dict[str, Any]] = None,
    step_id: Optional[str] = None,
) -> Callable:
    """Decorator to mark a method as a workflow step.

    Args:
        type: Step type (inference, io, cpu, human_approval, etc.)
        handler: Handler identifier (e.g., "openai/chat")
        dependencies: List of step IDs this step depends on
        config: Handler-specific configuration
        timeout: Timeout duration string (e.g., "30s")
        cost_model: Cost estimation dict with estimated_cost_usd, max_cost_usd
        retry_policy: Retry configuration dict
        step_id: Override the step ID (defaults to function name)
    """
    def decorator(func: Callable) -> Callable:
        func_name = func.__name__
        sid = step_id or func_name

        step_def = StepDefinition(
            func_name=func_name,
            step_id=sid,
            name=func_name.replace("_", " ").title(),
            type=type,
            handler=handler,
            dependencies=dependencies or [],
            config=config or {},
            timeout=timeout,
            cost_model=cost_model,
            retry_policy=retry_policy,
            func=func,
        )

        @functools.wraps(func)
        def wrapper(*args: Any, **kwargs: Any) -> Any:
            return func(*args, **kwargs)

        wrapper._foundry_step = step_def  # type: ignore[attr-defined]
        return wrapper

    return decorator


def workflow(
    name: str,
    version: str = "1.0",
    description: str = "",
    cost_budget: float = 0.0,
    cache_enabled: bool = False,
    cache_similarity_threshold: float = 0.95,
) -> Callable[[Type], Type]:
    """Decorator to mark a class as a Foundry workflow.

    Args:
        name: Workflow name
        version: Workflow version
        description: Workflow description
        cost_budget: Maximum cost budget in USD
        cache_enabled: Enable step-level caching
        cache_similarity_threshold: Similarity threshold for cache hits
    """
    def decorator(cls: Type) -> Type:
        wf_def = WorkflowDefinition(
            name=name,
            version=version,
            description=description,
            cost_budget=cost_budget,
            cache_enabled=cache_enabled,
            cache_similarity_threshold=cache_similarity_threshold,
        )

        # Collect step definitions from decorated methods
        for attr_name in dir(cls):
            attr = getattr(cls, attr_name, None)
            if attr and hasattr(attr, "_foundry_step"):
                step_def = attr._foundry_step
                # Use docstring as description if available
                if attr.__doc__ and not step_def.name:
                    step_def.name = attr.__doc__.strip().split("\n")[0]
                wf_def.steps.append(step_def)

        # Sort by dependency order (steps with no deps first)
        wf_def.steps.sort(key=lambda s: len(s.dependencies))

        cls._foundry_workflow = wf_def  # type: ignore[attr-defined]

        @classmethod  # type: ignore[misc]
        def to_dict(klass: Type) -> dict[str, Any]:
            """Generate workflow definition as a dictionary."""
            return _workflow_to_dict(klass._foundry_workflow)

        @classmethod  # type: ignore[misc]
        def to_yaml(klass: Type) -> str:
            """Generate workflow definition as YAML."""
            return yaml.dump(
                _workflow_to_dict(klass._foundry_workflow),
                default_flow_style=False,
                sort_keys=False,
            )

        @classmethod  # type: ignore[misc]
        def deploy(klass: Type, client: Any) -> Any:
            """Deploy the workflow to a Foundry server."""
            yaml_def = klass.to_yaml()
            return client.create_workflow(yaml_def)

        cls.to_dict = to_dict
        cls.to_yaml = to_yaml
        cls.deploy = deploy

        return cls

    return decorator


def _workflow_to_dict(wf: WorkflowDefinition) -> dict[str, Any]:
    """Convert a WorkflowDefinition to a serializable dict."""
    result: dict[str, Any] = {
        "name": wf.name,
        "version": wf.version,
    }
    if wf.description:
        result["description"] = wf.description
    if wf.cost_budget > 0:
        result["cost_budget"] = wf.cost_budget
    if wf.cache_enabled:
        result["cache"] = {
            "enabled": True,
            "similarity_threshold": wf.cache_similarity_threshold,
        }

    steps = []
    for s in wf.steps:
        step_dict: dict[str, Any] = {
            "id": s.step_id,
            "name": s.name,
            "type": s.type,
            "handler": s.handler,
        }
        if s.dependencies:
            step_dict["dependencies"] = s.dependencies
        if s.config:
            step_dict["config"] = s.config
        if s.timeout:
            step_dict["timeout"] = s.timeout
        if s.cost_model:
            step_dict["cost_model"] = s.cost_model
        if s.retry_policy:
            step_dict["retry_policy"] = s.retry_policy
        steps.append(step_dict)

    result["steps"] = steps
    return result
