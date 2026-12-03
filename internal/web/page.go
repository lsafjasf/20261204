package web

import (
	"html/template"
	"io"
	"time"

	"github.com/lsafjasf/20261204/indexhealth/internal/health"
	"github.com/lsafjasf/20261204/indexhealth/internal/model"
)

// PageData is the view model for the health page.
type PageData struct {
	Report    *model.HealthReport
	Ledger    *model.DifferencesFile
	Plan      *model.RebuildPlan
	Receipt   *model.SwitchReceipt
	Active    *model.ActivePointer
	Message   string
	OpenCount int
}

func renderPage(w io.Writer, data *PageData) error {
	return pageTemplate.Execute(w, data)
}

func shortValue(s string) string {
	if len(s) > 24 {
		return s[:12] + "…"
	}
	return s
}

func fmtTime(t time.Time) string {
	if t.IsZero() {
		return "-"
	}
	return t.UTC().Format("2006-01-02 15:04:05 UTC")
}

func fmtTimePtr(t *time.Time) string {
	if t == nil {
		return "-"
	}
	return fmtTime(*t)
}

func verdictClass(v string) string {
	switch v {
	case "equal":
		return "badge ok"
	case "modified":
		return "badge bad"
	case "missing":
		return "badge warn"
	default:
		return "badge muted"
	}
}

func statusClass(s string) string {
	if s == model.DiffFixed {
		return "badge ok"
	}
	return "badge bad"
}

var pageTemplate = template.Must(template.New("health").Funcs(template.FuncMap{
	"short":        shortValue,
	"fmtTime":      fmtTime,
	"fmtTimePtr":   fmtTimePtr,
	"kindTitle":    health.KindTitle,
	"verdictClass": verdictClass,
	"statusClass":  statusClass,
}).Parse(pageHTML))

const pageHTML = `<!DOCTYPE html>
<html lang="zh-CN">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>索引健康检查页 · Index Health</title>
<style>
  :root { --bg:#0f172a; --card:#ffffff; --ink:#0f172a; --muted:#64748b; --line:#e2e8f0;
    --ok:#15803d; --okbg:#dcfce7; --bad:#b91c1c; --badbg:#fee2e2; --warn:#b45309; --warnbg:#fef3c7;
    --brand:#1d4ed8; --brandbg:#dbeafe; }
  * { box-sizing:border-box; }
  body { margin:0; font-family:"PingFang SC","Microsoft YaHei",system-ui,-apple-system,sans-serif;
    background:#f1f5f9; color:var(--ink); line-height:1.55; }
  header.top { background:linear-gradient(120deg,#0f172a,#1e3a8a); color:#fff; padding:22px 28px; }
  header.top h1 { margin:0 0 6px; font-size:22px; }
  header.top .meta { font-size:13px; color:#cbd5e1; display:flex; flex-wrap:wrap; gap:14px; }
  main { max-width:1180px; margin:0 auto; padding:20px 20px 60px; }
  .banner { border-radius:12px; padding:14px 18px; margin:16px 0; font-weight:600; font-size:15px;
    display:flex; align-items:center; gap:10px; }
  .banner.healthy { background:var(--okbg); color:var(--ok); border:1px solid #86efac; }
  .banner.unhealthy { background:var(--badbg); color:var(--bad); border:1px solid #fca5a5; }
  .flash { background:var(--brandbg); color:#1e3a8a; border:1px solid #93c5fd; border-radius:10px;
    padding:10px 14px; margin:12px 0; font-size:14px; }
  .actions { display:flex; flex-wrap:wrap; gap:10px; margin:14px 0 4px; }
  form.inline { display:inline; }
  button, .btn { border:0; border-radius:8px; padding:8px 14px; font-size:13px; font-weight:600;
    cursor:pointer; text-decoration:none; display:inline-block; }
  button.primary { background:var(--brand); color:#fff; }
  button.ghost { background:#e2e8f0; color:#1e293b; }
  button.danger { background:#dc2626; color:#fff; }
  button:disabled { opacity:.45; cursor:not-allowed; }
  section.card { background:var(--card); border:1px solid var(--line); border-radius:14px;
    padding:18px 20px; margin:18px 0; box-shadow:0 1px 2px rgba(15,23,42,.05); }
  h2 { font-size:17px; margin:0 0 12px; display:flex; align-items:center; gap:8px; }
  h2 .sub { font-size:12px; color:var(--muted); font-weight:400; }
  .grid { display:grid; grid-template-columns:repeat(auto-fit,minmax(210px,1fr)); gap:12px; }
  .check { border:1px solid var(--line); border-radius:10px; padding:12px 14px; }
  .check .name { font-weight:700; font-size:14px; display:flex; justify-content:space-between; align-items:center; }
  .check .nums { font-size:12px; color:var(--muted); margin-top:6px; }
  .check .detail { font-size:12px; color:#334155; margin-top:4px; word-break:break-all; }
  .badge { display:inline-block; padding:2px 9px; border-radius:999px; font-size:12px; font-weight:700; white-space:nowrap; }
  .badge.ok { background:var(--okbg); color:var(--ok); }
  .badge.bad { background:var(--badbg); color:var(--bad); }
  .badge.warn { background:var(--warnbg); color:var(--warn); }
  .badge.muted { background:#e2e8f0; color:#475569; }
  table { width:100%; border-collapse:collapse; font-size:13px; }
  th, td { text-align:left; padding:9px 10px; border-bottom:1px solid var(--line); vertical-align:top; }
  th { color:var(--muted); font-size:12px; font-weight:600; background:#f8fafc; }
  td code, p code, li code { background:#f1f5f9; border-radius:5px; padding:1px 6px; font-size:12px;
    font-family:ui-monospace,SFMono-Regular,Menlo,monospace; word-break:break-all; }
  .mono { font-family:ui-monospace,SFMono-Regular,Menlo,monospace; font-size:12px; }
  .muted { color:var(--muted); }
  .tag-row { display:flex; gap:6px; flex-wrap:wrap; }
  .links a { color:var(--brand); margin-right:14px; font-size:13px; }
  .step-done { color:var(--ok); font-weight:700; }
  .step-pending { color:var(--bad); font-weight:700; }
  footer { color:var(--muted); font-size:12px; text-align:center; margin-top:26px; }
  .gate-item { display:flex; gap:10px; align-items:flex-start; padding:8px 0; border-bottom:1px dashed var(--line); }
  .gate-item:last-child { border-bottom:0; }
</style>
</head>
<body>
<header class="top">
  <h1>索引健康检查页 <span style="font-size:13px;font-weight:400;color:#bfdbfe">Index Health · Go 1.24 stdlib + 本地 mock 内容比对</span></h1>
  <div class="meta">
    <span>工作区：<code style="color:#e2e8f0">{{.Report.Root}}</code></span>
    <span>报告时间：{{fmtTime .Report.GeneratedAt}}</span>
    <span>Mock：{{.Report.MockStatus}} <code style="color:#e2e8f0">{{.Report.MockURL}}</code></span>
    <span>未修复差异：{{.OpenCount}}</span>
  </div>
</header>
<main>
  {{if .Message}}<div class="flash">✅ {{.Message}}</div>{{end}}

  <div class="banner {{if .Ledger.Summary.Open}}unhealthy{{else}}healthy{{end}}">
    {{if .Ledger.Summary.Open}}⚠️ 索引不健康：发现 {{.Ledger.Summary.Open}} 项待修复差异（台账累计 {{.Ledger.Summary.Total}} 项，已修复 {{.Ledger.Summary.Fixed}} 项）
    {{else}}✅ 索引健康：全部差异已修复，可执行切换前校验与原子切换{{end}}
  </div>

  <div class="actions">
    <form class="inline" method="post" action="/actions/repair-all">
      <button class="primary" type="submit">逐项修复全部差异</button>
    </form>
    <form class="inline" method="post" action="/actions/plan">
      <button class="ghost" type="submit">按重建计划执行修复</button>
    </form>
    <form class="inline" method="post" action="/actions/switch">
      <button class="danger" type="submit" {{if not .Report.Gate.OK}}disabled title="文档数/片段数/内容哈希闸门未全部通过"{{end}}>校验通过后切换活动索引</button>
    </form>
    <a class="btn ghost" href="/api/health">/api/health</a>
    <a class="btn ghost" href="/api/differences">/api/differences</a>
    <a class="btn ghost" href="/api/plan">/api/plan</a>
  </div>

  <section class="card">
    <h2>一、五项健康核对 <span class="sub">文档数 · 分片数 · 内容哈希 · 权限标签 · 孤儿片段（另含片段完整性）</span></h2>
    <div class="grid">
      {{range .Report.Checks}}
      <div class="check">
        <div class="name"><span>{{.Title}}</span>{{if .OK}}<span class="badge ok">一致</span>{{else}}<span class="badge bad">差异</span>{{end}}</div>
        <div class="nums">期望 {{.Expected}} ｜ 实际 {{.Actual}}</div>
        {{if .Details}}<div class="detail">{{.Details}}</div>{{end}}
      </div>
      {{end}}
    </div>
  </section>

  <section class="card">
    <h2>二、切换前三元闸门 <span class="sub">对比文档数、片段数、内容哈希后才允许切换</span></h2>
    {{if .Report.Gate}}
    <div class="gate-item">
      {{if .Report.Gate.OK}}<span class="badge ok">GATE PASS</span>{{else}}<span class="badge bad">GATE FAIL</span>{{end}}
      <div>闸门时间 {{fmtTime .Report.Gate.CheckedAt}}；本地 mock 比对 {{if .Report.Gate.MockOK}}<b class="step-done">全部 equal</b>{{else}}<b class="step-pending">存在非 equal 结论</b>{{end}}</div>
    </div>
    {{range .Report.Gate.Items}}
    <div class="gate-item">
      {{if .OK}}<span class="badge ok">PASS</span>{{else}}<span class="badge bad">FAIL</span>{{end}}
      <div><b>{{.Title}}</b>（<code>{{.Name}}</code>）：期望 {{.Expected}}，实际 {{.Actual}}<br><span class="muted">{{.Message}}</span></div>
    </div>
    {{end}}
    {{else}}<p class="muted">暂无闸门结果。</p>{{end}}
    <p class="links" style="margin-top:10px">活动指针：
      {{if .Active}}<code>{{.Active.ActiveIndex}}</code> · index_id={{.Active.IndexID}} · generation={{.Active.Generation}} · validated={{.Active.Validated}}{{else}}<span class="muted">state/active.json 不存在</span>{{end}}
      {{if .Receipt}}　最近切换回执：{{if .Receipt.Switched}}<span class="badge ok">已切换</span>{{else}}<span class="badge bad">已拒绝</span>{{end}} {{fmtTime .Receipt.SwitchedAt}}{{end}}
    </p>
  </section>

  <section class="card">
    <h2>三、本地 mock 内容比对结果 <span class="sub">结果由 local-content-mock 夹具经 HTTP 承载</span></h2>
    <table>
      <thead><tr><th>文档</th><th>mock 结论</th><th>期望哈希</th><th>索引观测哈希</th><th>说明</th></tr></thead>
      <tbody>
      {{range .Report.Comparisons}}
        <tr>
          <td class="mono">{{.DocID}}</td>
          <td><span class="{{verdictClass .Verdict}}">{{.Verdict}}</span></td>
          <td class="mono">{{short .ExpectedHash}}</td>
          <td class="mono">{{short .ObservedHash}}</td>
          <td class="muted">{{.Note}}</td>
        </tr>
      {{end}}
      </tbody>
    </table>
  </section>

  <section class="card">
    <h2>四、差异清单 <span class="sub">reports/differences.json · 可逐项修复</span></h2>
    <table>
      <thead><tr><th>ID</th><th>类别</th><th>范围</th><th>期望 → 实际</th><th>说明 / 修复动作</th><th>状态</th><th>操作</th></tr></thead>
      <tbody>
      {{range .Ledger.Diffs}}
        <tr>
          <td class="mono">{{.ID}}</td>
          <td>{{.Category}}<br><span class="muted mono">{{.Kind}}</span></td>
          <td class="mono">{{.Scope}}</td>
          <td><div>期望：{{short .Expected}}</div><div>实际：{{short .Actual}}</div></td>
          <td>{{.Message}}<br><span class="muted">action: <code>{{.FixAction}}</code></span>{{if .FixNote}}<br><span class="step-done">{{.FixNote}}</span>{{end}}</td>
          <td><span class="{{statusClass .Status}}">{{.Status}}</span>{{if .FixedAt}}<br><span class="muted">{{fmtTimePtr .FixedAt}}</span>{{end}}</td>
          <td>{{if eq .Status "open"}}
            <form class="inline" method="post" action="/actions/repair">
              <input type="hidden" name="diff_id" value="{{.ID}}">
              <button class="primary" type="submit">修复 {{.ID}}</button>
            </form>
          {{else}}<span class="muted">—</span>{{end}}</td>
        </tr>
      {{end}}
      </tbody>
    </table>
  </section>

  <section class="card">
    <h2>五、重建计划 <span class="sub">reports/rebuild-plan.json · 按序执行</span></h2>
    {{if .Plan}}
    <p class="muted">计划号 <code>{{.Plan.PlanID}}</code> ｜ {{.Plan.Reason}}</p>
    <table>
      <thead><tr><th>序</th><th>步骤</th><th>目标</th><th>关联差异</th><th>CLI</th><th>状态</th></tr></thead>
      <tbody>
      {{range .Plan.Steps}}
        <tr>
          <td>{{.Seq}}</td>
          <td><b>{{.ID}} {{.Title}}</b><br><span class="muted">{{.Detail}}</span></td>
          <td class="mono">{{.Target}}</td>
          <td class="mono">{{range .DiffIDs}}{{.}} {{end}}</td>
          <td class="mono">{{.CLI}}</td>
          <td>{{if eq .Status "fixed"}}<span class="step-done">done</span>{{else}}<span class="step-pending">pending</span>{{end}}</td>
        </tr>
      {{end}}
      </tbody>
    </table>
    {{else}}<p class="muted">尚未生成重建计划，请运行 <code>indexhealth plan</code>。</p>{{end}}
  </section>

  <footer>
    indexhealth · 文档数/分片数/哈希/孤儿片段均由 Go 1.24 标准库完成 · 内容比对由本地 mock 承载 · 差异清单与重建计划写入 reports/*.json
  </footer>
</main>
</body>
</html>`
