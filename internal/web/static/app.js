"use strict";

const api = async (path, options = {}) => {
  const response = await fetch(path, {
    headers: { "Content-Type": "application/json" },
    ...options,
  });
  const data = await response.json().catch(() => ({}));
  if (!response.ok) {
    throw new Error(data.error || `HTTP ${response.status}`);
  }
  return data;
};

const $ = (id) => document.getElementById(id);
const esc = (value) => String(value ?? "").replace(/[&<>"']/g, (ch) =>
  ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" }[ch]));
const pill = (kind) => `<span class="pill ${esc(kind)}">${esc(kind)}</span>`;

function toast(message, isError = false) {
  const element = $("toast");
  element.textContent = message;
  element.style.background = isError ? "#991b1b" : "#111827";
  element.classList.add("show");
  setTimeout(() => element.classList.remove("show"), 3200);
}

async function loadInstances() {
  const instances = await api("/api/instances");
  $("instances").innerHTML = instances.map((inst) => {
    const steps = Object.values(inst.nodeStates).map((state) =>
      `<tr><td class="mono">${esc(state.nodeId)}</td><td>${pill(state.status)}</td>
       <td>${state.attempts}</td><td class="muted">${esc(state.lastError || "")}</td></tr>`).join("");
    return `<div class="detail-box">
      <div class="card-head">
        <strong class="mono">${esc(inst.id)}</strong>
        ${pill(inst.status)}
      </div>
      <div class="kv">
        <span class="muted">绑定定义版本</span><strong>v${inst.definitionVersion}（升级不影响本实例）</strong>
        <span class="muted">当前步骤</span><span>${inst.currentStep}</span>
        <span class="muted">启动时间</span><span>${esc(new Date(inst.startedAt).toLocaleString())}</span>
      </div>
      <table><tr><th>节点</th><th>状态</th><th>尝试</th><th>错误</th></tr>${steps}</table>
      <div class="actions">
        ${inst.status === "running"
          ? `<button onclick="pauseInstance('${esc(inst.id)}')">暂停</button>` : ""}
        ${inst.status === "paused"
          ? `<button class="primary" onclick="resumeInstance('${esc(inst.id)}')">恢复</button>` : ""}
      </div>
    </div>`;
  }).join("") || `<p class="muted">暂无实例</p>`;
}

async function loadManualTasks() {
  const tasks = await api("/api/manual-tasks");
  $("manual-tasks").innerHTML = tasks.length ? `<table>
    <tr><th>任务</th><th>实例/节点</th><th>原因</th><th>状态</th><th>操作</th></tr>
    ${tasks.map((task) => `<tr>
      <td class="mono">${esc(task.id)}</td>
      <td><div class="mono">${esc(task.instanceId)}</div><div class="muted">${esc(task.nodeId)}</div></td>
      <td>${esc(task.reason)}<div class="muted">${esc(task.detail || "")}</div></td>
      <td>${pill(task.status)}</td>
      <td>${task.status === "pending" ? `
        <button class="primary" onclick="resolveTask('${esc(task.id)}', false)">标记已处理</button>
        <button class="danger" onclick="resolveTask('${esc(task.id)}', true)">忽略</button>`
        : `<span class="muted">${esc(task.resolvedBy || "")} · ${esc(task.resolution || "")}</span>`}</td>
    </tr>`).join("")}
  </table>` : `<p class="muted">人工队列为空</p>`;
}

async function loadHistory() {
  const events = await api("/api/history");
  const rows = [...events].reverse().slice(0, 60).map((event) =>
    `<tr><td class="mono">${event.seq}</td><td>${esc(new Date(event.at).toLocaleString())}</td>
     <td class="mono">${esc(event.type)}</td><td class="mono">${esc(event.instanceId || "")}</td>
     <td>${esc(event.message || "")}</td></tr>`).join("");
  $("history").innerHTML = events.length ? `<table>
    <tr><th>#</th><th>时间</th><th>事件</th><th>实例</th><th>说明</th></tr>${rows}</table>
    <p class="muted">仅展示最近 60 条；底层 history.jsonl 只追加，任何操作都不会重写历史。</p>`
    : `<p class="muted">暂无历史事件</p>`;
}

async function refreshAll() {
  try {
    await Promise.all([
      loadWorkflows(), loadSimulations(), loadInstances(),
      loadManualTasks(), loadHistory(),
    ]);
  } catch (error) {
    toast(error.message, true);
  }
}

window.applySimulation = async (id) => {
  try {
    await api(`/api/simulations/${id}/apply`, { method: "POST" });
    toast("升级已应用：运行中实例继续绑定旧版本，新实例使用新版本");
    await refreshAll();
  } catch (error) {
    toast(error.message, true);
  }
};

window.pauseInstance = async (id) => {
  try { await api(`/api/instances/${id}/pause`, { method: "POST" }); await refreshAll(); }
  catch (error) { toast(error.message, true); }
};

window.resumeInstance = async (id) => {
  try { await api(`/api/instances/${id}/resume`, { method: "POST" }); await refreshAll(); }
  catch (error) { toast(error.message, true); }
};

window.resolveTask = async (id, ignore) => {
  const resolution = ignore ? "operator ignored" : "operator mapped manually";
  try {
    await api(`/api/manual-tasks/${id}/resolve`, {
      method: "POST",
      body: JSON.stringify({ resolution, operator: "console-operator", ignore }),
    });
    toast(ignore ? "任务已忽略" : "任务已标记处理");
    await refreshAll();
  } catch (error) {
    toast(error.message, true);
  }
};

$("refresh-all").addEventListener("click", refreshAll);
$("show-diff").addEventListener("click", loadDiff);

$("start-instance").addEventListener("click", async () => {
  try {
    const instance = await api(`/api/workflows/${"order-fulfillment"}/instances`, {
      method: "POST",
      body: JSON.stringify({ input: { recordCount: 12 } }),
    });
    toast(`实例 ${instance.id} 已启动，绑定 v${instance.definitionVersion}`);
    await refreshAll();
  } catch (error) {
    toast(error.message, true);
  }
});

$("mock-upgrade").addEventListener("click", async () => {
  try {
    const result = await api(`/api/workflows/${"order-fulfillment"}/mock-upgrade`, { method: "POST" });
    toast(`v${result.simulation.toVersion} 快照已保留，迁移模拟已生成`);
    await refreshAll();
    await loadDiff();
  } catch (error) {
    toast(error.message, true);
  }
});

$("custom-upgrade").addEventListener("click", async () => {
  try {
    const nodes = JSON.parse($("custom-json").value);
    const result = await api(`/api/workflows/${"order-fulfillment"}/upgrades/preview`, {
      method: "POST",
      body: JSON.stringify({ nodes }),
    });
    toast(`自定义 v${result.simulation.toVersion} 已发布并完成模拟`);
    $("custom-json").value = "";
    await refreshAll();
  } catch (error) {
    toast(error.message, true);
  }
});

refreshAll().then(loadDiff);
setInterval(refreshAll, 4000);

async function loadWorkflows() {
  const workflows = await api("/api/workflows");
  $("workflows").innerHTML = workflows.map((wf) => `
    <div class="detail-box">
      <div class="kv">
        <span class="muted">工作流</span><strong>${esc(wf.id)}</strong>
        <span class="muted">最新版本</span><span>v${wf.latestVersion}</span>
        <span class="muted">保留快照数</span><span>${wf.snapshots}（旧快照不可覆盖）</span>
      </div>
    </div>`).join("") || `<p class="muted">暂无工作流</p>`;

  if (workflows.length) {
    $("diff-to").value = workflows[0].latestVersion;
  }
}

async function loadDiff() {
  const from = $("diff-from").value;
  const to = $("diff-to").value;
  const id = "order-fulfillment";
  try {
    const diffData = await api(`/api/diff/${id}/from/${from}/to/${to}`);
    const rows = diffData.changes.map((change) => {
      const configRows = (change.configChanges || []).map((c) =>
        `<tr><td class="mono">${esc(c.path)}</td><td class="mono">${esc(JSON.stringify(c.before))}</td>
         <td class="mono">${esc(JSON.stringify(c.after))}</td></tr>`).join("");
      return `<tr>
        <td class="mono">${esc(change.nodeId)}</td>
        <td>${pill(change.kind)}</td>
        <td>${configRows ? `<table><tr><th>路径</th><th>旧值</th><th>新值</th></tr>${configRows}</table>`
          : '<span class="muted">无配置级差异</span>'}</td>
      </tr>`;
    }).join("");
    $("diff-view").innerHTML =
      `<p class="muted">v${diffData.fromVersion} → v${diffData.toVersion} ·
       结构性变更：${diffData.changes.some((c) =>
         ["added", "removed", "semantic"].includes(c.kind)) ? "是" : "否"}</p>
       <table><tr><th>节点</th><th>变更类型</th><th>配置差异</th></tr>${rows}</table>`;
  } catch (error) {
    $("diff-view").innerHTML = `<p class="muted">${esc(error.message)}</p>`;
  }
}

async function loadSimulations() {
  const simulations = await api("/api/simulations");
  $("simulations").innerHTML = simulations.map((sim) => {
    const instanceRows = sim.instances.map((im) => {
      const steps = im.remainingStepDiffs.map((step) =>
        `<tr><td class="mono">${esc(step.nodeId)}</td><td>${esc(step.nodeName)}</td>
         <td>${pill(step.currentStatus)}</td>
         <td class="${step.mappable ? "step-mappable" : "step-unmappable"}">
           ${step.mappable ? "可自动映射" : "进入人工队列"}</td>
         <td class="muted">${esc(step.reason || "")}</td></tr>`).join("");
      return `<div class="detail-box">
        <div class="kv">
          <span class="muted">实例</span><span class="mono">${esc(im.instanceId)}</span>
          <span class="muted">当前/目标版本</span><span>v${im.boundVersion} → v${im.targetVersion}（保持绑定）</span>
          <span class="muted">策略</span><span>${esc(im.strategy)}</span>
          <span class="muted">不可映射步骤</span><span class="step-unmappable">${im.unmappableCount}</span>
        </div>
        <table><tr><th>剩余节点</th><th>名称</th><th>当前状态</th><th>映射结论</th><th>原因</th></tr>
          ${steps || '<tr><td colspan="5" class="muted">无剩余步骤</td></tr>'}</table>
      </div>`;
    }).join("");
    return `<div class="detail-box">
      <div class="card-head">
        <strong class="mono">${esc(sim.id)}</strong>
        ${sim.applied
          ? `<span class="pill resolved">已应用 · ${esc(new Date(sim.appliedAt).toLocaleString())}</span>`
          : `<button class="primary" onclick="applySimulation('${esc(sim.id)}')">应用升级（新版本仅对新实例生效）</button>`}
      </div>
      <p class="muted">v${sim.fromVersion} → v${sim.toVersion} ·
        人工任务 ${sim.manualTaskIds.length} 个 · 生成于 ${esc(new Date(sim.createdAt).toLocaleString())}</p>
      ${instanceRows || '<p class="muted">没有运行中的实例受影响</p>'}
    </div>`;
  }).join("") || `<p class="muted">暂无迁移模拟</p>`;
}
