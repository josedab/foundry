"""Tests for framework bridges."""

import json
from foundry_sdk.bridges import FoundryLangChainCallback, FoundryCrewAITool


def test_langchain_callback_metrics():
    cb = FoundryLangChainCallback(execution_id="exec-1")

    cb.on_llm_start({"name": "gpt-4o"}, ["prompt1"])
    cb.on_llm_end(type("Response", (), {"llm_output": {"token_usage": {"total_tokens": 100}}})())
    cb.on_tool_start({"name": "search"}, "query")
    cb.on_tool_end("result data")
    cb.on_chain_start({"name": "rag"}, {"input": "test"})
    cb.on_chain_end({"output": "result"})

    metrics = cb.get_metrics()
    assert metrics["total_calls"] == 6
    assert metrics["total_tokens"] == 100
    assert len(metrics["call_log"]) == 6


def test_langchain_callback_error():
    cb = FoundryLangChainCallback()
    cb.on_llm_error(ValueError("test error"))

    metrics = cb.get_metrics()
    assert metrics["call_log"][0]["type"] == "llm_error"
    assert "test error" in metrics["call_log"][0]["error"]


def test_crewai_tool_schema():
    tool = FoundryCrewAITool(
        name="rag_search",
        description="Search documents",
        workflow_id="wf-123",
    )

    schema = tool.tool_schema
    assert schema["name"] == "rag_search"
    assert schema["description"] == "Search documents"
    assert "input_text" in schema["parameters"]["properties"]


def test_crewai_tool_no_client():
    tool = FoundryCrewAITool(name="test", workflow_id="wf-1")
    result = tool.run("test input")
    parsed = json.loads(result)
    assert "error" in parsed
