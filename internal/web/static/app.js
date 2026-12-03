(function () {
  "use strict";

  function packageId() {
    var el = document.getElementById("handover-page");
    return el ? el.getAttribute("data-package-id") : null;
  }

  function receiverHeaders() {
    var id = (document.getElementById("receiver-id") || {}).value || "receiver-web";
    return { "Content-Type": "application/json", "X-Actor-Role": "receiver", "X-Actor-Id": id };
  }

  function escapeHtml(s) {
    return String(s == null ? "" : s)
      .replace(/&/g, "&amp;").replace(/</g, "&lt;").replace(/>/g, "&gt;")
      .replace(/"/g, "&quot;").replace(/'/g, "&#39;");
  }

  function renderDiff(container, report) {
    if (!container || !report) return;
    var rows = (report.diffs || []).map(function (d) {
      var changeLabel = { changed: "版本变化", added: "新增", removed: "已移除", unchanged: "一致" }[d.change] || d.change;
      var version = d.change === "added" ? "→ " + escapeHtml(d.to)
        : d.change === "removed" ? escapeHtml(d.from) + " → 缺失"
        : d.change === "unchanged" ? escapeHtml(d.from)
        : escapeHtml(d.from) + " → " + escapeHtml(d.to);
      return "<tr><td>" + (d.kind === "model" ? "模型" : "工具") + "</td>" +
        "<td>" + escapeHtml(d.name) + "</td>" +
        "<td><span class='badge sev-" + escapeHtml(d.severity) + "'>" + changeLabel + "</span></td>" +
        "<td class='mono'>" + version + "</td>" +
        "<td>" + escapeHtml(d.message) + "</td></tr>";
    }).join("");
    container.innerHTML =
      "<div class='banner " + (report.changed ? "danger" : "ok") + "'>" + escapeHtml(report.notice || "") +
      "（数据来源：" + escapeHtml(report.mockSource || "local mock") + "）</div>" +
      '<div class="table-scroll"><table class="diff-grid"><thead><tr><th>类型</th><th>名称</th><th>变化</th><th>版本</th><th>提示</th></tr></thead>' +
      "<tbody>" + rows + "</tbody></table></div>";
  }

  function showFlash(kind, message, diff) {
    var box = document.getElementById("action-flash");
    if (!box) { alert(message); return; }
    var html = "<div class='banner " + (kind === "ok" ? "ok" : "danger") + "'>" + escapeHtml(message) + "</div>";
    if (diff) {
      var diffBox = document.createElement("div");
      diffBox.id = "flash-diff";
      renderDiff(diffBox, diff);
      box.innerHTML = html;
      box.appendChild(diffBox);
    } else {
      box.innerHTML = html;
    }
    box.scrollIntoView({ behavior: "smooth", block: "center" });
  }

  async function api(path, options) {
    var resp = await fetch(path, options);
    var body = null;
    try { body = await resp.json(); } catch (e) { body = null; }
    return { ok: resp.ok, status: resp.status, body: body };
  }

  document.addEventListener("DOMContentLoaded", function () {
    var pid = packageId();

    var checkBtn = document.getElementById("btn-version-check");
    if (checkBtn && pid) {
      checkBtn.addEventListener("click", async function () {
        checkBtn.disabled = true;
        try {
          var r = await api("/api/packages/" + encodeURIComponent(pid) + "/version-diff");
          renderDiff(document.getElementById("version-diff-panel"), r.body);
          if (r.ok) showFlash("ok", "已从本地 mock 重新读取模型/工具版本差异。", null);
          else showFlash("error", (r.body && r.body.error) || "版本检查失败", r.body && r.body.versionDiff);
        } catch (e) {
          showFlash("error", "版本检查请求失败：" + e.message);
        } finally {
          checkBtn.disabled = false;
        }
      });
    }

    var confirmForm = document.getElementById("confirm-form");
    if (confirmForm && pid) {
      confirmForm.addEventListener("submit", async function (ev) {
        ev.preventDefault();
        var ack = document.getElementById("ack-confirm");
        var ackVersion = document.getElementById("ack-version");
        if (!ack || !ack.checked) {
          showFlash("error", "接收方必须勾选“我已重新确认交接内容”。");
          return;
        }
        var versionPanel = document.getElementById("version-diff-panel");
        var hasChange = versionPanel && versionPanel.querySelector(".badge.sev-high,.badge.sev-medium,.badge.sev-low") ;
        var needsVersion = document.body.getAttribute("data-needs-version-ack") === "true";
        if (needsVersion && (!ackVersion || !ackVersion.checked)) {
          showFlash("error", "检测到模型或工具版本变化，必须勾选版本差异确认后才能重新确认。");
          if (ackVersion) ackVersion.focus();
          return;
        }
        var note = document.getElementById("confirm-note");
        var btn = document.getElementById("btn-confirm");
        btn.disabled = true;
        try {
          var r = await api("/api/packages/" + encodeURIComponent(pid) + "/confirm", {
            method: "POST",
            headers: receiverHeaders(),
            body: JSON.stringify({
              receiverId: (document.getElementById("receiver-id") || {}).value || "receiver-web",
              acknowledge: true,
              acknowledgeVersionChanges: ackVersion ? ackVersion.checked : false,
              note: note ? note.value : ""
            })
          });
          if (r.ok) {
            showFlash("ok", "接收方重新确认已记录，页面即将刷新……");
            setTimeout(function () { window.location.reload(); }, 700);
          } else {
            showFlash("error", (r.body && r.body.error) || "确认失败", r.body && r.body.versionDiff);
            btn.disabled = false;
          }
        } catch (e) {
          showFlash("error", "确认请求失败：" + e.message);
          btn.disabled = false;
        }
      });
    }

    var restoreBtn = document.getElementById("btn-restore");
    if (restoreBtn && pid) {
      restoreBtn.addEventListener("click", async function () {
        restoreBtn.disabled = true;
        try {
          var r = await api("/api/packages/" + encodeURIComponent(pid) + "/restore", {
            method: "POST",
            headers: receiverHeaders(),
            body: JSON.stringify({ receiverId: (document.getElementById("receiver-id") || {}).value || "receiver-web" })
          });
          if (r.ok) {
            var b = r.body || {};
            showFlash("ok", b.message || "恢复完成，页面即将刷新……");
            setTimeout(function () { window.location.reload(); }, 900);
          } else {
            showFlash("error", (r.body && r.body.error) || "恢复失败", r.body && r.body.versionDiff);
            restoreBtn.disabled = false;
          }
        } catch (e) {
          showFlash("error", "恢复请求失败：" + e.message);
          restoreBtn.disabled = false;
        }
      });
    }

    var exportBtn = document.getElementById("btn-export");
    if (exportBtn) {
      exportBtn.addEventListener("click", async function () {
        exportBtn.disabled = true;
        try {
          var body = pid ? JSON.stringify({ packageId: pid }) : "{}";
          var r = await api("/api/diagnostics/export", {
            method: "POST",
            headers: { "Content-Type": "application/json" },
            body: body
          });
          if (r.ok && r.body) {
            showFlash("ok", "诊断数据结果已写入：" + r.body.jsonPath + " 与 " + r.body.htmlPath);
          } else {
            showFlash("error", (r.body && r.body.error) || "导出失败");
          }
        } catch (e) {
          showFlash("error", "导出请求失败：" + e.message);
        } finally {
          exportBtn.disabled = false;
        }
      });
    }
  });
})();
