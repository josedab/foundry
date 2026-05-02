import { WorkflowBuilder } from "../src/builder";
import { isTerminal } from "../src/models";

describe("WorkflowBuilder", () => {
  it("builds a workflow dict with steps", () => {
    const builder = new WorkflowBuilder("test-workflow", "1.0")
      .description("A test workflow")
      .costBudget(5.0)
      .addStep("classify", "Classify Input", {
        type: "inference",
        handler: "openai.chat",
        config: { model: "gpt-4o", prompt: "Classify this" },
      })
      .addStep("process", "Process Result", {
        type: "cpu",
        handler: "data.transform",
        dependencies: ["classify"],
      });

    const dict = builder.buildDict();
    expect(dict.name).toBe("test-workflow");
    expect(dict.version).toBe("1.0");
    expect(dict.description).toBe("A test workflow");
    expect(dict.cost_budget).toBe(5.0);
    expect(Array.isArray(dict.steps)).toBe(true);
    const steps = dict.steps as Record<string, unknown>[];
    expect(steps).toHaveLength(2);
    expect(steps[0].id).toBe("classify");
    expect(steps[1].dependencies).toEqual(["classify"]);
  });

  it("produces YAML output", () => {
    const builder = new WorkflowBuilder("simple", "2.0")
      .addStep("step1", "Step One", { handler: "noop" });

    const yaml = builder.buildYaml();
    expect(yaml).toContain("name: simple");
    expect(yaml).toContain("version: 2.0");
    expect(yaml).toContain("id: step1");
  });

  it("handles empty steps", () => {
    const builder = new WorkflowBuilder("empty");
    const dict = builder.buildDict();
    expect(dict.steps).toEqual([]);
  });
});

describe("isTerminal", () => {
  it("returns true for terminal statuses", () => {
    expect(isTerminal("completed")).toBe(true);
    expect(isTerminal("failed")).toBe(true);
    expect(isTerminal("cancelled")).toBe(true);
  });

  it("returns false for non-terminal statuses", () => {
    expect(isTerminal("pending")).toBe(false);
    expect(isTerminal("running")).toBe(false);
    expect(isTerminal("suspended")).toBe(false);
  });
});
