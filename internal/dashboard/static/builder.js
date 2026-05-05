/* Foundry Visual Workflow Builder - React Flow Canvas Integration */

const BuilderAPI = {
  async getPalette() {
    const r = await fetch('/api/v1/studio/palette');
    return r.json();
  },
  async createSession(userId) {
    const r = await fetch('/api/v1/studio/sessions', {
      method: 'POST',
      headers: {'Content-Type': 'application/json'},
      body: JSON.stringify({user_id: userId || 'anonymous'})
    });
    return r.json();
  },
  async updateGraph(sessionId, graph) {
    return fetch('/api/v1/studio/graph', {
      method: 'PUT',
      headers: {'Content-Type': 'application/json'},
      body: JSON.stringify({session_id: sessionId, graph})
    });
  },
  async previewYAML(graph) {
    const r = await fetch('/api/v1/studio/yaml/preview', {
      method: 'POST',
      headers: {'Content-Type': 'application/json'},
      body: JSON.stringify(graph)
    });
    return r.json();
  },
  async yamlToGraph(yaml) {
    const r = await fetch('/api/v1/builder/yaml-to-graph', {
      method: 'POST',
      headers: {'Content-Type': 'application/json'},
      body: JSON.stringify({yaml})
    });
    return r.json();
  },
  async validateConnection(graph, sourceId, targetId) {
    const r = await fetch('/api/v1/builder/validate-connection', {
      method: 'POST',
      headers: {'Content-Type': 'application/json'},
      body: JSON.stringify({graph, source_id: sourceId, target_id: targetId})
    });
    return r.json();
  },
  async estimateCost(graph) {
    const r = await fetch('/api/v1/builder/estimate-cost', {
      method: 'POST',
      headers: {'Content-Type': 'application/json'},
      body: JSON.stringify(graph)
    });
    return r.json();
  },
  async validateGraph(graph) {
    const r = await fetch('/api/v1/builder/validate', {
      method: 'POST',
      headers: {'Content-Type': 'application/json'},
      body: JSON.stringify(graph)
    });
    return r.json();
  },
  async deploy(sessionId, options = {}) {
    const r = await fetch('/api/v1/builder/deploy', {
      method: 'POST',
      headers: {'Content-Type': 'application/json'},
      body: JSON.stringify({session_id: sessionId, ...options})
    });
    return r.json();
  }
};

const STEP_ICONS = {
  inference: '🤖', io: '🔌', cpu: '⚡', human_approval: '👤',
  agent_loop: '🔄', workflow: '📋', eval: '📊', memory: '🧠',
  ensemble: '🎭', a2a: '🌐', mcp: '🔧'
};

const STEP_COLORS = {
  inference: '#3b82f6', io: '#10b981', cpu: '#f59e0b',
  human_approval: '#8b5cf6', agent_loop: '#ec4899',
  workflow: '#6366f1', eval: '#14b8a6', memory: '#f97316',
  ensemble: '#ef4444', a2a: '#06b6d4', mcp: '#84cc16'
};

let builderState = {
  sessionId: null,
  graph: { id: '', name: 'Untitled Workflow', version: '1.0.0', nodes: [], edges: [], viewport: {x:0, y:0, zoom:1} },
  selectedNode: null,
  yamlPreview: '',
  costEstimate: null,
  validationErrors: [],
  palette: [],
  dragType: null
};

async function initBuilder() {
  builderState.palette = await BuilderAPI.getPalette();
  const session = await BuilderAPI.createSession();
  builderState.sessionId = session.id;
  builderState.graph = session.graph;
  renderBuilder();
}

function renderBuilder() {
  const app = document.getElementById('builder-app');
  if (!app) return;

  app.innerHTML = `
    <div class="builder-layout">
      <div class="builder-sidebar">
        <h3>Step Palette</h3>
        <div class="palette-items">
          ${builderState.palette.map(item => `
            <div class="palette-item" draggable="true" data-type="${item.type}"
                 style="border-left: 3px solid ${STEP_COLORS[item.type] || '#999'}">
              <span class="palette-icon">${item.icon}</span>
              <div class="palette-info">
                <strong>${item.name}</strong>
                <small>${item.description}</small>
              </div>
            </div>
          `).join('')}
        </div>
        ${builderState.costEstimate ? `
          <div class="cost-panel">
            <h4>Cost Estimate</h4>
            <div class="cost-total">
              Est: $${builderState.costEstimate.total_estimated_usd.toFixed(4)}
              / Max: $${builderState.costEstimate.total_max_usd.toFixed(4)}
            </div>
          </div>
        ` : ''}
      </div>
      <div class="builder-canvas" id="canvas"
           ondrop="handleDrop(event)" ondragover="event.preventDefault()">
        <svg class="canvas-svg" id="canvas-svg">
          ${renderEdges()}
        </svg>
        ${renderNodes()}
      </div>
      <div class="builder-panel">
        <div class="panel-tabs">
          <button class="tab active" onclick="showPanel('yaml')">YAML</button>
          <button class="tab" onclick="showPanel('properties')">Properties</button>
          <button class="tab" onclick="showPanel('validation')">Validation</button>
        </div>
        <div class="panel-content" id="panel-content">
          <pre class="yaml-preview">${escapeHTML(builderState.yamlPreview)}</pre>
        </div>
        <div class="builder-actions">
          <button class="btn-validate" onclick="validateAndEstimate()">Validate</button>
          <button class="btn-deploy" onclick="deployWorkflow()">Deploy</button>
        </div>
      </div>
    </div>
  `;

  attachDragListeners();
}

function renderNodes() {
  return builderState.graph.nodes.map(node => `
    <div class="graph-node ${builderState.selectedNode === node.id ? 'selected' : ''}"
         style="left:${node.position.x}px; top:${node.position.y}px; border-color:${STEP_COLORS[node.type]||'#999'}"
         onclick="selectNode('${node.id}')" draggable="true"
         data-node-id="${node.id}">
      <div class="node-header" style="background:${STEP_COLORS[node.type]||'#999'}">
        ${STEP_ICONS[node.type]||'▪'} ${node.label || node.id}
      </div>
      <div class="node-body">
        <small>${node.type}${node.handler ? ' · ' + node.handler : ''}</small>
      </div>
      <div class="node-port node-port-out" data-port="out" data-node="${node.id}"></div>
      <div class="node-port node-port-in" data-port="in" data-node="${node.id}"></div>
    </div>
  `).join('');
}

function renderEdges() {
  return builderState.graph.edges.map(edge => {
    const src = builderState.graph.nodes.find(n => n.id === edge.source);
    const tgt = builderState.graph.nodes.find(n => n.id === edge.target);
    if (!src || !tgt) return '';
    const x1 = src.position.x + 120, y1 = src.position.y + 40;
    const x2 = tgt.position.x, y2 = tgt.position.y + 40;
    return `<line x1="${x1}" y1="${y1}" x2="${x2}" y2="${y2}" stroke="#666" stroke-width="2" marker-end="url(#arrow)"/>`;
  }).join('');
}

function handleDrop(e) {
  e.preventDefault();
  const type = e.dataTransfer.getData('text/plain');
  if (!type) return;
  const rect = document.getElementById('canvas').getBoundingClientRect();
  const id = type + '-' + Date.now().toString(36);
  builderState.graph.nodes.push({
    id, type, label: type.replace('_', ' '),
    handler: '', config: {},
    position: { x: e.clientX - rect.left, y: e.clientY - rect.top }
  });
  updatePreview();
  renderBuilder();
}

function attachDragListeners() {
  document.querySelectorAll('.palette-item').forEach(el => {
    el.addEventListener('dragstart', e => {
      e.dataTransfer.setData('text/plain', el.dataset.type);
    });
  });
}

function selectNode(nodeId) {
  builderState.selectedNode = nodeId;
  renderBuilder();
}

async function updatePreview() {
  const preview = await BuilderAPI.previewYAML(builderState.graph);
  builderState.yamlPreview = preview.yaml || '';
  builderState.validationErrors = preview.errors || [];
}

async function validateAndEstimate() {
  const [validation, cost] = await Promise.all([
    BuilderAPI.validateGraph(builderState.graph),
    BuilderAPI.estimateCost(builderState.graph)
  ]);
  builderState.validationErrors = validation.errors || [];
  builderState.costEstimate = cost;
  renderBuilder();
}

async function deployWorkflow() {
  if (!builderState.sessionId) { alert('No session'); return; }
  const result = await BuilderAPI.deploy(builderState.sessionId);
  if (result.success) {
    alert('Deployed! Workflow ID: ' + result.workflow_id);
  } else {
    alert('Deploy failed: ' + result.message);
  }
}

function showPanel(tab) {
  // Panel tab switching handled by renderBuilder
}

if (typeof window !== 'undefined') {
  window.initBuilder = initBuilder;
  window.handleDrop = handleDrop;
  window.selectNode = selectNode;
  window.validateAndEstimate = validateAndEstimate;
  window.deployWorkflow = deployWorkflow;
  window.showPanel = showPanel;
}
