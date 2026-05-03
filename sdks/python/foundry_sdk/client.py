"""HTTP client for the Foundry API."""

from __future__ import annotations

import asyncio
import time
from typing import Any, Optional

import httpx

from foundry_sdk.models import Execution, Workflow


class FoundryClient:
    """Synchronous and async client for the Foundry REST API.

    Usage:
        client = FoundryClient("http://localhost:8080")
        wf = client.create_workflow(yaml_definition)
        exec = client.run_workflow(wf.id)
        result = client.wait_for_completion(exec.id)
    """

    def __init__(
        self,
        base_url: str = "http://localhost:8080",
        api_key: Optional[str] = None,
        timeout: float = 30.0,
        max_retries: int = 3,
    ):
        self.base_url = base_url.rstrip("/")
        self.api_key = api_key
        self.timeout = timeout
        self.max_retries = max_retries
        self._headers = {"Content-Type": "application/json"}
        if api_key:
            self._headers["Authorization"] = f"Bearer {api_key}"

        transport = httpx.HTTPTransport(retries=max_retries)
        self._client = httpx.Client(
            base_url=f"{self.base_url}/api/v1",
            headers=self._headers,
            timeout=timeout,
            transport=transport,
        )

    def close(self) -> None:
        self._client.close()

    def __enter__(self) -> FoundryClient:
        return self

    def __exit__(self, *args: Any) -> None:
        self.close()

    def _raise_for_status(self, resp: httpx.Response) -> None:
        if resp.status_code >= 400:
            detail = resp.json().get("error", resp.text) if resp.headers.get("content-type", "").startswith("application/json") else resp.text
            raise FoundryAPIError(resp.status_code, str(detail))

    # --- Workflows ---

    def create_workflow(self, definition: str) -> Workflow:
        resp = self._client.post("/workflows", json={"definition": definition})
        self._raise_for_status(resp)
        return Workflow.from_dict(resp.json())

    def get_workflow(self, workflow_id: str) -> Workflow:
        resp = self._client.get(f"/workflows/{workflow_id}")
        self._raise_for_status(resp)
        return Workflow.from_dict(resp.json())

    def list_workflows(self, limit: int = 100, offset: int = 0) -> list[Workflow]:
        resp = self._client.get("/workflows", params={"limit": limit, "offset": offset})
        self._raise_for_status(resp)
        return [Workflow.from_dict(w) for w in resp.json()]

    def delete_workflow(self, workflow_id: str) -> None:
        resp = self._client.delete(f"/workflows/{workflow_id}")
        self._raise_for_status(resp)

    # --- Executions ---

    def run_workflow(self, workflow_id: str, input_data: Optional[dict[str, Any]] = None) -> Execution:
        body: dict[str, Any] = {}
        if input_data:
            body["input"] = input_data
        resp = self._client.post(f"/workflows/{workflow_id}/run", json=body)
        self._raise_for_status(resp)
        return Execution.from_dict(resp.json())

    def get_execution(self, execution_id: str) -> Execution:
        resp = self._client.get(f"/executions/{execution_id}")
        self._raise_for_status(resp)
        return Execution.from_dict(resp.json())

    def list_executions(self, workflow_id: str = "", limit: int = 100, offset: int = 0) -> list[Execution]:
        params: dict[str, Any] = {"limit": limit, "offset": offset}
        if workflow_id:
            params["workflow_id"] = workflow_id
        resp = self._client.get("/executions", params=params)
        self._raise_for_status(resp)
        return [Execution.from_dict(e) for e in resp.json()]

    def cancel_execution(self, execution_id: str) -> None:
        resp = self._client.post(f"/executions/{execution_id}/cancel")
        self._raise_for_status(resp)

    def suspend_execution(self, execution_id: str) -> None:
        resp = self._client.post(f"/executions/{execution_id}/suspend")
        self._raise_for_status(resp)

    def resume_execution(self, execution_id: str) -> None:
        resp = self._client.post(f"/executions/{execution_id}/resume")
        self._raise_for_status(resp)

    def wait_for_completion(
        self,
        execution_id: str,
        poll_interval: float = 1.0,
        timeout: float = 300.0,
    ) -> Execution:
        """Poll until execution reaches a terminal state."""
        start = time.time()
        while True:
            exec_result = self.get_execution(execution_id)
            if exec_result.is_terminal:
                return exec_result
            if time.time() - start > timeout:
                raise TimeoutError(f"Execution {execution_id} did not complete within {timeout}s")
            time.sleep(poll_interval)

    # --- Health ---

    def health(self) -> dict[str, str]:
        resp = self._client.get("/health")
        self._raise_for_status(resp)
        return resp.json()

    def stats(self) -> dict[str, Any]:
        resp = self._client.get("/stats")
        self._raise_for_status(resp)
        return resp.json()

    # --- Streaming ---

    def stream_execution(
        self,
        execution_id: str,
        step_id: Optional[str] = None,
    ) -> "Iterator[dict[str, Any]]":
        """Stream real-time LLM output chunks for an execution via SSE."""
        import json as _json

        params: dict[str, str] = {}
        if step_id:
            params["step_id"] = step_id
        url = f"/executions/{execution_id}/stream"
        with self._client.stream("GET", url, params=params, timeout=None) as resp:
            self._raise_for_status(resp)
            for line in resp.iter_lines():
                if line.startswith("data: "):
                    try:
                        yield _json.loads(line[6:])
                    except _json.JSONDecodeError:
                        continue


class AsyncFoundryClient:
    """Async client for the Foundry REST API."""

    def __init__(
        self,
        base_url: str = "http://localhost:8080",
        api_key: Optional[str] = None,
        timeout: float = 30.0,
    ):
        self.base_url = base_url.rstrip("/")
        headers = {"Content-Type": "application/json"}
        if api_key:
            headers["Authorization"] = f"Bearer {api_key}"

        self._client = httpx.AsyncClient(
            base_url=f"{self.base_url}/api/v1",
            headers=headers,
            timeout=timeout,
        )

    async def close(self) -> None:
        await self._client.aclose()

    async def __aenter__(self) -> AsyncFoundryClient:
        return self

    async def __aexit__(self, *args: Any) -> None:
        await self.close()

    def _raise_for_status(self, resp: httpx.Response) -> None:
        if resp.status_code >= 400:
            detail = resp.json().get("error", resp.text) if resp.headers.get("content-type", "").startswith("application/json") else resp.text
            raise FoundryAPIError(resp.status_code, str(detail))

    async def create_workflow(self, definition: str) -> Workflow:
        resp = await self._client.post("/workflows", json={"definition": definition})
        self._raise_for_status(resp)
        return Workflow.from_dict(resp.json())

    async def get_workflow(self, workflow_id: str) -> Workflow:
        resp = await self._client.get(f"/workflows/{workflow_id}")
        self._raise_for_status(resp)
        return Workflow.from_dict(resp.json())

    async def list_workflows(self, limit: int = 100, offset: int = 0) -> list[Workflow]:
        resp = await self._client.get("/workflows", params={"limit": limit, "offset": offset})
        self._raise_for_status(resp)
        return [Workflow.from_dict(w) for w in resp.json()]

    async def delete_workflow(self, workflow_id: str) -> None:
        resp = await self._client.delete(f"/workflows/{workflow_id}")
        self._raise_for_status(resp)

    async def run_workflow(self, workflow_id: str, input_data: Optional[dict[str, Any]] = None) -> Execution:
        body: dict[str, Any] = {}
        if input_data:
            body["input"] = input_data
        resp = await self._client.post(f"/workflows/{workflow_id}/run", json=body)
        self._raise_for_status(resp)
        return Execution.from_dict(resp.json())

    async def get_execution(self, execution_id: str) -> Execution:
        resp = await self._client.get(f"/executions/{execution_id}")
        self._raise_for_status(resp)
        return Execution.from_dict(resp.json())

    async def list_executions(self, workflow_id: str = "", limit: int = 100, offset: int = 0) -> list[Execution]:
        params: dict[str, Any] = {"limit": limit, "offset": offset}
        if workflow_id:
            params["workflow_id"] = workflow_id
        resp = await self._client.get("/executions", params=params)
        self._raise_for_status(resp)
        return [Execution.from_dict(e) for e in resp.json()]

    async def wait_for_completion(
        self,
        execution_id: str,
        poll_interval: float = 1.0,
        timeout: float = 300.0,
    ) -> Execution:
        start = time.time()
        while True:
            exec_result = await self.get_execution(execution_id)
            if exec_result.is_terminal:
                return exec_result
            if time.time() - start > timeout:
                raise TimeoutError(f"Execution {execution_id} did not complete within {timeout}s")
            await asyncio.sleep(poll_interval)

    async def cancel_execution(self, execution_id: str) -> None:
        resp = await self._client.post(f"/executions/{execution_id}/cancel")
        self._raise_for_status(resp)

    async def suspend_execution(self, execution_id: str) -> None:
        resp = await self._client.post(f"/executions/{execution_id}/suspend")
        self._raise_for_status(resp)

    async def resume_execution(self, execution_id: str) -> None:
        resp = await self._client.post(f"/executions/{execution_id}/resume")
        self._raise_for_status(resp)

    async def health(self) -> dict[str, str]:
        resp = await self._client.get("/health")
        self._raise_for_status(resp)
        return resp.json()

    async def stats(self) -> dict[str, Any]:
        resp = await self._client.get("/stats")
        self._raise_for_status(resp)
        return resp.json()

    async def stream_execution(
        self,
        execution_id: str,
        step_id: Optional[str] = None,
    ) -> "AsyncIterator[dict[str, Any]]":
        """Stream real-time LLM output chunks via SSE (async)."""
        import json as _json

        params: dict[str, str] = {}
        if step_id:
            params["step_id"] = step_id
        url = f"/executions/{execution_id}/stream"
        async with self._client.stream("GET", url, params=params, timeout=None) as resp:
            self._raise_for_status(resp)
            async for line in resp.aiter_lines():
                if line.startswith("data: "):
                    try:
                        yield _json.loads(line[6:])
                    except _json.JSONDecodeError:
                        continue


class FoundryAPIError(Exception):
    """Raised when the Foundry API returns an error."""

    def __init__(self, status_code: int, message: str):
        self.status_code = status_code
        self.message = message
        super().__init__(f"HTTP {status_code}: {message}")
