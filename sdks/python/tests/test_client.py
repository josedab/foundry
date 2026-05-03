"""Tests for the Foundry SDK client with mocked HTTP responses."""

import pytest
import httpx
import respx

from foundry_sdk.client import FoundryClient, AsyncFoundryClient, FoundryAPIError


SAMPLE_WORKFLOW = {
    "id": "wf-123",
    "name": "test-workflow",
    "version": "1.0",
    "description": "A test workflow",
    "steps": [
        {
            "id": "step1",
            "name": "Step One",
            "type": "inference",
            "handler": "openai.chat",
        }
    ],
    "cost_budget": 10.0,
    "created_at": "2025-01-01T00:00:00Z",
    "updated_at": "2025-01-01T00:00:00Z",
}

SAMPLE_EXECUTION = {
    "id": "exec-456",
    "workflow_id": "wf-123",
    "status": "running",
    "total_cost": 0.5,
    "cost_budget": 10.0,
    "steps": [
        {
            "id": "se-1",
            "execution_id": "exec-456",
            "step_id": "step1",
            "status": "completed",
            "attempt": 1,
            "actual_cost": 0.5,
        }
    ],
    "created_at": "2025-01-01T00:00:00Z",
}

COMPLETED_EXECUTION = {**SAMPLE_EXECUTION, "status": "completed"}


class TestFoundryClient:
    """Tests for the synchronous FoundryClient."""

    def _make_client(self) -> FoundryClient:
        return FoundryClient(base_url="http://test-server:8080", api_key="test-key")

    # --- Workflow CRUD ---

    @respx.mock
    def test_create_workflow(self):
        respx.post("http://test-server:8080/api/v1/workflows").mock(
            return_value=httpx.Response(200, json=SAMPLE_WORKFLOW)
        )
        client = self._make_client()
        wf = client.create_workflow("name: test")
        assert wf.id == "wf-123"
        assert wf.name == "test-workflow"
        client.close()

    @respx.mock
    def test_get_workflow(self):
        respx.get("http://test-server:8080/api/v1/workflows/wf-123").mock(
            return_value=httpx.Response(200, json=SAMPLE_WORKFLOW)
        )
        client = self._make_client()
        wf = client.get_workflow("wf-123")
        assert wf.id == "wf-123"
        assert len(wf.steps) == 1
        client.close()

    @respx.mock
    def test_list_workflows(self):
        respx.get("http://test-server:8080/api/v1/workflows").mock(
            return_value=httpx.Response(200, json=[SAMPLE_WORKFLOW])
        )
        client = self._make_client()
        workflows = client.list_workflows(limit=10)
        assert len(workflows) == 1
        assert workflows[0].name == "test-workflow"
        client.close()

    @respx.mock
    def test_delete_workflow(self):
        respx.delete("http://test-server:8080/api/v1/workflows/wf-123").mock(
            return_value=httpx.Response(204)
        )
        client = self._make_client()
        client.delete_workflow("wf-123")  # should not raise
        client.close()

    # --- Execution CRUD ---

    @respx.mock
    def test_run_workflow(self):
        respx.post("http://test-server:8080/api/v1/workflows/wf-123/run").mock(
            return_value=httpx.Response(200, json=SAMPLE_EXECUTION)
        )
        client = self._make_client()
        ex = client.run_workflow("wf-123", input_data={"key": "value"})
        assert ex.id == "exec-456"
        assert ex.status == "running"
        client.close()

    @respx.mock
    def test_get_execution(self):
        respx.get("http://test-server:8080/api/v1/executions/exec-456").mock(
            return_value=httpx.Response(200, json=SAMPLE_EXECUTION)
        )
        client = self._make_client()
        ex = client.get_execution("exec-456")
        assert ex.workflow_id == "wf-123"
        assert len(ex.steps) == 1
        assert ex.steps[0].actual_cost == 0.5
        client.close()

    @respx.mock
    def test_list_executions(self):
        respx.get("http://test-server:8080/api/v1/executions").mock(
            return_value=httpx.Response(200, json=[SAMPLE_EXECUTION])
        )
        client = self._make_client()
        execs = client.list_executions(limit=50)
        assert len(execs) == 1
        client.close()

    @respx.mock
    def test_cancel_execution(self):
        respx.post("http://test-server:8080/api/v1/executions/exec-456/cancel").mock(
            return_value=httpx.Response(200)
        )
        client = self._make_client()
        client.cancel_execution("exec-456")
        client.close()

    @respx.mock
    def test_suspend_execution(self):
        respx.post("http://test-server:8080/api/v1/executions/exec-456/suspend").mock(
            return_value=httpx.Response(200)
        )
        client = self._make_client()
        client.suspend_execution("exec-456")
        client.close()

    @respx.mock
    def test_resume_execution(self):
        respx.post("http://test-server:8080/api/v1/executions/exec-456/resume").mock(
            return_value=httpx.Response(200)
        )
        client = self._make_client()
        client.resume_execution("exec-456")
        client.close()

    # --- Wait for completion ---

    @respx.mock
    def test_wait_for_completion(self):
        respx.get("http://test-server:8080/api/v1/executions/exec-456").mock(
            return_value=httpx.Response(200, json=COMPLETED_EXECUTION)
        )
        client = self._make_client()
        ex = client.wait_for_completion("exec-456", poll_interval=0.01, timeout=1.0)
        assert ex.status == "completed"
        assert ex.is_terminal
        client.close()

    @respx.mock
    def test_wait_for_completion_timeout(self):
        respx.get("http://test-server:8080/api/v1/executions/exec-456").mock(
            return_value=httpx.Response(200, json=SAMPLE_EXECUTION)
        )
        client = self._make_client()
        with pytest.raises(TimeoutError):
            client.wait_for_completion("exec-456", poll_interval=0.01, timeout=0.05)
        client.close()

    # --- Health & Stats ---

    @respx.mock
    def test_health(self):
        respx.get("http://test-server:8080/api/v1/health").mock(
            return_value=httpx.Response(200, json={"status": "ok", "db": "connected"})
        )
        client = self._make_client()
        result = client.health()
        assert result["status"] == "ok"
        client.close()

    @respx.mock
    def test_stats(self):
        respx.get("http://test-server:8080/api/v1/stats").mock(
            return_value=httpx.Response(200, json={"executions": 42})
        )
        client = self._make_client()
        result = client.stats()
        assert result["executions"] == 42
        client.close()

    # --- Error handling ---

    @respx.mock
    def test_api_error_json(self):
        respx.get("http://test-server:8080/api/v1/workflows/bad-id").mock(
            return_value=httpx.Response(
                404,
                json={"error": "workflow not found"},
                headers={"content-type": "application/json"},
            )
        )
        client = self._make_client()
        with pytest.raises(FoundryAPIError) as exc_info:
            client.get_workflow("bad-id")
        assert exc_info.value.status_code == 404
        assert "workflow not found" in exc_info.value.message
        client.close()

    @respx.mock
    def test_api_error_text(self):
        respx.get("http://test-server:8080/api/v1/workflows/bad-id").mock(
            return_value=httpx.Response(
                500,
                text="internal server error",
                headers={"content-type": "text/plain"},
            )
        )
        client = self._make_client()
        with pytest.raises(FoundryAPIError) as exc_info:
            client.get_workflow("bad-id")
        assert exc_info.value.status_code == 500
        client.close()

    # --- Context manager ---

    @respx.mock
    def test_context_manager(self):
        respx.get("http://test-server:8080/api/v1/health").mock(
            return_value=httpx.Response(200, json={"status": "ok"})
        )
        with FoundryClient(base_url="http://test-server:8080") as client:
            result = client.health()
            assert result["status"] == "ok"

    # --- Auth header ---

    @respx.mock
    def test_auth_header_set(self):
        route = respx.get("http://test-server:8080/api/v1/health").mock(
            return_value=httpx.Response(200, json={"status": "ok"})
        )
        client = self._make_client()
        client.health()
        assert route.calls[0].request.headers["authorization"] == "Bearer test-key"
        client.close()

    def test_no_auth_header_without_key(self):
        client = FoundryClient(base_url="http://test-server:8080")
        assert "Authorization" not in client._headers
        client.close()


class TestAsyncFoundryClient:
    """Tests for the async client."""

    def _make_client(self) -> AsyncFoundryClient:
        return AsyncFoundryClient(base_url="http://test-server:8080", api_key="test-key")

    @respx.mock
    @pytest.mark.asyncio
    async def test_create_workflow(self):
        respx.post("http://test-server:8080/api/v1/workflows").mock(
            return_value=httpx.Response(200, json=SAMPLE_WORKFLOW)
        )
        client = self._make_client()
        wf = await client.create_workflow("name: test")
        assert wf.id == "wf-123"
        await client.close()

    @respx.mock
    @pytest.mark.asyncio
    async def test_get_workflow(self):
        respx.get("http://test-server:8080/api/v1/workflows/wf-123").mock(
            return_value=httpx.Response(200, json=SAMPLE_WORKFLOW)
        )
        client = self._make_client()
        wf = await client.get_workflow("wf-123")
        assert wf.name == "test-workflow"
        await client.close()

    @respx.mock
    @pytest.mark.asyncio
    async def test_run_workflow(self):
        respx.post("http://test-server:8080/api/v1/workflows/wf-123/run").mock(
            return_value=httpx.Response(200, json=SAMPLE_EXECUTION)
        )
        client = self._make_client()
        ex = await client.run_workflow("wf-123")
        assert ex.id == "exec-456"
        await client.close()

    @respx.mock
    @pytest.mark.asyncio
    async def test_get_execution(self):
        respx.get("http://test-server:8080/api/v1/executions/exec-456").mock(
            return_value=httpx.Response(200, json=SAMPLE_EXECUTION)
        )
        client = self._make_client()
        ex = await client.get_execution("exec-456")
        assert ex.workflow_id == "wf-123"
        await client.close()

    @respx.mock
    @pytest.mark.asyncio
    async def test_wait_for_completion(self):
        respx.get("http://test-server:8080/api/v1/executions/exec-456").mock(
            return_value=httpx.Response(200, json=COMPLETED_EXECUTION)
        )
        client = self._make_client()
        ex = await client.wait_for_completion("exec-456", poll_interval=0.01, timeout=1.0)
        assert ex.is_terminal
        await client.close()

    @respx.mock
    @pytest.mark.asyncio
    async def test_cancel_execution(self):
        respx.post("http://test-server:8080/api/v1/executions/exec-456/cancel").mock(
            return_value=httpx.Response(200)
        )
        client = self._make_client()
        await client.cancel_execution("exec-456")
        await client.close()

    @respx.mock
    @pytest.mark.asyncio
    async def test_api_error(self):
        respx.get("http://test-server:8080/api/v1/workflows/bad").mock(
            return_value=httpx.Response(
                404,
                json={"error": "not found"},
                headers={"content-type": "application/json"},
            )
        )
        client = self._make_client()
        with pytest.raises(FoundryAPIError):
            await client.get_workflow("bad")
        await client.close()

    @respx.mock
    @pytest.mark.asyncio
    async def test_async_context_manager(self):
        respx.post("http://test-server:8080/api/v1/workflows").mock(
            return_value=httpx.Response(200, json=SAMPLE_WORKFLOW)
        )
        async with AsyncFoundryClient(base_url="http://test-server:8080") as client:
            wf = await client.create_workflow("name: test")
            assert wf.id == "wf-123"
