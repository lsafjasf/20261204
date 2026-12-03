package main

// 调用链页：嵌在按批次结果之下，展示父子树、重试与对冲关系。
const traceTpl = `{{define "body"}}<h1>调用链 {{.Trace.TraceID}}</h1>
<p><a href="/batches/{{.Batch.BatchID}}">← 返回批次结果</a></p>
<p>状态：<span class="{{.Trace.Status}}">{{.Trace.Status}}</span> ·
总耗时 {{.Trace.Duration}} ms · 统一 Trace ID 关联请求 / 检索 / 工具 / 响应阶段</p>
{{with .Trace.Spans}}{{with index . 0}}
<p>敏感提示词摘要：{{.PromptSummary}}<br>
SHA-256：<span class="hash">{{.PromptHash}}</span></p>
{{end}}{{end}}
<ul class="tree" style="border-left:none;padding-left:0">
{{range .Roots}}{{template "span" .}}{{end}}
</ul>{{end}}`

const spanTreeTpl = `{{define "span"}}
<li class="{{.Span.Kind}}">
<b>{{.Span.Phase}}</b> {{.Span.Name}}
<span class="hash">{{.Span.SpanID}}</span>
· {{.Span.Duration}} ms ·
<span class="{{.Span.Status}}">{{.Span.Status}}</span>
{{if eq .Span.Kind "retry"}}<em>（重试 #{{.Span.Attempt}}，重试自 {{.Span.RetryOf}}）</em>{{end}}
{{if eq .Span.Kind "hedge"}}<em>（对冲请求，同组 {{range .Span.HedgedWith}}{{.}} {{end}}）</em>{{end}}
{{if .Span.Error}}<div class="error">错误：{{.Span.Error}}</div>{{end}}
{{if .Span.Note}}<div>备注：{{.Span.Note}}</div>{{end}}
{{if .Span.PromptSummary}}<div>摘要：{{.Span.PromptSummary}}
<span class="hash">hash: {{.Span.PromptHash}}</span></div>{{end}}
{{if .Children}}<ul class="tree">
{{range .Children}}{{template "span" .}}{{end}}
</ul>{{end}}
</li>{{end}}`
