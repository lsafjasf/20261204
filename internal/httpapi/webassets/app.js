"use strict";

const api = async (path, options) => {
  const res = await fetch(path, options);
  const data = await res.json().catch(() => ({}));
  if (!res.ok) throw new Error(data.error || res.statusText);
  return data;
};

const post = (path, body) =>
  api(path, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(body),
  });

const esc = (s) =>
  String(s).replace(/[&<>"']/g, (c) =>
    ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" }[c]));

const coord = (c) => `${c.line}:${c.column}@${c.offset}`;

async function refresh() {
  try {
    const [blocks, evidence, report] = await Promise.all([
      api("/api/blocks"),
      api("/api/evidence"),
      api("/api/report"),
    ]);
    renderReport(report);
    renderBlocks(blocks);
    renderEvidence(evidence);
  } catch (err) {
    document.getElementById("report").textContent = "暂无数据：" + err.message;
  }
}

function renderReport(report) {
  const el = document.getElementById("report");
  const status = report.ok ? "通过" : `发现 ${report.violations.length} 个边界问题`;
  let html = `<p class="${report.ok ? "ok" : "bad"}">校验结果：${status}（块数 ${report.blockCount}）</p>`;
  html += "<ul>" + report.violations.map((v) =>
    `<li><b>${esc(v.blockId)}</b> ${esc(v.kind)} / ${esc(v.rule)}：${esc(v.message)}</li>`
  ).join("") + "</ul>";
  el.innerHTML = html;
}

function renderBlocks(blocks) {
  const body = document.getElementById("blocks-body");
  body.innerHTML = blocks.map((b) => {
    const ev = (b.evidenceIds || []).join(", ");
    return `<tr>
      <td>${esc(b.id)}</td>
      <td>${esc(b.kind)}</td>
      <td class="text">${esc(b.text)}</td>
      <td><span title="起点 / 终点">${coord(b.span.start)} → ${coord(b.span.end)}</span></td>
      <td>${esc(ev)}</td>
      <td class="ops">
        <button onclick="confirmEdge('${esc(b.id)}','start')">确认起点</button>
        <button onclick="confirmEdge('${esc(b.id)}','end')">确认终点</button>
      </td>
    </tr>`;
  }).join("");
}

function renderEvidence(list) {
  const el = document.getElementById("evidence");
  if (!list.length) {
    el.innerHTML = "<p>无候选。</p>";
    return;
  }
  el.innerHTML = list.map((e) => `
    <article class="evidence">
      <h3>${esc(e.id)}：${esc(e.leftBlockId)} ↔ ${esc(e.rightBlockId)}
        <small>${esc(e.reason)}（置信度 ${e.confidence}）</small></h3>
      <p>前句 <code>[${coord(e.prevSpan.start)}]</code>：${esc(e.prevSentence)}</p>
      <p>后句 <code>[${coord(e.nextSpan.start)}]</code>：${esc(e.nextSentence)}</p>
    </article>`).join("");
}

window.confirmEdge = async (id, edge) => {
  try {
    await post(`/api/blocks/${encodeURIComponent(id)}/confirm?edge=${edge}`, {});
    await refresh();
  } catch (err) {
    alert(err.message);
  }
};

document.getElementById("load-btn").addEventListener("click", async () => {
  const text = document.getElementById("source-text").value;
  const name = document.getElementById("source-name").value || "source.md";
  try {
    await post("/api/source", { name, text });
    await refresh();
  } catch (err) {
    alert(err.message);
  }
});

document.getElementById("refresh-btn").addEventListener("click", refresh);

document.getElementById("resegment-btn").addEventListener("click", async () => {
  const from = Number(document.getElementById("resegment-from").value);
  const to = Number(document.getElementById("resegment-to").value);
  try {
    const st = await post("/api/resegment", { from, to });
    document.getElementById("action-result").textContent =
      `重切完成，当前块数 ${st.blocks.length}`;
    await refresh();
  } catch (err) {
    alert(err.message);
  }
});

document.getElementById("replay-btn").addEventListener("click", async () => {
  const blockId = document.getElementById("replay-block").value.trim();
  try {
    const res = await post("/api/replay", { blockId });
    document.getElementById("action-result").textContent =
      `重放修正 ${res.replayed.length} 条`;
    await refresh();
  } catch (err) {
    alert(err.message);
  }
});

refresh();
