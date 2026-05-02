"""Pythonic workflow builder with YAML serialization."""

from __future__ import annotations

from typing import Any, Optional

import yaml

from foundry_sdk.models import CostModel, RetryPolicy, Step


class WorkflowBuilder:
    """Fluent builder for constructing workflow definitions.

    Usage:
        wf = (WorkflowBuilder("my-workflow", version="1.0")
            .description("A sample workflow")
            .cost_budget(5.0)
            .add_step("classify", "Classify Input",
                      step_type="inference",
                      handler="openai.chat",
                      config={"model": "gpt-4o", "prompt": "Classify this"})
            .add_step("process", "Process Result",
                      step_type="cpu",
                      handler="data.transform",
                      dependencies=["classify"])
            .build_yaml())
    """

    def __init__(self, name: str, version: str = "1.0"):
        self._name = name
        self._version = version
        self._description = ""
        self._cost_budget = 0.0
        self._steps: list[Step] = []

    def description(self, desc: str) -> WorkflowBuilder:
        self._description = desc
        return self

    def cost_budget(self, budget: float) -> WorkflowBuilder:
        self._cost_budget = budget
        return self

    def add_step(
        self,
        step_id: str,
        name: str,
        step_type: str = "inference",
        handler: str = "",
        dependencies: Optional[list[str]] = None,
        config: Optional[dict[str, Any]] = None,
        timeout: str = "",
        cost_model: Optional[CostModel] = None,
        retry_policy: Optional[RetryPolicy] = None,
    ) -> WorkflowBuilder:
        self._steps.append(Step(
            id=step_id,
            name=name,
            type=step_type,
            handler=handler,
            dependencies=dependencies or [],
            config=config or {},
            timeout=timeout,
            cost_model=cost_model,
            retry_policy=retry_policy,
        ))
        return self

    def build_dict(self) -> dict[str, Any]:
        wf: dict[str, Any] = {
            "name": self._name,
            "version": self._version,
        }
        if self._description:
            wf["description"] = self._description
        if self._cost_budget > 0:
            wf["cost_budget"] = self._cost_budget
        wf["steps"] = [s.to_dict() for s in self._steps]
        return wf

    def build_yaml(self) -> str:
        return yaml.dump(self.build_dict(), default_flow_style=False, sort_keys=False)
