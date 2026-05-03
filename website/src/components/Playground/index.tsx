import React, { useState, useCallback, useMemo } from 'react';
import styles from './Playground.module.css';

const DEFAULT_WORKFLOW = `name: hello-world
version: "1.0"
description: A simple greeting workflow
cost_budget: 1.00

steps:
  - id: classify
    name: Classify Input
    type: inference
    handler: openai.chat
    config:
      model: gpt-4o-mini
      system_prompt: "Classify the user's intent."
      temperature: 0.3
    cost_model:
      estimated_cost_usd: 0.005
      max_cost_usd: 0.05
    timeout: 15s

  - id: respond
    name: Generate Response
    type: inference
    handler: openai.chat
    dependencies:
      - classify
    config:
      model: gpt-4o
      system_prompt: "Generate a helpful response."
      temperature: 0.7
    cost_model:
      estimated_cost_usd: 0.02
      max_cost_usd: 0.20
    timeout: 30s
`;

interface Step {
  id: string;
  name?: string;
  type: string;
  handler: string;
  dependencies?: string[];
  cost_model?: { estimated_cost_usd?: number; max_cost_usd?: number };
  timeout?: string;
}

interface Workflow {
  name: string;
  version?: string;
  description?: string;
  cost_budget?: number;
  steps: Step[];
}

interface ValidationResult {
  valid: boolean;
  errors: string[];
  warnings: string[];
}

interface SimulationResult {
  status: 'success' | 'error';
  totalCost: number;
  totalDuration: number;
  steps: { id: string; status: string; cost: number; duration: number }[];
}

function parseYAML(text: string): Workflow | null {
  try {
    // Simple YAML parser for workflow structure
    const lines = text.split('\n');
    const wf: Workflow = { name: '', steps: [] };
    let currentStep: Step | null = null;
    let currentSection = '';
    let inSteps = false;
    let inConfig = false;
    let inCostModel = false;
    let indent = 0;

    for (const line of lines) {
      const trimmed = line.trim();
      if (!trimmed || trimmed.startsWith('#')) continue;

      const lineIndent = line.search(/\S/);

      if (trimmed.startsWith('name:') && lineIndent === 0) {
        wf.name = trimmed.split(':').slice(1).join(':').trim().replace(/^["']|["']$/g, '');
      } else if (trimmed.startsWith('version:') && lineIndent === 0) {
        wf.version = trimmed.split(':').slice(1).join(':').trim().replace(/^["']|["']$/g, '');
      } else if (trimmed.startsWith('description:') && lineIndent === 0) {
        wf.description = trimmed.split(':').slice(1).join(':').trim();
      } else if (trimmed.startsWith('cost_budget:') && lineIndent === 0) {
        wf.cost_budget = parseFloat(trimmed.split(':')[1].trim());
      } else if (trimmed === 'steps:') {
        inSteps = true;
        inConfig = false;
        inCostModel = false;
      } else if (inSteps && trimmed.startsWith('- id:')) {
        if (currentStep) wf.steps.push(currentStep);
        currentStep = {
          id: trimmed.replace('- id:', '').trim(),
          type: 'cpu',
          handler: '',
        };
        inConfig = false;
        inCostModel = false;
      } else if (currentStep) {
        if (trimmed.startsWith('name:')) {
          currentStep.name = trimmed.split(':').slice(1).join(':').trim();
        } else if (trimmed.startsWith('type:')) {
          currentStep.type = trimmed.split(':')[1].trim();
        } else if (trimmed.startsWith('handler:')) {
          currentStep.handler = trimmed.split(':').slice(1).join(':').trim();
        } else if (trimmed.startsWith('timeout:')) {
          currentStep.timeout = trimmed.split(':')[1].trim();
        } else if (trimmed === 'dependencies:') {
          currentStep.dependencies = [];
        } else if (trimmed.startsWith('- ') && currentStep.dependencies !== undefined && !inConfig) {
          currentStep.dependencies.push(trimmed.replace('- ', '').trim());
        } else if (trimmed === 'cost_model:') {
          inCostModel = true;
          inConfig = false;
          currentStep.cost_model = {};
        } else if (trimmed === 'config:') {
          inConfig = true;
          inCostModel = false;
        } else if (inCostModel && trimmed.startsWith('estimated_cost_usd:')) {
          currentStep.cost_model!.estimated_cost_usd = parseFloat(trimmed.split(':')[1].trim());
        } else if (inCostModel && trimmed.startsWith('max_cost_usd:')) {
          currentStep.cost_model!.max_cost_usd = parseFloat(trimmed.split(':')[1].trim());
        }
      }
    }
    if (currentStep) wf.steps.push(currentStep);
    return wf;
  } catch {
    return null;
  }
}

function validateWorkflow(wf: Workflow): ValidationResult {
  const errors: string[] = [];
  const warnings: string[] = [];

  if (!wf.name) errors.push('Workflow name is required');
  if (wf.steps.length === 0) errors.push('At least one step is required');

  const stepIds = new Set<string>();
  for (const step of wf.steps) {
    if (!step.id) errors.push('Step ID is required');
    if (stepIds.has(step.id)) errors.push(`Duplicate step ID: ${step.id}`);
    stepIds.add(step.id);

    if (!step.handler) errors.push(`Step ${step.id}: handler is required`);

    for (const dep of step.dependencies || []) {
      if (!stepIds.has(dep)) errors.push(`Step ${step.id}: depends on unknown step "${dep}"`);
    }

    if (!step.cost_model && step.type === 'inference') {
      warnings.push(`Step ${step.id}: inference step without cost_model`);
    }
    if (!step.timeout) {
      warnings.push(`Step ${step.id}: no timeout set`);
    }
  }

  if (!wf.cost_budget) warnings.push('No cost_budget set');
  if (!wf.version) warnings.push('No version set');

  return { valid: errors.length === 0, errors, warnings };
}

function simulateExecution(wf: Workflow): SimulationResult {
  const stepResults = wf.steps.map((step) => {
    const baseCost = step.cost_model?.estimated_cost_usd || 0.001;
    const variance = (Math.random() - 0.5) * baseCost * 0.3;
    const cost = Math.max(0, baseCost + variance);
    const duration = step.type === 'inference' ? 500 + Math.random() * 2000 : 50 + Math.random() * 200;

    return {
      id: step.id,
      status: Math.random() > 0.05 ? 'completed' : 'failed',
      cost: Math.round(cost * 10000) / 10000,
      duration: Math.round(duration),
    };
  });

  const totalCost = stepResults.reduce((sum, s) => sum + s.cost, 0);
  const totalDuration = stepResults.reduce((sum, s) => sum + s.duration, 0);
  const hasFailure = stepResults.some((s) => s.status === 'failed');

  return {
    status: hasFailure ? 'error' : 'success',
    totalCost: Math.round(totalCost * 10000) / 10000,
    totalDuration: Math.round(totalDuration),
    steps: stepResults,
  };
}

function DAGVisualization({ workflow }: { workflow: Workflow | null }) {
  if (!workflow || workflow.steps.length === 0) {
    return <div className={styles.dagEmpty}>Define steps to see the DAG</div>;
  }

  // Compute layers using topological sort
  const deps = new Map<string, string[]>();
  for (const step of workflow.steps) {
    deps.set(step.id, step.dependencies || []);
  }

  const layers: string[][] = [];
  const assigned = new Set<string>();

  while (assigned.size < workflow.steps.length) {
    const layer: string[] = [];
    for (const step of workflow.steps) {
      if (assigned.has(step.id)) continue;
      const allDepsAssigned = (deps.get(step.id) || []).every((d) => assigned.has(d));
      if (allDepsAssigned) layer.push(step.id);
    }
    if (layer.length === 0) break;
    layers.push(layer);
    layer.forEach((id) => assigned.add(id));
  }

  const nodeWidth = 140;
  const nodeHeight = 50;
  const layerGap = 80;
  const nodeGap = 20;
  const padding = 40;

  const svgWidth = Math.max(400, layers.reduce((max, l) => Math.max(max, l.length), 0) * (nodeWidth + nodeGap) + padding * 2);
  const svgHeight = layers.length * (nodeHeight + layerGap) + padding * 2;

  const positions = new Map<string, { x: number; y: number }>();
  layers.forEach((layer, li) => {
    const totalWidth = layer.length * nodeWidth + (layer.length - 1) * nodeGap;
    const startX = (svgWidth - totalWidth) / 2;
    layer.forEach((id, ni) => {
      positions.set(id, {
        x: startX + ni * (nodeWidth + nodeGap),
        y: padding + li * (nodeHeight + layerGap),
      });
    });
  });

  const stepMap = new Map(workflow.steps.map((s) => [s.id, s]));

  const typeColors: Record<string, string> = {
    inference: '#6366f1',
    io: '#0ea5e9',
    cpu: '#10b981',
    human_approval: '#f59e0b',
    workflow: '#8b5cf6',
    agent_loop: '#ec4899',
  };

  return (
    <svg width="100%" viewBox={`0 0 ${svgWidth} ${svgHeight}`} className={styles.dagSvg}>
      {/* Edges */}
      {workflow.steps.map((step) =>
        (step.dependencies || []).map((dep) => {
          const from = positions.get(dep);
          const to = positions.get(step.id);
          if (!from || !to) return null;
          return (
            <line
              key={`${dep}-${step.id}`}
              x1={from.x + nodeWidth / 2}
              y1={from.y + nodeHeight}
              x2={to.x + nodeWidth / 2}
              y2={to.y}
              stroke="#94a3b8"
              strokeWidth="2"
              markerEnd="url(#arrowhead)"
            />
          );
        })
      )}
      <defs>
        <marker id="arrowhead" markerWidth="10" markerHeight="7" refX="10" refY="3.5" orient="auto">
          <polygon points="0 0, 10 3.5, 0 7" fill="#94a3b8" />
        </marker>
      </defs>
      {/* Nodes */}
      {workflow.steps.map((step) => {
        const pos = positions.get(step.id);
        if (!pos) return null;
        const color = typeColors[step.type] || '#64748b';
        return (
          <g key={step.id}>
            <rect
              x={pos.x}
              y={pos.y}
              width={nodeWidth}
              height={nodeHeight}
              rx="8"
              fill={color}
              opacity="0.9"
            />
            <text
              x={pos.x + nodeWidth / 2}
              y={pos.y + 20}
              textAnchor="middle"
              fill="white"
              fontSize="12"
              fontWeight="bold"
            >
              {step.id}
            </text>
            <text
              x={pos.x + nodeWidth / 2}
              y={pos.y + 38}
              textAnchor="middle"
              fill="rgba(255,255,255,0.7)"
              fontSize="10"
            >
              {step.type}
            </text>
          </g>
        );
      })}
    </svg>
  );
}

export default function Playground(): React.ReactElement {
  const [yaml, setYaml] = useState(DEFAULT_WORKFLOW);
  const [simulation, setSimulation] = useState<SimulationResult | null>(null);

  const workflow = useMemo(() => parseYAML(yaml), [yaml]);
  const validation = useMemo(() => (workflow ? validateWorkflow(workflow) : null), [workflow]);

  const handleSimulate = useCallback(() => {
    if (workflow && validation?.valid) {
      setSimulation(simulateExecution(workflow));
    }
  }, [workflow, validation]);

  const estimatedCost = useMemo(() => {
    if (!workflow) return 0;
    return workflow.steps.reduce((sum, s) => sum + (s.cost_model?.estimated_cost_usd || 0), 0);
  }, [workflow]);

  return (
    <div className={styles.playground}>
      <div className={styles.header}>
        <h2>🔬 Foundry Playground</h2>
        <p>Edit YAML, visualize DAGs, and simulate workflow execution — no installation needed.</p>
      </div>

      <div className={styles.layout}>
        {/* Editor Panel */}
        <div className={styles.editorPanel}>
          <div className={styles.panelHeader}>
            <span>📝 Workflow YAML</span>
            <button onClick={handleSimulate} className={styles.runButton} disabled={!validation?.valid}>
              ▶ Simulate
            </button>
          </div>
          <textarea
            className={styles.editor}
            value={yaml}
            onChange={(e) => setYaml(e.target.value)}
            spellCheck={false}
          />
        </div>

        {/* Right Panel */}
        <div className={styles.rightPanel}>
          {/* Validation */}
          <div className={styles.panel}>
            <div className={styles.panelHeader}>
              <span>{validation?.valid ? '✅' : '❌'} Validation</span>
            </div>
            <div className={styles.panelContent}>
              {validation?.errors.map((e, i) => (
                <div key={i} className={styles.error}>❌ {e}</div>
              ))}
              {validation?.warnings.map((w, i) => (
                <div key={i} className={styles.warning}>⚠️ {w}</div>
              ))}
              {validation?.valid && validation.warnings.length === 0 && (
                <div className={styles.success}>All checks passed</div>
              )}
            </div>
          </div>

          {/* DAG Visualization */}
          <div className={styles.panel}>
            <div className={styles.panelHeader}>
              <span>🔀 DAG Visualization</span>
            </div>
            <div className={styles.dagContainer}>
              <DAGVisualization workflow={workflow} />
            </div>
          </div>

          {/* Cost Simulation */}
          <div className={styles.panel}>
            <div className={styles.panelHeader}>
              <span>💰 Cost Estimate</span>
            </div>
            <div className={styles.panelContent}>
              <div>Estimated: <strong>${estimatedCost.toFixed(4)}</strong></div>
              {workflow?.cost_budget && (
                <div>Budget: <strong>${workflow.cost_budget.toFixed(2)}</strong></div>
              )}
            </div>
          </div>

          {/* Simulation Results */}
          {simulation && (
            <div className={styles.panel}>
              <div className={styles.panelHeader}>
                <span>{simulation.status === 'success' ? '✅' : '❌'} Simulation Result</span>
              </div>
              <div className={styles.panelContent}>
                <div>Status: <strong>{simulation.status}</strong></div>
                <div>Total Cost: <strong>${simulation.totalCost.toFixed(4)}</strong></div>
                <div>Duration: <strong>{simulation.totalDuration}ms</strong></div>
                <hr />
                {simulation.steps.map((s) => (
                  <div key={s.id} className={s.status === 'completed' ? styles.success : styles.error}>
                    {s.status === 'completed' ? '✓' : '✗'} {s.id}: ${s.cost.toFixed(4)} ({s.duration}ms)
                  </div>
                ))}
              </div>
            </div>
          )}
        </div>
      </div>
    </div>
  );
}
