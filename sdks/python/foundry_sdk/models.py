"""Data models for Foundry SDK."""

from __future__ import annotations

from dataclasses import dataclass, field
from typing import Any, Optional


@dataclass
class CostModel:
    estimated_cost_usd: float = 0.0
    max_cost_usd: float = 0.0
    cost_per_token: float = 0.0
    model: str = ""


@dataclass
class RetryPolicy:
    max_attempts: int = 3
    initial_interval: str = "1s"
    max_interval: str = "30s"
    backoff_factor: float = 2.0


@dataclass
class Step:
    id: str
    name: str
    type: str
    handler: str
    dependencies: list[str] = field(default_factory=list)
    config: dict[str, Any] = field(default_factory=dict)
    timeout: str = ""
    cost_model: Optional[CostModel] = None
    retry_policy: Optional[RetryPolicy] = None

    def to_dict(self) -> dict[str, Any]:
        d: dict[str, Any] = {
            "id": self.id,
            "name": self.name,
            "type": self.type,
            "handler": self.handler,
        }
        if self.dependencies:
            d["dependencies"] = self.dependencies
        if self.config:
            d["config"] = self.config
        if self.timeout:
            d["timeout"] = self.timeout
        if self.cost_model:
            d["cost_model"] = {
                "estimated_cost_usd": self.cost_model.estimated_cost_usd,
                "max_cost_usd": self.cost_model.max_cost_usd,
            }
        if self.retry_policy:
            d["retry_policy"] = {
                "max_attempts": self.retry_policy.max_attempts,
                "initial_interval": self.retry_policy.initial_interval,
                "max_interval": self.retry_policy.max_interval,
                "backoff_factor": self.retry_policy.backoff_factor,
            }
        return d


@dataclass
class Workflow:
    id: str = ""
    name: str = ""
    version: str = ""
    description: str = ""
    steps: list[Step] = field(default_factory=list)
    cost_budget: float = 0.0
    created_at: str = ""
    updated_at: str = ""

    @classmethod
    def from_dict(cls, data: dict[str, Any]) -> Workflow:
        steps = []
        for s in data.get("steps", []):
            steps.append(Step(
                id=s.get("id", ""),
                name=s.get("name", ""),
                type=s.get("type", ""),
                handler=s.get("handler", ""),
                dependencies=s.get("dependencies", []),
                config=s.get("config", {}),
                timeout=s.get("timeout", ""),
            ))
        return cls(
            id=data.get("id", ""),
            name=data.get("name", ""),
            version=data.get("version", ""),
            description=data.get("description", ""),
            steps=steps,
            cost_budget=data.get("cost_budget", 0.0),
            created_at=data.get("created_at", ""),
            updated_at=data.get("updated_at", ""),
        )


@dataclass
class StepExecution:
    id: str = ""
    execution_id: str = ""
    step_id: str = ""
    status: str = ""
    attempt: int = 0
    actual_cost: float = 0.0
    input: Any = None
    output: Any = None
    error_message: str = ""
    started_at: str = ""
    completed_at: str = ""

    @classmethod
    def from_dict(cls, data: dict[str, Any]) -> StepExecution:
        return cls(
            id=data.get("id", ""),
            execution_id=data.get("execution_id", ""),
            step_id=data.get("step_id", ""),
            status=data.get("status", ""),
            attempt=data.get("attempt", 0),
            actual_cost=data.get("actual_cost", 0.0),
            input=data.get("input"),
            output=data.get("output"),
            error_message=data.get("error_message", ""),
            started_at=data.get("started_at", ""),
            completed_at=data.get("completed_at", ""),
        )


@dataclass
class Execution:
    id: str = ""
    workflow_id: str = ""
    status: str = ""
    total_cost: float = 0.0
    cost_budget: float = 0.0
    input: Any = None
    output: Any = None
    steps: list[StepExecution] = field(default_factory=list)
    started_at: str = ""
    completed_at: str = ""
    created_at: str = ""
    updated_at: str = ""

    @property
    def is_terminal(self) -> bool:
        return self.status in ("completed", "failed", "cancelled")

    @classmethod
    def from_dict(cls, data: dict[str, Any]) -> Execution:
        steps = [StepExecution.from_dict(s) for s in data.get("steps", [])]
        return cls(
            id=data.get("id", ""),
            workflow_id=data.get("workflow_id", ""),
            status=data.get("status", ""),
            total_cost=data.get("total_cost", 0.0),
            cost_budget=data.get("cost_budget", 0.0),
            input=data.get("input"),
            output=data.get("output"),
            steps=steps,
            started_at=data.get("started_at", ""),
            completed_at=data.get("completed_at", ""),
            created_at=data.get("created_at", ""),
            updated_at=data.get("updated_at", ""),
        )
