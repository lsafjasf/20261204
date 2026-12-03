// Package catalog 提供工具目录页的 HTTP 接口。
package catalog

import (
	"encoding/json"
	"html/template"
	"net/http"

	"toolregistry/internal/registry"
)

const pageSource = `<!DOCTYPE html>
<html lang="zh-CN">
<head>
  <meta charset="utf-8">
  <title>工具目录</title>
  <style>
    body { font-family: system-ui, sans-serif; margin: 2rem; }
    table { border-collapse: collapse; width: 100%; }
    th, td { border: 1px solid #ccc; padding: .5rem .75rem; text-align: left; vertical-align: top; }
    th { background: #f4f4f4; }
    code { background: #f0f0f0; padding: 0 .25rem; border-radius: 3px; }
    pre { margin: 0; white-space: pre-wrap; }
  </style>
</head>
<body>
  <h1>工具目录</h1>
  <table>
    <tr><th>名称</th><th>版本</th><th>权限范围</th><th>兼容版本</th><th>参数 Schema</th><th>返回 Schema</th></tr>
    {{- range . }}
    <tr>
      <td><code>{{ .Name }}</code></td>
      <td>{{ .Version }}</td>
      <td>{{ range .Scopes }}<code>{{ . }}</code> {{ end }}</td>
      <td>{{ range .CompatibleVersions }}<code>{{ . }}</code> {{ end }}</td>
      <td><pre>{{ schemaJSON .ParamSchema }}</pre></td>
      <td><pre>{{ schemaJSON .ResultSchema }}</pre></td>
    </tr>
    {{- end }}
  </table>
</body>
</html>`

func schemaJSON(s registry.Schema) string {
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return "{}"
	}
	return string(data)
}

// Handler 返回工具目录页的 HTTP 处理器：
// GET /tools 渲染 HTML 目录页，GET /api/tools 返回 JSON。
func Handler(reg *registry.Registry) http.Handler {
	tpl := template.Must(template.New("catalog").
		Funcs(template.FuncMap{"schemaJSON": schemaJSON}).
		Parse(pageSource))

	mux := http.NewServeMux()
	mux.HandleFunc("GET /tools", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		if err := tpl.Execute(w, reg.List()); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
		}
	})
	mux.HandleFunc("GET /api/tools", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_ = json.NewEncoder(w).Encode(reg.List())
	})
	return mux
}
