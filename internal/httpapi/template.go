package httpapi

import "html/template"

var budgetTemplate = template.Must(template.New("budget").Parse(`<!doctype html>
<html lang="zh-CN">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>上下文预算</title>
<style>
:root { color-scheme: light; --ink:#17202a; --muted:#5d6d7e; --line:#d5dbdb; --bg:#f8f9f9; --ok:#1e8449; --bad:#b03a2e; --accent:#2471a3; }
* { box-sizing: border-box; }
body { margin:0; background:var(--bg); color:var(--ink); font:14px/1.5 ui-sans-serif,system-ui,-apple-system,sans-serif; }
main { max-width:1080px; margin:0 auto; padding:28px 20px 56px; }
h1 { margin:0 0 6px; font-size:28px; letter-spacing:-.02em; }
h2 { margin:28px 0 10px; font-size:18px; }
p { margin:0 0 12px; color:var(--muted); }
a { color:var(--accent); text-decoration:none; }
.links { display:flex; flex-wrap:wrap; gap:14px; margin:14px 0 22px; }
.card { background:#fff; border:1px solid var(--line); border-radius:10px; padding:18px; }
.error { margin:0 0 18px; padding:12px 14px; border:1px solid #e6b0aa; background:#fdedec; color:var(--bad); border-radius:8px; white-space:pre-wrap; }
form { display:grid; gap:14px; }
label { display:grid; gap:6px; font-weight:600; }
input,select,textarea { width:100%; border:1px solid var(--line); border-radius:7px; padding:9px 10px; background:#fff; color:var(--ink); font:inherit; }
textarea { min-height:92px; resize:vertical; }
button { justify-self:start; border:0; border-radius:7px; padding:10px 18px; background:var(--accent); color:#fff; font:600 14px/1 inherit; cursor:pointer; }
.summary { display:grid; grid-template-columns:repeat(auto-fit,minmax(155px,1fr)); gap:10px; }
.metric { background:#fff; border:1px solid var(--line); border-radius:8px; padding:12px; }
.metric span { display:block; color:var(--muted); font-size:12px; text-transform:uppercase; letter-spacing:.04em; }
.metric strong { display:block; margin-top:4px; font-size:18px; }
.status { grid-column:1/-1; display:flex; align-items:center; gap:10px; padding:13px 15px; border-radius:8px; background:#fff; border:1px solid var(--line); }
.status.ok { border-color:#a9dfbf; background:#eafaf1; color:var(--ok); }
.status.bad { border-color:#f0b9b3; background:#fdedec; color:var(--bad); }
.status strong { font-size:17px; }
table { width:100%; border-collapse:collapse; background:#fff; border:1px solid var(--line); border-radius:8px; overflow:hidden; }
th,td { padding:9px 11px; border-bottom:1px solid var(--line); text-align:left; vertical-align:top; }
th { background:#f4f6f7; color:var(--muted); font-weight:600; }
tr:last-child td { border-bottom:0; }
.mono { font-family:ui-monospace,SFMono-Regular,Menlo,monospace; font-size:12px; overflow-wrap:anywhere; }
.fragment { margin:10px 0; padding:12px; border:1px solid #e6b0aa; border-radius:8px; background:#fff; }
.fragment pre { margin:8px 0 0; padding:10px; background:#fdf2f0; border-radius:6px; white-space:pre-wrap; overflow-wrap:anywhere; font:12px/1.45 ui-monospace,Menlo,monospace; }
.empty { color:var(--muted); }
</style>
</head>
<body>
<main>
<header>
<h1>上下文预算</h1>
<p>发送前按实际模型解析 Tokenizer、上下文窗口和输出上限；预算响应包含每项限制的来源。</p>
<nav class="links">
<a href="/v1/models">模型目录 JSON</a>
<a href="/v1/fragments">超限片段 JSON</a>
<a href="/v1/cache">缓存版本 JSON</a>
<a href="/mock/token-samples">Mock Token 样例</a>
</nav>
</header>
{{if .Error}}<div class="error">{{.Error}}</div>{{end}}
<section class="card">
<form method="post" action="/budget">
<label>模型
<select name="model">
{{range .Models}}<option value="{{.ID}}"{{if .Selected}} selected{{end}}>{{.ID}} · {{.Provider}} · {{.ContextWindow}} tokens</option>
{{end}}</select>
</label>
<label>System prompt
<textarea name="system">{{.Form.System}}</textarea>
</label>
<label>User prompt
<textarea name="prompt" required>{{.Form.Prompt}}</textarea>
</label>
<label>Max output tokens（0 表示模型默认值）
<input type="number" name="max_output_tokens" min="0" step="1" value="{{.Form.MaxOutputTokens}}">
</label>
<button type="submit">计算预算</button>
</form>
</section>
{{if .Result}}
<h2>预算摘要</h2>
<section class="summary">
<div class="status {{if .Result.Report.Fits}}ok{{else}}bad{{end}}">
<strong>{{if .Result.Report.Fits}}可以发送{{else}}超出上下文窗口{{end}}</strong>
<span>request {{.Result.Report.RequestID}}</span>
</div>
<div class="metric"><span>模型</span><strong>{{.Result.Report.Model.ID}}</strong></div>
<div class="metric"><span>Tokenizer</span><strong>{{.Result.Report.Tokenizer.ID}}@{{.Result.Report.Tokenizer.Version}}</strong></div>
<div class="metric"><span>上下文窗口</span><strong>{{.Result.Report.ContextWindow}}</strong></div>
<div class="metric"><span>输入 Tokens</span><strong>{{.Result.Report.Input.Total}}</strong></div>
<div class="metric"><span>输出预留</span><strong>{{.Result.Report.Output.Reserved}}</strong></div>
<div class="metric"><span>安全余量</span><strong>{{.Result.Report.SafetyMargin}}</strong></div>
<div class="metric"><span>已用 Tokens</span><strong>{{.Result.Report.UsedTokens}}</strong></div>
<div class="metric"><span>剩余 Tokens</span><strong>{{.Result.Report.Remaining}}</strong></div>
<div class="metric"><span>超限 Tokens</span><strong>{{.Result.Report.OverLimit}}</strong></div>
<div class="metric"><span>输入可用</span><strong>{{.Result.Report.InputAllowance}}</strong></div>
<div class="metric"><span>缓存命中/未命中</span><strong>{{.Result.Report.Cache.Hits}} / {{.Result.Report.Cache.Misses}}</strong></div>
</section>
{{with .Result.Report.Warnings}}<h2>提示</h2><ul>{{range .}}<li>{{.}}</li>{{end}}</ul>{{end}}
<h2>输入分解</h2>
<table>
<tr><th>System</th><th>Messages</th><th>Tools</th><th>请求开销</th><th>总计</th></tr>
<tr><td>{{.Result.Report.Input.System}}</td><td>{{.Result.Report.Input.Messages}}</td><td>{{.Result.Report.Input.Tools}}</td><td>{{.Result.Report.Input.RequestOverhead}}</td><td>{{.Result.Report.Input.Total}}</td></tr>
</table>
{{if .Result.Report.Input.Details}}<table style="margin-top:10px">
<tr><th>#</th><th>Role</th><th>Content</th><th>Framing</th><th>Total</th></tr>
{{range .Result.Report.Input.Details}}<tr><td>{{.Index}}</td><td>{{.Role}}</td><td>{{.ContentTokens}}</td><td>{{.Overhead}}</td><td>{{.Tokens}}</td></tr>{{end}}
</table>{{end}}
<h2>来源</h2>
<table>
<tr><th>字段</th><th>类型</th><th>引用</th><th>详情</th></tr>
{{range .Result.Report.Sources}}<tr><td>{{.Field}}</td><td>{{.Kind}}</td><td class="mono">{{.Ref}}</td><td>{{.Detail}}</td></tr>{{end}}
</table>
<h2>超限片段</h2>
<p>本请求新写入 {{.Result.StoredFragments}} 个片段；落盘文件为 <span class="mono">data/overlimit.json</span>。</p>
{{if .Result.Report.Fragments}}{{range .Result.Report.Fragments}}
<article class="fragment">
<div><strong class="mono">{{.Path}}</strong> · {{.Tokens}} tokens · {{.Bytes}} bytes</div>
<div class="mono">{{.SHA256}}</div>
<pre>{{.Preview}}</pre>
</article>
{{end}}{{else}}<p class="empty">没有可保存的文本片段（超限可能来自消息 framing、输出预留或安全余量）。</p>{{end}}
{{end}}
</main>
</body>
</html>`))
