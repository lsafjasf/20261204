package main

import "html/template"

// spanNode 是调用链树节点，完整保留父子关系。
type spanNode struct {
	Span     *Span
	Children []*spanNode
}

type traceView struct {
	Batch *Batch
	Trace *Trace
	Roots []*spanNode
}

func buildTree(tr *Trace) []*spanNode {
	nodes := make(map[string]*spanNode, len(tr.Spans))
	for _, sp := range tr.Spans {
		nodes[sp.SpanID] = &spanNode{Span: sp}
	}
	var roots []*spanNode
	for _, sp := range tr.Spans {
		n := nodes[sp.SpanID]
		if p, ok := nodes[sp.ParentID]; ok && sp.ParentID != "" {
			p.Children = append(p.Children, n)
		} else {
			roots = append(roots, n)
		}
	}
	return roots
}

const layoutTpl = `{{define "layout"}}<!doctype html>
<html lang="zh-CN"><head><meta charset="utf-8"><title>模型调用链追踪</title>
<style>
body{font-family:system-ui,sans-serif;margin:2rem;color:#222}
table{border-collapse:collapse;width:100%}
th,td{border:1px solid #ddd;padding:.4rem .6rem;text-align:left;font-size:.9rem}
th{background:#f5f5f5}
.ok{color:#0a7d2c}.error{color:#c02626}
.retry{background:#fff8e1}.hedge{background:#e8f1ff}
ul.tree{list-style:none;padding-left:1.2rem;border-left:2px solid #ddd}
.hash{font-family:monospace;font-size:.8rem;color:#666}
a{color:#1456c8}
</style></head><body>{{template "body" .}}</body></html>{{end}}`

const indexTpl = `{{define "body"}}<h1>批次列表</h1>
<form method="post" action="/batches">
<p>每行一条敏感提示词（留空使用默认样例）：</p>
<textarea name="items" rows="4" cols="60"></textarea><br>
<button type="submit">运行新批次</button></form>
<table><tr><th>批次 ID</th><th>开始时间</th><th>耗时(ms)</th><th>调用链数</th></tr>
{{range .}}<tr>
<td><a href="/batches/{{.BatchID}}">{{.BatchID}}</a></td>
<td>{{.Start.Format "2006-01-02 15:04:05"}}</td><td>{{.Duration}}</td><td>{{len .Traces}}</td>
</tr>{{end}}</table>{{end}}`

const batchTpl = `{{define "body"}}<h1>批次结果 {{.BatchID}}</h1>
<p><a href="/">← 返回批次列表</a> · 总耗时 {{.Duration}} ms</p>
<table><tr><th>Trace ID</th><th>提示词摘要</th><th>状态</th><th>耗时(ms)</th><th>结果</th><th>调用链</th></tr>
{{range .Traces}}<tr>
<td class="hash">{{.TraceID}}</td>
<td>{{with .Spans}}{{with index . 0}}{{.PromptSummary}}{{end}}{{end}}</td>
<td class="{{.Status}}">{{.Status}}</td><td>{{.Duration}}</td>
<td>{{.Answer}}</td>
<td><a href="/batches/{{$.BatchID}}/traces/{{.TraceID}}">查看调用链</a></td>
</tr>{{end}}</table>{{end}}`

var templates = map[string]*template.Template{
	indexTpl: template.Must(template.New("page").Parse(layoutTpl + indexTpl)),
	batchTpl: template.Must(template.New("page").Parse(layoutTpl + batchTpl)),
	traceTpl: template.Must(template.New("page").Parse(layoutTpl + traceTpl + spanTreeTpl)),
}
