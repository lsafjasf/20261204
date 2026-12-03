// 诊断页全部数据通过接口读取：/api/diagnose、/api/confirm、/api/effect、/api/records
let diagnosis = null;
let lastExecution = null;

const $ = (id) => document.getElementById(id);

function toast(msg, ok = true) {
  const el = document.createElement("div");
  el.className = "banner " + (ok ? "ok" : "err");
  el.style.cssText = "position:fixed;bottom:16px;right:16px;z-index:9;box-shadow:0 2px 8px rgba(0,0,0,.15)";
  el.textContent = msg;
  document.body.appendChild(el);
  setTimeout(() => el.remove(), 3500);
}

async function api(path, body) {
  const opts = body ? { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify(body) } : {};
  const res = await fetch(path, opts);
  const data = await res.json();
  if (!res.ok) throw new Error(data.error || res.statusText);
  return data;
}

function tag(text, cls) { return `<span class="tag ${cls}">${text}</span>`; }

function renderDiagnosis(d) {
  diagnosis = d;
  $("diagPanel").classList.remove("hidden");
  $("execPanel").classList.add("hidden");
  $("effectForm").classList.add("hidden");
  $("diagMeta").textContent =
    `诊断 ${d.id} ｜ 错误 ${d.error.code} ｜ 模型 ${d.error.model} ｜ ${new Date(d.createdAt).toLocaleString()}`;

  const tbody = $("affectedTable").querySelector("tbody");
  tbody.innerHTML = d.affectedRequests
    .map((r) => `<tr><td>${r.id}</td><td>${r.endpoint}</td><td>${r.status}</td></tr>`)
    .join("");

  $("steps").innerHTML = d.steps
    .map((s) => {
      const tags = [
        s.verified ? tag("历史验证有效", "verified") : "",
        s.recommended ? tag("优先推荐", "rec") : "",
        tag("风险 " + s.risk, "risk-" + s.risk),
        tag("回归 " + s.regression, "reg-" + s.regression),
      ].join("");
      return `<div class="step ${s.recommended ? "recommended" : ""}">
        <div><strong>[${s.action}] ${s.title}</strong></div>
        <div style="margin:6px 0">${tags}</div>
        <div class="muted">${s.detail}（来源：${s.source}）</div>
        <button data-step="${s.id}" class="btnConfirm" style="margin-top:8px">人工确认并执行</button>
      </div>`;
    })
    .join("");

  document.querySelectorAll(".btnConfirm").forEach((btn) =>
    btn.addEventListener("click", () => confirmStep(btn.dataset.step, btn))
  );
}

async function confirmStep(stepId, btn) {
  const operator = $("operator").value.trim();
  if (!operator) { toast("请先填写操作人再确认", false); return; }
  if (!window.confirm("确认执行该恢复步骤？执行后将留档。")) return;
  btn.disabled = true;
  try {
    const data = await api("/api/confirm", { diagnosisId: diagnosis.id, stepId, operator });
    lastExecution = data.execution;
    $("execPanel").classList.remove("hidden");
    $("effectForm").classList.remove("hidden");
    $("execResult").innerHTML =
      `<div class="banner ${data.execution.outcome === "succeeded" ? "ok" : "err"}">
        执行 ${data.execution.action}：${data.execution.outcome} ｜ ${data.execution.detail}
      </div>
      <div class="muted">确认单 ${data.confirmation.id} ｜ 执行单 ${data.execution.id} ｜ 操作人 ${data.confirmation.operator}</div>`;
    toast("已执行并留档，请记录实际效果");
  } catch (e) {
    toast("执行失败：" + e.message, false);
  } finally {
    btn.disabled = false;
  }
}

$("btnDiagnose").addEventListener("click", async () => {
  try {
    const d = await api("/api/diagnose", {
      code: $("errCode").value,
      model: $("errModel").value.trim(),
      message: $("errMsg").value.trim(),
    });
    renderDiagnosis(d);
    toast("只读诊断已生成");
  } catch (e) {
    toast("诊断失败：" + e.message, false);
  }
});

$("btnEffect").addEventListener("click", async () => {
  if (!lastExecution) return;
  try {
    await api("/api/effect", {
      executionId: lastExecution.id,
      effect: $("effect").value,
      note: $("effectNote").value.trim(),
    });
    toast("效果已记录；相同错误将优先推荐验证过的方案");
    loadRecords();
  } catch (e) {
    toast("记录失败：" + e.message, false);
  }
});

async function loadRecords() {
  try {
    const data = await api("/api/records");
    $("records").textContent = JSON.stringify(data, null, 2);
  } catch (e) {
    $("records").textContent = "加载失败：" + e.message;
  }
}
$("btnRecords").addEventListener("click", loadRecords);
