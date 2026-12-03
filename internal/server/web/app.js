(() => {
  "use strict";

  const $ = (selector) => document.querySelector(selector);
  const state = {
    models: [],
    builtinTools: [],
    panel: null,
    revision: 0,
    drift: false,
    images: [],
    negotiationID: null,
    currentPlan: null,
    toastTimer: null,
  };

  const els = {
    matrix: $("#cap-matrix"),
    legend: $("#legend"),
    revision: $("#revision-value"),
    vendor: $("#vendor-value"),
    probeTime: $("#probe-time"),
    modelCount: $("#model-count"),
    driftState: $("#drift-state"),
    modelSelect: $("#model-select"),
    prompt: $("#prompt"),
    contextLength: $("#context-length"),
    toolToggle: $("#tool-toggle"),
    streamToggle: $("#stream-toggle"),
    jsonToggle: $("#json-toggle"),
    visionToggle: $("#vision-toggle"),
    imageInput: $("#image-input"),
    imageDrop: $("#image-drop"),
    imageList: $("#image-list"),
    form: $("#request-form"),
    runBtn: $("#run-btn"),
    negotiateBtn: $("#negotiate-btn"),
    demoBtn: $("#demo-btn"),
    planStatus: $("#plan-status"),
    planEmpty: $("#plan-empty"),
    planContent: $("#plan-content"),
    planModel: $("#plan-model"),
    planRevision: $("#plan-revision"),
    planSelection: $("#plan-selection"),
    planCaps: $("#plan-caps"),
    planChain: $("#plan-chain"),
    missingCount: $("#missing-count"),
    planAlts: $("#plan-alts"),
    planWarnings: $("#plan-warnings"),
    responseEmpty: $("#response-empty"),
    responseContent: $("#response-content"),
    responseText: $("#response-text"),
    responseTools: $("#response-tools"),
    responseMeta: $("#response-meta"),
    records: $("#records-list"),
    recordsPath: $("#records-path"),
    degradationFile: $("#degradation-file"),
    toast: $("#toast"),
  };

  function element(tag, className, text) {
    const node = document.createElement(tag);
    if (className) node.className = className;
    if (text !== undefined) node.textContent = text;
    return node;
  }

  function toast(message, kind = "") {
    window.clearTimeout(state.toastTimer);
    els.toast.textContent = message;
    els.toast.className = "toast visible " + kind;
    state.toastTimer = window.setTimeout(() => {
      els.toast.className = "toast " + kind;
    }, 3400);
  }

  async function api(path, options = {}) {
    const response = await fetch(path, {
      headers: { "Content-Type": "application/json" },
      ...options,
    });
    const contentType = response.headers.get("content-type") || "";
    if (!response.ok) {
      let message = `${response.status} ${response.statusText}`;
      if (contentType.includes("application/json")) {
        const body = await response.json();
        if (body.error) message = body.error;
      }
      throw new Error(message);
    }
    if (contentType.includes("application/json")) {
      return response.json();
    }
    return response;
  }

  function setBusy(button, busy) {
    button.disabled = busy;
    if (busy) {
      button.dataset.label = button.textContent;
      button.textContent = "处理中…";
    } else if (button.dataset.label) {
      button.textContent = button.dataset.label;
    }
  }

  function markRequestChanged() {
    if (!state.negotiationID) return;
    state.negotiationID = null;
    els.planStatus.textContent = "STALE · 重新协商";
    els.planStatus.className = "status-pill degraded";
  }

  async function loadModels() {
    const data = await api("/api/models");
    const selected = els.modelSelect.value;
    state.models = data.models || [];
    state.builtinTools = data.builtin_tools || [];
    state.panel = data.capability_panel;
    state.revision = data.registry_revision;
    state.drift = data.drifted;

    els.revision.textContent = data.registry_revision;
    els.vendor.textContent = data.vendor;
    els.modelCount.textContent = state.models.length;
    els.probeTime.textContent = formatTime(data.probed_at);
    els.driftState.textContent = data.drifted ? "drifted" : "stable";
    els.driftState.style.color = data.drifted ? "var(--amber)" : "";
    els.recordsPath.textContent = data.degradation_file;
    els.degradationFile.textContent = data.degradation_file;
    renderMatrix(data.capability_panel);
    renderModelOptions(selected);
    return data;
  }

  function renderMatrix(panel) {
    els.matrix.replaceChildren();
    if (!panel || !panel.rows || !panel.rows.length) {
      els.matrix.append(element("div", "matrix-loading", "没有可用的 mock 模型。"));
      return;
    }
    const grid = element("div", "matrix-grid");
    grid.append(element("div", "matrix-head", "MODEL / PROVIDER"));
    for (const column of panel.columns) {
      grid.append(element("div", "matrix-head", column));
    }

    for (const row of panel.rows) {
      const modelCell = element("div", "matrix-cell model matrix-model");
      const orb = element("span", "model-orb", initials(row.name));
      const info = element("span");
      info.append(element("strong", "", row.name), element("small", "", `${row.provider} · ${row.model_id}`));
      modelCell.append(orb, info);
      modelCell.addEventListener("click", () => {
        els.modelSelect.value = row.model_id;
        markRequestChanged();
      });
      grid.append(modelCell);

      for (const cell of row.cells) {
        const node = element("div", `matrix-cell ${cell.status}`);
        if (cell.capability === "context_length") node.classList.add("context");
        node.title = `${cell.label}: ${cell.display}`;
        node.append(
          element("span", "cell-mark", cell.mark),
          element("span", "cell-value", cell.display)
        );
        grid.append(node);
      }
    }
    els.matrix.append(grid);
    els.legend.replaceChildren();
    for (const item of panel.legend || []) {
      const mark = item.slice(0, 1);
      const wrapper = element("span");
      const markNode = element("b", `mark ${mark === "✓" ? "supported" : mark === "✗" ? "missing" : ""}`, mark);
      wrapper.append(markNode, document.createTextNode(item.slice(1).trim()));
      els.legend.append(wrapper);
    }
  }

  function renderModelOptions(selected) {
    els.modelSelect.replaceChildren();
    const auto = element("option", "", "自动选择公共能力最优模型");
    auto.value = "";
    els.modelSelect.append(auto);
    for (const model of state.models) {
      const option = element("option", "", `${model.name} · ${model.id}`);
      option.value = model.id;
      els.modelSelect.append(option);
    }
    els.modelSelect.value = selected && state.models.some((model) => model.id === selected) ? selected : "";
  }

  function initials(name) {
    const parts = name.split(/\s+/).filter(Boolean);
    return parts.slice(0, 2).map((part) => part[0]).join("").toUpperCase() || "M";
  }

  function formatTime(value) {
    if (!value) return "—";
    const date = new Date(value);
    if (Number.isNaN(date.getTime())) return "—";
    return new Intl.DateTimeFormat("zh-CN", {
      month: "2-digit", day: "2-digit", hour: "2-digit", minute: "2-digit", second: "2-digit",
    }).format(date);
  }

  async function readImageFile(file) {
    if (!["image/png", "image/jpeg", "image/gif"].includes(file.type)) {
      throw new Error(`${file.name}: 仅支持 PNG / JPEG / GIF`);
    }
    if (file.size > 8 * 1024 * 1024) {
      throw new Error(`${file.name}: 超过 8 MiB`);
    }
    const dataURL = await new Promise((resolve, reject) => {
      const reader = new FileReader();
      reader.onerror = () => reject(new Error(`无法读取 ${file.name}`));
      reader.onload = () => resolve(String(reader.result));
      reader.readAsDataURL(file);
    });
    const image = await new Promise((resolve, reject) => {
      const node = new Image();
      node.onerror = () => reject(new Error(`${file.name}: 图片格式无效`));
      node.onload = () => resolve(node);
      node.src = dataURL;
    });
    const comma = dataURL.indexOf(",");
    return {
      name: file.name,
      media_type: file.type,
      data_base64: dataURL.slice(comma + 1),
      width: image.naturalWidth,
      height: image.naturalHeight,
      bytes: file.size,
    };
  }

  async function addImageFiles(fileList) {
    const files = Array.from(fileList || []);
    if (!files.length) return;
    try {
      for (const file of files) {
        state.images.push(await readImageFile(file));
      }
      els.visionToggle.checked = true;
      renderImages();
      markRequestChanged();
      toast(`已附加 ${files.length} 张图片`, "success");
    } catch (error) {
      toast(error.message, "error");
    } finally {
      els.imageInput.value = "";
    }
  }

  function renderImages() {
    els.imageList.replaceChildren();
    for (const image of state.images) {
      els.imageList.append(element("span", "image-chip", `${image.name} · ${image.width}x${image.height}`));
    }
  }

  function baseRequest() {
    const required = [];
    const request = {
      prompt: els.prompt.value,
      model_id: els.modelSelect.value,
      context_length: Number(els.contextLength.value) || 0,
    };
    if (els.toolToggle.checked) {
      required.push("tool_calling");
      request.tools = state.builtinTools;
    }
    if (els.streamToggle.checked) {
      required.push("streaming");
      request.stream = true;
    }
    if (els.jsonToggle.checked) {
      required.push("structured_json");
      request.response_format = { type: "json_object" };
    }
    if (els.visionToggle.checked) {
      required.push("multimodal");
      if (state.images.length) request.images = state.images;
    }
    if (request.context_length > 0) required.push("context_length");
    request.required_capabilities = required;
    return request;
  }

  function renderPlan(plan, metadata = {}) {
    state.currentPlan = plan;
    state.negotiationID = metadata.negotiationID || state.negotiationID;
    els.planEmpty.classList.add("hidden");
    els.planContent.classList.remove("hidden");
    els.planModel.textContent = `${plan.model.name} · ${plan.model.id}`;
    els.planRevision.textContent = plan.registry_revision;
    els.planSelection.textContent = plan.selection;

    const missing = plan.missing_capabilities || [];
    els.planStatus.className = "status-pill " + (missing.length ? "degraded" : "ready");
    els.planStatus.textContent = missing.length
      ? (metadata.persisted ? "DEGRADED · SAVED" : "DEGRADED")
      : (metadata.revalidated ? "REVALIDATED · COMPATIBLE" : "COMPATIBLE");

    els.planCaps.replaceChildren();
    const panel = plan.capability_panel || [];
    for (const capability of panel) {
      const chip = element("span", `cap-chip ${capability.status.replace("_", "-")}`);
      chip.title = capability.detail || "";
      chip.append(
        element("em", "", capability.mark),
        document.createTextNode(`${capability.label} · ${capability.status}`)
      );
      els.planCaps.append(chip);
    }

    els.planChain.replaceChildren();
    els.missingCount.textContent = missing.length
      ? `${missing.length} 项缺失`
      : "0 项缺失";
    if (!missing.length) {
      els.planChain.append(element("div", "chain-empty", "✓ 公共能力完整，没有参数被移除。"));
    } else {
      for (const step of plan.degradation_chain || []) {
        const chainStep = element("div", "chain-step");
        const order = element("span", "chain-order", `0${step.order}`.slice(-2));
        const body = element("div");
        body.append(
          element("strong", "", `${step.label} → ${step.action}`),
          element("small", "", step.description),
          element("div", "chain-code", `${step.removed_parameter || "context"} · ${step.replacement}`)
        );
        chainStep.append(order, body);
        els.planChain.append(chainStep);
      }
    }

    els.planAlts.replaceChildren();
    const alternatives = plan.alternatives || [];
    if (alternatives.length && missing.length) {
      els.planAlts.append(element("span", "field-label", "ALTERNATIVE MODELS"));
      for (const alternative of alternatives) {
        const row = element("div", "alternative");
        row.append(element("b", "", `${alternative.name} · ${alternative.model_id}`));
        const gap = alternative.missing_capabilities || [];
        row.append(element(
          "span",
          gap.length ? "" : "full",
          gap.length ? `仍缺 ${gap.join(", ")}` : "可完整满足本次请求"
        ));
        els.planAlts.append(row);
      }
    }

    const warnings = plan.warnings || [];
    if (warnings.length) {
      els.planWarnings.classList.remove("hidden");
      els.planWarnings.textContent = warnings.join(" ");
    } else {
      els.planWarnings.classList.add("hidden");
      els.planWarnings.textContent = "";
    }
  }

  function renderResult(result, metadata = {}) {
    els.responseEmpty.classList.add("hidden");
    els.responseContent.classList.remove("hidden");
    let text = result.text || "";
    if (result.structured) {
      text = JSON.stringify(result.structured, null, 2);
    }
    els.responseText.textContent = text;
    els.responseText.classList.remove("streaming");
    els.responseMeta.textContent = [
      `${result.provider} / ${result.model_id}`,
      result.streamed ? "SSE streamed" : "single response",
      `${result.prompt_tokens || 0} in · ${result.completion_tokens || 0} out`,
      `${result.images_accepted || 0} image(s)`,
      metadata.revalidated ? "revalidated" : "",
    ].filter(Boolean).join(" · ");

    els.responseTools.replaceChildren();
    for (const trace of result.tool_calls || []) {
      const row = element("div", "tool-trace");
      row.append(
        element("span", "tool-name", `${trace.call.name}(${trace.call.id})`),
        element("span", "tool-result", trace.is_error ? `ERROR: ${trace.result}` : trace.result)
      );
      els.responseTools.append(row);
    }
  }

  async function negotiate() {
    const request = baseRequest();
    setBusy(els.negotiateBtn, true);
    try {
      const data = await api("/api/negotiate", {
        method: "POST",
        body: JSON.stringify(request),
      });
      state.negotiationID = data.plan.id;
      renderPlan(data.plan, {
        persisted: data.persisted,
        negotiationID: data.plan.id,
      });
      toast(data.plan.missing_capabilities?.length
        ? `协商完成：${data.plan.missing_capabilities.length} 项能力缺失，降级链已生成`
        : "协商完成：公共能力完整", data.plan.missing_capabilities?.length ? "" : "success");
      await loadRecords();
    } catch (error) {
      toast(`协商失败：${error.message}`, "error");
    } finally {
      setBusy(els.negotiateBtn, false);
    }
  }

  async function execute(event) {
    event.preventDefault();
    const request = baseRequest();
    const payload = state.negotiationID
      ? { ...request, negotiation_id: state.negotiationID }
      : request;
    setBusy(els.runBtn, true);
    els.responseEmpty.classList.add("hidden");
    els.responseContent.classList.remove("hidden");
    els.responseText.textContent = "等待本地 mock 响应…";
    els.responseText.classList.add("streaming");
    els.responseTools.replaceChildren();
    els.responseMeta.textContent = "negotiating · local mock";

    try {
      const response = await fetch("/api/run", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify(payload),
      });
      if (!response.ok) {
        let message = `${response.status} ${response.statusText}`;
        try {
          const body = await response.json();
          if (body.error) message = body.error;
        } catch (_) {
          // Keep HTTP status text.
        }
        throw new Error(message);
      }
      const contentType = response.headers.get("content-type") || "";
      if (contentType.includes("text/event-stream")) {
        await consumeSSE(response);
      } else {
        const data = await response.json();
        renderPlan(data.plan, {
          persisted: data.persisted,
          revalidated: data.revalidated,
          negotiationID: state.negotiationID,
        });
        renderResult(data.result, { revalidated: data.revalidated });
        toast(data.revalidated ? "能力已变化，请求已重新验证后执行" : "执行完成", "success");
      }
      await loadRecords();
    } catch (error) {
      els.responseText.classList.remove("streaming");
      els.responseText.textContent = `执行失败：${error.message}`;
      els.responseMeta.textContent = "error";
      toast(`执行失败：${error.message}`, "error");
    } finally {
      setBusy(els.runBtn, false);
    }
  }

  async function consumeSSE(response) {
    if (!response.body) throw new Error("响应没有可读取的流");
    const reader = response.body.getReader();
    const decoder = new TextDecoder();
    let buffer = "";
    let text = "";

    while (true) {
      const { value, done } = await reader.read();
      if (done) break;
      buffer += decoder.decode(value, { stream: true }).replace(/\r\n/g, "\n");
      let boundary = buffer.indexOf("\n\n");
      while (boundary >= 0) {
        const block = buffer.slice(0, boundary);
        buffer = buffer.slice(boundary + 2);
        const dataLines = block.split("\n").filter((line) => line.startsWith("data:"));
        if (dataLines.length) {
          const raw = dataLines.map((line) => line.slice(5).trimStart()).join("\n");
          const event = JSON.parse(raw);
          if (event.type === "meta") {
            renderPlan(event.plan, {
              persisted: event.persisted,
              revalidated: event.revalidated,
              negotiationID: state.negotiationID,
            });
            els.responseText.textContent = "";
            els.responseText.classList.add("streaming");
            els.responseMeta.textContent = "SSE streaming · local mock";
          } else if (event.type === "delta") {
            text += event.text || "";
            els.responseText.textContent = text;
          } else if (event.type === "done") {
            renderResult(event.result, { revalidated: false });
            toast("流式执行完成", "success");
          } else if (event.type === "error") {
            throw new Error(event.error);
          }
        }
        boundary = buffer.indexOf("\n\n");
      }
    }
    els.responseText.classList.remove("streaming");
  }

  async function probe() {
    setBusy($("#probe-btn"), true);
    try {
      const data = await api("/api/probe", { method: "POST", body: "{}" });
      await loadModels();
      const changed = data.probe.changes || [];
      markStaleAfterRegistryChange(changed);
      toast(changed.length
        ? `探测完成：${changed.length} 个模型能力发生变化`
        : "探测完成：能力声明无变化", changed.length ? "" : "success");
    } catch (error) {
      toast(`探测失败：${error.message}`, "error");
    } finally {
      setBusy($("#probe-btn"), false);
    }
  }

  async function drift() {
    setBusy($("#drift-btn"), true);
    try {
      const data = await api("/api/mock/drift", { method: "POST", body: "{}" });
      await loadModels();
      markStaleAfterRegistryChange(data.probe.changes || []);
      toast(data.drifted
        ? "已切换到能力漂移状态；后续执行会重新验证旧协商"
        : "已恢复正常能力声明并重新探测", "success");
    } catch (error) {
      toast(`漂移模拟失败：${error.message}`, "error");
    } finally {
      setBusy($("#drift-btn"), false);
    }
  }

  function markStaleAfterRegistryChange(changes) {
    if (!state.negotiationID || !changes.length) return;
    els.planStatus.textContent = "REVALIDATE · 能力已变化";
    els.planStatus.className = "status-pill degraded";
  }

  function fillDegradationDemo() {
    els.prompt.value = "计算 18 * (7 + 3)，读取这张图，并以 JSON 形式总结；同时启用流式输出。";
    els.contextLength.value = 40000;
    els.toolToggle.checked = true;
    els.streamToggle.checked = true;
    els.jsonToggle.checked = true;
    els.visionToggle.checked = true;
    if (state.models.some((model) => model.id === "pocket-1b")) {
      els.modelSelect.value = "pocket-1b";
    }
    state.images = [{
      name: "demo-pixel.png",
      media_type: "image/png",
      data_base64: "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII=",
      width: 1,
      height: 1,
      bytes: 68,
    }];
    renderImages();
    markRequestChanged();
    toast("已填入降级演示：Pocket 1B 缺少工具、流式、多模态与大上下文能力", "success");
  }

  async function loadRecords() {
    try {
      const data = await api("/api/degradations?limit=8");
      const document = data.document;
      if (data.path) els.degradationFile.textContent = data.path;
      renderRecords(document.records || []);
    } catch (error) {
      els.records.replaceChildren(
        element("div", "empty-state inline", `读取降级记录失败：${error.message}`)
      );
    }
  }

  function renderRecords(records) {
    els.records.replaceChildren();
    if (!records.length) {
      const empty = element("div", "empty-state inline");
      empty.append(element("p", "", "尚无降级记录。协商或执行带缺失能力的请求后，JSON 文件会自动更新。"));
      els.records.append(empty);
      return;
    }
    for (const record of records.slice().reverse()) {
      const node = element("div", "record");
      const main = element("div");
      const head = element("div", "record-head");
      head.append(
        element("strong", "", `${record.model_name} · ${record.model_id}`),
        element("span", "", formatTime(record.recorded_at)),
        element("span", "", `rev ${record.registry_revision}`)
      );
      const missing = element("div", "record-missing");
      for (const capability of record.missing_capabilities || []) {
        missing.append(element("span", "missing-badge", `${capability} · 缺失`));
      }
      const chain = element("div", "record-chain");
      const steps = record.degradation_chain || [];
      chain.textContent = steps.map((step) => (
        `${step.order}. ${step.label} → ${step.action} (${step.removed_parameter || "context"})`
      )).join("  →  ");
      main.append(head, missing, chain);

      const meta = element("div", "record-meta");
      meta.append(
        document.createTextNode(`${record.negotiated_context || 0} ctx`),
        element("b", "", record.context_truncated ? "context truncated" : `${steps.length} fallback(s)`)
      );
      node.append(main, meta);
      els.records.append(node);
    }
  }

  const requestInputs = [
    els.prompt, els.modelSelect, els.contextLength, els.toolToggle,
    els.streamToggle, els.jsonToggle, els.visionToggle,
  ];
  for (const input of requestInputs) {
    input.addEventListener("input", markRequestChanged);
    input.addEventListener("change", markRequestChanged);
  }

  els.form.addEventListener("submit", execute);
  els.negotiateBtn.addEventListener("click", negotiate);
  els.demoBtn.addEventListener("click", fillDegradationDemo);
  $("#probe-btn").addEventListener("click", probe);
  $("#drift-btn").addEventListener("click", drift);
  $("#refresh-records").addEventListener("click", loadRecords);
  els.imageInput.addEventListener("change", () => addImageFiles(els.imageInput.files));
  els.imageDrop.addEventListener("dragover", (event) => {
    event.preventDefault();
    els.imageDrop.classList.add("dragging");
  });
  els.imageDrop.addEventListener("dragleave", () => {
    els.imageDrop.classList.remove("dragging");
  });
  els.imageDrop.addEventListener("drop", (event) => {
    event.preventDefault();
    els.imageDrop.classList.remove("dragging");
    addImageFiles(event.dataTransfer.files);
  });

  Promise.all([loadModels(), loadRecords()])
    .then(() => {
      els.responseMeta.textContent = "local mock · ready";
    })
    .catch((error) => {
      toast(`初始化失败：${error.message}`, "error");
      els.matrix.replaceChildren(
        element("div", "matrix-loading", `无法连接后端：${error.message}`)
      );
    });
})();
