"""Tests for the Foundry workflow builder."""

from foundry_sdk.builder import WorkflowBuilder


def test_builder_basic():
    yaml_str = (WorkflowBuilder("test-wf", version="1.0")
                .description("A test workflow")
                .cost_budget(10.0)
                .add_step("step1", "Step One", step_type="inference", handler="openai.chat",
                          config={"model": "gpt-4o"})
                .add_step("step2", "Step Two", step_type="cpu", handler="transform",
                          dependencies=["step1"])
                .build_yaml())
    assert "test-wf" in yaml_str
    assert "step1" in yaml_str
    assert "step2" in yaml_str
    assert "openai.chat" in yaml_str


def test_builder_dict():
    d = (WorkflowBuilder("test", version="2.0")
         .add_step("s1", "S1", handler="h1")
         .build_dict())
    assert d["name"] == "test"
    assert d["version"] == "2.0"
    assert len(d["steps"]) == 1
    assert d["steps"][0]["id"] == "s1"
