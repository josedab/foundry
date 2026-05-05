const API = '/api/v1';
let currentSandboxId = null;

async function fetchJSON(url, opts) {
  const r = await fetch(url, opts);
  if (!r.ok) {
    const body = await r.json().catch(() => ({}));
    throw new Error(body.error || `HTTP ${r.status}`);
  }
  return r.json();
}

async function loadExamples() {
  try {
    const examples = await fetchJSON(`${API}/sandbox/examples`);
    const sel = document.getElementById('examples-select');
    examples.forEach((ex, i) => {
      const opt = document.createElement('option');
      opt.value = i;
      opt.textContent = ex.name;
      sel.appendChild(opt);
    });
    window._examples = examples;
  } catch (e) {
    console.error('Failed to load examples:', e);
  }
}

function loadExample() {
  const sel = document.getElementById('examples-select');
  const idx = sel.value;
  if (idx === '' || !window._examples) return;
  const ex = window._examples[parseInt(idx)];
  document.getElementById('code-editor').value = ex.code;
  document.getElementById('editor-status').textContent = ex.name;
  sel.value = '';
  currentSandboxId = null;
  document.getElementById('sandbox-id').textContent = 'No sandbox';
}

async function runSandbox() {
  const code = document.getElementById('code-editor').value.trim();
  if (!code) return;

  const resultsPanel = document.getElementById('results-panel');
  resultsPanel.innerHTML = '<div class="empty-state"><div class="icon">⏳</div><div>Running simulation...</div></div>';
  document.getElementById('results-status').textContent = 'running...';

  try {
    const sb = await fetchJSON(`${API}/sandbox/create`, {
      method: 'POST',
      headers: {'Content-Type': 'application/json'},
      body: JSON.stringify({code})
    });
    currentSandboxId = sb.id;
    document.getElementById('sandbox-id').textContent = `Sandbox: ${sb.id.substring(0, 8)}...`;

    const result = await fetchJSON(`${API}/sandbox/${sb.id}/run`, {
      method: 'POST',
      headers: {'Content-Type': 'application/json'}
    });

    renderResults(result);
    document.getElementById('results-status').textContent = result.parsed ? '✓ parsed' : '✗ errors';
    document.getElementById('step-count').textContent = `${result.step_count} steps`;
  } catch (e) {
    resultsPanel.innerHTML = `<div class="result-section"><h3>❌ Error</h3><div class="error-item">${escapeHtml(e.message)}</div></div>`;
    document.getElementById('results-status').textContent = 'error';
  }
}

function renderResults(result) {
  const panel = document.getElementById('results-panel');
  let html = '';

  if (result.workflow_name) {
    html += `<div class="result-section">
      <div class="workflow-name">${escapeHtml(result.workflow_name)}</div>
      <div class="workflow-meta">${result.step_count} steps · Estimated cost: $${result.estimated_cost_usd.toFixed(4)}</div>
    </div>`;
  }

  if (result.validation_errors && result.validation_errors.length > 0) {
    html += '<div class="result-section"><h3>⚠️ Validation Errors</h3>';
    result.validation_errors.forEach(err => {
      html += `<div class="error-item">${escapeHtml(err)}</div>`;
    });
    html += '</div>';
  }

  if (result.nodes && result.nodes.length > 0) {
    html += '<div class="result-section"><h3>🔀 DAG Preview</h3>';
    html += `<div class="dag-container" id="dag-container" style="min-height:${Math.max(200, computeDAGHeight(result))}px">`;
    html += renderDAG(result.nodes, result.edges || []);
    html += '</div></div>';
  }

  if (result.simulated_steps && result.simulated_steps.length > 0) {
    html += '<div class="result-section"><h3>📋 Execution Order</h3>';
    result.simulated_steps.forEach(step => {
      html += `<div class="step-item">
        <div class="step-order">${step.order}</div>
        <div class="step-name">${escapeHtml(step.name)}</div>
        <span class="step-type">${escapeHtml(step.type)}</span>
        ${step.estimated_cost_usd > 0 ? `<span class="step-cost">$${step.estimated_cost_usd.toFixed(4)}</span>` : ''}
      </div>`;
    });
    html += '</div>';
  }

  if (result.parsed) {
    const overBudget = result.validation_errors && result.validation_errors.some(e => e.includes('exceeds budget'));
    html += `<div class="result-section"><h3>💰 Cost Estimate</h3>
      <div class="cost-total ${overBudget ? 'over-budget' : ''}">$${result.estimated_cost_usd.toFixed(4)}</div>
      ${overBudget ? '<div style="color:var(--red);font-size:12px;margin-top:4px">Exceeds workflow budget</div>' : ''}
    </div>`;
  }

  panel.innerHTML = html;
}

function computeDAGHeight(result) {
  if (!result.nodes) return 200;
  const levels = computeLevels(result.nodes, result.edges || []);
  return (Math.max(...Object.values(levels)) + 1) * 80 + 40;
}

function computeLevels(nodes, edges) {
  const levels = {};
  const deps = {};
  nodes.forEach(n => { levels[n.id] = 0; deps[n.id] = []; });
  edges.forEach(e => { if (deps[e.to]) deps[e.to].push(e.from); });

  let changed = true;
  while (changed) {
    changed = false;
    nodes.forEach(n => {
      if (deps[n.id].length > 0) {
        const maxDep = Math.max(...deps[n.id].map(d => levels[d] || 0));
        const newLevel = maxDep + 1;
        if (newLevel > levels[n.id]) {
          levels[n.id] = newLevel;
          changed = true;
        }
      }
    });
  }
  return levels;
}

function renderDAG(nodes, edges) {
  const levels = computeLevels(nodes, edges);
  const levelGroups = {};
  nodes.forEach(n => {
    const lvl = levels[n.id];
    if (!levelGroups[lvl]) levelGroups[lvl] = [];
    levelGroups[lvl].push(n);
  });

  const nodePositions = {};
  let html = '';

  Object.keys(levelGroups).sort((a,b) => a-b).forEach(lvl => {
    const group = levelGroups[lvl];
    const y = parseInt(lvl) * 80 + 16;
    group.forEach((n, i) => {
      const x = (i * 160) + 16 + ((parseInt(lvl) % 2) * 40);
      nodePositions[n.id] = {x: x + 60, y: y + 20};
      html += `<div class="dag-node" style="left:${x}px;top:${y}px">
        <div class="node-label">${escapeHtml(n.name || n.id)}</div>
        <div class="node-type">${escapeHtml(n.type)}</div>
      </div>`;
    });
  });

  let svg = '<svg class="dag-edges">';
  edges.forEach(e => {
    const from = nodePositions[e.from];
    const to = nodePositions[e.to];
    if (from && to) {
      svg += `<line x1="${from.x}" y1="${from.y + 20}" x2="${to.x}" y2="${to.y - 4}"/>`;
    }
  });
  svg += '</svg>';

  return svg + html;
}

async function shareSandbox() {
  if (!currentSandboxId) {
    await runSandbox();
    if (!currentSandboxId) return;
  }
  try {
    const resp = await fetchJSON(`${API}/sandbox/${currentSandboxId}/share-url`);
    document.getElementById('share-url-input').value = window.location.origin + resp.share_url;
    document.getElementById('share-modal').classList.add('active');
  } catch (e) {
    alert('Failed to generate share URL: ' + e.message);
  }
}

function closeShareModal() {
  document.getElementById('share-modal').classList.remove('active');
}

function copyShareURL() {
  const input = document.getElementById('share-url-input');
  input.select();
  navigator.clipboard.writeText(input.value).then(() => {
    const btn = document.getElementById('copy-share-btn');
    btn.textContent = '✓ Copied!';
    setTimeout(() => { btn.textContent = '📋 Copy URL'; }, 2000);
  });
}

async function loadSharedSandbox() {
  const params = new URLSearchParams(window.location.search);
  const token = params.get('share');
  if (!token) return;

  try {
    const sb = await fetchJSON(`${API}/sandbox/share/${token}`);
    document.getElementById('code-editor').value = sb.code;
    currentSandboxId = sb.id;
    document.getElementById('sandbox-id').textContent = `Sandbox: ${sb.id.substring(0, 8)}... (shared)`;
    document.getElementById('editor-status').textContent = 'Loaded from share link';
    await runSandbox();
  } catch (e) {
    console.error('Failed to load shared sandbox:', e);
  }
}

function escapeHtml(str) {
  const d = document.createElement('div');
  d.textContent = str;
  return d.innerHTML;
}

document.addEventListener('DOMContentLoaded', function() {
  document.getElementById('examples-select').addEventListener('change', loadExample);
  document.getElementById('run-btn').addEventListener('click', runSandbox);
  document.getElementById('share-btn').addEventListener('click', shareSandbox);
  document.getElementById('close-share-btn').addEventListener('click', closeShareModal);
  document.getElementById('copy-share-btn').addEventListener('click', copyShareURL);

  document.getElementById('code-editor').addEventListener('keydown', function(e) {
    if (e.key === 'Tab') {
      e.preventDefault();
      const start = this.selectionStart;
      this.value = this.value.substring(0, start) + '  ' + this.value.substring(this.selectionEnd);
      this.selectionStart = this.selectionEnd = start + 2;
    }
    if ((e.ctrlKey || e.metaKey) && e.key === 'Enter') {
      e.preventDefault();
      runSandbox();
    }
  });

  loadExamples();
  loadSharedSandbox();
});
