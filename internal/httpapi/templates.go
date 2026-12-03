package httpapi

import (
	"html/template"
	"net/http"
)

const layout = `
<!DOCTYPE html>
<html lang="zh-CN">
<head>
<meta charset="utf-8">
<title>{{.Title}}</title>
<style>
body{font-family:system-ui,"PingFang SC","Microsoft YaHei",sans-serif;margin:2rem;color:#1f2937}
nav a{margin-right:1rem}
table{border-collapse:collapse;width:100%;margin-top:1rem}
th,td{border:1px solid #d1d5db;padding:.45rem .6rem;text-align:left;font-size:.92rem}
th{background:#f3f4f6}
code{background:#f3f4f6;padding:.1rem .3rem;border-radius:4px}
pre{background:#0f172a;color:#e2e8f0;padding:1rem;border-radius:8px;overflow:auto}
.ok{color:#047857;font-weight:600}.bad{color:#b91c1c;font-weight:600}
.muted{color:#6b7280}input,button{padding:.4rem .6rem;font-size:1rem}
</style>
</head>
<body>
<nav><a href="/">检索</a><a href="/history">历史记录</a></nav>
{{block "body" .}}{{end}}
</body></html>`

const indexBody = `{{define "body"}}
<h1>知识检索（版本生效期 / 失效期 / 替换关系过滤）</h1>
<form method="get" action="/api/query">
  <label>查询：<input name="q" size="34" placeholder="例如：住宿标准 报销"></label>
  <label>查询日期：<input type="date" name="date" value="2025-06-01"></label>
  <button type="submit">检索（返回 JSON）</button>
</form>
<p class="muted">提示：可把日期改为 2025-06-01 / 2025-08-01 / 2026-02-01 对比 v1、v2、v3 的版本选择结果。
当前审计记录共 {{.Count}} 条，可在 <a href="/history">历史记录页</a> 核对。</p>
{{end}}`

const historyBody = `{{define "body"}}
<h1>历史检索与变更记录</h1>
<table>
<thead><tr><th>时间</th><th>类型</th><th>查询</th><th>查询时点</th><th>文档/版本</th><th>答案</th><th>快照</th><th></th></tr></thead>
<tbody>
{{range .Records}}
<tr>
 <td>{{.At.Format "2006-01-02 15:04:05"}}</td>
 <td>{{.Type}}</td>
 <td>{{.Query}}</td>
 <td>{{if .QueryAt.IsZero}}-{{else}}{{.QueryAt.Format "2006-01-02"}}{{end}}</td>
 <td>{{.DocumentID}}<br><code>{{.VersionID}}</code></td>
 <td>{{if .AnswerID}}<code>{{.AnswerID}}</code>{{else}}-{{end}}</td>
 <td>{{if .SnapshotPath}}已保存{{else}}-{{end}}</td>
 <td><a href="/records/{{.ID}}">核对</a></td>
</tr>
{{end}}
</tbody></table>
<p>
{{if .HasPrev}}<a href="/history?page={{sub .Page 1}}">上一页</a>{{end}}
<span class="muted">第 {{.Page}} 页</span>
{{if .HasNext}}<a href="/history?page={{add .Page 1}}">下一页</a>{{end}}
</p>
{{end}}`

const recordBody = `{{define "body"}}
<h1>记录 <code>{{.Record.ID}}</code></h1>
<table>
<tr><th>类型</th><td>{{.Record.Type}}</td></tr>
<tr><th>发生时间</th><td>{{.Record.At.Format "2006-01-02 15:04:05"}}</td></tr>
<tr><th>查询 / 查询时点</th><td>{{.Record.Query}} / {{if .Record.QueryAt.IsZero}}-{{else}}{{.Record.QueryAt.Format "2006-01-02"}}{{end}}</td></tr>
<tr><th>文档 / 版本</th><td>{{.Record.DocumentID}} / <code>{{.Record.VersionID}}</code></td></tr>
<tr><th>证据集</th><td><code>{{.Record.EvidenceID}}</code></td></tr>
<tr><th>原因</th><td>{{.Record.Reason}}</td></tr>
<tr><th>明细</th><td>{{.Record.Detail}}</td></tr>
<tr><th>快照文件</th><td><code>{{.Record.SnapshotPath}}</code></td></tr>
</table>
{{if .SnapshotError}}<p class="bad">快照读取失败：{{.SnapshotError}}</p>{{end}}
{{if .Snapshot}}
<h2>旧引用快照（JSON）</h2>
<p>证据摘要核对：
{{if .DigestOK}}<span class="ok">一致（sha256 重新计算匹配）</span>{{else}}<span class="bad">不一致</span>{{end}}
</p>
<pre>{{prettyJSON .Snapshot}}</pre>
{{end}}
<p><a href="/history">← 返回历史记录</a></p>
{{end}}`

var funcMap = template.FuncMap{
	"add": func(a, b int) int { return a + b },
	"sub": func(a, b int) int { return a - b },
	"prettyJSON": func(v any) (string, error) {
		data, err := marshalIndent(v)
		return string(data), err
	},
}

var pageBodies = map[string]string{
	indexTpl:   indexBody,
	historyTpl: historyBody,
	recordTpl:  recordBody,
}

func render(w http.ResponseWriter, name string, status int, data any) {
	body, ok := pageBodies[name]
	if !ok {
		http.Error(w, "未知页面: "+name, http.StatusInternalServerError)
		return
	}
	tmpl, err := template.New("layout").Funcs(funcMap).Parse(layout)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	tmpl, err = tmpl.Parse(body)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	if err := tmpl.ExecuteTemplate(w, "layout", data); err != nil {
		http.Error(w, "模板渲染失败: "+err.Error(), http.StatusInternalServerError)
	}
}
