const statuses = [
  ["pending", "#526071"],
  ["running", "#1f65d6"],
  ["waiting", "#a65f00"],
  ["succeeded", "#137a4b"],
  ["failed", "#b42318"],
  ["canceled", "#637083"],
];

const statusColors = new Map([
  ["pending", { fill: "#f8fafc", stroke: "#526071", text: "#172033" }],
  ["running", { fill: "#e8f0ff", stroke: "#1f65d6", text: "#1f65d6" }],
  ["waiting", { fill: "#fff5e8", stroke: "#a65f00", text: "#a65f00" }],
  ["succeeded", { fill: "#eaf7ef", stroke: "#137a4b", text: "#137a4b" }],
  ["failed", { fill: "#fff0ef", stroke: "#b42318", text: "#b42318" }],
  ["blocked", { fill: "#fff0ef", stroke: "#b42318", text: "#b42318" }],
  ["canceled", { fill: "#eef1f5", stroke: "#637083", text: "#637083" }],
  ["skipped", { fill: "#eef1f5", stroke: "#637083", text: "#637083" }],
]);

let selectedInstanceID = "";
let selectedDetail = null;

function setText(id, value) {
  document.getElementById(id).textContent = String(value);
}

function statusBadge(status) {
  return `<span class="badge ${escapeHTML(status)}">${escapeHTML(status)}</span>`;
}

function escapeHTML(value) {
  return String(value ?? "")
    .replaceAll("&", "&amp;")
    .replaceAll("<", "&lt;")
    .replaceAll(">", "&gt;")
    .replaceAll('"', "&quot;")
    .replaceAll("'", "&#39;");
}

function formatTime(value) {
  if (!value) return "-";
  const date = new Date(value);
  if (Number.isNaN(date.getTime())) return "-";
  return date.toLocaleString();
}

async function fetchJSON(path, options) {
  const res = await fetch(path, { cache: "no-store", ...(options || {}) });
  if (!res.ok) {
    let message = `daemon returned HTTP ${res.status}`;
    try {
      const body = await res.json();
      if (body.error) message = body.error;
    } catch (_) {
      // Keep the HTTP status message when the response is not JSON.
    }
    throw new Error(message);
  }
  return res.json();
}

function renderRows(counts, total) {
  const list = document.getElementById("status-list");
  list.replaceChildren();
  statuses.forEach((item) => {
    const name = item[0];
    const color = item[1];
    const count = counts[name] || 0;
    const pct = total > 0 ? Math.round((count / total) * 100) : 0;
    const row = document.createElement("div");
    row.className = "status-row";
    row.innerHTML = "<div class=\"status-name\"><span class=\"dot\"></span><span></span></div><div class=\"bar\"><span></span></div><div class=\"count\"></div>";
    row.querySelector(".dot").style.background = color;
    row.querySelector(".status-name span:last-child").textContent = name;
    row.querySelector(".bar span").style.width = `${pct}%`;
    row.querySelector(".bar span").style.background = color;
    row.querySelector(".count").textContent = count;
    list.appendChild(row);
  });
}

function setDaemonState(ok, text) {
  const state = document.getElementById("daemon-state");
  state.className = `state ${ok ? "ok" : "bad"}`;
  state.querySelector(".dot").style.background = ok ? "#137a4b" : "#b42318";
  state.querySelector("span:last-child").textContent = text;
}

async function refreshStatus() {
  const error = document.getElementById("error");
  try {
    const data = await fetchJSON("/v1/status");
    const store = data.store || {};
    const counts = store.instances_by_status || {};
    setText("workflow-definitions", store.workflow_definitions || 0);
    setText("workflow-instances", store.workflow_instances || 0);
    setText("runnable-instances", store.runnable_instances || 0);
    setText("waiting-instances", store.waiting_instances || 0);
    renderRows(counts, store.workflow_instances || 0);
    setDaemonState(true, data.status || "ok");
    setText("detail-status", data.status || "ok");
    setText("detail-updated", data.time ? formatTime(data.time) : formatTime(new Date()));
    error.style.display = "none";
  } catch (err) {
    setDaemonState(false, "offline");
    setText("detail-status", "offline");
    error.textContent = err.message;
    error.style.display = "block";
  }
}

async function refreshInstances() {
  const data = await fetchJSON("/v1/workflow-instances");
  const instances = data.instances || [];
  const tbody = document.getElementById("instances-body");
  const empty = document.getElementById("instances-empty");
  tbody.replaceChildren();
  empty.style.display = instances.length === 0 ? "block" : "none";
  instances.forEach((instance) => {
    const row = document.createElement("tr");
    row.className = `instance-row ${instance.id === selectedInstanceID ? "selected" : ""}`;
    row.innerHTML = `
      <td class="id-cell" title="${escapeHTML(instance.id)}">${escapeHTML(instance.id)}</td>
      <td>${escapeHTML(instance.workflow_id)}</td>
      <td>v${escapeHTML(instance.workflow_version || 1)}</td>
      <td>${statusBadge(instance.status)}</td>
      <td>${escapeHTML(formatTime(instance.updated_at))}</td>
    `;
    row.addEventListener("click", () => selectInstance(instance.id));
    tbody.appendChild(row);
  });
  if (!selectedInstanceID && instances.length > 0) {
    await selectInstance(instances[0].id);
  } else if (selectedInstanceID) {
    await loadSelectedDetail();
  }
}

async function selectInstance(id) {
  selectedInstanceID = id;
  document.querySelectorAll(".instance-row").forEach((row) => row.classList.remove("selected"));
  const rows = Array.from(document.querySelectorAll(".instance-row"));
  const row = rows.find((candidate) => candidate.querySelector(".id-cell")?.textContent === id);
  if (row) row.classList.add("selected");
  await loadSelectedDetail();
}

async function loadSelectedDetail() {
  if (!selectedInstanceID) return;
  selectedDetail = await fetchJSON(`/v1/workflow-instances/${encodeURIComponent(selectedInstanceID)}`);
  const logs = await fetchJSON(`/v1/workflow-instances/${encodeURIComponent(selectedInstanceID)}/logs`);
  renderDetail(selectedDetail, logs || []);
}

function renderDetail(detail, logs) {
  document.getElementById("detail-empty").style.display = "none";
  document.getElementById("detail-content").style.display = "block";
  setText("selected-instance", `${detail.instance.workflow_id} v${detail.instance.workflow_version || detail.version || 1} / ${detail.instance.id}`);
  renderDAG(detail);
  renderEventForm(detail);
  renderContext(detail.instance.context);
  renderLogs(logs);
}

function renderDAG(detail) {
  const nodeStates = new Map((detail.nodes || []).map((node) => [node.node_id, node]));
  renderDAGGraph(detail, nodeStates);
  const list = document.getElementById("dag-list");
  list.replaceChildren();
  (detail.definition.nodes || []).forEach((node) => {
    const state = nodeStates.get(node.id) || {};
    const needs = node.needs && node.needs.length > 0 ? node.needs.join(", ") : "root";
    const action = node.wait_event ? "wait_event" : `run: ${node.run?.command || ""}`;
    const el = document.createElement("div");
    el.className = "dag-node";
    el.innerHTML = `
      <div class="dag-node-title">
        <span>${escapeHTML(node.id)}</span>
        ${statusBadge(state.status || "pending")}
      </div>
      <div class="dag-node-meta">needs: ${escapeHTML(needs)}</div>
      <div class="dag-node-meta">${escapeHTML(action)}</div>
      ${node.if ? `<div class="dag-node-meta">if: ${escapeHTML(node.if)}</div>` : ""}
      ${state.error ? `<div class="dag-node-meta">error: ${escapeHTML(state.error)}</div>` : ""}
    `;
    list.appendChild(el);
  });
}

function renderDAGGraph(detail, nodeStates) {
  const svg = document.getElementById("dag-graph");
  svg.replaceChildren();
  const nodes = detail.definition.nodes || [];
  if (nodes.length === 0) {
    svg.setAttribute("viewBox", "0 0 320 80");
    return;
  }

  const layout = computeDAGLayout(nodes);
  const maxLayerSize = Math.max(...layout.layers.map((layer) => layer.length), 1);
  const margin = 24;
  const nodeWidth = 150;
  const nodeHeight = 50;
  const xGap = 52;
  const yGap = 84;
  const width = Math.max(320, margin * 2 + maxLayerSize * nodeWidth + (maxLayerSize - 1) * xGap);
  const height = Math.max(120, margin * 2 + layout.layers.length * nodeHeight + (layout.layers.length - 1) * yGap);

  layout.layers.forEach((layer, layerIndex) => {
    const layerWidth = layer.length * nodeWidth + Math.max(0, layer.length - 1) * xGap;
    const startX = (width - layerWidth) / 2;
    layer.forEach((node, nodeIndex) => {
      layout.positions.set(node.id, {
        x: startX + nodeIndex * (nodeWidth + xGap),
        y: margin + layerIndex * (nodeHeight + yGap),
      });
    });
  });

  svg.setAttribute("viewBox", `0 0 ${width} ${height}`);
  svg.appendChild(createArrowMarker());

  nodes.forEach((node) => {
    (node.needs || []).forEach((need) => {
      const from = layout.positions.get(need);
      const to = layout.positions.get(node.id);
      if (!from || !to) return;
      svg.appendChild(createEdge(
        from.x + nodeWidth / 2,
        from.y + nodeHeight,
        to.x + nodeWidth / 2,
        to.y,
      ));
    });
  });

  nodes.forEach((node) => {
    const pos = layout.positions.get(node.id);
    if (!pos) return;
    const state = nodeStates.get(node.id) || {};
    svg.appendChild(createGraphNode(node, state.status || "pending", pos.x, pos.y, nodeWidth, nodeHeight));
  });
}

function computeDAGLayout(nodes) {
  const nodeByID = new Map(nodes.map((node) => [node.id, node]));
  const depthByID = new Map(nodes.map((node) => [node.id, 0]));

  // The workflow validator rejects cycles; this bounded pass keeps the UI defensive for older data.
  for (let i = 0; i < nodes.length; i += 1) {
    nodes.forEach((node) => {
      const needs = (node.needs || []).filter((need) => nodeByID.has(need));
      if (needs.length === 0) return;
      const depth = Math.max(...needs.map((need) => depthByID.get(need) || 0)) + 1;
      depthByID.set(node.id, Math.max(depthByID.get(node.id) || 0, depth));
    });
  }

  const layers = [];
  nodes.forEach((node) => {
    const depth = depthByID.get(node.id) || 0;
    if (!layers[depth]) layers[depth] = [];
    layers[depth].push(node);
  });

  return { layers: layers.filter(Boolean), positions: new Map() };
}

function createArrowMarker() {
  const defs = svgEl("defs");
  const marker = svgEl("marker", {
    id: "dag-arrow",
    markerWidth: "8",
    markerHeight: "8",
    refX: "7",
    refY: "4",
    orient: "auto",
    markerUnits: "strokeWidth",
  });
  const path = svgEl("path", { d: "M 0 0 L 8 4 L 0 8 z", fill: "#a7b0be" });
  marker.appendChild(path);
  defs.appendChild(marker);
  return defs;
}

function createEdge(x1, y1, x2, y2) {
  const midY = y1 + Math.max(28, (y2 - y1) / 2);
  return svgEl("path", {
    d: `M ${x1} ${y1} C ${x1} ${midY}, ${x2} ${midY}, ${x2} ${y2}`,
    class: "dag-edge",
    "marker-end": "url(#dag-arrow)",
  });
}

function createGraphNode(node, status, x, y, width, height) {
  const colors = statusColors.get(status) || statusColors.get("pending");
  const group = svgEl("g", { class: "dag-graph-node" });
  group.appendChild(svgEl("rect", {
    x,
    y,
    width,
    height,
    rx: "8",
    fill: colors.fill,
    stroke: colors.stroke,
  }));
  const title = svgEl("text", { x: x + 12, y: y + 21, class: "dag-graph-title" });
  title.textContent = truncateLabel(node.id, 18);
  const meta = svgEl("text", { x: x + 12, y: y + 39, class: "dag-graph-meta", fill: colors.text });
  meta.textContent = status;
  group.appendChild(title);
  group.appendChild(meta);
  return group;
}

function truncateLabel(value, max) {
  const text = String(value || "");
  return text.length > max ? `${text.slice(0, max - 3)}...` : text;
}

function svgEl(name, attrs) {
  const el = document.createElementNS("http://www.w3.org/2000/svg", name);
  Object.entries(attrs || {}).forEach(([key, value]) => el.setAttribute(key, value));
  return el;
}

function renderEventForm(detail) {
  const nodeStates = new Map((detail.nodes || []).map((node) => [node.node_id, node]));
  const waitNodes = (detail.definition.nodes || []).filter((node) => {
    const state = nodeStates.get(node.id);
    return node.wait_event && state && state.status === "waiting";
  });
  const form = document.getElementById("event-form");
  const empty = document.getElementById("event-empty");
  const select = document.getElementById("event-node");
  select.replaceChildren();
  if (waitNodes.length === 0) {
    form.classList.remove("active");
    empty.style.display = "block";
    return;
  }
  waitNodes.forEach((node) => {
    const option = document.createElement("option");
    option.value = node.id;
    option.textContent = node.id;
    select.appendChild(option);
  });
  empty.style.display = "none";
  form.classList.add("active");
  setText("event-message", "");
}

function renderContext(contextValue) {
  const view = document.getElementById("context-view");
  try {
    view.textContent = JSON.stringify(JSON.parse(contextValue || "{}"), null, 2);
  } catch (_) {
    view.textContent = contextValue || "{}";
  }
}

function renderLogs(logs) {
  const list = document.getElementById("logs-list");
  list.replaceChildren();
  if (logs.length === 0) {
    const empty = document.createElement("div");
    empty.className = "log-row";
    empty.textContent = "No logs yet.";
    list.appendChild(empty);
    return;
  }
  logs.forEach((log) => {
    const row = document.createElement("div");
    row.className = "log-row";
    row.innerHTML = `
      <div class="log-meta">${escapeHTML(formatTime(log.created_at))} ${escapeHTML(log.level)} ${escapeHTML(log.node_id || "workflow")}</div>
      <div class="log-message">${escapeHTML(log.message)}</div>
    `;
    list.appendChild(row);
  });
}

async function sendEvent(event) {
  event.preventDefault();
  const message = document.getElementById("event-message");
  message.className = "form-message";
  if (!selectedInstanceID) return;
  let body;
  try {
    body = JSON.parse(document.getElementById("event-body").value || "{}");
  } catch (err) {
    message.className = "form-message error-text";
    message.textContent = `Invalid JSON: ${err.message}`;
    return;
  }
  try {
    await fetchJSON(`/v1/workflow-instances/${encodeURIComponent(selectedInstanceID)}/events`, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({
        node_id: document.getElementById("event-node").value,
        event: body,
      }),
    });
    message.textContent = "Event queued.";
    await refreshAll();
  } catch (err) {
    message.className = "form-message error-text";
    message.textContent = err.message;
  }
}

async function refreshAll() {
  await refreshStatus();
  await refreshInstances();
}

document.getElementById("refresh-button").addEventListener("click", refreshAll);
document.getElementById("event-form").addEventListener("submit", sendEvent);

refreshAll();
setInterval(refreshAll, 5000);
