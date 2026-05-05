"""Framework bridges for integrating Foundry with LangChain and CrewAI.

Provides callback handlers and tool wrappers that connect Foundry's workflow
engine with popular AI orchestration frameworks.
"""

from __future__ import annotations

import json
from dataclasses import dataclass, field
from typing import Any, Optional


@dataclass
class FoundryLangChainCallback:
    """LangChain callback handler that reports execution data to Foundry.

    Tracks LLM calls, tool invocations, and chain executions,
    forwarding metrics and traces to a Foundry execution context.

    Usage:
        from foundry_sdk.bridges import FoundryLangChainCallback

        callback = FoundryLangChainCallback(
            client=foundry_client,
            execution_id="exec-123",
        )
        # Pass to LangChain as a callback
        chain.invoke(input, config={"callbacks": [callback]})
    """
    client: Any = None
    execution_id: str = ""
    step_id: str = ""
    _calls: list[dict[str, Any]] = field(default_factory=list)
    _total_tokens: int = 0
    _total_cost: float = 0.0

    def on_llm_start(self, serialized: dict[str, Any], prompts: list[str], **kwargs: Any) -> None:
        """Called when an LLM call starts."""
        self._calls.append({
            "type": "llm_start",
            "model": serialized.get("name", "unknown"),
            "prompts": len(prompts),
        })

    def on_llm_end(self, response: Any, **kwargs: Any) -> None:
        """Called when an LLM call ends."""
        token_usage = {}
        if hasattr(response, "llm_output") and response.llm_output:
            token_usage = response.llm_output.get("token_usage", {})

        tokens = token_usage.get("total_tokens", 0)
        self._total_tokens += tokens
        self._calls.append({
            "type": "llm_end",
            "tokens": tokens,
        })

    def on_llm_error(self, error: Exception, **kwargs: Any) -> None:
        """Called when an LLM call errors."""
        self._calls.append({
            "type": "llm_error",
            "error": str(error),
        })

    def on_tool_start(self, serialized: dict[str, Any], input_str: str, **kwargs: Any) -> None:
        """Called when a tool invocation starts."""
        self._calls.append({
            "type": "tool_start",
            "tool": serialized.get("name", "unknown"),
        })

    def on_tool_end(self, output: str, **kwargs: Any) -> None:
        """Called when a tool invocation ends."""
        self._calls.append({
            "type": "tool_end",
            "output_length": len(output),
        })

    def on_chain_start(self, serialized: dict[str, Any], inputs: dict[str, Any], **kwargs: Any) -> None:
        """Called when a chain starts."""
        self._calls.append({
            "type": "chain_start",
            "chain": serialized.get("name", "unknown"),
        })

    def on_chain_end(self, outputs: dict[str, Any], **kwargs: Any) -> None:
        """Called when a chain ends."""
        self._calls.append({
            "type": "chain_end",
        })

    def get_metrics(self) -> dict[str, Any]:
        """Return aggregated metrics from the callback."""
        return {
            "total_calls": len(self._calls),
            "total_tokens": self._total_tokens,
            "total_cost": self._total_cost,
            "call_log": self._calls,
        }


@dataclass
class FoundryCrewAITool:
    """CrewAI tool wrapper that executes a Foundry workflow as a tool.

    Usage:
        from foundry_sdk.bridges import FoundryCrewAITool

        tool = FoundryCrewAITool(
            client=foundry_client,
            workflow_id="wf-123",
            name="rag_search",
            description="Search documents using RAG pipeline",
        )
        # Use in a CrewAI agent
        agent = Agent(tools=[tool])
    """
    client: Any = None
    workflow_id: str = ""
    name: str = ""
    description: str = ""
    timeout: float = 120.0

    def run(self, input_text: str) -> str:
        """Execute the Foundry workflow with the given input."""
        if not self.client or not self.workflow_id:
            return json.dumps({"error": "Foundry client or workflow_id not configured"})

        try:
            input_data = {"input": input_text}
            try:
                parsed = json.loads(input_text)
                if isinstance(parsed, dict):
                    input_data = parsed
            except (json.JSONDecodeError, TypeError):
                pass

            execution = self.client.run_workflow(self.workflow_id, input_data)
            result = self.client.wait_for_completion(
                execution.id,
                timeout=self.timeout,
            )

            if result.output:
                if isinstance(result.output, str):
                    return result.output
                return json.dumps(result.output)
            return json.dumps({
                "status": result.status,
                "execution_id": result.id,
                "total_cost": result.total_cost,
            })

        except Exception as e:
            return json.dumps({"error": str(e)})

    @property
    def tool_schema(self) -> dict[str, Any]:
        """Return the tool schema for framework registration."""
        return {
            "name": self.name,
            "description": self.description,
            "parameters": {
                "type": "object",
                "properties": {
                    "input_text": {
                        "type": "string",
                        "description": "Input text for the workflow",
                    }
                },
                "required": ["input_text"],
            },
        }


@dataclass
class FoundryStreamingBridge:
    """Bridge for streaming Foundry execution output to framework consumers.

    Provides async iteration over SSE events from a Foundry execution,
    suitable for use with streaming-aware frameworks.
    """
    client: Any = None
    execution_id: str = ""
    step_id: Optional[str] = None

    def stream(self) -> Any:
        """Return a synchronous iterator of execution output chunks."""
        if not self.client or not self.execution_id:
            return iter([])
        return self.client.stream_execution(
            self.execution_id,
            step_id=self.step_id,
        )

    async def astream(self) -> Any:
        """Return an async iterator of execution output chunks."""
        if not self.client or not self.execution_id:
            return
        async for chunk in self.client.stream_execution(
            self.execution_id,
            step_id=self.step_id,
        ):
            yield chunk
