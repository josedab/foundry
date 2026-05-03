/** Data models for the Foundry SDK. */

export interface CostModel {
  estimated_cost_usd: number;
  max_cost_usd: number;
  cost_per_token?: number;
  model?: string;
}

export interface RetryPolicy {
  max_attempts: number;
  initial_interval: string;
  max_interval: string;
  backoff_factor: number;
}

export interface Step {
  id: string;
  name: string;
  type: string;
  handler: string;
  dependencies?: string[];
  config?: Record<string, unknown>;
  timeout?: string;
  cost_model?: CostModel;
  retry_policy?: RetryPolicy;
}

export interface Workflow {
  id: string;
  name: string;
  version: string;
  description: string;
  steps: Step[];
  cost_budget: number;
  created_at: string;
  updated_at: string;
}

export interface StepExecution {
  id: string;
  execution_id: string;
  step_id: string;
  status: string;
  attempt: number;
  actual_cost: number;
  input?: unknown;
  output?: unknown;
  error_message: string;
  started_at: string;
  completed_at: string;
}

export interface Execution {
  id: string;
  workflow_id: string;
  status: string;
  total_cost: number;
  cost_budget: number;
  input?: unknown;
  output?: unknown;
  steps: StepExecution[];
  started_at: string;
  completed_at: string;
  created_at: string;
  updated_at: string;
}

export type ExecutionStatus =
  | "pending"
  | "running"
  | "suspended"
  | "completed"
  | "failed"
  | "cancelled";

const TERMINAL_STATUSES: ExecutionStatus[] = [
  "completed",
  "failed",
  "cancelled",
];

export function isTerminal(status: string): boolean {
  return TERMINAL_STATUSES.includes(status as ExecutionStatus);
}

export interface StatsResponse {
  workflows: number;
  executions: number;
}

export interface HealthResponse {
  status: string;
  service: string;
  db: string;
}

export interface ErrorResponse {
  error: string;
  code: string;
  request_id?: string;
}

export type StreamChunkType = "token" | "done" | "error" | "metadata";

export interface StreamChunk {
  id: string;
  execution_id: string;
  step_id: string;
  type: StreamChunkType;
  content: string;
  model?: string;
  provider?: string;
  token_index: number;
  finish_reason?: string;
  cost_usd?: number;
  metadata?: unknown;
  timestamp: string;
}
