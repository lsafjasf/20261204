let currentReview = null;
let currentManifestId = null;

const api = async (path, options = {}) => {
  const res = await fetch(path, {
    headers: { "Content-Type": "application/json" },
    ...options,
  });
  const body = await res.json();
  if (!res.ok) throw new Error(body.error || res.statusText);
  return body;
};

const pct = (value) => `${(value * 100).toFixed(1)}%`;
const pill = (ok, text) => `<span class="pill ${ok ? "ok" : "bad"}">${text}</span>`;

function groupRow(g, name) {
  return `<tr>
    <td>${name || g.key}</td>
    <td>${g.total}</td>
    <td>${pct(g.passRate)} (${g.passed}/${g.total})</td>
    <td>${g.refusalDiffCount} (${pct(g.refusalDiffPct)})</td>
    <td>${g.termConflictCount}</td>
  </tr>`;
}

async function renderReview(report) {
  currentReview = report;
  document.getElementById("raw").textContent = JSON.stringify(report, null, 2);

  document.getElementById("langBody").innerHTML = report.languageStatus.map((s) => `
    <tr>
      <td>${s.locale}</td>
      <td>${s.promptVersion}</td>
      <td>${s.eligible ? pill(true, "可启用") : pill(false, "拦截")}
          <span class="muted">样本 ${s.sampleCount}</span></td>
      <td>${(s.blockReasons || []).join("；") || ""}</td>
    </tr>`).join("");

  document.getElementById("langReportBody").innerHTML =
    report.byLanguage.map((g) => groupRow(g, g.language)).join("");
  document.getElementById("regionBody").innerHTML =
    report.byRegion.map((g) => groupRow(g, g.region || g.language)).join("");
  document.getElementById("taskBody").innerHTML =
    report.byTaskType.map((g) => groupRow(g, g.taskType)).join("");

  const approved = report.approved;
  document.getElementById("manifestBtn").disabled = !approved;
  document.getElementById("manifestHint").textContent = approved
    ? `评审 ${report.id} 已通过`
    : `评审未通过：${(report.blockReasons || []).join("；")}`;
}

async function loadManifests() {
  const manifests = await api("/api/manifests");
  document.getElementById("manifestBody").innerHTML = manifests.length
    ? manifests.map((m) => `<tr>
        <td>${m.manifestId}</td>
        <td>${m.sourceVersion}</td>
        <td>${m.configs.length}</td>
        <td><code>${m.checksum.slice(0, 16)}…</code></td>
      </tr>`).join("")
    : `<tr><td colspan="4" class="muted">暂无清单</td></tr>`;
  if (manifests.length) {
    currentManifestId = manifests[manifests.length - 1].manifestId;
    document.getElementById("rollbackBtn").disabled = false;
  }
}

document.getElementById("runBtn").addEventListener("click", async () => {
  try {
    const report = await api("/api/reviews", { method: "POST", body: "{}" });
    await renderReview(report);
  } catch (err) {
    alert(err.message);
  }
});

document.getElementById("refreshBtn").addEventListener("click", async () => {
  try {
    const reports = await api("/api/reviews");
    if (reports.length) await renderReview(reports[reports.length - 1]);
    await loadManifests();
  } catch (err) {
    alert(err.message);
  }
});

document.getElementById("manifestBtn").addEventListener("click", async () => {
  if (!currentReview) return;
  try {
    await api(`/api/reviews/${currentReview.id}/manifest`, { method: "POST" });
    await loadManifests();
  } catch (err) {
    alert(err.message);
  }
});

document.getElementById("rollbackBtn").addEventListener("click", async () => {
  const locale = document.getElementById("rollbackLocale").value.trim();
  if (!locale || !currentManifestId) return;
  try {
    const next = await api(`/api/manifests/${currentManifestId}/rollback`, {
      method: "POST",
      body: JSON.stringify({ locale }),
    });
    currentManifestId = next.manifestId;
    await loadManifests();
  } catch (err) {
    alert(err.message);
  }
});

(async () => {
  try {
    const reports = await api("/api/reviews");
    if (reports.length) await renderReview(reports[reports.length - 1]);
    await loadManifests();
  } catch (err) {
    document.getElementById("raw").textContent = err.message;
  }
})();
