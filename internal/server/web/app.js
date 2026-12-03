"use strict";

const state = {
  glossaryVersion: "",
  languages: [
    ["en", "English"], ["zh", "Chinese"], ["ja", "Japanese"],
    ["ko", "Korean"], ["fr", "French"], ["de", "German"],
    ["es", "Spanish"], ["ru", "Russian"],
  ],
  lastResponse: null,
};

const $ = (id) => document.getElementById(id);

async function api(path, options = {}) {
  const response = await fetch(path, {
    headers: { "Content-Type": "application/json" },
    ...options,
  });
  const payload = await response.json();
  if (!response.ok) {
    throw new Error(payload.error || `HTTP ${response.status}`);
  }
  return payload;
}

function esc(value) {
  return String(value ?? "").replace(/[&<>"']/g, (ch) => ({
    "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;",
  }[ch]));
}

function initLanguageOptions() {
  const select = $("language");
  for (const [code, label] of state.languages) {
    const option = document.createElement("option");
    option.value = code;
    option.textContent = `${label} (${code})`;
    select.appendChild(option);
  }
}

function parseTargets() {
  return $("targets").value
    .split(",")
    .map((item) => item.trim())
    .filter(Boolean);
}

async function runSearch() {
  const query = $("query").value.trim();
  if (!query) {
    $("detect-hint").textContent = "请输入问题。";
    return;
  }
  $("detect-hint").textContent = "检索中…";
  try {
    const payload = await api("/api/search", {
      method: "POST",
      body: JSON.stringify({
        query,
        language: $("language").value || undefined,
        targets: parseTargets(),
      }),
    });
    state.lastResponse = payload;
    renderResponse(payload);
    await loadLocks();
  } catch (err) {
    $("detect-hint").textContent = `检索失败：${err.message}`;
  }
}

async function rerun() {
  if (!state.lastResponse) return;
  $("detect-hint").textContent = "重跑中…";
  try {
    const payload = await api(`/api/rerun/${state.lastResponse.queryId}`, {
      method: "POST",
    });
    state.lastResponse = payload;
    renderResponse(payload);
    await loadLocks();
  } catch (err) {
    $("detect-hint").textContent = `重跑失败：${err.message}`;
  }
}

async function lockTerm() {
  const body = {
    term: $("lock-term").value.trim(),
    source: $("lock-source").value.trim(),
    target: $("lock-target").value.trim(),
    lockedText: $("lock-text").value.trim(),
  };
  if (!body.term || !body.source || !body.target || !body.lockedText) {
    alert("术语、源语言、目标语言和锁定译法均为必填。");
    return;
  }
  try {
    await api("/api/locks", { method: "POST", body: JSON.stringify(body) });
    $("lock-term").value = "";
    $("lock-source").value = "";
    $("lock-target").value = "";
    $("lock-text").value = "";
    await loadLocks();
  } catch (err) {
    alert(`锁定失败：${err.message}`);
  }
}

async function deleteLock(term, source, target) {
  try {
    await api("/api/locks", {
      method: "DELETE",
      body: JSON.stringify({ term, source, target }),
    });
    await loadLocks();
  } catch (err) {
    alert(`删除失败：${err.message}`);
  }
}

document.addEventListener("DOMContentLoaded", async () => {
  initLanguageOptions();
  $("btn-search").addEventListener("click", runSearch);
  $("btn-rerun").addEventListener("click", rerun);
  $("btn-lock").addEventListener("click", lockTerm);
  await loadGlossaryMeta();
  await loadConflicts();
  await loadLocks();
});

async function loadGlossaryMeta() {
  const payload = await api("/api/conflicts");
  state.glossaryVersion = payload.glossaryVersion;
  $("glossary-version").textContent = payload.glossaryVersion;
}

async function loadConflicts() {
  const payload = await api("/api/conflicts");
  const root = $("conflicts");
  if (!payload.conflicts.length) {
    root.innerHTML = '<p class="muted">无冲突。</p>';
    return;
  }
  root.innerHTML = payload.conflicts.map((item) => `
    <div class="panel-danger">
      <strong>${esc(item.term)}</strong>
      <span class="muted">${esc(item.source)} → ${esc(item.target)}</span>
      <table>
        <tr><th>候选</th><th>置信度</th><th></th></tr>
        ${item.candidates.map((candidate) => `
          <tr>
            <td>${esc(candidate.text)}</td>
            <td>${candidate.confidence.toFixed(2)}</td>
            <td>
              <button class="small"
                onclick="fillLock('${esc(item.term)}','${esc(item.source)}','${esc(item.target)}','${esc(candidate.text)}')">
                锁定
              </button>
            </td>
          </tr>`).join("")}
      </table>
    </div>`).join("");
}

async function loadLocks() {
  const payload = await api("/api/locks");
  const root = $("locks");
  if (!payload.locks.length) {
    root.innerHTML = '<p class="muted">尚未锁定任何译法。</p>';
    return;
  }
  root.innerHTML = `
    <table>
      <tr><th>术语</th><th>方向</th><th>译法 / 术语版本</th><th></th></tr>
      ${payload.locks.map((view) => `
        <tr>
          <td>${esc(view.term)}</td>
          <td class="muted">${esc(view.source)} → ${esc(view.target)}</td>
          <td>
            <strong>${esc(view.lockedText)}</strong><br>
            <code>${esc(view.glossaryVersion)}</code>
            ${view.stale ? '<span class="badge conflict" style="margin-left:4px">版本已过期</span>' : ""}
          </td>
          <td>
            <button class="small secondary"
              onclick="deleteLock('${esc(view.term)}','${esc(view.source)}','${esc(view.target)}')">
              删除
            </button>
          </td>
        </tr>`).join("")}
    </table>`;
}

window.fillLock = (term, source, target, text) => {
  $("lock-term").value = term;
  $("lock-source").value = source;
  $("lock-target").value = target;
  $("lock-text").value = text;
};

window.deleteLock = deleteLock;

function renderResponse(payload) {
  $("btn-rerun").disabled = false;
  const rerunNote = payload.rerunOf
    ? `（重跑自 <code>${esc(payload.rerunOf)}</code>，新查询 ID <code>${esc(payload.queryId)}</code>）`
    : `（查询 ID <code>${esc(payload.queryId)}</code>）`;
  $("detect-hint").innerHTML =
    `问题语言检测为 <strong>${esc(payload.questionLanguage)}</strong>，${rerunNote}`;

  renderAlerts(payload);
  renderRewrite(payload);
  renderResults(payload);
  renderHistoryNote(payload);
}

function renderAlerts(payload) {
  const card = $("alerts-card");
  const root = $("alerts");
  const conflictTerms = new Set(
    payload.rewrite.segments
      .filter((segment) => segment.conflicted)
      .map((segment) => `${segment.source}:${segment.token}`)
  );

  const conflictBlocks = [...conflictTerms].map((key) => {
    const [source, token] = key.split(":");
    const entry = payload.conflicts.find(
      (item) => item.source === source && item.term === token
    );
    if (!entry) return "";
    return `
      <div class="panel-danger">
        <span class="badge conflict">术语冲突</span>
        术语 <strong>${esc(entry.term)}</strong>（${esc(entry.source)} → ${esc(entry.target)}）存在多个候选：
        ${entry.candidates.map((candidate) =>
          `${esc(candidate.text)} (${candidate.confidence.toFixed(2)})`).join("；")}
        <div style="margin-top:6px">
          <button class="small"
            onclick="fillLock('${esc(entry.term)}','${esc(entry.source)}','${esc(entry.target)}','${esc(entry.candidates[0].text)}')">
            锁定首选候选
          </button>
        </div>
      </div>`;
  }).join("");

  const lowBlocks = payload.lowConfidence.map((item) => `
    <div class="panel-warn">
      <span class="badge lowconf">低置信翻译</span>
      术语 <strong>${esc(item.token)}</strong> 无术语表条目，本地 mock 置信度
      ${item.confidence.toFixed(2)}，仅用于召回：
      ${Object.entries(item.mockText).map(([lang, text]) =>
        `<code>${esc(lang)}: ${esc(text)}</code>`).join(" ")}
      <div class="muted" style="margin-top:4px">${esc(item.reason)}</div>
    </div>`).join("");

  if (!conflictBlocks && !lowBlocks) {
    card.hidden = true;
    root.innerHTML = "";
    return;
  }
  card.hidden = false;
  root.innerHTML = conflictBlocks + lowBlocks;
}

function renderRewrite(payload) {
  const targetLines = Object.entries(payload.rewrite.byTarget)
    .map(([lang, text]) => `<div><code>${esc(lang)}</code> → ${esc(text)}</div>`)
    .join("");
  const segmentChips = payload.rewrite.segments.map((segment) => {
    const kindLabel = {
      locked: ["locked", "锁定"],
      glossary: ["glossary", "术语表"],
      lowconf: ["lowconf", "低置信"],
    }[segment.kind];
    const conflict = segment.conflicted ? ' <span class="badge conflict">冲突</span>' : "";
    return `<span class="chip">${esc(segment.token)}
      <span class="badge ${kindLabel[0]}">${kindLabel[1]} ${segment.confidence.toFixed(2)}</span>${conflict}
    </span>`;
  }).join(" ");
  $("rewrite").innerHTML =
    `<div class="stack">${targetLines}</div>
     <div class="chips" style="margin-top:10px">${segmentChips}</div>`;
}

function renderResults(payload) {
  const root = $("results");
  if (!payload.results.length) {
    root.innerHTML = '<p class="muted">没有召回结果。</p>';
    return;
  }
  root.innerHTML = payload.results.map((result) => `
    <div class="result">
      <h3>${esc(result.document.title)}
        <span class="badge">${esc(result.document.language)} 原文</span>
        <span class="badge glossary">得分 ${result.score}</span>
      </h3>
      <p>${esc(result.document.content)}</p>
      <div class="src">引用来源（原文链接）：${esc(result.document.source)} · 文档 ID ${esc(result.document.id)}</div>
      <div class="chips">
        ${result.matches.map((match) =>
          `<span class="chip">${esc(match.term)} · ${esc(match.language)} · ${esc(match.origin)}</span>`).join("")}
      </div>
    </div>`).join("");
}

function renderHistoryNote(payload) {
  const lockLines = payload.activeLocks.length
    ? payload.activeLocks.map((view) =>
        `${esc(view.term)} → ${esc(view.lockedText)}（${esc(view.glossaryVersion)}${view.stale ? "，已过期" : ""}）`).join("；")
    : "无";
  $("history").innerHTML = `
    <div class="history-item">
      <span>最近查询 <code>${esc(payload.queryId)}</code>，生效锁定：${lockLines}</span>
      <button class="small" onclick="rerun()">重跑该查询</button>
    </div>`;
}
