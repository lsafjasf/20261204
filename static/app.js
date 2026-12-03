const $ = (id) => document.getElementById(id);

function toast(msg) {
  const el = $("toast");
  el.textContent = msg;
  el.style.opacity = 1;
  setTimeout(() => (el.style.opacity = 0), 2200);
}

async function api(path, options) {
  const res = await fetch(path, options);
  const body = await res.json();
  if (!res.ok) throw new Error(body.error || res.statusText);
  return body;
}

async function loadState() {
  const st = await api("/api/state");
  renderCapacity(st);
  return st;
}

function renderCapacity(st) {
  const rows = [];
  for (const e of st.unlocked || []) rows.push(capRow(e, "unlocked", "未锁定"));
  for (const e of st.commitments || []) rows.push(capRow(e, "locked", "已锁定"));
  $("capacityRows").innerHTML = rows.join("") ||
    '<tr><td colspan="6" style="color:var(--muted)">暂无容量记录</td></tr>';
}

function capRow(e, cls, label) {
  const t = e.updatedAt ? new Date(e.updatedAt).toLocaleString() : "-";
  return `<tr><td>${e.model}</td><td>${e.capacity}</td><td>${e.source}</td>` +
    `<td><span class="tag ${cls}">${label}</span></td><td>${e.note || ""}</td><td>${t}</td></tr>`;
}

async function runForecast() {
  const model = $("modelSel").value;
  const level = $("levelSel").value;
  const data = await api(`/api/forecast?model=${model}&level=${level}`);
  renderForecast(data.forecast);
  renderPlans(data.plans || []);
  await loadState();
}

function renderForecast(f) {
  $("forecastStats").innerHTML = [
    stat("当前有效容量", f.effective, ""),
    stat("预测下周峰值", f.predictedPeak, ""),
    stat(`含冗余需求（${f.serviceLevel}）`, f.required, ""),
    stat("并发缺口", f.gap, "gap"),
  ].join("");
}

function stat(label, value, cls) {
  return `<div class="stat"><div class="label">${label}</div>` +
    `<div class="value ${cls}">${value}</div></div>`;
}

function renderPlans(plans) {
  if (!plans.length) {
    $("planList").innerHTML = '<p style="color:var(--muted)">无缺口，无需扩容方案。</p>';
    return;
  }
  $("planList").innerHTML = plans.map((p) => `
    <div class="plan">
      <h3>${p.title}</h3>
      <div class="cost">¥${p.cost.toFixed(2)}</div>
      <p>增加并发 <b>${p.capacityGain}</b>，获批后配额变为 <b>${p.quotaAfter}</b></p>
      <p>${p.tradeoff}</p>
      <button data-plan='${JSON.stringify(p)}'>批准该方案</button>
    </div>`).join("");
  $("planList").querySelectorAll("button").forEach((btn) => {
    btn.onclick = () => approvePlan(JSON.parse(btn.dataset.plan));
  });
}

async function approvePlan(p) {
  await api("/api/plans/approve", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({
      planId: p.id, kind: p.kind, model: p.model,
      quotaAfter: p.quotaAfter, cost: p.cost,
    }),
  });
  toast(`方案「${p.title}」已获批，配额更新为 ${p.quotaAfter}`);
  await loadState();
}

async function addCommitment() {
  const model = $("cmtModel").value.trim();
  const capacity = Number($("cmtCapacity").value);
  const note = $("cmtNote").value.trim();
  if (!model || !(capacity > 0)) { toast("请填写模型与正数并发"); return; }
  await api("/api/commitments", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ model, capacity, note }),
  });
  toast("人工承诺已登记并锁定");
  await loadState();
}

async function loadMock() {
  const model = $("modelSel").value;
  const [traffic, sugg] = await Promise.all([
    api(`/api/mock/traffic?model=${model}`),
    api("/api/mock/suggestions"),
  ]);
  const peaks = traffic.history.slice(-7).map((p) => `${p.date.slice(5)}: ${p.peak}`).join("<br>");
  const suggHtml = sugg.suggestions.map((s) =>
    `<div><b>${s.model}</b>（${s.score}）${s.reason} · 延迟 ${s.latency}</div>`).join("");
  $("mockPanel").innerHTML =
    `<div class="stat" style="flex:1;min-width:240px"><div class="label">近 7 日峰值（mock）</div><div style="margin-top:6px;font-size:13px;line-height:1.7">${peaks}</div></div>` +
    `<div class="stat" style="flex:2;min-width:280px"><div class="label">模型建议（mock）</div><div style="margin-top:6px;font-size:13px;line-height:1.9">${suggHtml}</div></div>`;
}

async function init() {
  const models = ["chat-lite", "chat-pro", "embed-v3"];
  $("modelSel").innerHTML = models.map((m) => `<option>${m}</option>`).join("");
  $("forecastBtn").onclick = () => runForecast().then(loadMock).catch((e) => toast(e.message));
  $("reloadBtn").onclick = () => loadState().then(() => toast("已回读最新状态"));
  $("cmtBtn").onclick = () => addCommitment().catch((e) => toast(e.message));
  await runForecast().catch((e) => toast(e.message));
  await loadMock();
}

init();
