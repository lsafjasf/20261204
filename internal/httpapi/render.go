package httpapi

import (
	"encoding/json"
	"html/template"
	"net/http"

	"longtask/internal/lease"
	"longtask/internal/task"
)

// TaskView is the read-back model served on the executor status page.
type TaskView struct {
	Task      *task.Task             `json:"task"`
	Lease     *lease.Lease           `json:"lease,omitempty"`
	Takeovers []lease.TakeoverRecord `json:"takeovers"`
}

// errorBody is the uniform JSON error envelope.
type errorBody struct {
	Error string `json:"error"`
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	_ = enc.Encode(value)
}

func writeError(w http.ResponseWriter, status int, err error) {
	writeJSON(w, status, errorBody{Error: err.Error()})
}

var statusTmpl = template.Must(template.New("status").Parse(`<!doctype html>
<html lang="en">
<head>
  <meta charset="utf-8">
  <title>Task {{.Task.ID}} — executor status</title>
  <style>
    body { font-family: system-ui, sans-serif; margin: 2rem; color: #1a1a1a; }
    table { border-collapse: collapse; margin: 1rem 0; }
    th, td { border: 1px solid #ccc; padding: 0.4rem 0.8rem; text-align: left; }
    th { background: #f3f3f3; }
    .badge { padding: 0.1rem 0.5rem; border-radius: 0.8rem; background: #eef; font-size: 0.9rem; }
    code { background: #f6f6f6; padding: 0 0.3rem; border-radius: 0.3rem; }
  </style>
</head>
<body>
  <h1>Task <code>{{.Task.ID}}</code></h1>
  <p>Status: <span class="badge">{{.Task.Status}}</span>
     Executor: <code>{{or .Task.ExecutorID "—"}}</code>
     Fencing token: <code>{{.Task.FencingToken}}</code></p>
  <h2>Steps</h2>
  <table>
    <tr><th>#</th><th>Name</th><th>State</th><th>Fencing token</th></tr>
    {{range $i, $s := .Task.Steps}}
    <tr><td>{{$i}}</td><td>{{$s.Name}}</td><td>{{$s.State}}</td>
        <td>{{if $s.FencingToken}}{{$s.FencingToken}}{{else}}—{{end}}</td></tr>
    {{end}}
  </table>
  <h2>Takeovers</h2>
  {{if .Takeovers}}
  <table>
    <tr><th>At</th><th>From</th><th>To</th><th>Token</th><th>Reason</th></tr>
    {{range .Takeovers}}
    <tr><td>{{.At.Format "2006-01-02T15:04:05Z07:00"}}</td>
        <td><code>{{.FromExecutor}}</code></td>
        <td><code>{{.ToExecutor}}</code></td>
        <td>{{.FromToken}} → {{.ToToken}}</td><td>{{.Reason}}</td></tr>
    {{end}}
  </table>
  {{else}}<p>No takeovers recorded.</p>{{end}}
</body>
</html>`))

func renderStatusPage(w http.ResponseWriter, view TaskView) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	if err := statusTmpl.Execute(w, view); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}
