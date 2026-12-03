// PromptGate UI bootstrap. Sections are filled in progressively.
const state = { templates: [], selected: null, data: null, releases: [], migrations: [] };

window.addEventListener("DOMContentLoaded", () => {
  document.getElementById("status").textContent = "ready";
  loadTemplates();
});

async function api(path, options) {
  const res = await fetch(path, options);
  const body = await res.json().catch(() => ({}));
  if (!res.ok) throw new Error(body.error || `HTTP ${res.status}`);
  return body;
}

async function loadTemplates() {
  const out = await api("/api/templates");
  state.templates = out.templates || [];
  renderTemplateList();
  if (state.templates.length) selectTemplate(state.templates[0].id);
}

function renderTemplateList() {
  const el = document.getElementById("template-list");
  el.innerHTML = `<h2>模板</h2>`;
  for (const t of state.templates) {
    const btn = document.createElement("button");
    btn.className = "template-item" + (state.selected === t.id ? " active" : "");
    btn.innerHTML = `${escapeHtml(t.name)}<small>${escapeHtml(t.id)} · ${escapeHtml(t.version)}</small>`;
    btn.onclick = () => selectTemplate(t.id);
    el.appendChild(btn);
  }
}

function escapeHtml(s) {
  return String(s).replace(/[&<>"']/g, c => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" }[c]));
}

async function selectTemplate(id) {
  state.selected = id;
  state.mock = null;
  state.selectedRelease = null;
  state.lastMigration = null;
  state.renameResult = null;
  await refreshData();
  renderTemplateList();
  renderWorkspace();
}

async function refreshData() {
  const id = encodeURIComponent(state.selected);
  const [data, rel, mig] = await Promise.all([
    api(`/api/templates/${id}`),
    api(`/api/templates/${id}/releases`),
    api(`/api/templates/${id}/migrations`),
  ]);
  state.data = data;
  state.releases = rel.releases || [];
  state.migrations = mig.migrations || [];
}

function renderWorkspace() {
  const el = document.getElementById("workspace");
  const t = state.data.template;
  el.innerHTML = `
    <div class="card">
      <h2>模板草稿 <span id="save-state" class="badge ok">已保存</span></h2>
      <div class="row">
        <label>名称 <input id="t-name" value="${escapeHtml(t.name)}"></label>
        <label>发布版本 <input id="t-version" value="${escapeHtml(t.version)}"></label>
        <label>上一版本 <input value="${escapeHtml(t.prevVersion || "—")}" disabled></label>
      </div>
      <label style="margin-top:10px">模板正文
        <textarea id="t-body" spellcheck="false">${escapeHtml(t.body)}</textarea>
      </label>
      <div class="muted" style="margin-top:6px">语法：<code>{{var}}</code>、<code>{{#if cond}}</code>、<code>{{else if cond}}</code>、<code>{{else}}</code>、<code>{{/if}}</code></div>
      <h3>变量声明</h3>
      <table>
        <thead><tr><th>名称</th><th>类型</th><th>必填</th><th>枚举值 / 默认值(JSON)</th><th></th></tr></thead>
        <tbody id="var-rows"></tbody>
      </table>
      <div class="actions"><button id="add-var">+ 添加变量</button></div>
      <h3>示例（旧输入与过期示例在此暴露）</h3>
      <label>示例 JSON <textarea id="t-examples" class="tall" spellcheck="false">${escapeHtml(JSON.stringify(t.examples || [], null, 2))}</textarea></label>
      <div class="actions">
        <button id="save-btn">保存草稿</button>
        <button id="validate-btn">校验变量 / 类型 / 示例</button>
        <button id="publish-btn" class="primary">发布</button>
        <button id="mock-missing" class="danger">本地模拟缺失变量</button>
        <button id="mock-stale" class="danger">本地模拟示例过期</button>
        <button id="mock-type" class="danger">本地模拟类型不匹配</button>
      </div>
    </div>
    <div id="analysis-card"></div>
    <div id="mock-card"></div>
    <div class="two-col">
      <div class="card" id="releases-card"></div>
      <div class="card" id="rename-card"></div>
    </div>
    <div id="migrations-card"></div>
  `;
  renderVarRows(t.variables || []);
  bindEditorActions();
  renderAnalysis(document.getElementById("analysis-card"), state.data.analysis, "发布前校验");
  renderMock();
  renderReleases();
  renderRenameCard();
  renderMigrations();
}

function bindEditorActions() {
  document.getElementById("add-var").onclick = () => addVarRow({ name: "", type: "string", required: true });
  document.getElementById("save-btn").onclick = saveDraft;
  document.getElementById("validate-btn").onclick = validateDraft;
  document.getElementById("publish-btn").onclick = publishDraft;
  document.getElementById("mock-missing").onclick = () => runMock("missing_variable");
  document.getElementById("mock-stale").onclick = () => runMock("stale_example");
  document.getElementById("mock-type").onclick = () => runMock("type_mismatch");
}

function renderVarRows(variables) {
  const body = document.getElementById("var-rows");
  body.innerHTML = "";
  variables.forEach(v => addVarRow(v));
}

function addVarRow(v) {
  const body = document.getElementById("var-rows");
  const tr = document.createElement("tr");
  tr.innerHTML = `
    <td><input class="v-name" value="${escapeHtml(v.name || "")}"></td>
    <td><select class="v-type">
      ${["string", "number", "bool", "enum"].map(t => `<option ${v.type === t ? "selected" : ""}>${t}</option>`).join("")}
    </select></td>
    <td style="text-align:center"><input class="v-required" type="checkbox" ${v.required ? "checked" : ""}></td>
    <td><input class="v-extra" placeholder='["formal","friendly"] 或 12' value="${escapeHtml(extraValue(v))}"></td>
    <td><button class="danger v-remove">移除</button></td>
  `;
  tr.querySelector(".v-remove").onclick = () => tr.remove();
  body.appendChild(tr);
}

function extraValue(v) {
  if (v.type === "enum" && v.enum && v.enum.length) return JSON.stringify(v.enum);
  if (v.default !== undefined) return JSON.stringify(v.default);
  return "";
}

function collectTemplate() {
  const descriptions = {};
  for (const v of (state.data.template.variables || [])) descriptions[v.name] = v.description;
  const variables = [...document.querySelectorAll("#var-rows tr")].map(tr => {
    const name = tr.querySelector(".v-name").value.trim();
    const type = tr.querySelector(".v-type").value;
    const required = tr.querySelector(".v-required").checked;
    const extra = tr.querySelector(".v-extra").value.trim();
    const v = { name, type, required };
    if (descriptions[name]) v.description = descriptions[name];
    if (extra) {
      let parsed;
      try { parsed = JSON.parse(extra); } catch (e) {
        throw new Error(`变量 ${name || "(未命名)"} 的枚举值/默认值不是合法 JSON`);
      }
      if (type === "enum") v.enum = parsed; else v.default = parsed;
    }
    return v;
  });
  let examples;
  try {
    examples = JSON.parse(document.getElementById("t-examples").value || "[]");
  } catch (e) {
    throw new Error("示例 JSON 解析失败：" + e.message);
  }
  if (!Array.isArray(examples)) throw new Error("示例 JSON 必须是数组");
  return {
    id: state.selected,
    name: document.getElementById("t-name").value.trim(),
    version: document.getElementById("t-version").value.trim(),
    body: document.getElementById("t-body").value,
    variables,
    examples,
  };
}

function setSaveState(text, kind) {
  const el = document.getElementById("save-state");
  if (!el) return;
  el.textContent = text;
  el.className = "badge " + (kind || "warn");
}

async function saveDraft() {
  try {
    setSaveState("保存中…", "warn");
    const tpl = collectTemplate();
    const out = await api(`/api/templates/${encodeURIComponent(state.selected)}`, {
      method: "PUT", headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ template: tpl }),
    });
    state.data = out;
    await refreshLists();
    renderWorkspace();
    renderAnalysis(document.getElementById("analysis-card"), out.analysis, "发布前校验");
    setSaveState("已保存", "ok");
  } catch (e) {
    setSaveState("保存失败", "error");
    alert(e.message);
  }
}

async function refreshLists() {
  const id = encodeURIComponent(state.selected);
  const [rel, mig] = await Promise.all([
    api(`/api/templates/${id}/releases`),
    api(`/api/templates/${id}/migrations`),
  ]);
  state.releases = rel.releases || [];
  state.migrations = mig.migrations || [];
}

async function validateDraft() {
  try {
    setSaveState("校验中…", "warn");
    const tpl = collectTemplate();
    const out = await api(`/api/templates/${encodeURIComponent(state.selected)}/validate`, {
      method: "POST", headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ template: tpl }),
    });
    renderAnalysis(document.getElementById("analysis-card"), out.analysis, "发布前校验（未保存草稿）");
    setSaveState(out.analysis.ok ? "校验通过" : "校验有阻塞项", out.analysis.ok ? "ok" : "error");
  } catch (e) {
    setSaveState("校验失败", "error");
    alert(e.message);
  }
}

async function publishDraft() {
  try {
    setSaveState("发布中…", "warn");
    const tpl = collectTemplate();
    const res = await fetch(`/api/templates/${encodeURIComponent(state.selected)}/publish`, {
      method: "POST", headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ template: tpl }),
    });
    const body = await res.json().catch(() => ({}));
    if (!res.ok) {
      if (body.analysis) renderAnalysis(document.getElementById("analysis-card"), body.analysis, "发布被拦截");
      setSaveState("发布被拦截", "error");
      alert(body.error || "发布失败");
      return;
    }
    state.selectedRelease = body.release;
    state.data = await api(`/api/templates/${encodeURIComponent(state.selected)}`);
    await refreshLists();
    renderWorkspace();
    setSaveState("已发布 " + body.release.version, "ok");
  } catch (e) {
    setSaveState("发布失败", "error");
    alert(e.message);
  }
}

async function runMock(scenario) {
  try {
    const out = await api(`/api/templates/${encodeURIComponent(state.selected)}/mock`, {
      method: "POST", headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ scenario }),
    });
    state.mock = out;
    renderMock();
  } catch (e) {
    alert(e.message);
  }
}

function renderAnalysis(container, analysis, title) {
  if (!container) return;
  if (!analysis) { container.innerHTML = ""; return; }
  const issues = (analysis.issues || []).map(i => `
    <div class="issue ${i.severity}">
      <span class="badge ${i.severity === "error" ? "error" : "warn"}">${escapeHtml(i.severity)}</span>
      <code>${escapeHtml(i.code)}</code>
      ${escapeHtml(i.message)}
      ${i.variable ? `<span class="muted"> · var=${escapeHtml(i.variable)}</span>` : ""}
      ${i.example ? `<span class="muted"> · example=${escapeHtml(i.example)}</span>` : ""}
      ${i.branch ? `<span class="muted"> · branch=${escapeHtml(i.branch)}</span>` : ""}
    </div>`).join("");
  const usage = (analysis.usage || []).map(u => `
    <tr>
      <td><code>${escapeHtml(u.name)}</code>${u.declared ? "" : ' <span class="badge error">未声明</span>'}</td>
      <td>${escapeHtml(u.type || "—")}</td>
      <td>${u.root ? "根级" : ""}${u.root && (u.branches || []).length ? " · " : ""}${(u.labels || []).map(escapeHtml).join("<br>") || (u.root ? "" : "—")}</td>
    </tr>`).join("");
  const branches = (analysis.branches || []).map(b => `
    <tr><td><code>${escapeHtml(b.id)}</code></td><td>${escapeHtml(b.label)}</td><td>${(b.variables || []).map(escapeHtml).join(", ") || "—"}</td></tr>
  `).join("");
  container.innerHTML = `
    <div class="card">
      <h2>${escapeHtml(title)} <span class="badge ${analysis.ok ? "ok" : "error"}">${analysis.ok ? "可发布" : "已阻塞"}</span></h2>
      ${issues || '<div class="muted">没有发现问题。</div>'}
      <h3>变量使用范围</h3>
      <table>
        <thead><tr><th>变量</th><th>类型</th><th>使用的分支（后端计算，发布快照落库）</th></tr></thead>
        <tbody>${usage || `<tr><td colspan="3" class="muted">无变量</td></tr>`}</tbody>
      </table>
      <h3>解析出的分支</h3>
      <table>
        <thead><tr><th>分支</th><th>条件</th><th>条件变量</th></tr></thead>
        <tbody>${branches || `<tr><td colspan="3" class="muted">无分支</td></tr>`}</tbody>
      </table>
    </div>`;
}

function renderMock() {
  const el = document.getElementById("mock-card");
  if (!el) return;
  if (!state.mock) { el.innerHTML = ""; return; }
  const m = state.mock;
  const badge = `<span class="badge ${m.analysis.ok ? "ok" : "error"}">${m.analysis.ok ? "mock 未触发问题" : "mock 已触发问题"}</span>`;
  el.innerHTML = `
    <div class="card">
      <h2>本地 Mock：${escapeHtml(m.scenario)} ${badge}</h2>
      <p class="muted">${escapeHtml(m.description)}。草稿未被修改，发布页可继续回读真实版本。</p>
    </div>`;
  const analysisHost = document.createElement("div");
  el.appendChild(analysisHost);
  renderAnalysis(analysisHost, m.analysis, "Mock 校验结果");
}

function renderReleases() {
  const el = document.getElementById("releases-card");
  if (!el) return;
  const rows = (state.releases || []).map(r => `
    <div class="release-row">
      <div><strong>${escapeHtml(r.version)}</strong><br><small class="muted">${escapeHtml(r.publishedAt)}</small></div>
      <button onclick="loadRelease('${escapeHtml(r.version)}')">回读</button>
    </div>`).join("");
  el.innerHTML = `
    <h2>发布回读</h2>
    ${rows || '<div class="muted">尚无发布版本。通过校验后点击发布。</div>'}
    <div id="release-detail"></div>`;
  renderReleaseDetail();
}

async function loadRelease(version) {
  try {
    const out = await api(`/api/templates/${encodeURIComponent(state.selected)}/releases/${encodeURIComponent(version)}`);
    state.selectedRelease = out.release;
    renderReleaseDetail();
  } catch (e) {
    alert(e.message);
  }
}

function renderReleaseDetail() {
  const host = document.getElementById("release-detail");
  if (!host) return;
  const r = state.selectedRelease;
  if (!r) { host.innerHTML = ""; return; }
  const checks = (r.checks || []).map(c => `<div class="issue ${c.passed ? "ok" : "error"}">${c.passed ? "✓" : "✗"} <code>${escapeHtml(c.code)}</code> ${escapeHtml(c.message)}</div>`).join("");
  const usage = (r.usage || []).map(u => `<tr><td><code>${escapeHtml(u.name)}</code></td><td>${(u.labels || []).concat(u.root ? ["根级"] : []).map(escapeHtml).join("<br>") || "—"}</td></tr>`).join("");
  host.innerHTML = `
    <div style="margin-top:14px">
      <h3>${escapeHtml(r.version)} 快照</h3>
      <div class="muted">JSON: templates/${escapeHtml(r.templateId)}/releases/${escapeHtml(r.version)}.json</div>
      ${checks}
      <h3>变量与分支范围</h3>
      <table><thead><tr><th>变量</th><th>分支</th></tr></thead><tbody>${usage}</tbody></table>
      <h3>模板正文</h3>
      <pre></pre>
      <h3>完整快照 JSON</h3>
      <pre id="release-json"></pre>
    </div>`;
  host.querySelector("pre").textContent = r.body;
  document.getElementById("release-json").textContent = JSON.stringify(r, null, 2);
}

function renderRenameCard() {
  const el = document.getElementById("rename-card");
  if (!el) return;
  const t = state.data.template;
  const vars = t.variables || [];
  const options = vars.map(v => `<option value="${escapeHtml(v.name)}">${escapeHtml(v.name)} (${escapeHtml(v.type)})</option>`).join("");
  el.innerHTML = `
    <h2>变量改名与调用方迁移</h2>
    <p class="muted">改名是硬切换：模板、示例、调用方都必须迁移，运行时不会用空值兜底。</p>
    <div class="row">
      <label>旧变量名<select id="rename-old">${options || '<option value="">无变量</option>'}</select></label>
      <label>新变量名<input id="rename-new" placeholder="例如 voice"></label>
      <label>迁移版本<input id="rename-version" value="${escapeHtml(t.version)}"></label>
    </div>
    <div class="actions"><button id="rename-btn" class="primary">执行改名并生成迁移清单</button></div>
    <div id="rename-result"></div>`;
  document.getElementById("rename-btn").onclick = renameVariable;
  if (state.renameResult) renderRenameResult(document.getElementById("rename-result"), state.renameResult.migration);
}

async function renameVariable() {
  try {
    const oldName = document.getElementById("rename-old").value;
    const newName = document.getElementById("rename-new").value.trim();
    const version = document.getElementById("rename-version").value.trim();
    if (!newName) { alert("请输入新变量名"); return; }
    const res = await fetch(`/api/templates/${encodeURIComponent(state.selected)}/rename`, {
      method: "POST", headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ oldName, newName, version }),
    });
    const body = await res.json().catch(() => ({}));
    if (!res.ok) { alert(body.error || "改名失败"); return; }
    state.renameResult = body;
    state.data = { template: body.template, analysis: body.analysis };
    await refreshLists();
    renderWorkspace();
    setSaveState("已改名 " + oldName + " → " + newName, "ok");
  } catch (e) {
    alert(e.message);
  }
}

function renderRenameResult(host, mig) {
  if (!host || !mig) return;
  host.innerHTML = `
    <h3>迁移映射</h3>
    <table><thead><tr><th>旧变量</th><th>新变量</th><th>版本</th></tr></thead><tbody>
      ${Object.entries(mig.mapping || {}).map(([o, n]) => `<tr><td><code>${escapeHtml(o)}</code></td><td><code>${escapeHtml(n)}</code></td><td>${escapeHtml(mig.version)}</td></tr>`).join("")}
    </tbody></table>
    <div class="muted">已写入 templates/${escapeHtml(mig.templateId)}/migrations/${escapeHtml(mig.version)}.json（含旧输入快照）</div>
    <h3>调用方迁移清单</h3>
    <table><thead><tr><th>调用方</th><th>位置</th><th>动作</th></tr></thead><tbody>
      ${(mig.checklist || []).map(c => `<tr><td>${escapeHtml(c.caller)}</td><td>${escapeHtml(c.location)}</td><td>${escapeHtml(c.action)}</td></tr>`).join("")}
    </tbody></table>`;
}

function renderMigrations() {
  const el = document.getElementById("migrations-card");
  if (!el) return;
  const list = state.migrations || [];
  if (!list.length) {
    el.innerHTML = `<div class="card"><h2>迁移映射留存</h2><div class="muted">暂无变量改名迁移记录。</div></div>`;
    return;
  }
  const blocks = list.map((m, idx) => {
    const mapping = Object.entries(m.mapping || {}).map(([o, n]) => `<tr><td><code>${escapeHtml(o)}</code></td><td><code>${escapeHtml(n)}</code></td></tr>`).join("");
    const checklist = (m.checklist || []).map(c => `<tr><td>${escapeHtml(c.caller)}</td><td>${escapeHtml(c.location)}</td><td>${escapeHtml(c.action)}</td></tr>`).join("");
    return `
      <details class="card" style="margin-bottom:10px" ${idx === 0 ? "open" : ""}>
        <summary><strong>${escapeHtml(m.version)}</strong> · ${escapeHtml(m.id)} <span class="muted">${escapeHtml(m.renamedAt)}</span></summary>
        <div class="muted">JSON: templates/${escapeHtml(m.templateId)}/migrations/${escapeHtml(m.version)}.json</div>
        <h3>映射</h3><table><thead><tr><th>旧</th><th>新</th></tr></thead><tbody>${mapping}</tbody></table>
        <h3>调用方清单</h3><table><thead><tr><th>调用方</th><th>位置</th><th>动作</th></tr></thead><tbody>${checklist}</tbody></table>
        <h3>旧输入快照</h3><pre class="old-inputs"></pre>
      </details>`;
  }).join("");
  el.innerHTML = `<div class="card"><h2>迁移映射留存（按版本 JSON）</h2></div>${blocks}`;
  const pres = el.querySelectorAll(".old-inputs");
  pres.forEach((pre, i) => { pre.textContent = JSON.stringify(list[i].oldInputs || [], null, 2); });
}
