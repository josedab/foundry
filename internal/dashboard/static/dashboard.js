const API = '/api/v1';
let currentView = 'overview';
let refreshInterval;

async function fetchJSON(url) {
  try {
    const r = await fetch(url);
    if (!r.ok) throw new Error(`HTTP ${r.status}`);
    return await r.json();
  } catch(e) {
    console.error('Fetch error:', e);
    return null;
  }
}

function statusClass(s) { return `status ${s}`; }

function escapeHTML(str) {
  if (!str) return '';
  return str.replace(/&/g,'&amp;').replace(/</g,'&lt;').replace(/>/g,'&gt;').replace(/"/g,'&quot;').replace(/'/g,'&#039;');
}

function showView(view) {
  currentView = view;
  document.querySelectorAll('.nav-item').forEach((el, i) => {
    el.classList.toggle('active', ['overview','workflows','executions','workers','analytics','debugger'][i] === view);
  });
  refresh();
}

async function renderOverview() {
  const [stats, health] = await Promise.all([fetchJSON(`${API}/stats`), fetchJSON(`${API}/health`)]);
  const executions = await fetchJSON(`${API}/executions?limit=10`);

  const main = document.getElementById('main-content');
  main.innerHTML = `
    <div class="stats">
      <div class="stat"><div class="value">${stats?.workflows ?? '–'}</div><div class="label">Workflows</div></div>
      <div class="stat"><div class="value">${stats?.executions ?? '–'}</div><div class="label">Total Executions</div></div>
      <div class="stat"><div class="value" style="color:${health?.status==='ok'?'var(--green)':'var(--red)'}">●</div><div class="label">${health?.status ?? 'unknown'}</div></div>
      <div class="stat"><div class="value">${health?.db ?? '–'}</div><div class="label">Database</div></div>
    </div>
    <div class="card">
      <h3>Recent Executions</h3>
      ${renderExecutionsTable(executions)}
    </div>`;
}

function renderExecutionsTable(execs) {
  if (!execs || execs.length === 0) return '<div class="empty">No executions yet</div>';
  return `<table>
    <tr><th>ID</th><th>Workflow</th><th>Status</th><th>Cost</th><th>Created</th></tr>
    ${execs.map(e => `<tr style="cursor:pointer" data-action="viewExecution" data-id="${e.id}">
      <td style="font-family:monospace;font-size:11px">${e.id.substring(0,8)}…</td>
      <td style="font-family:monospace;font-size:11px">${e.workflow_id.substring(0,8)}…</td>
      <td><span class="${statusClass(e.status)}">${escapeHTML(e.status)}</span></td>
      <td>$${(e.total_cost||0).toFixed(4)}</td>
      <td style="font-size:11px;color:var(--muted)">${escapeHTML(new Date(e.created_at).toLocaleString())}</td>
    </tr>`).join('')}
  </table>`;
}

async function renderWorkflows() {
  const workflows = await fetchJSON(`${API}/workflows?limit=50`);
  const main = document.getElementById('main-content');
  if (!workflows || workflows.length === 0) {
    main.innerHTML = '<div class="empty">No workflows defined yet</div>';
    return;
  }
  main.innerHTML = `<div class="card"><h3>Workflows</h3><table>
    <tr><th>Name</th><th>Version</th><th>Steps</th><th>Budget</th><th>ID</th></tr>
    ${workflows.map(w => `<tr>
      <td><strong>${escapeHTML(w.name)}</strong></td><td>${escapeHTML(w.version||'–')}</td>
      <td>${(w.steps||[]).length}</td><td>${w.cost_budget?'$'+w.cost_budget.toFixed(2):'–'}</td>
      <td style="font-family:monospace;font-size:11px">${w.id.substring(0,8)}…</td>
    </tr>`).join('')}
  </table></div>`;
}

async function renderExecutions() {
  const execs = await fetchJSON(`${API}/executions?limit=50`);
  const main = document.getElementById('main-content');
  main.innerHTML = `<div class="card"><h3>Executions</h3>${renderExecutionsTable(execs)}</div>`;
}

async function renderWorkers() {
  const main = document.getElementById('main-content');
  main.innerHTML = `<div class="card"><h3>Worker Pools</h3>
    <div id="pool-stats">
      ${['inference','io','cpu','human_approval','default'].map(p => `
        <div class="pool-meter">
          <div class="pool-label"><span>${p}</span><span id="pool-${p}-info">–</span></div>
          <div class="bar-bg"><div class="bar-fill" id="pool-${p}-bar" style="width:0%;background:var(--accent)"></div></div>
        </div>`).join('')}
    </div>
    <p style="font-size:12px;color:var(--muted);margin-top:12px">Pool utilization is updated every 5 seconds via Prometheus metrics.</p>
  </div>`;
}

async function viewExecution(id) {
  const exec = await fetchJSON(`${API}/executions/${id}`);
  if (!exec) return;
  const wf = await fetchJSON(`${API}/workflows/${exec.workflow_id}`);
  const main = document.getElementById('main-content');

  let dagHTML = '';
  let timelineHTML = '';
  let costHTML = '';
  const steps = exec.steps || [];
  const wfSteps = wf?.steps || [];

  // DAG visualization
  if (wfSteps.length > 0) {
    const positions = layoutDAG(wfSteps);
    const maxX = Math.max(...Object.values(positions).map(p=>p.x)) + 180;
    const maxY = Math.max(...Object.values(positions).map(p=>p.y)) + 80;
    let edges = '';
    let nodes = '';
    const stepStatus = {};
    steps.forEach(s => { stepStatus[s.step_id] = s.status; });
    wfSteps.forEach(s => {
      const p = positions[s.id];
      const st = stepStatus[s.id] || 'pending';
      nodes += `<div class="dag-node ${st}" style="left:${p.x}px;top:${p.y}px">
        <div class="node-label">${s.name||s.id}</div><div class="node-status">${st}</div></div>`;
      (s.dependencies||[]).forEach(dep => {
        const dp = positions[dep];
        if (dp) edges += `<line x1="${dp.x+60}" y1="${dp.y+40}" x2="${p.x+60}" y2="${p.y}" stroke-dasharray="${st==='pending'?'4':''}" />`;
      });
    });
    dagHTML = `<div class="dag-container" style="height:${maxY+40}px">
      <svg class="dag-edges" viewBox="0 0 ${maxX} ${maxY+40}">${edges}</svg>${nodes}</div>`;
  }

  // Timeline
  if (steps.length > 0) {
    const colors = {completed:'var(--green)',running:'var(--accent)',failed:'var(--red)',pending:'var(--border)',suspended:'var(--purple)'};
    timelineHTML = `<div class="timeline">${steps.map(s => {
      const dur = s.started_at && s.completed_at ? ((new Date(s.completed_at)-new Date(s.started_at))/1000).toFixed(1)+'s' : '–';
      return `<div class="timeline-item">
        <span style="min-width:100px;font-size:12px">${s.step_id}</span>
        <div class="timeline-bar" style="width:${Math.max(20,Math.min(200,(parseFloat(dur)||1)*20))}px;background:${colors[s.status]||colors.pending}"></div>
        <span style="font-size:11px;color:var(--muted)">${dur}</span>
        <span class="${statusClass(s.status)}">${s.status}</span>
      </div>`;
    }).join('')}</div>`;
  }

  // Cost breakdown
  const totalCost = exec.total_cost || 0;
  if (steps.length > 0 && totalCost > 0) {
    const maxCost = Math.max(...steps.map(s=>s.actual_cost||0), 0.0001);
    costHTML = steps.filter(s=>s.actual_cost>0).map(s => `
      <div class="cost-bar">
        <span style="min-width:100px;font-size:12px">${s.step_id}</span>
        <div class="bar" style="width:${Math.max(4,(s.actual_cost/maxCost)*200)}px"></div>
        <span class="cost-label">$${s.actual_cost.toFixed(4)}</span>
      </div>`).join('');
  }

  main.innerHTML = `
    <div style="margin-bottom:16px"><a href="#" data-action="showView" data-view="executions" style="color:var(--accent);text-decoration:none">← Back</a></div>
    <div class="stats">
      <div class="stat"><div class="value" style="font-size:16px;font-family:monospace">${exec.id.substring(0,12)}…</div><div class="label">Execution ID</div></div>
      <div class="stat"><div class="value"><span class="${statusClass(exec.status)}">${exec.status}</span></div><div class="label">Status</div></div>
      <div class="stat"><div class="value">$${totalCost.toFixed(4)}</div><div class="label">Total Cost</div></div>
      <div class="stat"><div class="value">${steps.length}</div><div class="label">Steps</div></div>
    </div>
    <div class="tab-bar">
      <div class="tab active" data-action="switchTab" data-tab="dag-tab">DAG</div>
      <div class="tab" data-action="switchTab" data-tab="timeline-tab">Timeline</div>
      <div class="tab" data-action="switchTab" data-tab="cost-tab">Costs</div>
      <div class="tab" data-action="switchTab" data-tab="steps-tab">Steps</div>
    </div>
    <div id="dag-tab" class="card">${dagHTML||'<div class="empty">No DAG data</div>'}</div>
    <div id="timeline-tab" class="card" style="display:none">${timelineHTML||'<div class="empty">No timeline data</div>'}</div>
    <div id="cost-tab" class="card" style="display:none">${costHTML||'<div class="empty">No cost data</div>'}</div>
    <div id="steps-tab" class="card" style="display:none"><table>
      <tr><th>Step</th><th>Status</th><th>Attempt</th><th>Cost</th><th>Error</th></tr>
      ${steps.map(s=>`<tr><td>${s.step_id}</td><td><span class="${statusClass(s.status)}">${s.status}</span></td>
        <td>${s.attempt}</td><td>$${(s.actual_cost||0).toFixed(4)}</td>
        <td style="font-size:11px;color:var(--red)">${escapeHTML(s.error_message||'')}</td></tr>`).join('')}
    </table></div>`;
}

function switchTab(el, id) {
  el.parentElement.querySelectorAll('.tab').forEach(t=>t.classList.remove('active'));
  el.classList.add('active');
  const tabs = el.parentElement.dataset.tabs ? el.parentElement.dataset.tabs.split(',') : ['dag-tab','timeline-tab','cost-tab','steps-tab'];
  tabs.forEach(t=>{
    const e = document.getElementById(t);
    if(e) e.style.display = t===id?'block':'none';
  });
}

// --- Analytics View ---
async function renderAnalytics() {
  const main = document.getElementById('main-content');
  const [summary, trends, modelUsage, latency, anomalies, patterns] = await Promise.all([
    fetchJSON(`${API}/analytics/summary`),
    fetchJSON(`${API}/analytics/cost-trends?granularity=daily`),
    fetchJSON(`${API}/analytics/model-usage`),
    fetchJSON(`${API}/analytics/latency`),
    fetchJSON(`${API}/analytics/anomalies`),
    fetchJSON(`${API}/analytics/patterns`)
  ]);

  let anomalyHTML = '<div class="empty">No anomalies detected</div>';
  if (anomalies && anomalies.length > 0) {
    anomalyHTML = `<table><tr><th>Type</th><th>Message</th><th>Value</th></tr>
      ${anomalies.map(a => `<tr><td><span class="status failed">${escapeHTML(a.type)}</span></td>
        <td>${escapeHTML(a.message)}</td><td>$${(a.value||0).toFixed(4)}</td></tr>`).join('')}</table>`;
  }

  let modelHTML = '<div class="empty">No model usage data</div>';
  if (modelUsage && modelUsage.length > 0) {
    const maxCost = Math.max(...modelUsage.map(m => m.total_cost), 0.0001);
    modelHTML = modelUsage.map(m => `<div class="cost-bar">
      <span style="min-width:140px;font-size:12px">${escapeHTML(m.model)}</span>
      <div class="bar" style="width:${Math.max(4,(m.total_cost/maxCost)*200)}px"></div>
      <span class="cost-label">$${m.total_cost.toFixed(4)} · ${m.calls} calls</span>
    </div>`).join('');
  }

  let trendHTML = '<div class="empty">No trend data</div>';
  if (trends && trends.data_points && trends.data_points.length > 0) {
    trendHTML = `<table><tr><th>Date</th><th>Cost</th><th>Records</th></tr>
      ${trends.data_points.map(dp => `<tr><td>${escapeHTML(new Date(dp.timestamp).toLocaleDateString())}</td>
        <td>$${dp.cost.toFixed(4)}</td><td>${dp.count}</td></tr>`).join('')}</table>`;
  }

  main.innerHTML = `
    <div class="stats">
      <div class="stat"><div class="value">$${(summary?.total_cost||0).toFixed(4)}</div><div class="label">Total Cost</div></div>
      <div class="stat"><div class="value">${summary?.execution_count||0}</div><div class="label">Executions</div></div>
      <div class="stat"><div class="value">${latency?.p50?.toFixed(1)||'–'}ms</div><div class="label">P50 Latency</div></div>
      <div class="stat"><div class="value">${latency?.p99?.toFixed(1)||'–'}ms</div><div class="label">P99 Latency</div></div>
    </div>
    <div class="tab-bar" data-tabs="analytics-trends,analytics-models,analytics-anomalies,analytics-patterns">
      <div class="tab active" data-action="switchTab" data-tab="analytics-trends">Cost Trends</div>
      <div class="tab" data-action="switchTab" data-tab="analytics-models">Model Usage</div>
      <div class="tab" data-action="switchTab" data-tab="analytics-anomalies">Anomalies</div>
      <div class="tab" data-action="switchTab" data-tab="analytics-patterns">Patterns</div>
    </div>
    <div id="analytics-trends" class="card"><h3>Cost Trends</h3>${trendHTML}</div>
    <div id="analytics-models" class="card" style="display:none"><h3>Model Usage</h3>${modelHTML}</div>
    <div id="analytics-anomalies" class="card" style="display:none"><h3>Anomalies</h3>${anomalyHTML}</div>
    <div id="analytics-patterns" class="card" style="display:none"><h3>Execution Patterns</h3>
      <div style="display:grid;grid-template-columns:1fr 1fr;gap:16px">
        <div><strong style="font-size:12px;color:var(--muted)">By Hour of Day</strong>
          <table><tr><th>Hour</th><th>Count</th></tr>
            ${patterns ? Array.from({length:24},(_, i) => patterns.by_hour[i] > 0 ? `<tr><td>${i}:00</td><td>${patterns.by_hour[i]}</td></tr>` : '').join('') : ''}
          </table></div>
        <div><strong style="font-size:12px;color:var(--muted)">By Day of Week</strong>
          <table><tr><th>Day</th><th>Count</th></tr>
            ${patterns ? ['Sun','Mon','Tue','Wed','Thu','Fri','Sat'].map((d,i) => patterns.by_day_of_week[i] > 0 ? `<tr><td>${d}</td><td>${patterns.by_day_of_week[i]}</td></tr>` : '').join('') : ''}
          </table></div>
      </div>
    </div>`;
}

// --- Debugger View ---
let debugExecId = '';

async function renderDebugger() {
  const main = document.getElementById('main-content');
  main.innerHTML = `
    <div class="card">
      <h3>Workflow Debugger</h3>
      <div style="display:flex;gap:8px;margin-bottom:12px">
        <input id="dbg-exec-id" placeholder="Execution ID" value="${escapeHTML(debugExecId)}"
          style="flex:1;padding:6px 10px;background:var(--bg);border:1px solid var(--border);border-radius:4px;color:var(--text);font-family:monospace;font-size:13px">
        <button data-action="loadDebugger" style="padding:6px 16px;background:var(--accent);color:#fff;border:none;border-radius:4px;cursor:pointer">Load</button>
      </div>
    </div>
    <div id="dbg-content">${debugExecId ? '<div id="loading">Loading debugger...</div>' : '<div class="empty">Enter an execution ID to start debugging</div>'}</div>`;
  if (debugExecId) await loadDebuggerData();
}

async function loadDebugger() {
  debugExecId = document.getElementById('dbg-exec-id').value.trim();
  if (!debugExecId) return;
  await renderDebugger();
}

async function loadDebuggerData() {
  const id = debugExecId;
  const [dag, timeline, breakpoints, scrubber, costBreakdown] = await Promise.all([
    fetchJSON(`${API}/debugger/${id}/dag`),
    fetchJSON(`${API}/debugger/${id}/timeline`),
    fetchJSON(`${API}/debugger/${id}/breakpoints`),
    fetchJSON(`${API}/debugger/${id}/scrubber`),
    fetchJSON(`${API}/debugger/${id}/cost-breakdown`)
  ]);

  const el = document.getElementById('dbg-content');

  // DAG tab
  let dagHTML = '<div class="empty">No DAG data</div>';
  if (dag && dag.nodes && dag.nodes.length > 0) {
    const w = (dag.width || 800) + 40;
    const h = (dag.height || 300) + 80;
    let edges = '';
    let nodes = '';
    dag.nodes.forEach(n => {
      const st = n.status || 'pending';
      nodes += `<div class="dag-node ${st}" style="left:${n.x+20}px;top:${n.y+20}px" data-action="dbgInspectStep" data-step-id="${escapeHTML(n.step_id)}">
        <div class="node-label">${escapeHTML(n.label)}</div>
        <div class="node-status">${st} · $${(n.cost||0).toFixed(4)}</div></div>`;
    });
    (dag.edges||[]).forEach(e => {
      const src = dag.nodes.find(n=>n.step_id===e.source_id);
      const tgt = dag.nodes.find(n=>n.step_id===e.target_id);
      if (src && tgt) edges += `<line x1="${src.x+80}" y1="${src.y+50}" x2="${tgt.x+80}" y2="${tgt.y+20}" />`;
    });
    dagHTML = `<div class="dag-container" style="height:${h}px"><svg class="dag-edges" viewBox="0 0 ${w} ${h}">${edges}</svg>${nodes}</div>`;
  }

  // Timeline tab
  let timelineHTML = '<div class="empty">No timeline data</div>';
  if (timeline && timeline.events && timeline.events.length > 0) {
    const colors = {completed:'var(--green)',running:'var(--accent)',failed:'var(--red)',pending:'var(--border)',skipped:'var(--muted)'};
    timelineHTML = `<div class="timeline">${timeline.events.map(ev => `
      <div class="timeline-item">
        <span style="min-width:100px;font-size:12px">${escapeHTML(ev.step_id)}</span>
        <div class="timeline-bar" style="width:${Math.max(20,Math.min(200,(ev.elapsed_ms||1)/10))}px;background:${colors[ev.status]||colors.pending}"></div>
        <span style="font-size:11px;color:var(--muted)">${ev.elapsed_ms}ms</span>
        <span class="status ${ev.status}">${ev.status}</span>
        <span style="font-size:11px;color:var(--muted)">$${(ev.cost||0).toFixed(4)}</span>
      </div>`).join('')}</div>`;
  }

  // Breakpoints tab
  let bpHTML = `<div style="display:flex;gap:8px;margin-bottom:12px">
    <input id="bp-step-id" placeholder="Step ID" style="flex:1;padding:6px 10px;background:var(--bg);border:1px solid var(--border);border-radius:4px;color:var(--text);font-size:13px">
    <select id="bp-type" style="padding:6px;background:var(--bg);border:1px solid var(--border);border-radius:4px;color:var(--text);font-size:13px">
      <option value="step_entry">Step Entry</option><option value="step_exit">Step Exit</option><option value="conditional">Conditional</option>
    </select>
    <button data-action="dbgSetBreakpoint" style="padding:6px 12px;background:var(--green);color:#fff;border:none;border-radius:4px;cursor:pointer">Add</button>
  </div>`;
  if (breakpoints && breakpoints.length > 0) {
    bpHTML += `<table><tr><th>Step</th><th>Type</th><th>Hits</th><th>Enabled</th><th></th></tr>
      ${breakpoints.map(bp => `<tr>
        <td style="font-family:monospace">${escapeHTML(bp.step_id)}</td>
        <td>${escapeHTML(bp.type)}</td><td>${bp.hit_count}</td>
        <td>${bp.enabled?'✓':'✗'}</td>
        <td><button data-action="dbgRemoveBreakpoint" data-step-id="${escapeHTML(bp.step_id)}" style="padding:2px 8px;background:var(--red);color:#fff;border:none;border-radius:3px;cursor:pointer;font-size:11px">Remove</button></td>
      </tr>`).join('')}</table>`;
  } else {
    bpHTML += '<div class="empty">No breakpoints set</div>';
  }

  // Scrubber tab
  let scrubberHTML = '<div class="empty">No scrubber data</div>';
  if (scrubber && scrubber.states && scrubber.states.length > 0) {
    scrubberHTML = `<div style="margin-bottom:12px">
      <input type="range" id="dbg-scrubber" min="0" max="${scrubber.states.length-1}" value="0"
        style="width:100%;accent-color:var(--accent)" data-action="dbgScrubberChange">
      <div style="display:flex;justify-content:space-between;font-size:11px;color:var(--muted)">
        <span>Step 0</span><span id="dbg-scrubber-label">Step 0: ${escapeHTML(scrubber.states[0].step_id)}</span><span>Step ${scrubber.states.length-1}</span>
      </div>
    </div>
    <div id="dbg-scrubber-detail" class="card" style="font-size:13px">
      <strong>${escapeHTML(scrubber.states[0].step_id)}</strong> · ${scrubber.states[0].phase} · $${(scrubber.states[0].cost_usd||0).toFixed(4)}
    </div>
    <div style="margin-top:12px;display:flex;gap:8px">
      <input id="dbg-diff-from" type="number" min="0" max="${scrubber.states.length-1}" value="0" placeholder="From" style="width:80px;padding:6px;background:var(--bg);border:1px solid var(--border);border-radius:4px;color:var(--text)">
      <input id="dbg-diff-to" type="number" min="0" max="${scrubber.states.length-1}" value="${Math.min(1,scrubber.states.length-1)}" placeholder="To" style="width:80px;padding:6px;background:var(--bg);border:1px solid var(--border);border-radius:4px;color:var(--text)">
      <button data-action="dbgComputeDiff" style="padding:6px 12px;background:var(--accent);color:#fff;border:none;border-radius:4px;cursor:pointer">Diff</button>
    </div>
    <div id="dbg-diff-result"></div>`;
    window._scrubberStates = scrubber.states;
  }

  // Cost breakdown tab
  let costHTML = '<div class="empty">No cost data</div>';
  if (costBreakdown && costBreakdown.steps && costBreakdown.steps.length > 0) {
    const maxCost = Math.max(...costBreakdown.steps.map(s=>s.cost), 0.0001);
    costHTML = `<div style="margin-bottom:12px;font-size:14px">Total: <strong>$${(costBreakdown.total_cost||0).toFixed(4)}</strong></div>
      ${costBreakdown.steps.map(s => `<div class="cost-bar">
        <span style="min-width:120px;font-size:12px">${escapeHTML(s.step_id)}</span>
        <div class="bar" style="width:${Math.max(4,(s.cost/maxCost)*200)}px"></div>
        <span class="cost-label">$${s.cost.toFixed(4)} (${s.percent.toFixed(1)}%)</span>
      </div>`).join('')}`;
  }

  // Step inspector panel
  let inspectorHTML = '<div id="dbg-inspector"><div class="empty">Click a DAG node to inspect a step</div></div>';

  el.innerHTML = `
    <div class="tab-bar" data-tabs="dbg-dag,dbg-timeline,dbg-bp,dbg-scrub,dbg-cost">
      <div class="tab active" data-action="switchTab" data-tab="dbg-dag">DAG</div>
      <div class="tab" data-action="switchTab" data-tab="dbg-timeline">Timeline</div>
      <div class="tab" data-action="switchTab" data-tab="dbg-bp">Breakpoints</div>
      <div class="tab" data-action="switchTab" data-tab="dbg-scrub">Time Travel</div>
      <div class="tab" data-action="switchTab" data-tab="dbg-cost">Costs</div>
    </div>
    <div id="dbg-dag" class="card">${dagHTML}${inspectorHTML}</div>
    <div id="dbg-timeline" class="card" style="display:none">${timelineHTML}</div>
    <div id="dbg-bp" class="card" style="display:none">${bpHTML}</div>
    <div id="dbg-scrub" class="card" style="display:none">${scrubberHTML}</div>
    <div id="dbg-cost" class="card" style="display:none">${costHTML}</div>`;
}

async function dbgInspectStep(stepId) {
  const detail = await fetchJSON(`${API}/debugger/${debugExecId}/inspect/${stepId}`);
  const el = document.getElementById('dbg-inspector');
  if (!detail) { el.innerHTML = '<div class="empty">Failed to load step details</div>'; return; }
  el.innerHTML = `<div class="card" style="margin-top:12px">
    <h3>Step: ${escapeHTML(detail.step_id)}</h3>
    <div style="display:grid;grid-template-columns:1fr 1fr;gap:12px;margin-top:8px">
      <div><strong style="font-size:12px;color:var(--muted)">Status</strong><div><span class="status ${detail.status}">${detail.status}</span></div></div>
      <div><strong style="font-size:12px;color:var(--muted)">Duration</strong><div>${detail.duration_ms}ms</div></div>
      <div><strong style="font-size:12px;color:var(--muted)">Cost</strong><div>$${(detail.cost||0).toFixed(4)}</div></div>
      <div><strong style="font-size:12px;color:var(--muted)">Snapshots</strong><div>${(detail.snapshots||[]).length}</div></div>
    </div>
    ${detail.input ? `<div style="margin-top:12px"><strong style="font-size:12px;color:var(--muted)">Input</strong><pre style="background:var(--bg);padding:8px;border-radius:4px;font-size:11px;overflow-x:auto;margin-top:4px">${escapeHTML(JSON.stringify(detail.input,null,2))}</pre></div>` : ''}
    ${detail.output ? `<div style="margin-top:12px"><strong style="font-size:12px;color:var(--muted)">Output</strong><pre style="background:var(--bg);padding:8px;border-radius:4px;font-size:11px;overflow-x:auto;margin-top:4px">${escapeHTML(JSON.stringify(detail.output,null,2))}</pre></div>` : ''}
  </div>`;
}

async function dbgSetBreakpoint() {
  const stepId = document.getElementById('bp-step-id').value.trim();
  const bpType = document.getElementById('bp-type').value;
  if (!stepId) return;
  await fetch(`${API}/debugger/${debugExecId}/breakpoints`, {
    method:'POST', headers:{'Content-Type':'application/json'},
    body: JSON.stringify({step_id: stepId, type: bpType})
  });
  await loadDebuggerData();
}

async function dbgRemoveBreakpoint(stepId) {
  await fetch(`${API}/debugger/${debugExecId}/breakpoints/${stepId}`, {method:'DELETE'});
  await loadDebuggerData();
}

function dbgScrubberChange(val) {
  const states = window._scrubberStates;
  if (!states || !states[val]) return;
  const s = states[val];
  document.getElementById('dbg-scrubber-label').textContent = `Step ${val}: ${s.step_id}`;
  document.getElementById('dbg-scrubber-detail').innerHTML = `<strong>${escapeHTML(s.step_id)}</strong> · ${escapeHTML(s.phase)} · $${(s.cost_usd||0).toFixed(4)}`;
}

async function dbgComputeDiff() {
  const from = document.getElementById('dbg-diff-from').value;
  const to = document.getElementById('dbg-diff-to').value;
  const diff = await fetchJSON(`${API}/debugger/${debugExecId}/diff?from=${from}&to=${to}`);
  const el = document.getElementById('dbg-diff-result');
  if (!diff) { el.innerHTML = '<div class="empty" style="margin-top:8px">No diff data</div>'; return; }
  const changes = Object.values(diff.changes || {});
  el.innerHTML = `<div class="card" style="margin-top:12px">
    <div style="font-size:13px;margin-bottom:8px">Cost Δ: <strong>$${(diff.cost_delta||0).toFixed(4)}</strong> · Time Δ: <strong>${diff.time_delta_ms||0}ms</strong></div>
    ${changes.length > 0 ? `<table><tr><th>Variable</th><th>Type</th><th>Old</th><th>New</th></tr>
      ${changes.map(c=>`<tr><td>${escapeHTML(c.key)}</td><td><span class="status ${c.type==='added'?'completed':c.type==='removed'?'failed':'running'}">${c.type}</span></td>
        <td style="font-size:11px;font-family:monospace">${c.old_value?escapeHTML(JSON.stringify(c.old_value)):'-'}</td>
        <td style="font-size:11px;font-family:monospace">${c.new_value?escapeHTML(JSON.stringify(c.new_value)):'-'}</td></tr>`).join('')}
    </table>` : '<div class="empty">No variable changes</div>'}
  </div>`;
}

function layoutDAG(steps) {
  const deps = {};
  const levels = {};
  steps.forEach(s => { deps[s.id] = s.dependencies || []; });

  function getLevel(id, visited = new Set()) {
    if (levels[id] !== undefined) return levels[id];
    if (visited.has(id)) return 0;
    visited.add(id);
    const d = deps[id] || [];
    levels[id] = d.length === 0 ? 0 : Math.max(...d.map(dep => getLevel(dep, visited))) + 1;
    return levels[id];
  }
  steps.forEach(s => getLevel(s.id));

  const byLevel = {};
  steps.forEach(s => {
    const l = levels[s.id] || 0;
    if (!byLevel[l]) byLevel[l] = [];
    byLevel[l].push(s.id);
  });

  const positions = {};
  Object.keys(byLevel).sort((a,b)=>a-b).forEach(l => {
    byLevel[l].forEach((id, i) => {
      positions[id] = { x: parseInt(l) * 200 + 20, y: i * 70 + 20 };
    });
  });
  return positions;
}

async function loadRecentExecutions() {
  const execs = await fetchJSON(`${API}/executions?limit=5`);
  const el = document.getElementById('recent-list');
  if (!execs || execs.length === 0) { el.innerHTML = '<div class="empty">No executions</div>'; return; }
  el.innerHTML = execs.map(e => `
    <div class="nav-item" data-action="viewExecution" data-id="${e.id}">
      <span class="${statusClass(e.status)}">${e.status}</span>
      <span style="font-size:11px;font-family:monospace;margin-left:4px">${e.id.substring(0,8)}…</span>
    </div>`).join('');
}

async function refresh() {
  switch(currentView) {
    case 'overview': await renderOverview(); break;
    case 'workflows': await renderWorkflows(); break;
    case 'executions': await renderExecutions(); break;
    case 'workers': await renderWorkers(); break;
    case 'analytics': await renderAnalytics(); break;
    case 'debugger': await renderDebugger(); break;
  }
  await loadRecentExecutions();
}

// Auto-refresh every 5 seconds
function startAutoRefresh() {
  if (refreshInterval) clearInterval(refreshInterval);
  refreshInterval = setInterval(refresh, 5000);
}

// Event delegation for dynamically generated elements
document.addEventListener('click', function(e) {
  const target = e.target.closest('[data-action]');
  if (!target) return;

  if (target.tagName === 'A') e.preventDefault();

  switch(target.dataset.action) {
    case 'showView': showView(target.dataset.view); break;
    case 'viewExecution': viewExecution(target.dataset.id); break;
    case 'switchTab': switchTab(target, target.dataset.tab); break;
    case 'loadDebugger': loadDebugger(); break;
    case 'dbgInspectStep': dbgInspectStep(target.dataset.stepId); break;
    case 'dbgSetBreakpoint': dbgSetBreakpoint(); break;
    case 'dbgRemoveBreakpoint': dbgRemoveBreakpoint(target.dataset.stepId); break;
    case 'dbgComputeDiff': dbgComputeDiff(); break;
  }
});

document.addEventListener('input', function(e) {
  const target = e.target.closest('[data-action]');
  if (!target) return;

  switch(target.dataset.action) {
    case 'dbgScrubberChange': dbgScrubberChange(target.value); break;
  }
});

document.addEventListener('DOMContentLoaded', () => { refresh(); startAutoRefresh(); });
