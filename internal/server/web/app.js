const api = {
  adapters: "/api/adapters",
  anomalies: "/api/anomalies",
  audit: "/api/audit",
  replay: "/api/replay/run",
};

function badge(text, className) {
  return `<span class="badge ${className}">${text}</span>`;
}

async function getJSON(url, options) {
  const response = await fetch(url, options);
  const data = await response.json();
  return { ok: response.ok, data };
}

async function renderAdapters() {
  const { data } = await getJSON(api.adapters);
  document.getElementById("adapter-count").textContent = `(${data.length})`;
  document.getElementById("adapters").innerHTML = data
    .map((item) => `<tr><td>${item.provider}</td><td>${item.min_adapter_version}</td><td>${item.sample_count}</td></tr>`)
    .join("");
}

async function renderAnomalies() {
  const { data } = await getJSON(api.anomalies);
  document.getElementById("anomaly-count").textContent = `(${data.length})`;
  document.getElementById("anomalies").innerHTML = data
    .map((record) => {
      const detail = (record.anomalies || [])
        .map((item) => `<div><strong>${item.field}</strong>: ${item.reason}<pre>${JSON.stringify(item.old_value)}</pre></div>`)
        .join("") || `<div>${record.error || ""}</div>`;
      const statusClass = record.status === "failed" ? "bad" : "warn";
      return `<tr><td>${record.at}</td><td>${record.provider}</td><td>${badge(record.status, statusClass)}</td><td>${detail}</td></tr>`;
    })
    .join("");
}

async function renderAudit() {
  const { data } = await getJSON(api.audit);
  document.getElementById("audit").innerHTML = data
    .map((record) => {
      const statusClass = record.status === "ok" ? "ok" : record.status === "failed" ? "bad" : "warn";
      return `<tr>
        <td>${record.id}</td>
        <td>${record.provider}</td>
        <td>${badge(record.status, statusClass)}</td>
        <td>${record.blocked ? badge("blocked", "bad") : badge("passed", "ok")}</td>
        <td><pre>${JSON.stringify(record.raw_response)}</pre></td>
      </tr>`;
    })
    .join("");
}

async function runReplay() {
  const button = document.getElementById("run-replay");
  button.disabled = true;
  try {
    const { data } = await getJSON(api.replay, { method: "POST" });
    document.getElementById("replay-summary").textContent =
      `清单 ${data.manifest_version}：共 ${data.total} 条，通过 ${data.passed} 条，失败 ${data.failed} 条。`;
    document.getElementById("replay-cases").innerHTML = data.cases
      .map((item) => {
        const notes = (item.failures && item.failures.length ? item.failures : item.anomaly_summaries || []).join("<br>");
        return `<tr>
          <td>${item.id}</td>
          <td>${item.provider}</td>
          <td>${item.passed ? badge("pass", "ok") : badge("fail", "bad")}</td>
          <td>${item.blocked ? badge("blocked", "warn") : badge("allowed", "ok")}</td>
          <td>${notes || "-"}</td>
        </tr>`;
      })
      .join("");
  } finally {
    button.disabled = false;
  }
}

document.getElementById("run-replay").addEventListener("click", runReplay);

async function boot() {
  await Promise.all([renderAdapters(), renderAnomalies(), renderAudit()]);
  await runReplay();
  setInterval(() => {
    renderAnomalies();
    renderAudit();
  }, 5000);
}

boot().catch((error) => {
  document.body.insertAdjacentHTML("afterbegin", `<pre class="bad">${error}</pre>`);
});
