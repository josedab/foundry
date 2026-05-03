/** HTTP client for the Foundry API. */

import {
  Workflow,
  Execution,
  StatsResponse,
  HealthResponse,
  ErrorResponse,
  StreamChunk,
  isTerminal,
} from "./models";

export interface ClientOptions {
  /** API key for authentication. */
  apiKey?: string;
  /** Request timeout in milliseconds. Default: 30000. */
  timeout?: number;
  /** Maximum number of retries on transient errors. Default: 3. */
  maxRetries?: number;
}

export class FoundryAPIError extends Error {
  constructor(
    public readonly statusCode: number,
    public readonly detail: string,
    public readonly requestId?: string,
  ) {
    super(`HTTP ${statusCode}: ${detail}`);
    this.name = "FoundryAPIError";
  }
}

export class FoundryClient {
  private readonly baseURL: string;
  private readonly headers: Record<string, string>;
  private readonly timeout: number;
  private readonly maxRetries: number;

  constructor(baseURL = "http://localhost:8080", options: ClientOptions = {}) {
    this.baseURL = baseURL.replace(/\/+$/, "");
    this.timeout = options.timeout ?? 30_000;
    this.maxRetries = options.maxRetries ?? 3;
    this.headers = { "Content-Type": "application/json" };
    if (options.apiKey) {
      this.headers["Authorization"] = `Bearer ${options.apiKey}`;
    }
  }

  // --- Workflows ---

  async createWorkflow(definition: string): Promise<Workflow> {
    return this.post<Workflow>("/workflows", { definition });
  }

  async getWorkflow(workflowId: string): Promise<Workflow> {
    return this.get<Workflow>(`/workflows/${workflowId}`);
  }

  async listWorkflows(
    limit = 100,
    offset = 0,
  ): Promise<Workflow[]> {
    return this.get<Workflow[]>(
      `/workflows?limit=${limit}&offset=${offset}`,
    );
  }

  async deleteWorkflow(workflowId: string): Promise<void> {
    await this.doDelete(`/workflows/${workflowId}`);
  }

  // --- Executions ---

  async runWorkflow(
    workflowId: string,
    input?: Record<string, unknown>,
  ): Promise<Execution> {
    const body: Record<string, unknown> = {};
    if (input) {
      body.input = input;
    }
    return this.post<Execution>(`/workflows/${workflowId}/run`, body);
  }

  async getExecution(executionId: string): Promise<Execution> {
    return this.get<Execution>(`/executions/${executionId}`);
  }

  async listExecutions(
    workflowId = "",
    limit = 100,
    offset = 0,
  ): Promise<Execution[]> {
    let path = `/executions?limit=${limit}&offset=${offset}`;
    if (workflowId) {
      path += `&workflow_id=${workflowId}`;
    }
    return this.get<Execution[]>(path);
  }

  async cancelExecution(executionId: string): Promise<void> {
    await this.post(`/executions/${executionId}/cancel`, {});
  }

  async suspendExecution(executionId: string): Promise<void> {
    await this.post(`/executions/${executionId}/suspend`, {});
  }

  async resumeExecution(executionId: string): Promise<void> {
    await this.post(`/executions/${executionId}/resume`, {});
  }

  async waitForCompletion(
    executionId: string,
    pollIntervalMs = 1000,
    timeoutMs = 300_000,
  ): Promise<Execution> {
    const start = Date.now();
    while (true) {
      const exec = await this.getExecution(executionId);
      if (isTerminal(exec.status)) {
        return exec;
      }
      if (Date.now() - start > timeoutMs) {
        throw new Error(
          `Execution ${executionId} did not complete within ${timeoutMs}ms`,
        );
      }
      await sleep(pollIntervalMs);
    }
  }

  // --- Health ---

  async health(): Promise<HealthResponse> {
    return this.get<HealthResponse>("/health");
  }

  async stats(): Promise<StatsResponse> {
    return this.get<StatsResponse>("/stats");
  }

  // --- Streaming ---

  /**
   * Stream real-time LLM output chunks for an execution via SSE.
   * Returns an async iterable of StreamChunk objects.
   */
  async *streamExecution(
    executionId: string,
    stepId?: string,
  ): AsyncGenerator<StreamChunk> {
    let path = `/executions/${executionId}/stream`;
    if (stepId) {
      path += `?step_id=${stepId}`;
    }
    const url = `${this.baseURL}/api/v1${path}`;
    const resp = await fetch(url, {
      headers: { ...this.headers },
    });
    if (!resp.ok || !resp.body) {
      throw new FoundryAPIError(resp.status, "stream failed");
    }
    const reader = resp.body.getReader();
    const decoder = new TextDecoder();
    let buffer = "";
    while (true) {
      const { done, value } = await reader.read();
      if (done) break;
      buffer += decoder.decode(value, { stream: true });
      const lines = buffer.split("\n");
      buffer = lines.pop() ?? "";
      for (const line of lines) {
        if (line.startsWith("data: ")) {
          try {
            yield JSON.parse(line.slice(6)) as StreamChunk;
          } catch {
            // skip malformed chunks
          }
        }
      }
    }
  }

  // --- Internal HTTP helpers ---

  private async post<T>(path: string, body: unknown): Promise<T> {
    return this.request<T>("POST", path, body);
  }

  private async get<T>(path: string): Promise<T> {
    return this.request<T>("GET", path);
  }

  private async doDelete(path: string): Promise<void> {
    await this.request<void>("DELETE", path);
  }

  private async request<T>(
    method: string,
    path: string,
    body?: unknown,
  ): Promise<T> {
    const url = `${this.baseURL}/api/v1${path}`;
    const controller = new AbortController();
    const timer = setTimeout(() => controller.abort(), this.timeout);

    let lastError: Error | undefined;
    for (let attempt = 0; attempt <= this.maxRetries; attempt++) {
      try {
        const init: RequestInit = {
          method,
          headers: { ...this.headers },
          signal: controller.signal,
        };
        if (body !== undefined) {
          init.body = JSON.stringify(body);
        }

        const resp = await fetch(url, init);
        clearTimeout(timer);

        if (resp.status >= 400) {
          const text = await resp.text();
          let detail = text;
          let requestId: string | undefined;
          try {
            const errBody: ErrorResponse = JSON.parse(text);
            detail = errBody.error || text;
            requestId = errBody.request_id;
          } catch {
            // use raw text
          }
          throw new FoundryAPIError(resp.status, detail, requestId);
        }

        if (resp.status === 204 || resp.headers.get("content-length") === "0") {
          return undefined as unknown as T;
        }

        return (await resp.json()) as T;
      } catch (err) {
        lastError = err as Error;
        if (
          err instanceof FoundryAPIError &&
          err.statusCode >= 400 &&
          err.statusCode < 500
        ) {
          throw err; // Don't retry client errors
        }
        if (attempt < this.maxRetries) {
          await sleep(Math.min(1000 * 2 ** attempt, 10_000));
          continue;
        }
      }
    }
    clearTimeout(timer);
    throw lastError ?? new Error("request failed");
  }
}

function sleep(ms: number): Promise<void> {
  return new Promise((resolve) => setTimeout(resolve, ms));
}
