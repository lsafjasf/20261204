package httpapi

import (
	"net/http"
	"text/template"
)

const receiptTpl = `<!DOCTYPE html>
<html lang="zh-CN">
<head>
  <meta charset="utf-8">
  <title>处理回执 {{.QueryID}}</title>
  <style>
    body { font-family: sans-serif; margin: 2rem; color: #1f2933; }
    table { border-collapse: collapse; width: 100%; margin: 0.5rem 0 1.5rem; }
    th, td { border: 1px solid #cbd2d9; padding: 0.45rem 0.6rem; text-align: left; }
    th { background: #f5f7fa; }
    .tag { display: inline-block; padding: 0.1rem 0.5rem; border-radius: 1rem; background: #e4e7eb; }
    .conflict { background: #fff3e0; }
    code { background: #f5f7fa; padding: 0.05rem 0.3rem; }
  </style>
</head>
<body>
  <h1>知识索引处理回执</h1>
  <p><strong>查询编号：</strong><code>{{.QueryID}}</code></p>
  <p><strong>问题：</strong>{{.Question}}</p>
  <p>
    <span class="tag">模糊问题：{{if .Fuzzy}}是{{else}}否{{end}}</span>
    <span class="tag">并行召回：{{if .Parallel}}是{{else}}否{{end}}</span>
  </p>

  <h2>路由记录与双索引冲突来源</h2>
  <table>
    <thead><tr><th>主题</th><th>主选索引</th><th>版本</th><th>对端冲突来源</th><th>下线排除</th><th>依据</th></tr></thead>
    <tbody>
    {{range .Route.Selections}}
      <tr class="{{if .Conflicted}}conflict{{end}}">
        <td>{{.Topic}}</td>
        <td>{{.Primary.ID}}<br><small>运行 {{.Primary.RunID}} · 权限 {{.Primary.Permission}}</small></td>
        <td>{{.Primary.Version}}</td>
        <td>{{if .Rival}}{{.Rival.ID}} ({{.Rival.Version}})<br><small>运行 {{.Rival.RunID}} · 权限 {{.Rival.Permission}}</small>{{else}}—{{end}}</td>
        <td>{{range .ExcludedIDs}}<code>{{.}}</code> {{else}}—{{end}}</td>
        <td>{{.Reason}}</td>
      </tr>
    {{end}}
    </tbody>
  </table>

  <h2>并行召回原始结果（按索引来源）</h2>
  <table>
    <thead><tr><th>来源索引</th><th>文档</th><th>标题</th><th>置信度</th></tr></thead>
    <tbody>
    {{range $indexID, $candidates := .RawRecall}}
      {{if not $candidates}}
      <tr><td><code>{{$indexID}}</code></td><td colspan="3">无候选</td></tr>
      {{end}}
      {{range $candidates}}
      <tr>
        <td><code>{{.IndexID}}</code></td>
        <td>{{.DocID}}</td>
        <td>{{.Title}}</td>
        <td>{{printf "%.3f" .Confidence}}</td>
      </tr>
      {{end}}
    {{end}}
    </tbody>
  </table>

  <h2>置信度对照（不只取最高分）</h2>
  <p>{{.SelectionNote}}</p>
  <table>
    <thead><tr><th>文档</th><th>来源数</th><th>跨索引互证</th><th>均值</th><th>最高分</th><th>调整分</th><th>依据</th></tr></thead>
    <tbody>
    {{range .Compared}}
      <tr>
        <td>{{.DocID}}<br><small>{{.Title}}</small></td>
        <td>{{len .Sources}}</td>
        <td>{{if .Corroborated}}是{{else}}否{{end}}</td>
        <td>{{printf "%.3f" .MeanConfidence}}</td>
        <td>{{printf "%.3f" .BestConfidence}}</td>
        <td><strong>{{printf "%.3f" .AdjustedScore}}</strong></td>
        <td>{{range .Reasons}}<div>{{.}}</div>{{end}}</td>
      </tr>
    {{else}}
      <tr><td colspan="7">无候选通过置信度阈值</td></tr>
    {{end}}
    </tbody>
  </table>
</body>
</html>`

var receiptTemplate = template.Must(template.New("receipt").Parse(receiptTpl))

// receiptPage 通过 ?question=...&version=... 触发查询并渲染 HTML 回执。
func (s *Server) receiptPage(w http.ResponseWriter, r *http.Request) {
	question := r.URL.Query().Get("question")
	if question == "" {
		http.Error(w, "question query parameter is required", http.StatusBadRequest)
		return
	}
	receipt, err := s.svc.Ask(r.Context(), question, r.URL.Query().Get("version"))
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := receiptTemplate.Execute(w, receipt); err != nil {
		http.Error(w, "template render failure", http.StatusInternalServerError)
	}
}
