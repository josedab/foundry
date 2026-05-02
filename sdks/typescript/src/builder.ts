/** Fluent workflow builder with YAML serialization. */

import { CostModel, RetryPolicy, Step } from "./models";

export class WorkflowBuilder {
  private name: string;
  private version: string;
  private _description = "";
  private _costBudget = 0;
  private _steps: StepDef[] = [];

  constructor(name: string, version = "1.0") {
    this.name = name;
    this.version = version;
  }

  description(desc: string): this {
    this._description = desc;
    return this;
  }

  costBudget(budget: number): this {
    this._costBudget = budget;
    return this;
  }

  addStep(
    id: string,
    stepName: string,
    opts: {
      type?: string;
      handler?: string;
      dependencies?: string[];
      config?: Record<string, unknown>;
      timeout?: string;
      costModel?: CostModel;
      retryPolicy?: RetryPolicy;
    } = {},
  ): this {
    this._steps.push({
      id,
      name: stepName,
      type: opts.type ?? "inference",
      handler: opts.handler ?? "",
      dependencies: opts.dependencies ?? [],
      config: opts.config ?? {},
      timeout: opts.timeout ?? "",
      cost_model: opts.costModel,
      retry_policy: opts.retryPolicy,
    });
    return this;
  }

  buildDict(): Record<string, unknown> {
    const wf: Record<string, unknown> = {
      name: this.name,
      version: this.version,
    };
    if (this._description) wf.description = this._description;
    if (this._costBudget > 0) wf.cost_budget = this._costBudget;

    wf.steps = this._steps.map((s) => {
      const step: Record<string, unknown> = {
        id: s.id,
        name: s.name,
        type: s.type,
        handler: s.handler,
      };
      if (s.dependencies.length > 0) step.dependencies = s.dependencies;
      if (Object.keys(s.config).length > 0) step.config = s.config;
      if (s.timeout) step.timeout = s.timeout;
      if (s.cost_model) {
        step.cost_model = {
          estimated_cost_usd: s.cost_model.estimated_cost_usd,
          max_cost_usd: s.cost_model.max_cost_usd,
        };
      }
      if (s.retry_policy) {
        step.retry_policy = {
          max_attempts: s.retry_policy.max_attempts,
          initial_interval: s.retry_policy.initial_interval,
          max_interval: s.retry_policy.max_interval,
          backoff_factor: s.retry_policy.backoff_factor,
        };
      }
      return step;
    });
    return wf;
  }

  /** Produces a YAML string (simple serializer, no external deps). */
  buildYaml(): string {
    return toYaml(this.buildDict());
  }
}

interface StepDef {
  id: string;
  name: string;
  type: string;
  handler: string;
  dependencies: string[];
  config: Record<string, unknown>;
  timeout: string;
  cost_model?: CostModel;
  retry_policy?: RetryPolicy;
}

/** Minimal YAML serializer (handles plain objects, arrays, strings, numbers). */
function toYaml(obj: unknown, indent = 0): string {
  const pad = "  ".repeat(indent);
  if (obj === null || obj === undefined) return "null\n";
  if (typeof obj === "string") {
    if (obj.includes("\n") || obj.includes(":") || obj.includes("#")) {
      return `"${obj.replace(/\\/g, "\\\\").replace(/"/g, '\\"')}"\n`;
    }
    return `${obj}\n`;
  }
  if (typeof obj === "number" || typeof obj === "boolean") return `${obj}\n`;
  if (Array.isArray(obj)) {
    if (obj.length === 0) return "[]\n";
    let result = "\n";
    for (const item of obj) {
      if (typeof item === "object" && item !== null && !Array.isArray(item)) {
        const entries = Object.entries(item);
        if (entries.length > 0) {
          const [firstKey, firstVal] = entries[0];
          result += `${pad}- ${firstKey}: ${toYaml(firstVal, indent + 2).trimStart()}`;
          for (let i = 1; i < entries.length; i++) {
            const [k, v] = entries[i];
            result += `${pad}  ${k}: ${toYaml(v, indent + 2).trimStart()}`;
          }
        }
      } else {
        result += `${pad}- ${toYaml(item, indent + 1).trimStart()}`;
      }
    }
    return result;
  }
  if (typeof obj === "object") {
    const entries = Object.entries(obj as Record<string, unknown>);
    if (entries.length === 0) return "{}\n";
    let result = "\n";
    for (const [key, val] of entries) {
      result += `${pad}${key}: ${toYaml(val, indent + 1).trimStart()}`;
    }
    return result;
  }
  return `${obj}\n`;
}
