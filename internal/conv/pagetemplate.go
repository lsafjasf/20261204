package conv

const diffPageTemplate = `<!doctype html>
<html lang="zh-CN">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>长对话压缩前后差异页</title>
<style>
  :root { --ink:#1f2328; --muted:#6b7280; --line:#e5e7eb; --bg:#f6f8fa;
    --del-bg:#fdecea; --del-ink:#b3261e; --ins-bg:#e6f4ea; --ins-ink:#1e7e34;
    --keep-bg:#e8f0fe; --keep-ink:#1a56db; --drop-bg:#f1f3f5; --drop-ink:#6b7280; }
  * { box-sizing: border-box; }
  body { margin:0; font:14px/1.6 -apple-system,"Segoe UI","PingFang SC","Microsoft YaHei",sans-serif; color:var(--ink); background:var(--bg); }
  header.top { background:#0f172a; color:#f8fafc; padding:24px 28px; }
  header.top h1 { margin:0 0 6px; font-size:22px; }
  header.top .meta { margin:0; color:#cbd5e1; font-size:13px; }
  .legend { margin-top:12px; display:flex; gap:10px; flex-wrap:wrap; }
  .legend span { font-size:12px; padding:2px 10px; border-radius:999px; }
  .lg-del { background:var(--del-bg); color:var(--del-ink); }
  .lg-ins { background:var(--ins-bg); color:var(--ins-ink); }
  .lg-eq { background:#e5e7eb; color:#374151; }
  main { max-width:1180px; margin:0 auto; padding:20px 16px 60px; }
  .panel, .record { background:#fff; border:1px solid var(--line); border-radius:10px; padding:18px 20px; margin-bottom:22px; box-shadow:0 1px 2px rgba(16,24,40,.04); }
  h2 { font-size:18px; margin:0 0 12px; }
  h3 { font-size:15px; margin:20px 0 8px; }
  code { background:#f3f4f6; padding:1px 6px; border-radius:4px; font-family:ui-monospace,SFMono-Regular,Menlo,Consolas,monospace; font-size:12.5px; }
  .tag { font-size:12px; background:#fff7ed; color:#c2410c; border:1px solid #fed7aa; padding:2px 10px; border-radius:999px; vertical-align:middle; }
  .cards { display:grid; grid-template-columns:repeat(auto-fit,minmax(150px,1fr)); gap:10px; margin:12px 0; }
  .card { border:1px solid var(--line); border-radius:8px; padding:10px 12px; display:flex; flex-direction:column; gap:2px; background:#fbfcfd; }
  .card .k { color:var(--muted); font-size:12px; }
  .card .v { font-size:20px; font-weight:700; }
  .card.good .v { color:var(--ins-ink); }
  .card.warn .v { color:var(--del-ink); }
  .card.lock .v { color:var(--keep-ink); }
  table { width:100%; border-collapse:collapse; font-size:13px; }
  th, td { border:1px solid var(--line); padding:7px 10px; text-align:left; vertical-align:top; }
  th { background:#f9fafb; font-weight:600; }
  tr.row-keep { background:#f8fbff; }
  tr.row-drop { background:#fafafa; color:var(--drop-ink); }
  .badge { display:inline-block; padding:1px 9px; border-radius:999px; font-size:12px; white-space:nowrap; }
  .badge.keep { background:var(--keep-bg); color:var(--keep-ink); }
  .badge.drop { background:var(--drop-bg); color:var(--drop-ink); }
  .chip-label { margin:12px 0 4px; font-size:13px; color:#374151; }
  .chips { display:flex; flex-wrap:wrap; gap:6px; }
  .chip { font-family:ui-monospace,Menlo,Consolas,monospace; font-size:12px; padding:2px 8px; border-radius:6px; border:1px solid transparent; }
  .chip.keep { background:var(--keep-bg); color:var(--keep-ink); border-color:#c7d7fe; }
  .chip.drop { background:var(--drop-bg); color:var(--drop-ink); border-color:#dee2e6; text-decoration:line-through; }
  .summary-text { background:#f8fafc; border:1px solid var(--line); border-left:4px solid var(--keep-ink); border-radius:8px; padding:12px 14px; white-space:pre-wrap; word-break:break-word; margin:6px 0; }
  .diff { border:1px solid var(--line); border-radius:8px; overflow:hidden; font-family:ui-monospace,SFMono-Regular,Menlo,Consolas,monospace; font-size:12.5px; }
  .row { display:grid; grid-template-columns:52px 22px 1fr; align-items:start; }
  .row .ln { color:#9ca3af; text-align:right; padding:0 8px; user-select:none; border-right:1px solid var(--line); }
  .row .sym { text-align:center; user-select:none; font-weight:700; }
  .row .text { padding:0 10px; white-space:pre-wrap; word-break:break-word; }
  .row.op-equal { background:#fff; }
  .row.op-equal .sym { color:#9ca3af; }
  .row.op-insert { background:var(--ins-bg); }
  .row.op-insert .sym, .row.op-insert .text { color:var(--ins-ink); }
  .row.op-delete { background:var(--del-bg); }
  .row.op-delete .sym, .row.op-delete .text { color:var(--del-ink); }
  details { margin-top:12px; }
  summary { cursor:pointer; font-size:13px; color:var(--keep-ink); }
  pre.unified { background:#0f172a; color:#e2e8f0; padding:14px; border-radius:8px; overflow:auto; font-size:12px; white-space:pre; }
  footer { text-align:center; color:var(--muted); font-size:12px; padding:20px; }
</style>
</head>
<body>
<header class="top">
  <h1>长对话压缩 · 前后差异页</h1>
  <p class="meta">生成时间 {{.GeneratedAt.Format "2006-01-02 15:04:05 MST"}} ｜ 压缩记录 {{len .Records}} 条 ｜ 锁定消息 {{.Locked.Count}} 条 ｜ 摘要版本 {{.Versions.Count}} 个 ｜ 数据来源：本地 mock + JSON 产物</p>
  <div class="legend">
    <span class="lg-eq">灰色：压缩前后一致</span>
    <span class="lg-del">红色 -：压缩前存在、压缩后移除</span>
    <span class="lg-ins">绿色 +：压缩后新增的结构化上下文/摘要</span>
  </div>
</header>
<main>
  <section class="panel" id="locked-messages">
    <h2>用户锁定消息（压缩路径不得删除）</h2>
    {{if .Locked.Locked}}
    <table>
      <thead><tr><th>消息 ID</th><th>来源</th><th>锁定时间</th><th>内容原文</th></tr></thead>
      <tbody>
      {{range .Locked.Locked}}
        <tr><td><code>{{.Message.ID}}</code></td><td>{{.LockSource}}</td><td>{{.LockedAt.Format "2006-01-02 15:04:05"}}</td><td>{{.Message.Content}}</td></tr>
      {{end}}
      </tbody>
    </table>
    {{else}}<p>暂无锁定消息。</p>{{end}}
  </section>

  <section class="panel" id="summary-versions">
    <h2>摘要版本（summary_versions.json）</h2>
    {{if .Versions.Versions}}
    <table>
      <thead><tr><th>版本</th><th>基线</th><th>重算范围</th><th>候选/来源</th><th>增量消息</th><th>处理 token</th><th>时间</th></tr></thead>
      <tbody>
      {{range .Versions.Versions}}
        <tr>
          <td><strong>v{{.Version}}</strong></td>
          <td>{{if .BaseVersion}}v{{.BaseVersion}}{{else}}—{{end}}</td>
          <td>{{.RecomputedScope}}{{if .Incremental}}（增量）{{else}}（全量）{{end}}</td>
          <td>{{if .CandidateID}}<code>{{.CandidateID}}</code>{{else}}{{.Source}}{{end}}</td>
          <td>{{len .AddedMessageIDs}} 条{{if .AddedMessageIDs}}：{{range .AddedMessageIDs}}{{.}} {{end}}{{end}}</td>
          <td>{{.ProcessedTokens}}</td>
          <td>{{.CreatedAt.Format "2006-01-02 15:04:05"}}</td>
        </tr>
      {{end}}
      </tbody>
    </table>
    {{range .Versions.Versions}}
    <details>
      <summary>摘要 v{{.Version}} 全文（{{.RecomputedScope}}{{if .Incremental}}，增量合并{{end}}；{{.Source}}）</summary>
      <pre class="summary-text">{{.Text}}</pre>
    </details>
    {{end}}
    {{else}}<p>暂无摘要版本。</p>{{end}}
  </section>

  {{range .Records}}
  <section class="record" id="{{.ID}}">
    <h2>压缩 #{{.Seq}} <code>{{.ID}}</code> <span class="tag">触发原因：{{.Reason}}</span></h2>
    <div class="cards">
      <div class="card"><span class="k">压缩前渲染 token</span><span class="v">{{.BeforeTokens}}</span></div>
      <div class="card"><span class="k">压缩后渲染 token</span><span class="v">{{.AfterTokens}}</span></div>
      <div class="card good"><span class="k">token 压缩率</span><span class="v">{{printf "%.1f" .Diff.Stats.ReductionPercent}}%</span></div>
      <div class="card"><span class="k">对话预算 used/threshold/limit</span><span class="v" style="font-size:15px">{{.Budget.UsedTokens}} / {{.Budget.Threshold}} / {{.Budget.Limit}}</span></div>
      <div class="card"><span class="k">保留消息</span><span class="v">{{len .KeptMessageIDs}}</span></div>
      <div class="card warn"><span class="k">裁剪消息</span><span class="v">{{len .RemovedMessageIDs}}</span></div>
      <div class="card lock"><span class="k">锁定消息全部保留</span><span class="v">{{len .LockedKeptIDs}}</span></div>
    </div>

    <h3>硬约束保留情况（决定来自本地 mock/retention.json）</h3>
    <table>
      <thead><tr><th>ID</th><th>硬约束</th><th>mock 决定</th><th>原因</th></tr></thead>
      <tbody>
      {{range .ConstraintsEvaluated}}
        <tr class="{{if .Retained}}row-keep{{else}}row-drop{{end}}">
          <td><code>{{.ID}}</code></td>
          <td>{{.Description}}</td>
          <td>{{if .Retained}}<span class="badge keep">保留</span>{{else}}<span class="badge drop">不保留</span>{{end}}</td>
          <td>{{.Reason}}</td>
        </tr>
      {{end}}
      </tbody>
    </table>

    <h3>消息去向</h3>
    <p class="chip-label">保留进入压缩上下文（{{len .KeptMessageIDs}} 条）：</p>
    <div class="chips">{{range .KeptMessageIDs}}<span class="chip keep">{{.}}</span>{{end}}</div>
    <p class="chip-label">压缩后由摘要承载、原文移出上下文（{{len .RemovedMessageIDs}} 条）：</p>
    <div class="chips">{{range .RemovedMessageIDs}}<span class="chip drop">{{.}}</span>{{end}}</div>

    <h3>本次摘要（版本 v{{.Summary.Version}}，mock 候选 {{.Summary.CandidateID}}，{{.Summary.Source}}）</h3>
    <pre class="summary-text">{{.Summary.Text}}</pre>

    <h3>压缩前后内容差异（行级 LCS，共 {{len .Diff.Ops}} 个操作；删除 {{.Diff.Stats.DeletedLines}} 行 / 新增 {{.Diff.Stats.InsertedLines}} 行 / 一致 {{.Diff.Stats.EqualLines}} 行）</h3>
    <div class="diff">
      {{range .Diff.Ops}}
      <div class="row op-{{.Type}}">
        <span class="ln">{{if .BeforeNo}}{{.BeforeNo}}{{else}}{{.AfterNo}}{{end}}</span>
        <span class="sym">{{diffSymbol .Type}}</span>
        <span class="text">{{.Text}}</span>
      </div>
      {{end}}
    </div>
    <details>
      <summary>查看统一 diff（unified）文本</summary>
      <pre class="unified">{{.Diff.Unified}}</pre>
    </details>
  </section>
  {{end}}
</main>
<footer>由 github.com/lsafjasf/20261204/longconv 生成 ｜ 仅依赖 Go 1.24 标准库 ｜ 本页面为自包含静态 HTML</footer>
</body>
</html>
`
