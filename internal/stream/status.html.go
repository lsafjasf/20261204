package stream

// statusHTML 是调用状态页模板：接口记录按批次分组展示，附隔离队列。
const statusHTML = `<!DOCTYPE html>
<html lang="zh-CN">
<head>
<meta charset="utf-8">
<title>工具调用状态</title>
<style>
body { font-family: system-ui, sans-serif; margin: 2rem; color: #222; }
h1 { font-size: 1.4rem; }
h2 { font-size: 1.1rem; margin-top: 1.6rem; }
table { border-collapse: collapse; width: 100%; margin-top: .5rem; }
th, td { border: 1px solid #ddd; padding: .4rem .6rem; font-size: .85rem; text-align: left; }
th { background: #f5f5f5; }
.pending { color: #1a6fc4; } .executed { color: #1a7f37; }
.schema_error, .isolated { color: #b3261e; }
.cancelled { color: #777; } .assembling { color: #9a6700; }
</style>
</head>
<body>
<h1>工具调用状态（按批次）</h1>
{{range .Batches}}
<h2>批次：{{.BatchID}}</h2>
<table>
<tr><th>调用 ID</th><th>工具</th><th>状态</th><th>进度</th><th>重复片段</th><th>乱序片段</th><th>详情</th></tr>
{{range .Records}}
<tr>
<td>{{.CallID}}</td><td>{{.Tool}}</td>
<td class="{{.Status}}">{{.Status}}</td>
<td>{{.Received}}/{{.Total}}</td>
<td>{{.Duplicates}}</td><td>{{.Reordered}}</td>
<td>{{.Detail}}</td>
</tr>
{{end}}
</table>
{{else}}
<p>暂无接口记录。</p>
{{end}}
<h2>隔离队列（半截调用）</h2>
<table>
<tr><th>调用 ID</th><th>工具</th><th>已收片段</th><th>原因</th></tr>
{{range .Isolated}}
<tr><td>{{.Record.CallID}}</td><td>{{.Record.Tool}}</td>
<td>{{.Record.Received}}/{{.Record.Total}}</td><td>{{.Reason}}</td></tr>
{{else}}
<tr><td colspan="4">隔离队列为空。</td></tr>
{{end}}
</table>
</body>
</html>`
