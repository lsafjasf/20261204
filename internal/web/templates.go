package web

import "html/template"

const baseStyle = `
<style>
body { font-family: -apple-system, "Segoe UI", sans-serif; margin: 2rem; color: #1f2933; background: #f7f8fa; }
h1, h2 { margin-bottom: .4rem; }
table { border-collapse: collapse; width: 100%; background: #fff; box-shadow: 0 1px 3px rgba(0,0,0,.08); }
th, td { border: 1px solid #d9dee3; padding: .5rem .7rem; text-align: left; font-size: .92rem; }
th { background: #eef1f4; }
.ok { color: #1a7f37; font-weight: 600; }
.bad { color: #b42318; font-weight: 600; }
.pill { display: inline-block; padding: .1rem .55rem; border-radius: 999px; font-size: .8rem; }
.pill.success { background: #dcfce7; color: #166534; }
.pill.blocked { background: #fee4e2; color: #912018; }
pre { background: #101418; color: #d6e2ea; padding: 1rem; border-radius: 8px; overflow:auto; }
a { color: #0b5fff; text-decoration: none; } a:hover { text-decoration: underline; }
nav a { margin-right: 1rem; }
ul.issues { color: #912018; }
</style>`

var indexPage = template.Must(template.New("index").Funcs(template.FuncMap{
	"receiptName": receiptName,
}).Parse(`<!doctype html>
<html lang="zh-CN"><head><meta charset="utf-8"><title>提示词部署清单</title>` + baseStyle + `</head>
<body>
<h1>提示词部署清单</h1>
<nav><a href="/">清单</a><a href="/history">部署历史</a><a href="/api/health">健康检查</a></nav>
<h2>清单列表</h2>
<table>
<tr><th>文件</th><th>名称</th><th>版本</th><th>清单 ID</th><th>负责人</th><th>校验</th><th>详情</th></tr>
{{range .Rows}}
<tr>
  <td>{{.Path}}</td><td>{{.Name}}</td><td>{{.Version}}</td><td>{{.ManifestID}}</td>
  <td>{{range .Owners}}{{.}} {{end}}</td>
  <td>{{if .Valid}}<span class="ok">通过</span>{{else}}<span class="bad">不一致</span>{{end}}</td>
  <td><a href="/manifests/{{.Path}}">查看</a></td>
</tr>
{{else}}<tr><td colspan="7">暂无清单文件</td></tr>{{end}}
</table>
<h2>最近部署</h2>
<table>
<tr><th>时间</th><th>清单</th><th>版本</th><th>动作</th><th>状态</th><th>操作人</th><th>回执</th></tr>
{{range .Recent}}
<tr><td>{{.CreatedAt}}</td><td>{{.ManifestID}}</td><td>{{.Version}}</td><td>{{.Action}}</td>
<td><span class="pill {{.Status}}">{{.Status}}</span></td><td>{{.Operator}}</td>
<td>{{if .ReceiptPath}}<a href="/receipts/{{receiptName .ReceiptPath}}">回执</a>{{else}}-{{end}}</td></tr>
{{end}}
</table>
</body></html>`))

var manifestPage = template.Must(template.New("manifest").Funcs(template.FuncMap{
	"receiptName": receiptName,
}).Parse(`<!doctype html>
<html lang="zh-CN"><head><meta charset="utf-8"><title>{{.Name}}</title>` + baseStyle + `</head>
<body>
<nav><a href="/">← 返回清单列表</a><a href="/history">部署历史</a></nav>
<h1>{{.Name}}</h1>
<p>清单 ID：<code>{{.ID}}</code></p>
<p>校验结果：{{if .Valid}}<span class="ok">通过，可发布</span>{{else}}<span class="bad">不一致，发布将被阻止</span>{{end}}</p>
{{if .Issues}}<ul class="issues">
{{range .Issues}}<li><code>{{.Field}}</code> — {{.Message}}</li>{{end}}
</ul>{{end}}
<h2>清单内容</h2>
<pre>{{.JSON}}</pre>
<h2>该清单的部署记录</h2>
<table>
<tr><th>时间</th><th>动作</th><th>状态</th><th>操作人</th><th>原因</th><th>回执</th></tr>
{{range .Records}}
<tr><td>{{.CreatedAt}}</td><td>{{.Action}}</td>
<td><span class="pill {{.Status}}">{{.Status}}</span></td><td>{{.Operator}}</td>
<td>{{.Reason}}</td>
<td>{{if .ReceiptPath}}<a href="/receipts/{{receiptName .ReceiptPath}}">回执</a>{{else}}-{{end}}</td></tr>
{{else}}<tr><td colspan="6">暂无记录</td></tr>{{end}}
</table>
</body></html>`))

var historyPage = template.Must(template.New("history").Funcs(template.FuncMap{
	"receiptName": receiptName,
}).Parse(`<!doctype html>
<html lang="zh-CN"><head><meta charset="utf-8"><title>部署历史</title>` + baseStyle + `</head>
<body>
<nav><a href="/">← 返回清单列表</a></nav>
<h1>部署历史</h1>
<table>
<tr><th>时间</th><th>清单 ID</th><th>名称</th><th>版本</th><th>动作</th><th>状态</th><th>操作人</th><th>原因</th><th>回执</th></tr>
{{range .}}
<tr><td>{{.CreatedAt}}</td><td>{{.ManifestID}}</td><td>{{.Name}}</td><td>{{.Version}}</td>
<td>{{.Action}}</td><td><span class="pill {{.Status}}">{{.Status}}</span></td>
<td>{{.Operator}}</td><td>{{.Reason}}</td>
<td>{{if .ReceiptPath}}<a href="/receipts/{{receiptName .ReceiptPath}}">回执</a>{{else}}-{{end}}</td></tr>
{{else}}<tr><td colspan="9">暂无历史</td></tr>{{end}}
</table>
</body></html>`))

func receiptName(path string) string {
	for i := len(path) - 1; i >= 0; i-- {
		if path[i] == '/' || path[i] == '\\' {
			name := path[i+1:]
			if len(name) > 5 {
				return name[:len(name)-5]
			}
			return name
		}
	}
	return path
}
