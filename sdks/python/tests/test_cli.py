"""Tests for the Foundry CLI with mocked HTTP responses."""

import json
import os
import tempfile

import httpx
import respx
from click.testing import CliRunner

from foundry_sdk.cli import cli


SAMPLE_WORKFLOW = {
    "id": "wf-123",
    "name": "test-workflow",
    "version": "1.0",
    "description": "A test",
    "steps": [],
    "cost_budget": 10.0,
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
            "actual_cost": 0.25,
            "output": "hello",
            "error_message": "",
        }
    ],
}

COMPLETED_EXECUTION = {
    **SAMPLE_EXECUTION,
    "status": "completed",
    "steps": [
        {
            **SAMPLE_EXECUTION["steps"][0],
            "status": "completed",
        }
    ],
}


class TestDeployCommand:
    @respx.mock
    def test_deploy_success(self, tmp_path):
        wf_file = tmp_path / "workflow.yaml"
        wf_file.write_text("name: test-workflow\nversion: '1.0'\nsteps: []")
        respx.post("http://localhost:8080/api/v1/workflows").mock(
            return_value=httpx.Response(200, json=SAMPLE_WORKFLOW)
        )
        runner = CliRunner()
        result = runner.invoke(cli, ["deploy", str(wf_file)])
        assert result.exit_code == 0
        assert "Deployed workflow" in result.output
        assert "wf-123" in result.output

    @respx.mock
    def test_deploy_api_error(self, tmp_path):
        wf_file = tmp_path / "workflow.yaml"
        wf_file.write_text("name: test\nsteps: []")
        respx.post("http://localhost:8080/api/v1/workflows").mock(
            return_value=httpx.Response(
                400,
                json={"error": "invalid workflow"},
                headers={"content-type": "application/json"},
            )
        )
        runner = CliRunner()
        result = runner.invoke(cli, ["deploy", str(wf_file)])
        assert result.exit_code == 1
        assert "Error" in result.output

    def test_deploy_invalid_yaml(self, tmp_path):
        wf_file = tmp_path / "bad.yaml"
        wf_file.write_text("invalid: yaml: [broken")
        runner = CliRunner()
        result = runner.invoke(cli, ["deploy", str(wf_file)])
        assert result.exit_code == 1


class TestRunCommand:
    @respx.mock
    def test_run_success(self):
        respx.post("http://localhost:8080/api/v1/workflows/wf-123/run").mock(
            return_value=httpx.Response(200, json=SAMPLE_EXECUTION)
        )
        runner = CliRunner()
        result = runner.invoke(cli, ["run", "wf-123"])
        assert result.exit_code == 0
        assert "exec-456" in result.output

    @respx.mock
    def test_run_with_input(self):
        respx.post("http://localhost:8080/api/v1/workflows/wf-123/run").mock(
            return_value=httpx.Response(200, json=SAMPLE_EXECUTION)
        )
        runner = CliRunner()
        result = runner.invoke(cli, ["run", "wf-123", "--input", '{"key": "val"}'])
        assert result.exit_code == 0
        assert "exec-456" in result.output

    @respx.mock
    def test_run_with_wait(self):
        respx.post("http://localhost:8080/api/v1/workflows/wf-123/run").mock(
            return_value=httpx.Response(200, json=SAMPLE_EXECUTION)
        )
        respx.get("http://localhost:8080/api/v1/executions/exec-456").mock(
            return_value=httpx.Response(200, json=COMPLETED_EXECUTION)
        )
        runner = CliRunner()
        result = runner.invoke(cli, ["run", "wf-123", "--wait", "--timeout", "1"])
        assert result.exit_code == 0
        assert "completed" in result.output

    @respx.mock
    def test_run_api_error(self):
        respx.post("http://localhost:8080/api/v1/workflows/wf-123/run").mock(
            return_value=httpx.Response(
                404,
                json={"error": "workflow not found"},
                headers={"content-type": "application/json"},
            )
        )
        runner = CliRunner()
        result = runner.invoke(cli, ["run", "wf-123"])
        assert result.exit_code == 1
        assert "Error" in result.output


class TestStatusCommand:
    @respx.mock
    def test_status_success(self):
        respx.get("http://localhost:8080/api/v1/executions/exec-456").mock(
            return_value=httpx.Response(200, json=SAMPLE_EXECUTION)
        )
        runner = CliRunner()
        result = runner.invoke(cli, ["status", "exec-456"])
        assert result.exit_code == 0
        assert "exec-456" in result.output
        assert "running" in result.output

    @respx.mock
    def test_status_with_steps(self):
        respx.get("http://localhost:8080/api/v1/executions/exec-456").mock(
            return_value=httpx.Response(200, json=COMPLETED_EXECUTION)
        )
        runner = CliRunner()
        result = runner.invoke(cli, ["status", "exec-456"])
        assert result.exit_code == 0
        assert "step1" in result.output

    @respx.mock
    def test_status_api_error(self):
        respx.get("http://localhost:8080/api/v1/executions/bad-id").mock(
            return_value=httpx.Response(
                404,
                json={"error": "not found"},
                headers={"content-type": "application/json"},
            )
        )
        runner = CliRunner()
        result = runner.invoke(cli, ["status", "bad-id"])
        assert result.exit_code == 1


class TestLogsCommand:
    @respx.mock
    def test_logs_all_steps(self):
        respx.get("http://localhost:8080/api/v1/executions/exec-456").mock(
            return_value=httpx.Response(200, json=SAMPLE_EXECUTION)
        )
        runner = CliRunner()
        result = runner.invoke(cli, ["logs", "exec-456"])
        assert result.exit_code == 0
        assert "step1" in result.output

    @respx.mock
    def test_logs_filter_step(self):
        respx.get("http://localhost:8080/api/v1/executions/exec-456").mock(
            return_value=httpx.Response(200, json=SAMPLE_EXECUTION)
        )
        runner = CliRunner()
        result = runner.invoke(cli, ["logs", "exec-456", "--step", "step1"])
        assert result.exit_code == 0
        assert "step1" in result.output

    @respx.mock
    def test_logs_filter_nonexistent_step(self):
        respx.get("http://localhost:8080/api/v1/executions/exec-456").mock(
            return_value=httpx.Response(200, json=SAMPLE_EXECUTION)
        )
        runner = CliRunner()
        result = runner.invoke(cli, ["logs", "exec-456", "--step", "nonexistent"])
        assert result.exit_code == 0
        assert "step1" not in result.output


class TestListCommand:
    @respx.mock
    def test_list_workflows(self):
        respx.get("http://localhost:8080/api/v1/workflows").mock(
            return_value=httpx.Response(200, json=[SAMPLE_WORKFLOW])
        )
        runner = CliRunner()
        result = runner.invoke(cli, ["list", "--workflows"])
        assert result.exit_code == 0
        assert "wf-123" in result.output

    @respx.mock
    def test_list_executions(self):
        respx.get("http://localhost:8080/api/v1/executions").mock(
            return_value=httpx.Response(200, json=[SAMPLE_EXECUTION])
        )
        runner = CliRunner()
        result = runner.invoke(cli, ["list", "--executions"])
        assert result.exit_code == 0
        assert "exec-456" in result.output


class TestHealthCommand:
    @respx.mock
    def test_health_ok(self):
        respx.get("http://localhost:8080/api/v1/health").mock(
            return_value=httpx.Response(200, json={"status": "ok", "db": "connected"})
        )
        runner = CliRunner()
        result = runner.invoke(cli, ["health"])
        assert result.exit_code == 0
        assert "ok" in result.output

    @respx.mock
    def test_health_unreachable(self):
        respx.get("http://localhost:8080/api/v1/health").mock(
            side_effect=httpx.ConnectError("connection refused")
        )
        runner = CliRunner()
        result = runner.invoke(cli, ["health"])
        assert result.exit_code == 1
        assert "unreachable" in result.output


class TestCLIOptions:
    @respx.mock
    def test_custom_base_url(self):
        respx.get("http://custom:9090/api/v1/health").mock(
            return_value=httpx.Response(200, json={"status": "ok"})
        )
        runner = CliRunner()
        result = runner.invoke(cli, ["--base-url", "http://custom:9090", "health"])
        assert result.exit_code == 0
        assert "ok" in result.output
