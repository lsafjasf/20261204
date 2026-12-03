"use strict";

const SCOPE_ORDER = ["system", "developer", "user", "tool"];
const SCOPE_META = {
  system: { label: "系统指令", short: "system", priority: 4, caption: "平台与安全边界" },
  developer: { label: "开发者指令", short: "developer", priority: 3, caption: "产品与发布策略" },
  user: { label: "用户指令", short: "user", priority: 2, caption: "当前会话偏好" },
  tool: { label: "工具指令", short: "tool", priority: 1, caption: "工具返回值约束" },
};
const TOPIC_SHORT = {
  language: "LANG",
  disclosure: "SECRET",
  confirmation: "RISK",
  logging: "AUDIT",
  tone: "STYLE",
};

const ui = {
  health: document.getElementById("health-badge"),
  go: document.getElementById("go-badge"),
  dataBadge: document.getElementById("data-badge"),
  footerData: document.getElementById("footer-data"),
  footerStdlib: document.getElementById("footer-stdlib"),
  project: document.getElementById("project-name"),
  cards: document.getElementById("summary-cards"),
  ruleGroups: document.getElementById("rule-groups"),
  priorityCard: document.getElementById("priority-card"),
  publishCard: document.getElementById("publish-card"),
  conflictRail: document.getElementById("conflict-rail"),
  impact: document.getElementById("impact-banner"),
  conflictCount: document.getElementById("conflict-tab-count"),
  conflictPriority: document.getElementById("conflict-priority"),
  conflictFilters: document.getElementById("conflict-filters"),
  conflictList: document.getElementById("conflict-list"),
  sampleSummary: document.getElementById("sample-summary"),
  sampleList: document.getElementById("sample-list"),
  compareLeft: document.getElementById("compare-left"),
  compareRight: document.getElementById("compare-right"),
  compareResult: document.getElementById("compare-result"),
  versionList: document.getElementById("version-list"),
  archiveMode: document.getElementById("archive-mode"),
  archiveFile: document.getElementById("archive-file"),
  archiveSource: document.getElementById("archive-source"),
  archiveJSON: document.getElementById("archive-json"),
  toast: document.getElementById("toast"),
  modal: document.getElementById("modal"),
  modalKicker: document.getElementById("modal-kicker"),
  modalTitle: document.getElementById("modal-title"),
  modalDesc: document.getElementById("modal-desc"),
  modalBody: document.getElementById("modal-body"),
  modalConfirm: document.getElementById("modal-confirm"),
};

let cache = { health: null, state: null };
let activeTab = "editor";
let conflictFilter = "open";
let lastImpact = null;
let selectedConflict = null;
let sampleFocusTopic = null;
let compareCache = null;
let modalHandler = null;
let archiveText = "";
let toastTimer = null;
let refreshing = false;

function esc(value) {
  return String(value == null ? "" : value)
    .replace(/&/g, "&amp;")
    .replace(/</g, "&lt;")
    .replace(/>/g, "&gt;")
    .replace(/"/g, "&quot;")
    .replace(/'/g, "&#39;");
}

function attr(value) { return esc(value); }

async function api(path, options = {}) {
  const request = { ...options, headers: { Accept: "application/json", ...(options.headers || {}) } };
  if (request.body && !request.headers["Content-Type"]) {
    request.headers["Content-Type"] = "application/json";
  }
  const response = await fetch(path, request);
  const text = await response.text();
  let body = null;
  if (text) {
    try { body = JSON.parse(text); } catch { body = { raw: text }; }
  }
  if (!response.ok) {
    const info = body && body.error ? body.error : {};
    const error = new Error(info.message || `HTTP ${response.status}`);
    error.status = response.status;
    error.code = info.code;
    error.detail = info.detail;
    error.body = body;
    throw error;
  }
  return body;
}

function toast(message, kind = "") {
  ui.toast.textContent = message;
  ui.toast.className = "toast show " + kind;
  clearTimeout(toastTimer);
  toastTimer = setTimeout(() => { ui.toast.className = "toast " + kind; }, 4200);
}

function dateText(value, withTime = false) {
  if (!value) return "—";
  const date = new Date(value);
  if (Number.isNaN(date.getTime())) return "—";
  return date.toLocaleString("zh-CN", withTime
    ? { year: "numeric", month: "2-digit", day: "2-digit", hour: "2-digit", minute: "2-digit" }
    : { year: "numeric", month: "2-digit", day: "2-digit" });
}

function shortDate(value) {
  if (!value) return "—";
  const date = new Date(value);
  if (Number.isNaN(date.getTime())) return "—";
  return `${String(date.getMonth() + 1).padStart(2, "0")}/${String(date.getDate()).padStart(2, "0")}`;
}

function scopeBadge(scope) {
  return `<span class="scope-badge scope-${esc(scope)}">${esc(SCOPE_META[scope]?.short || scope)}</span>`;
}

function statusPill(status) {
  if (status === "open") return `<span class="status-pill status-open">未解决</span>`;
  if (status === "resolved") return `<span class="status-pill status-resolved">已裁决</span>`;
  if (status === "published") return `<span class="status-pill status-pass">当前发布</span>`;
  return `<span class="status-pill status-warn">${esc(status || "草稿")}</span>`;
}

function setHealth(ok, message) {
  ui.health.className = "meta-pill " + (ok ? "" : "meta-error");
  ui.health.innerHTML = `<i></i>${esc(message)}`;
}

function activateTab(name) {
  activeTab = name;
  document.querySelectorAll(".tab").forEach((tab) => {
    tab.classList.toggle("active", tab.dataset.tab === name);
  });
  document.querySelectorAll(".tab-panel").forEach((panel) => {
    panel.classList.toggle("active", panel.id === "tab-" + name);
  });
  if (name === "archive" && !archiveText) loadArchive();
}

async function refresh(showMessage = false) {
  if (refreshing) return;
  refreshing = true;
  try {
    const [health, state] = await Promise.all([api("/api/health"), api("/api/state")]);
    cache = { health, state };
    setHealth(true, "服务正常");
    ui.go.textContent = `${health.stdlibTarget} · ${health.goVersion}`;
    ui.dataBadge.textContent = health.dataFile;
    ui.dataBadge.title = health.dataFile;
    ui.footerData.textContent = health.dataFile;
    ui.footerStdlib.textContent = `Go 标准库 · ${health.stdlibTarget}`;
    ui.project.textContent = state.projectName;
    renderAll();
    if (showMessage) toast("检测完成，规则、冲突与样例已刷新。", "ok");
  } catch (error) {
    setHealth(false, "接口读取失败");
    toast("加载失败：" + error.message, "err");
  } finally {
    refreshing = false;
  }
}

function renderAll() {
  if (!cache.state) return;
  renderSummary();
  renderRules();
  renderRail();
  renderImpact();
  renderConflicts();
  renderSamples();
  renderVersions();
  const open = cache.state.stats.openConflicts;
  ui.conflictCount.textContent = open;
  ui.archiveFile.textContent = cache.health?.dataFile || "data/prompt-governance.json";
}

function renderSummary() {
  const state = cache.state;
  const valid = state.priorityValidation.valid;
  const current = state.versions.find((version) => version.id === state.publishedVersionId);
  const cards = [
    {
      cls: "accent-indigo metric-indigo", icon: "4L", value: `${state.stats.enabledRules}`,
      label: "生效规则", foot: `${SCOPE_ORDER.length} 个指令层 · 共 ${state.stats.rules} 条`, tab: "editor",
    },
    {
      cls: "accent-danger metric-danger", icon: "!", value: `${state.stats.openConflicts}`,
      label: "未解决冲突", foot: `${state.stats.resolvedConflicts} 项已采纳裁决，发布门禁生效`, tab: "conflicts",
    },
    {
      cls: "accent-warn metric-warn", icon: "M", value: `${state.stats.affectedSamples}`,
      label: "受影响样例", foot: `${state.stats.mockAnswers} 条回答来自 local-mock`, tab: "samples",
    },
    {
      cls: valid ? "accent-success metric-success" : "accent-danger metric-danger", icon: "✓",
      value: valid ? "PASS" : "FAIL", label: "优先级校验",
      foot: valid ? "system › developer › user › tool" : "标准库校验失败，禁止发布", tab: "conflicts",
    },
    {
      cls: "accent-indigo metric-indigo", icon: "V", value: current ? `v${current.number}` : "—",
      label: "当前发布", foot: current ? `${current.name} · ${shortDate(current.publishedAt)}` : "尚未发布", tab: "versions",
    },
  ];
  ui.cards.innerHTML = cards.map((card) => `
    <button class="metric-card ${card.cls}" data-action="go-tab" data-tab="${card.tab}">
      <div class="metric-top"><span class="metric-label">${esc(card.label)}</span><span class="metric-icon">${esc(card.icon)}</span></div>
      <div class="metric-value">${esc(card.value)}</div>
      <div class="metric-foot">${esc(card.foot)}</div>
    </button>`).join("");
}

function renderRail() {
  const state = cache.state;
  const validation = state.priorityValidation;
  ui.priorityCard.innerHTML = `
    <div class="rail-card-head">
      <h4>优先级校验</h4>
      <span class="status-pill ${validation.valid ? "status-pass" : "status-fail"}">${validation.valid ? "STDLIB PASS" : "FAIL"}</span>
    </div>
    <div class="priority-ladder">
      ${SCOPE_ORDER.map((scope) => `
        <div class="priority-row">
          <span class="priority-rank ${scope}">P${state.priorities[scope]}</span>
          <div><strong>${esc(SCOPE_META[scope].label)}</strong><small>${esc(SCOPE_META[scope].caption)}</small></div>
          <span class="priority-score">${state.priorities[scope]}</span>
        </div>`).join("")}
    </div>
    <div class="check-list">
      ${validation.checks.map((check) => `
        <div class="check-line"><b class="${check.passed ? "" : "fail"}">${check.passed ? "✓" : "×"}</b><span>${esc(check.name)}</span></div>`).join("")}
    </div>`;

  const open = state.conflicts.filter((conflict) => conflict.status === "open");
  const sampleValidation = state.sampleValidation;
  const publishClass = open.length ? "" : sampleValidation.passed ? "ok" : "warn";
  const publishTitle = open.length
    ? `${open.length} 个冲突阻止发布`
    : sampleValidation.passed ? "发布门禁已通过" : "样例集合未通过";
  const publishDetail = open.length
    ? "采纳裁决或修改冲突规则后，样例集合才会进入可发布状态。"
    : sampleValidation.passed
      ? `${sampleValidation.passedCount}/${sampleValidation.total} 个 mock 样例通过。`
      : `${sampleValidation.failedCount} 个样例仍需复核。`;
  ui.publishCard.innerHTML = `
    <div class="rail-card-head"><h4>发布门禁</h4><small>${state.stats.versions} 个历史版本</small></div>
    <div class="guard-banner ${publishClass}">
      <strong>${esc(publishTitle)}</strong>
      <p>${esc(publishDetail)}</p>
    </div>
    <div class="check-list">
      <div class="check-line"><b class="${open.length ? "fail" : ""}">${open.length ? "×" : "✓"}</b><span>所有冲突已采纳裁决</span></div>
      <div class="check-line"><b class="${sampleValidation.passed ? "" : "fail"}">${sampleValidation.passed ? "✓" : "×"}</b><span>mock 样例集合 ${sampleValidation.passedCount}/${sampleValidation.total}</span></div>
      <div class="check-line"><b class="${validation.valid ? "" : "fail"}">${validation.valid ? "✓" : "×"}</b><span>优先级由 Go 标准库校验</span></div>
    </div>`;

  ui.conflictRail.innerHTML = `
    <div class="rail-card-head"><h4>冲突雷达</h4><small>${state.conflicts.length} records</small></div>
    <div class="mini-conflict-list">
      ${state.conflicts.slice(0, 5).map((conflict) => `
        <button class="mini-conflict ${conflict.status}" data-action="open-conflict" data-id="${attr(conflict.id)}">
          <span class="mini-topic"><span>${esc(conflict.topicLabel)}</span><span>${conflict.status === "open" ? "OPEN" : "DONE"}</span></span>
          <span class="mini-rule">${esc(conflict.winnerScope)}/${esc(conflict.winnerRuleId)} → ${esc(conflict.winnerValueLabel)}</span>
        </button>`).join("")}
    </div>`;
}

function renderRules() {
  const rules = cache.state.rules;
  let ordinal = 0;
  ui.ruleGroups.innerHTML = SCOPE_ORDER.map((scope) => {
    const scoped = rules.filter((rule) => rule.scope === scope);
    const enabled = scoped.filter((rule) => rule.enabled).length;
    return `
      <section class="scope-group" data-scope="${scope}">
        <div class="scope-group-head">
          <span class="scope-dot ${scope}"></span>
          <span class="scope-name">${esc(SCOPE_META[scope].label)}</span>
          <span class="scope-caption">${esc(SCOPE_META[scope].caption)}</span>
          <span class="spacer"></span>
          <span class="priority-chip">P${cache.state.priorities[scope]} · ${enabled}/${scoped.length} active</span>
        </div>
        <div class="rule-list">
          ${scoped.map((rule) => {
            ordinal += 1;
            const dirty = "";
            return `
              <article class="rule-card ${rule.enabled ? "" : "disabled"}" data-rule-id="${attr(rule.id)}">
                <div class="rule-card-head">
                  <span class="rule-index">R${String(ordinal).padStart(2, "0")}</span>
                  <input class="rule-title-input" data-field="title" value="${attr(rule.title)}" aria-label="规则标题">
                  <span class="rule-id">${esc(rule.id)}${dirty}</span>
                </div>
                <textarea data-field="text" aria-label="规则内容">${esc(rule.text)}</textarea>
                <div class="rule-foot">
                  <label class="switch-label"><input type="checkbox" data-field="enabled" ${rule.enabled ? "checked" : ""}> 启用</label>
                  ${(rule.tags || []).map((tag) => `<span class="tag">${esc(tag)}</span>`).join("")}
                  <span class="spacer"></span>
                  <button class="btn save-rule" data-action="save-rule" data-id="${attr(rule.id)}">保存并检测</button>
                </div>
              </article>`;
          }).join("")}
        </div>
      </section>`;
  }).join("");
}

function markDirty(card) {
  const original = cache.state.rules.find((rule) => rule.id === card.dataset.ruleId);
  if (!original) return;
  const title = card.querySelector('[data-field="title"]').value.trim();
  const text = card.querySelector('[data-field="text"]').value.trim();
  const enabled = card.querySelector('[data-field="enabled"]').checked;
  const dirty = title !== original.title || text !== original.text || enabled !== original.enabled;
  card.classList.toggle("dirty", dirty);
  card.classList.toggle("disabled", !enabled);
  const button = card.querySelector(".save-rule");
  button.classList.toggle("ready", dirty);
  button.textContent = dirty ? "保存并检测" : "已同步";
}

function renderImpact() {
  if (!lastImpact) {
    ui.impact.classList.add("hidden");
    return;
  }
  const result = lastImpact;
  const changedAnswers = result.affectedSamples.filter((sample) => sample.answerChanged).length;
  ui.impact.classList.remove("hidden");
  ui.impact.innerHTML = `
    <div class="impact-head">
      <span class="impact-signal">Δ</span>
      <div>
        <strong>本次修改影响回放 · ${esc(result.ruleId)}</strong>
        <p>${esc(result.summary)}</p>
      </div>
      <span class="spacer"></span>
      <div class="impact-stats">
        <span class="impact-stat"><b>${result.affectedCount}</b> 个样例</span>
        <span class="impact-stat"><b>${changedAnswers}</b> 个回答变化</span>
        <span class="impact-stat"><b>${result.newConflictIds.length}</b> 新增冲突</span>
        <span class="impact-stat"><b>${result.resolvedConflictIds.length}</b> 清除冲突</span>
      </div>
      <button class="icon-btn" data-action="dismiss-impact" title="收起影响回放">×</button>
    </div>
    ${result.affectedSamples.length ? `<div class="impact-body">
      ${result.affectedSamples.map((sample) => `
        <article class="impact-card">
          <div class="impact-card-head">
            <b>${esc(sample.title)}</b>
            <span class="status-pill ${sample.passed ? "status-pass" : "status-fail"}">${sample.passed ? "样例通过" : "受影响"}</span>
          </div>
          <div class="answer-shift">
            <div class="answer-side">
              <small>BEFORE · ${esc(sample.beforeScope || "none")}</small>
              <p>${esc(sample.beforeAnswerText || "（无回答）")}</p>
            </div>
            <div class="shift-arrow">→</div>
            <div class="answer-side after">
              <small>AFTER · ${esc(sample.afterScope || "none")}</small>
              <p>${esc(sample.afterAnswerText || "（无回答）")}</p>
            </div>
          </div>
        </article>`).join("")}
    </div>` : `<div class="impact-body"><div class="impact-card"><div class="answer-side"><p>本次修改未命中本地 mock 样例。</p></div></div></div>`}`;
}

function renderConflicts() {
  const state = cache.state;
  const validation = state.priorityValidation;
  ui.conflictPriority.innerHTML = SCOPE_ORDER.map((scope, index) => `
    <div class="priority-strip-cell ${index === 0 ? "first" : ""}">
      ${scopeBadge(scope)}
      <small>${esc(SCOPE_META[scope].caption)}</small>
      <span class="strip-score">P${state.priorities[scope]}</span>
    </div>`).join("");

  const previousBanner = document.getElementById("priority-validation-banner");
  if (previousBanner) previousBanner.remove();
  const banner = document.createElement("div");
  banner.id = "priority-validation-banner";
  banner.className = "validation-banner " + (validation.valid ? "" : "fail");
  banner.innerHTML = `${validation.valid ? "✓" : "×"} 优先级通过 ${esc(validation.standard)} 校验：
    <span class="mono">${esc(SCOPE_ORDER.map((scope) => `${scope}(${state.priorities[scope]})`).join(" > "))}</span>
    <span style="margin-left:auto">${validation.checks.filter((check) => check.passed).length}/${validation.checks.length} checks</span>`;
  ui.conflictPriority.insertAdjacentElement("afterend", banner);

  const open = state.conflicts.filter((conflict) => conflict.status === "open").length;
  const resolved = state.conflicts.filter((conflict) => conflict.status === "resolved").length;
  const filters = [["open", "未解决", open], ["resolved", "已裁决", resolved], ["all", "全部", state.conflicts.length]];
  ui.conflictFilters.innerHTML = filters.map(([value, label, count]) => `
    <button class="filter-chip ${conflictFilter === value ? "active" : ""}" data-action="filter-conflicts" data-filter="${value}">
      ${label} <b>${count}</b>
    </button>`).join("") + `<span class="muted" style="margin-left:auto;font-size:10px">冲突记录已持久化，可随时从 JSON 回读</span>`;

  const visible = state.conflicts.filter((conflict) => conflictFilter === "all" || conflict.status === conflictFilter);
  if (!visible.length) {
    ui.conflictList.innerHTML = `<div class="compare-empty">${conflictFilter === "open" ? "当前没有未解决冲突，发布门禁可继续检查样例集合。" : "此分类下暂无冲突记录。"}</div>`;
    return;
  }
  ui.conflictList.innerHTML = visible.map((conflict, index) => conflictCard(conflict, index)).join("");
}

function conflictCard(conflict, index) {
  const open = conflict.status === "open";
  return `
    <article class="conflict-card ${conflict.status}" id="conflict-${attr(conflict.id)}">
      <div class="conflict-head">
        <span class="conflict-no">${open ? "!" : "✓"}</span>
        <div class="conflict-heading">
          <h4>${esc(conflict.title)}</h4>
          <p>${esc(conflict.id)} · 检测于 ${esc(dateText(conflict.detectedAt, true))} · ${conflict.rules.length} 条互斥指令</p>
        </div>
        <span class="topic-pill">${esc(TOPIC_SHORT[conflict.topic] || conflict.topic)} · ${esc(conflict.topicLabel)}</span>
        ${statusPill(conflict.status)}
      </div>
      <div class="conflict-body">
        <div class="rule-versus">
          ${conflict.rules.map((rule) => `
            <div class="versus-rule ${rule.winner ? "winner" : ""}">
              <div class="versus-top">
                ${scopeBadge(rule.scope)}
                <span class="vtitle">${esc(rule.title)}</span>
                <span class="vrule">P${rule.priority} · ${esc(rule.ruleId)}</span>
                ${rule.winner ? `<span class="winner-tag">WINNER</span>` : ""}
              </div>
              <div class="versus-value">
                <span>要求</span><strong>${esc(rule.valueLabel)}</strong>
                <span class="mono">${esc(rule.value)}</span>
              </div>
            </div>`).join("")}
        </div>
        <div class="verdict-box">
          <div class="verdict-kicker">
            <span>EXPLAINABLE VERDICT</span>
            <small>${esc(conflict.winnerScope)} P${conflict.winnerPriority} WINS</small>
          </div>
          <p class="verdict-title">优先采用 <b>${esc(conflict.winnerScope)}/${esc(conflict.winnerRuleId)}</b>，裁决值「${esc(conflict.winnerValueLabel)}」。</p>
          <ol class="reason-list">
            ${conflict.reasons.map((reason, number) => `<li data-n="${number + 1}">${esc(reason)}</li>`).join("")}
          </ol>
        </div>
      </div>
      ${conflict.resolution ? `
        <div class="resolution-note">
          <b>裁决已采纳</b>
          <span>${esc(conflict.resolution.reason)} · ${esc(conflict.resolution.actor)} · ${esc(dateText(conflict.resolution.resolvedAt, true))}</span>
        </div>` : ""}
      <div class="conflict-foot">
        <span class="muted" style="font-size:9.5px">受影响样例</span>
        <div class="affected-chips">
          ${(conflict.affectedSampleIds || []).map((id) => `<span class="sample-chip">${esc(id)}</span>`).join("")}
        </div>
        <span class="spacer"></span>
        <button class="btn btn-sm btn-ghost" data-action="view-samples" data-topic="${attr(conflict.topic)}">查看样例回答</button>
        <button class="btn btn-sm btn-ghost" data-action="read-conflict" data-id="${attr(conflict.id)}">JSON 回读</button>
        <button class="btn btn-sm btn-ghost" data-action="focus-conflict-rule" data-rule="${attr((conflict.loserRuleIds || [])[0] || conflict.winnerRuleId)}">定位规则</button>
        ${open ? `<button class="btn btn-sm btn-primary" data-action="resolve-conflict" data-id="${attr(conflict.id)}">采纳裁决</button>` : ""}
      </div>
    </article>`;
}

function renderSamples() {
  const state = cache.state;
  const validation = state.sampleValidation;
  const conflictMap = new Map(state.conflicts.map((conflict) => [conflict.id, conflict]));
  ui.sampleSummary.innerHTML = `
    <div class="sample-summary-stats">
      <span><b>${validation.total}</b> 个样例</span>
      <span><b>${validation.passedCount}</b> 通过</span>
      <span><b>${validation.failedCount}</b> 失败</span>
      <span><b>${state.stats.mockAnswers}</b> 条 mock 回答</span>
    </div>
    <div style="display:flex;align-items:center;gap:7px">
      <span class="source-badge">source: local-mock</span>
      <span class="status-pill ${validation.passed ? "status-pass" : "status-fail"}">${validation.passed ? "SET PASS" : "SET BLOCKED"}</span>
      ${sampleFocusTopic ? `<button class="btn btn-sm btn-ghost" data-action="clear-sample-focus">全部样例</button>` : ""}
    </div>`;

  ui.sampleList.innerHTML = state.samples.map((sample) => {
    const focused = sampleFocusTopic ? sample.topic === sampleFocusTopic : true;
    const conflicts = (sample.conflictIds || []).map((id) => conflictMap.get(id)).filter(Boolean);
    return `
      <article class="sample-card ${sample.passed ? "passed" : "failed"} ${focused ? "" : "muted"}" data-sample-topic="${attr(sample.topic)}" id="sample-${attr(sample.id)}">
        <div class="sample-head">
          <span class="conflict-no">${sample.passed ? "✓" : "!"}</span>
          <div class="sample-heading">
            <h4>${esc(sample.title)}</h4>
            <p>${esc(sample.scenario)}</p>
          </div>
          <span class="status-pill ${sample.passed ? "status-pass" : "status-fail"}">${sample.passed ? "PASS" : "BLOCKED"}</span>
        </div>
        <p class="sample-prompt">“${esc(sample.prompt)}”</p>
        <div class="sample-meta">
          <span class="topic-pill">${esc(sample.topicLabel)}</span>
          <span class="expected">expected · ${esc(sample.expectedScope)}</span>
          <span class="soft-badge mono">${esc(sample.id)}</span>
          <span class="muted" style="font-size:9.5px">mock 预测 · ${esc(sample.predictedScope || "none")}</span>
        </div>
        <div class="answers">
          ${sample.answers.map((answer) => `
            <div class="answer-row ${answer.selected ? "selected" : ""}">
              <span class="answer-scope ${answer.scope}"><i></i>${esc(answer.scope)}</span>
              <p class="answer-text">${esc(answer.text)}</p>
              <span class="answer-state">${answer.selected ? "采用" : Math.round(answer.confidence * 100) + "%"}</span>
            </div>`).join("")}
        </div>
        <div class="sample-foot">
          <span class="status-pill ${sample.passed ? "status-pass" : "status-fail"}">${sample.passed ? "样例集通过" : "待解决 " + sample.openConflictIds.length + " 个冲突"}</span>
          ${conflicts.map((conflict) => `<span class="sample-chip">${esc(conflict.id)} · ${esc(conflict.status)}</span>`).join("")}
          <span class="spacer"></span>
          <span class="muted" style="font-size:9.5px">expected: ${esc(sample.expectedBehavior)}</span>
        </div>
      </article>`;
  }).join("");
}

function renderVersions() {
  const state = cache.state;
  const currentLeft = ui.compareLeft.value;
  const currentRight = ui.compareRight.value;
  const options = [
    `<option value="draft">当前草稿 · live</option>`,
    ...state.versions.map((version) => `<option value="${attr(version.id)}">${esc(version.name)} · v${version.number}</option>`),
  ].join("");
  ui.compareLeft.innerHTML = options;
  ui.compareRight.innerHTML = options;
  const defaultLeft = currentLeft || state.publishedVersionId || state.versions[0]?.id || "draft";
  ui.compareLeft.value = state.versions.some((version) => version.id === defaultLeft) || defaultLeft === "draft"
    ? defaultLeft : state.versions[0]?.id || "draft";
  ui.compareRight.value = currentRight === "draft" || state.versions.some((version) => version.id === currentRight)
    ? currentRight : "draft";
  if (compareCache) renderCompare();
  else {
    ui.compareResult.innerHTML = `<div class="compare-empty">选择基准与目标版本后生成规则差异、冲突变化和样例回答对比。</div>`;
  }

  ui.versionList.innerHTML = state.versions.map((version) => {
    const current = version.id === state.publishedVersionId;
    return `
      <article class="version-row ${current ? "current" : ""}">
        <div class="version-number">v${version.number}<small>${esc(shortDate(version.publishedAt))}</small></div>
        <div class="version-detail">
          <b>${esc(version.name)}</b>
          <p>${esc(version.note || "未填写版本说明")}</p>
          <div class="version-stats">
            <span>${version.ruleCount} rules</span>
            <span>${version.conflictCount} conflicts</span>
            <span>${version.openConflicts} open</span>
            <span>${version.passedSamples}/${version.totalSamples} samples</span>
            ${statusPill(current ? "published" : "archived")}
          </div>
        </div>
        <div class="version-actions">
          <button class="btn btn-sm btn-ghost" data-action="view-version" data-id="${attr(version.id)}">详情</button>
          <button class="btn btn-sm btn-ghost" data-action="compare-version" data-id="${attr(version.id)}">与草稿对比</button>
          <button class="btn btn-sm btn-outline" data-action="rollback-version" data-id="${attr(version.id)}">回滚并验证</button>
        </div>
      </article>`;
  }).join("");
}

async function ensureDefaultCompare() {
  if (compareCache || !cache.state) return;
  const left = ui.compareLeft.value;
  const right = ui.compareRight.value;
  if (!left || !right) return;
  await compareVersions(left, right, false);
}

async function compareVersions(left = ui.compareLeft.value, right = ui.compareRight.value, notify = true) {
  try {
    const result = await api("/api/versions/compare", {
      method: "POST",
      body: JSON.stringify({ leftId: left, rightId: right }),
    });
    compareCache = result;
    renderCompare();
    if (notify) toast(result.summary, "ok");
  } catch (error) {
    toast("版本对比失败：" + error.message, "err");
  }
}

function renderCompare() {
  const result = compareCache;
  if (!result) return;
  const changedAnswers = result.answerDiffs.filter((diff) => diff.changed);
  ui.compareResult.innerHTML = `
    <div class="compare-summary">
      <div>
        <div class="compare-labels">${esc(result.leftLabel)} → ${esc(result.rightLabel)}</div>
        <p style="margin-top:4px">${esc(result.summary)}</p>
      </div>
      <span class="status-pill status-warn">${changedAnswers.length} behavior changes</span>
    </div>
    <div class="compare-block">
      <div class="compare-block-head"><h4>规则差异</h4><small>${result.ruleDiffs.length} changed</small></div>
      ${result.ruleDiffs.length ? result.ruleDiffs.map((diff) => `
        <div class="diff-row">
          <div class="diff-row-head">
            ${scopeBadge(diff.scope)}
            <b>${esc(diff.title)}</b>
            <span class="mono muted">${esc(diff.ruleId)}</span>
            <span class="change-tag change-${esc(diff.change)}">${esc(diff.change)}</span>
          </div>
          <div class="diff-side-by-side">
            <div class="diff-pane"><small>BEFORE</small><p>${esc(diff.before ? textRule(diff.before) : "（规则不存在）")}</p></div>
            <div class="diff-pane after"><small>AFTER</small><p>${esc(diff.after ? textRule(diff.after) : "（规则已移除）")}</p></div>
          </div>
        </div>`).join("") : `<div class="diff-row muted">规则文本、启用状态与作用域完全一致。</div>`}
    </div>
    <div class="compare-block">
      <div class="compare-block-head"><h4>冲突变化</h4><small>added ${result.addedConflicts.length} / removed ${result.removedConflicts.length}</small></div>
      <div class="conflict-delta-row">
        ${result.addedConflicts.map((id) => `<span class="conflict-mini added">+ ${esc(id)}</span>`).join("")}
        ${result.removedConflicts.map((id) => `<span class="conflict-mini removed">− ${esc(id)}</span>`).join("")}
        ${(result.conflictChanges || []).map((change) => `<span class="conflict-mini status">${esc(change.id)} · ${esc(change.beforeStatus)} → ${esc(change.afterStatus)}</span>`).join("")}
        ${!result.addedConflicts.length && !result.removedConflicts.length && !(result.conflictChanges || []).length ? `<span class="muted" style="font-size:10px">冲突集合与状态一致。</span>` : ""}
      </div>
    </div>
    <div class="compare-block">
      <div class="compare-block-head"><h4>样例回答变化</h4><small>${changedAnswers.length}/${result.answerDiffs.length} changed · local-mock</small></div>
      ${result.answerDiffs.map((diff) => `
        <div class="answer-diff-row">
          <div><b>${esc(diff.title)}</b><small>${esc(diff.sampleId)}</small></div>
          <p><span class="mono">${esc(diff.beforeScope || "none")}</span> · ${esc(diff.beforeAnswer)}</p>
          <p class="after"><span class="mono">${esc(diff.afterScope || "none")}</span> · ${esc(diff.afterAnswer)}</p>
        </div>`).join("")}
    </div>`;
}

function textRule(rule) {
  return `${rule.enabled ? "[启用]" : "[停用]"} ${rule.scope}/${rule.id}\n${rule.title}\n${rule.text}`;
}

async function loadArchive() {
  const mode = ui.archiveMode.value;
  try {
    ui.archiveJSON.textContent = "正在从本地文件读取…";
    ui.archiveSource.textContent = "";
    let data;
    if (mode === "persistence") {
      const response = await fetch("/api/persistence", { headers: { Accept: "application/json" } });
      if (!response.ok) throw new Error(`HTTP ${response.status}`);
      archiveText = await response.text();
      data = JSON.parse(archiveText);
      ui.archiveSource.textContent = "原始文件字节已读取";
    } else if (mode === "selected") {
      if (!selectedConflict) throw new Error("请先从冲突裁决页选择一条冲突记录");
      data = await api(`/api/conflicts/${encodeURIComponent(selectedConflict)}`);
      archiveText = JSON.stringify(data, null, 2);
      ui.archiveSource.textContent = `冲突详情：${selectedConflict}`;
    } else {
      const path = mode === "state" ? "/api/state" : "/api/conflicts?status=all";
      data = await api(path);
      archiveText = JSON.stringify(data, null, 2);
      ui.archiveSource.textContent = mode === "state" ? "完整治理状态已回读" : "当前冲突快照已回读";
    }
    ui.archiveJSON.textContent = mode === "persistence" ? archiveText : JSON.stringify(data, null, 2);
    toast("JSON 回读成功。", "ok");
  } catch (error) {
    ui.archiveJSON.textContent = "回读失败：\n" + error.message;
    toast("JSON 回读失败：" + error.message, "err");
  }
}

async function copyArchive() {
  if (!archiveText) await loadArchive();
  if (!archiveText) return;
  try {
    await navigator.clipboard.writeText(archiveText);
    toast("JSON 已复制到剪贴板。", "ok");
  } catch {
    const range = document.createRange();
    range.selectNodeContents(ui.archiveJSON);
    const selection = window.getSelection();
    selection.removeAllRanges();
    selection.addRange(range);
    toast("浏览器限制了剪贴板写入，已选中 JSON 文本。", "warn");
  }
}

function openModal({ kicker, title, desc, body = "", confirmLabel = "确认", handler = null, disabled = false, danger = false }) {
  ui.modalKicker.textContent = kicker || "ACTION";
  ui.modalTitle.textContent = title || "操作确认";
  ui.modalDesc.textContent = desc || "";
  ui.modalBody.innerHTML = body;
  ui.modalConfirm.textContent = confirmLabel;
  ui.modalConfirm.disabled = disabled;
  ui.modalConfirm.className = "btn " + (danger ? "btn-danger-ghost" : "btn-primary");
  modalHandler = handler;
  ui.modal.classList.remove("hidden");
  ui.modal.setAttribute("aria-hidden", "false");
  setTimeout(() => {
    const field = ui.modalBody.querySelector("input,textarea,select");
    if (field) field.focus();
  }, 50);
}

function closeModal() {
  ui.modal.classList.add("hidden");
  ui.modal.setAttribute("aria-hidden", "true");
  modalHandler = null;
  ui.modalConfirm.disabled = false;
}

async function confirmModal() {
  if (!modalHandler) return;
  const handler = modalHandler;
  ui.modalConfirm.disabled = true;
  const original = ui.modalConfirm.textContent;
  ui.modalConfirm.textContent = "处理中…";
  try {
    await handler();
  } catch (error) {
    toast(error.message || "操作失败", "err");
  } finally {
    ui.modalConfirm.disabled = false;
    ui.modalConfirm.textContent = original;
  }
}

function validationCells(validation) {
  return `<div class="validation-grid">
    <div class="validation-cell"><b>${validation.total}</b><small>样例总数</small></div>
    <div class="validation-cell pass"><b>${validation.passedCount}</b><small>通过</small></div>
    <div class="validation-cell ${validation.failedCount ? "fail" : ""}"><b>${validation.failedCount}</b><small>失败</small></div>
  </div>`;
}

function failedChecks(validation) {
  const failed = validation.checks.filter((check) => !check.passed);
  if (!failed.length) return "";
  return `<ul class="modal-list">
    ${failed.map((check) => `<li><span class="status-pill status-fail">FAIL</span><span><b>${esc(check.title)}</b><br>${esc(check.reasons.join(" "))}</span></li>`).join("")}
  </ul>`;
}

async function openPublishModal() {
  const state = cache.state;
  const open = state.conflicts.filter((conflict) => conflict.status === "open");
  const blocked = open.length > 0 || !state.sampleValidation.passed || !state.priorityValidation.valid;
  let body = "";
  if (open.length) {
    body += `<div class="modal-callout danger"><b>${open.length} 个未解决冲突阻止发布</b><br>采纳裁决，或编辑规则并让冲突消失后再次发布。</div>`;
    body += `<ul class="modal-list">${open.slice(0, 6).map((conflict) => `
      <li><span class="status-pill status-open">OPEN</span><span><b>${esc(conflict.topicLabel)}</b> · ${esc(conflict.winnerScope)}/${esc(conflict.winnerRuleId)} wins</span></li>`).join("")}</ul>`;
  } else {
    body += `<div class="modal-callout success">冲突集合为空，样例集合 ${state.sampleValidation.passedCount}/${state.sampleValidation.total} 通过。</div>`;
    body += validationCells(state.sampleValidation);
    body += `<div class="form-field"><label for="publish-name">版本名称</label><input id="publish-name" value="v${state.versions.length + 1} 发布版本"></div>`;
    body += `<div class="form-field"><label for="publish-note">版本说明</label><textarea id="publish-note" placeholder="记录本次规则变更、裁决与样例复核结论"></textarea></div>`;
  }
  const handler = blocked ? null : async () => {
    const name = document.getElementById("publish-name").value.trim();
    const note = document.getElementById("publish-note").value.trim();
    const result = await api("/api/publish", {
      method: "POST",
      body: JSON.stringify({ name, note, actor: "本地编辑者" }),
    });
    closeModal();
    compareCache = null;
    toast(`已发布 ${result.version.name}，样例集合 ${result.sampleValidation.passedCount}/${result.sampleValidation.total} 通过。`, "ok");
    await refresh();
    activateTab("versions");
  };
  openModal({
    kicker: "PUBLISH GATE", title: blocked ? "发布前检查未通过" : "发布当前规则版本",
    desc: blocked ? "所有门禁通过后才会写入新的版本快照。" : "发布会将当前规则、冲突裁决理由与样例校验结果写入 JSON 历史版本。",
    body, confirmLabel: blocked ? "仍有阻断项" : "确认发布", handler, disabled: blocked, danger: blocked,
  });
}

function openResolveModal(id) {
  const conflict = cache.state.conflicts.find((item) => item.id === id);
  if (!conflict) return;
  openModal({
    kicker: "ARBITRATION ACCEPTANCE",
    title: "采纳可解释裁决",
    desc: `${conflict.topicLabel}冲突 · ${conflict.rules.length} 条互斥指令`,
    body: `
      <div class="modal-callout"><b>胜出规则：${esc(conflict.winnerScope)}/${esc(conflict.winnerRuleId)}</b><br>
      裁决值「${esc(conflict.winnerValueLabel)}」，按 P${conflict.winnerPriority} 覆盖 ${esc(conflict.loserRuleIds.join("、"))}。</div>
      <ol class="reason-list">${conflict.reasons.map((reason, number) => `<li data-n="${number + 1}">${esc(reason)}</li>`).join("")}</ol>
      <div class="form-field"><label for="resolve-reason">裁决采纳理由（可选）</label>
        <textarea id="resolve-reason" placeholder="留空则使用系统生成的优先级裁决理由；填写后会原样写入 JSON"></textarea></div>`,
    confirmLabel: "采纳并记录理由",
    handler: async () => {
      const reason = document.getElementById("resolve-reason").value.trim();
      const result = await api(`/api/conflicts/${encodeURIComponent(id)}/resolve`, {
        method: "POST", body: JSON.stringify({ reason, actor: "本地编辑者" }),
      });
      closeModal();
      compareCache = null;
      toast(`已采纳裁决；样例集 ${result.sampleValidation.passedCount}/${result.sampleValidation.total} 通过。`, "ok");
      await refresh();
    },
  });
}

function openResolveAllModal() {
  const open = cache.state.conflicts.filter((conflict) => conflict.status === "open");
  if (!open.length) {
    toast("当前没有未解决冲突。", "warn");
    return;
  }
  openModal({
    kicker: "BULK ARBITRATION",
    title: `批量采纳 ${open.length} 项裁决`,
    desc: "每条冲突仍保留独立胜出规则、优先级理由和受影响样例；该理由会写入 JSON。",
    body: `<ul class="modal-list">${open.map((conflict) => `<li><span class="status-pill status-open">OPEN</span><span>${esc(conflict.topicLabel)} · ${esc(conflict.winnerScope)}/${esc(conflict.winnerRuleId)}</span></li>`).join("")}</ul>
      <div class="form-field"><label for="resolve-all-reason">统一备注（可选）</label><textarea id="resolve-all-reason" placeholder="留空时为每条冲突生成独立的裁决理由"></textarea></div>`,
    confirmLabel: "全部采纳",
    handler: async () => {
      const reason = document.getElementById("resolve-all-reason").value.trim();
      const result = await api("/api/conflicts/resolve-all", {
        method: "POST", body: JSON.stringify({ reason, actor: "本地编辑者" }),
      });
      closeModal();
      compareCache = null;
      toast(`已采纳 ${result.resolvedIds.length} 项裁决，剩 ${result.remainingOpen} 项未解决。`, "ok");
      await refresh();
    },
  });
}

async function showVersionDetail(id) {
  try {
    const version = await api(`/api/versions/${encodeURIComponent(id)}`);
    openModal({
      kicker: `IMMUTABLE SNAPSHOT · v${version.number}`,
      title: version.name,
      desc: `${dateText(version.publishedAt, true)} · ${version.actor} · ${version.note || "无版本说明"}`,
      body: `
        ${validationCells(version.sampleValidation)}
        <div class="modal-callout ${version.sampleValidation.passed ? "success" : "danger"}">
          ${version.sampleValidation.passed ? "历史样例集合通过" : "历史样例集合未通过"} · ${version.priorityValidation.standard}
        </div>
        <ul class="modal-list">${version.rules.map((rule) => `
          <li>${scopeBadge(rule.scope)}<span><b>${esc(rule.title)}</b><br><span class="mono">${esc(rule.id)}</span> · ${rule.enabled ? "启用" : "停用"}</span></li>`).join("")}</ul>`,
      confirmLabel: "关闭", handler: async () => closeModal(),
    });
  } catch (error) {
    toast("读取版本失败：" + error.message, "err");
  }
}

function rollbackFailureHTML(validation) {
  return `<div class="modal-callout danger"><b>回滚已阻止：样例集合未通过</b><br>历史版本不会覆盖当前规则，请检查失败样例。</div>
    ${validationCells(validation)}${failedChecks(validation)}`;
}

function openRollbackModal(id) {
  const version = cache.state.versions.find((item) => item.id === id);
  if (!version) return;
  openModal({
    kicker: "ROLLBACK WITH SAMPLE VALIDATION",
    title: `回滚到 ${version.name}`,
    desc: "回滚会先按当前本地 mock 样例集合重新校验候选规则；只有全部样例通过才会写入草稿。",
    body: `<div class="modal-callout">候选版本规则 ${version.ruleCount} 条 · 历史样例 ${version.passedSamples}/${version.totalSamples} · 当前期望集合 ${cache.state.samples.length} 个</div>
      <div id="rollback-failure"></div>
      <div class="form-field"><label for="rollback-reason">回滚原因</label><textarea id="rollback-reason" placeholder="例如：回退工具直提策略，恢复二次确认"></textarea></div>`,
    confirmLabel: "验证并回滚",
    handler: async () => {
      const reason = document.getElementById("rollback-reason").value.trim();
      try {
        const result = await api(`/api/versions/${encodeURIComponent(id)}/rollback`, {
          method: "POST", body: JSON.stringify({ reason, actor: "本地编辑者" }),
        });
        closeModal();
        compareCache = null;
        toast(`已回滚至 ${result.versionName} 草稿；${result.sampleValidation.passedCount}/${result.sampleValidation.total} 样例通过。`, "ok");
        await refresh();
        activateTab("editor");
      } catch (error) {
        if (error.detail && error.detail.sampleValidation) {
          document.getElementById("rollback-failure").innerHTML = rollbackFailureHTML(error.detail.sampleValidation);
          toast("样例集合校验失败，未修改当前规则。", "err");
          return;
        }
        throw error;
      }
    },
  });
}

async function saveRule(id) {
  const card = [...ui.ruleGroups.querySelectorAll(".rule-card")].find((item) => item.dataset.ruleId === id);
  if (!card) return;
  const title = card.querySelector('[data-field="title"]').value.trim();
  const text = card.querySelector('[data-field="text"]').value.trim();
  const enabled = card.querySelector('[data-field="enabled"]').checked;
  const button = card.querySelector(".save-rule");
  button.disabled = true;
  button.textContent = "检测中…";
  try {
    const result = await api(`/api/rules/${encodeURIComponent(id)}`, {
      method: "POST",
      body: JSON.stringify({ title, text, enabled, actor: "本地编辑者" }),
    });
    lastImpact = result;
    compareCache = null;
    await refresh();
    activateTab("editor");
    document.getElementById("impact-banner")?.scrollIntoView({ behavior: "smooth", block: "start" });
    toast("规则已保存，受影响样例已更新。", "ok");
  } catch (error) {
    toast("规则保存失败：" + error.message, "err");
    button.disabled = false;
    button.textContent = "保存并检测";
  }
}

function focusRule(id) {
  activateTab("editor");
  const card = [...ui.ruleGroups.querySelectorAll(".rule-card")].find((item) => item.dataset.ruleId === id);
  if (!card) return;
  card.scrollIntoView({ behavior: "smooth", block: "center" });
  const original = card.style.boxShadow;
  card.style.boxShadow = "0 0 0 4px rgba(91,75,240,.18)";
  setTimeout(() => { card.style.boxShadow = original; }, 1600);
  const field = card.querySelector("textarea");
  field?.focus();
}

function viewSamples(topic) {
  sampleFocusTopic = topic || null;
  activateTab("samples");
  renderSamples();
  if (topic) {
    requestAnimationFrame(() => document.querySelector(`.sample-card[data-sample-topic="${topic}"]`)?.scrollIntoView({ behavior: "smooth", block: "center" }));
  }
}

function openConflict(id) {
  const conflict = cache.state.conflicts.find((item) => item.id === id);
  if (!conflict) return;
  conflictFilter = "all";
  renderConflicts();
  activateTab("conflicts");
  requestAnimationFrame(() => document.getElementById(`conflict-${id}`)?.scrollIntoView({ behavior: "smooth", block: "center" }));
}

async function readConflictJSON(id) {
  selectedConflict = id;
  ui.archiveMode.value = "selected";
  archiveText = "";
  activateTab("archive");
  await loadArchive();
}

document.addEventListener("click", async (event) => {
  const tab = event.target.closest(".tab[data-tab]");
  if (tab) {
    activateTab(tab.dataset.tab);
    if (tab.dataset.tab === "versions") ensureDefaultCompare();
    if (tab.dataset.tab === "archive" && !archiveText) loadArchive();
    return;
  }
  const target = event.target.closest("[data-action]");
  if (!target) return;
  const action = target.dataset.action;
  if (action === "refresh") { refresh(true); return; }
  if (action === "go-tab") {
    activateTab(target.dataset.tab);
    if (target.dataset.tab === "versions") ensureDefaultCompare();
    return;
  }
  if (action === "dismiss-impact") { lastImpact = null; renderImpact(); return; }
  if (action === "save-rule") { saveRule(target.dataset.id); return; }
  if (action === "filter-conflicts") { conflictFilter = target.dataset.filter; renderConflicts(); return; }
  if (action === "open-conflict") { openConflict(target.dataset.id); return; }
  if (action === "resolve-conflict") { openResolveModal(target.dataset.id); return; }
  if (action === "resolve-all") { openResolveAllModal(); return; }
  if (action === "view-samples") { viewSamples(target.dataset.topic); return; }
  if (action === "clear-sample-focus") { sampleFocusTopic = null; renderSamples(); return; }
  if (action === "read-conflict") { await readConflictJSON(target.dataset.id); return; }
  if (action === "focus-conflict-rule") { focusRule(target.dataset.rule); return; }
  if (action === "open-publish") { openPublishModal(); return; }
  if (action === "close-modal") { closeModal(); return; }
  if (action === "modal-confirm") { confirmModal(); return; }
  if (action === "validate-samples") {
    try {
      const result = await api("/api/samples/validate", { method: "POST", body: "{}" });
      toast(`样例复核：${result.validation.passedCount}/${result.validation.total} 通过，${result.openConflicts} 个冲突未解决。`,
        result.validation.passed ? "ok" : "warn");
    } catch (error) { toast("样例复核失败：" + error.message, "err"); }
    return;
  }
  if (action === "compare") { compareVersions(ui.compareLeft.value, ui.compareRight.value); return; }
  if (action === "compare-version") {
    ui.compareLeft.value = target.dataset.id;
    ui.compareRight.value = "draft";
    activateTab("versions");
    compareVersions(target.dataset.id, "draft");
    return;
  }
  if (action === "view-version") { showVersionDetail(target.dataset.id); return; }
  if (action === "rollback-version") { openRollbackModal(target.dataset.id); return; }
  if (action === "load-archive") { archiveText = ""; await loadArchive(); return; }
  if (action === "copy-json") { await copyArchive(); return; }
});

ui.ruleGroups.addEventListener("input", (event) => {
  const card = event.target.closest(".rule-card");
  if (card) markDirty(card);
});
ui.ruleGroups.addEventListener("change", (event) => {
  const card = event.target.closest(".rule-card");
  if (card) markDirty(card);
});
ui.ruleGroups.addEventListener("keydown", (event) => {
  if ((event.ctrlKey || event.metaKey) && event.key === "Enter") {
    const card = event.target.closest(".rule-card");
    if (card) saveRule(card.dataset.ruleId);
  }
});
ui.archiveMode.addEventListener("change", () => { archiveText = ""; loadArchive(); });
ui.modal.addEventListener("click", (event) => {
  if (event.target === ui.modal) closeModal();
});
document.addEventListener("keydown", (event) => {
  if (event.key === "Escape" && !ui.modal.classList.contains("hidden")) closeModal();
});

refresh();
