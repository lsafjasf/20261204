(() => {
  "use strict";

  const state = {
    session: null,
    currentVersion: null,
    loadedVersion: null,
    report: null,
    results: [],
    versions: [],
    storagePath: "",
    busy: false,
  };

  const $ = (id) => document.getElementById(id);
  const userStorageKey = "kq_experiment_user_id";

  function escapeHTML(value) {
    return String(value ?? "")
      .replaceAll("&", "&amp;")
      .replaceAll("<", "&lt;")
      .replaceAll(">", "&gt;")
      .replaceAll('"', "&quot;")
      .replaceAll("'", "&#039;");
  }

  function randomUserID() {
    if (globalThis.crypto?.randomUUID) {
      return `user_${crypto.randomUUID()}`;
    }
    return `user_${Date.now()}_${Math.random().toString(16).slice(2)}`;
  }

  function showError(error) {
    const banner = $("error-banner");
    banner.textContent = error instanceof Error ? error.message : String(error);
    banner.hidden = false;
  }

  function clearError() {
    $("error-banner").hidden = true;
  }

  async function api(path, options = {}) {
    const response = await fetch(path, {
      credentials: "same-origin",
      ...options,
      headers: {
        ...(options.body ? { "Content-Type": "application/json" } : {}),
        ...options.headers,
      },
    });
    const payload = await response.json().catch(() => ({}));
    if (!response.ok) {
      throw new Error(payload.error || `请求失败 (${response.status})`);
    }
    return payload;
  }

  function setBusy(button, busy, busyText = "处理中…") {
    if (!button) return;
    if (busy) {
      button.dataset.label = button.textContent;
      button.textContent = busyText;
      button.disabled = true;
    } else {
      button.textContent = button.dataset.label || button.textContent;
      button.disabled = false;
    }
  }

  async function ensureSession() {
    let userID = localStorage.getItem(userStorageKey);
    if (!userID) {
      userID = randomUserID();
      localStorage.setItem(userStorageKey, userID);
    }
    const payload = await api("/api/session", {
      method: "POST",
      body: JSON.stringify({ user_id: userID }),
    });
    state.session = payload.session;
    state.currentVersion = payload.current_version.id;
    localStorage.setItem(userStorageKey, payload.session.user_id);
    renderSession();
  }

  function renderSession() {
    const session = state.session;
    if (!session) return;
    const badge = $("group-badge");
    badge.textContent = `${session.variant} 组`;
    badge.classList.toggle("group-b", session.variant === "B");
    $("session-id").textContent = session.id;
    $("user-id").textContent = session.user_id;
    $("assignment-bucket").textContent = String(session.assignment_bucket).padStart(3, "0");
    $("current-version").textContent = state.currentVersion || "—";
  }

  async function loadExperiment(versionID = "") {
    const query = new URLSearchParams({ limit: "500" });
    if (versionID) query.set("version", versionID);
    const payload = await api(`/api/experiment?${query.toString()}`);
    state.loadedVersion = payload.version.id;
    state.currentVersion = payload.current_version;
    state.report = payload.report;
    state.results = payload.results;
    state.versions = payload.versions;
    state.storagePath = payload.storage_path;
    renderSession();
    renderVersionSelector();
    renderVersionSummary(payload.version);
    renderReport(payload.version, payload.report);
    renderHistory(payload.results, payload.version);
    renderPersistedLatest();
    $("sync-state").textContent = "JSON 已同步";
    $("storage-path").textContent = `JSON：${payload.storage_path}`;
  }

  function renderVersionSelector() {
    const select = $("version-select");
    select.innerHTML = state.versions
      .map((version) => {
        const current = version.current ? " · 当前" : "";
        return `<option value="${escapeHTML(version.id)}">${escapeHTML(version.id + current)} · ${escapeHTML(version.note)}</option>`;
      })
      .join("");
    select.value = state.loadedVersion;
  }

  function renderVersionSummary(version) {
    const currentMark = version.id === state.currentVersion ? "当前生效版本" : "历史版本（只读）";
    const split = version.traffic_split || {};
    const configA = version.configs?.A || {};
    const configB = version.configs?.B || {};
    $("version-summary").innerHTML = `
      <strong>${escapeHTML(version.id)}</strong> · ${escapeHTML(currentMark)} · 流量 A ${escapeHTML(split.A)}% / B ${escapeHTML(split.B)}%
      <br>
      A：${escapeHTML(configA.name || "—")}（${escapeHTML(configA.strategy || "—")}，TopK ${escapeHTML(configA.top_k || "—")}）
      &nbsp;·&nbsp;
      B：${escapeHTML(configB.name || "—")}（${escapeHTML(configB.strategy || "—")}，TopK ${escapeHTML(configB.top_k || "—")}）
    `;
  }

  function renderPersistedLatest() {
    if (!state.session) return;
    const ownLatest = state.results.find((result) => result.session_id === state.session.id);
    if (ownLatest) {
      renderResult(ownLatest);
    } else {
      $("result-panel").hidden = true;
      $("result-empty").hidden = false;
      $("result-variant").textContent = "—";
      $("result-variant").className = "badge muted";
    }
  }

  function percent(value, digits = 1) {
    return `${(Number(value || 0) * 100).toFixed(digits)}%`;
  }

  function formatCost(value) {
    return `$${Number(value || 0).toFixed(6)}`;
  }

  function formatSigned(value, digits) {
    const number = Number(value || 0);
    return `${number >= 0 ? "+" : ""}${number.toFixed(digits)}`;
  }

  function formatComparisonValue(metric, value) {
    if (metric === "cost") {
      return `${value >= 0 ? "+" : "−"}$${Math.abs(Number(value || 0)).toFixed(6)}`;
    }
    if (metric === "evidence_coverage") return `${formatSigned(value * 100, 2)} pp`;
    return formatSigned(value, 3);
  }

  function renderReport(version, report) {
    $("report-title").textContent = `版本对照 · ${version.id}`;
    const banner = $("decision-banner");
    banner.textContent = report.message;
    banner.className = "decision-banner";
    if (report.decision === "insufficient_samples") {
      banner.classList.add("waiting");
    } else if (report.decision === "no_clear_winner") {
      banner.classList.add("neutral");
    } else {
      banner.classList.add("ready");
    }

    $("variant-grid").innerHTML = ["A", "B"]
      .map((variant) => {
        const metrics = report.variants?.[variant] || {};
        const config = metrics.config || {};
        const isMine = state.session?.variant === variant;
        const samples = Number(metrics.samples || 0);
        const progress = Math.min((samples / report.sample_target_per_variant) * 100, 100);
        const cls = `variant-card is-${variant.toLowerCase()}${isMine ? " is-mine" : ""}`;
        return `
          <article class="${cls}">
            <div class="variant-title">
              <strong>${variant} 组${isMine ? " · 我的分组" : ""}</strong>
              <span class="badge ${variant === "B" ? "group-b" : ""}">${escapeHTML(config.strategy || "—")}</span>
            </div>
            <p class="variant-subtitle">${escapeHTML(config.name || "—")} · TopK ${escapeHTML(config.top_k || "—")}</p>
            <div class="variant-stats">
              <div><span>证据覆盖</span><strong>${percent(metrics.evidence_coverage)}</strong></div>
              <div><span>回答质量</span><strong>${Number(metrics.quality_score || 0).toFixed(3)}</strong></div>
              <div><span>单次成本</span><strong>${formatCost(metrics.cost_usd)}</strong></div>
              <div><span>平均耗时</span><strong>${Math.round(Number(metrics.latency_ms || 0))} ms</strong></div>
            </div>
            <div class="sample-progress" style="color: var(--${variant.toLowerCase()})">
              <span style="width:${progress}%"></span>
            </div>
            <div class="sample-progress-label"><span>样本 ${samples} / ${report.sample_target_per_variant}</span><span>${Math.round(progress)}%</span></div>
          </article>
        `;
      })
      .join("");

    const rows = [
      ["证据覆盖", report.coverage_comparison, "evidence_coverage", percent],
      ["回答质量", report.quality_comparison, "quality", (value) => Number(value).toFixed(3)],
      ["平均成本", report.cost_comparison, "cost", formatCost],
    ];
    const sampleA = Number(report.variants?.A?.samples || 0);
    const sampleB = Number(report.variants?.B?.samples || 0);
    const sampleReady = sampleA >= report.sample_target_per_variant &&
      sampleB >= report.sample_target_per_variant;
    $("compare-details").innerHTML = rows
      .map(([label, comparison, metric]) => {
        const diff = formatComparisonValue(metric, comparison?.mean_diff || 0);
        const ci = comparison?.ci95
          ? `[${formatComparisonValue(metric, comparison.ci95[0])}, ${formatComparisonValue(metric, comparison.ci95[1])}]`
          : "—";
        let verdict = "样本不足";
        if (comparison?.significant) {
          verdict = `${comparison.better_variant} 组显著更优`;
        } else if (sampleReady) {
          verdict = "差异未显著";
        }
        const verdictClass = comparison?.significant ? "significant" : "not-significant";
        return `
          <div class="compare-row">
            <span>${label}</span>
            <code>A − B = ${diff} · 95% CI ${ci}</code>
            <span class="${verdictClass}">${escapeHTML(verdict)}</span>
          </div>
        `;
      })
      .join("");
  }

  function renderResult(result) {
    $("result-empty").hidden = true;
    $("result-panel").hidden = false;
    const variant = $("result-variant");
    variant.textContent = `${result.variant} 组 · ${result.config?.strategy || "—"}`;
    variant.className = `badge${result.variant === "B" ? " group-b" : ""}`;
    $("result-answer").textContent = result.quality?.answer || "本地 mock 未返回回答摘要。";
    $("result-metrics").innerHTML = `
      <div class="metric"><span>证据覆盖</span><strong>${percent(result.evidence?.coverage)}</strong></div>
      <div class="metric"><span>回答质量</span><strong>${Number(result.quality?.score || 0).toFixed(3)}</strong></div>
      <div class="metric"><span>单次成本</span><strong>${formatCost(result.cost?.usd)}</strong></div>
      <div class="metric"><span>请求耗时</span><strong>${Number(result.cost?.latency_ms || 0)} ms</strong></div>
    `;
    $("result-config").textContent = `${result.config?.name || "—"} · v${result.version_id}`;
    const evidence = result.evidence?.retrieved || [];
    $("result-evidence").innerHTML = evidence
      .map((item) => `
        <div class="evidence-item">
          <strong>${escapeHTML(item.title)} · ${escapeHTML(item.document_id)}</strong>
          <p>${escapeHTML(item.snippet)}</p>
        </div>
      `)
      .join("");
  }

  function renderHistory(results, version) {
    $("history-count").textContent = `${version.id} · 显示 ${results.length} 条`;
    if (!results.length) {
      $("history-body").innerHTML = '<tr><td colspan="7" class="table-empty">当前版本还没有样本，先提交一个问题。</td></tr>';
      return;
    }
    $("history-body").innerHTML = results
      .map((result) => {
        const groupClass = result.variant === "B" ? " group-b" : "";
        return `
          <tr>
            <td>${escapeHTML(new Date(result.created_at).toLocaleString("zh-CN", { hour12: false }))}</td>
            <td><span class="badge${groupClass}">${escapeHTML(result.variant)}</span></td>
            <td class="question-cell">${escapeHTML(result.question)}</td>
            <td>${percent(result.evidence?.coverage)}</td>
            <td>${Number(result.quality?.score || 0).toFixed(3)}</td>
            <td>${formatCost(result.cost?.usd)}</td>
            <td>${Number(result.cost?.latency_ms || 0)} ms</td>
          </tr>
        `;
      })
      .join("");
  }

  async function submitQuestion(event) {
    event.preventDefault();
    if (state.busy) return;
    clearError();
    const question = $("question").value.trim();
    if (!question) {
      showError(new Error("请先输入问题"));
      return;
    }
    const button = $("ask-button");
    state.busy = true;
    setBusy(button, true, "检索并记录中…");
    try {
      const payload = await api("/api/ask", {
        method: "POST",
        body: JSON.stringify({ question }),
      });
      renderResult(payload.result);
      await loadExperiment(payload.version.id);
    } catch (error) {
      showError(error);
    } finally {
      state.busy = false;
      setBusy(button, false);
    }
  }

  async function switchVersion(event) {
    event.preventDefault();
    if (state.busy) return;
    clearError();
    const note = $("version-note").value.trim();
    const trafficA = Number($("traffic-a").value);
    const topkA = Number($("topk-a").value);
    const topkB = Number($("topk-b").value);
    if (!Number.isInteger(trafficA) || trafficA < 1 || trafficA > 99) {
      showError(new Error("A 组流量必须是 1 到 99 的整数"));
      return;
    }
    if (!Number.isInteger(topkA) || topkA < 1 || topkA > 20 ||
        !Number.isInteger(topkB) || topkB < 1 || topkB > 20) {
      showError(new Error("TopK 必须是 1 到 20 的整数"));
      return;
    }
    const button = $("version-button");
    state.busy = true;
    setBusy(button, true, "切换中…");
    try {
      const payload = await api("/api/versions", {
        method: "POST",
        body: JSON.stringify({
          note,
          traffic_percent_a: trafficA,
          config_a: { strategy: $("strategy-a").value, top_k: topkA },
          config_b: { strategy: $("strategy-b").value, top_k: topkB },
        }),
      });
      $("version-note").value = "";
      await loadExperiment(payload.version.id);
    } catch (error) {
      showError(error);
    } finally {
      state.busy = false;
      setBusy(button, false);
    }
  }

  function updateQuestionCount() {
    $("question-count").textContent = `${$("question").value.length} / 500`;
  }

  function bindEvents() {
    $("ask-form").addEventListener("submit", submitQuestion);
    $("version-form").addEventListener("submit", switchVersion);
    $("refresh-button").addEventListener("click", async () => {
      clearError();
      try {
        await loadExperiment(state.loadedVersion || "");
      } catch (error) {
        showError(error);
      }
    });
    $("load-version-button").addEventListener("click", async () => {
      clearError();
      try {
        await loadExperiment($("version-select").value);
      } catch (error) {
        showError(error);
      }
    });
    $("version-select").addEventListener("change", () => {
      state.loadedVersion = $("version-select").value;
    });
    $("question").addEventListener("input", updateQuestionCount);
    document.querySelectorAll(".chip[data-question]").forEach((chip) => {
      chip.addEventListener("click", () => {
        $("question").value = chip.dataset.question || "";
        updateQuestionCount();
        $("question").focus();
      });
    });
  }

  async function initialize() {
    bindEvents();
    updateQuestionCount();
    try {
      await ensureSession();
      await loadExperiment();
    } catch (error) {
      showError(error);
      $("decision-banner").textContent = "初始化失败，请确认服务与 JSON 数据文件可用。";
    }
  }

  initialize();
})();
