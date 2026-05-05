"""Tests for the decorator DSL."""

import yaml
from foundry_sdk.decorators import workflow, step


@workflow(name="test-pipeline", version="2.0", description="Test pipeline", cost_budget=5.0)
class TestPipeline:

    @step(type="inference", handler="openai/chat", config={"model": "gpt-4o"})
    def classify(self, text: str) -> str:
        """Classify input text."""
        return text

    @step(type="cpu", handler="internal/transform", dependencies=["classify"])
    def process(self, data: str) -> dict:
        """Process classified data."""
        return {"result": data}

    @step(type="io", handler="db/write", dependencies=["process"])
    def save(self, result: dict) -> None:
        """Save results to database."""
        pass


def test_workflow_decorator():
    assert hasattr(TestPipeline, "_foundry_workflow")
    wf = TestPipeline._foundry_workflow
    assert wf.name == "test-pipeline"
    assert wf.version == "2.0"
    assert wf.cost_budget == 5.0
    assert len(wf.steps) == 3


def test_step_ordering():
    wf = TestPipeline._foundry_workflow
    step_ids = [s.step_id for s in wf.steps]
    assert "classify" in step_ids
    assert "process" in step_ids
    assert "save" in step_ids


def test_to_dict():
    d = TestPipeline.to_dict()
    assert d["name"] == "test-pipeline"
    assert d["version"] == "2.0"
    assert d["cost_budget"] == 5.0
    assert len(d["steps"]) == 3

    step_map = {s["id"]: s for s in d["steps"]}
    assert step_map["classify"]["type"] == "inference"
    assert step_map["classify"]["handler"] == "openai/chat"
    assert step_map["classify"]["config"]["model"] == "gpt-4o"
    assert step_map["process"]["dependencies"] == ["classify"]
    assert step_map["save"]["dependencies"] == ["process"]


def test_to_yaml():
    yaml_str = TestPipeline.to_yaml()
    parsed = yaml.safe_load(yaml_str)
    assert parsed["name"] == "test-pipeline"
    assert len(parsed["steps"]) == 3


def test_step_function_still_callable():
    pipeline = TestPipeline()
    result = pipeline.classify("test")
    assert result == "test"
    result2 = pipeline.process("data")
    assert result2 == {"result": "data"}


@workflow(name="cached-pipeline", version="1.0", cache_enabled=True, cache_similarity_threshold=0.9)
class CachedPipeline:

    @step(type="inference", handler="openai/chat")
    def generate(self, prompt: str) -> str:
        return prompt


def test_cache_config_in_yaml():
    d = CachedPipeline.to_dict()
    assert d["cache"]["enabled"] is True
    assert d["cache"]["similarity_threshold"] == 0.9


def test_step_with_cost_and_retry():

    @workflow(name="cost-test", version="1.0")
    class CostWorkflow:

        @step(
            type="inference",
            handler="openai/chat",
            cost_model={"estimated_cost_usd": 0.05, "max_cost_usd": 0.1},
            retry_policy={"max_attempts": 3, "backoff_factor": 2.0},
        )
        def expensive_step(self, data: str) -> str:
            return data

    d = CostWorkflow.to_dict()
    step_d = d["steps"][0]
    assert step_d["cost_model"]["estimated_cost_usd"] == 0.05
    assert step_d["retry_policy"]["max_attempts"] == 3
