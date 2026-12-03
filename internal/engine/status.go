package engine

import (
	"encoding/json"
	"html/template"
	"net/http"
)

// StatusHandler exposes verifiable subtask pages: every state
// transition is listed with its timestamp, and each subtask can be
// canceled independently through the UI or the JSON API.
func StatusHandler(e *Engine) http.Handler {
	mux := http.NewServeMux()
	mux.Handle("GET /{$}", http.HandlerFunc(e.serveIndex))
	mux.Handle("GET /tasks/{id}", http.HandlerFunc(e.serveTask))
	mux.Handle("POST /tasks/{id}/cancel", http.HandlerFunc(e.serveCancelTask))
	mux.Handle("POST /cancel", http.HandlerFunc(e.serveCancelAll))
	mux.Handle("GET /api/tasks", http.HandlerFunc(e.serveAPITasks))
	mux.Handle("GET /api/tasks/{id}", http.HandlerFunc(e.serveAPITask))
	return mux
}

var indexTpl = template.Must(template.New("index").Parse(`<!doctype html>
<html><head><meta charset="utf-8"><title>plan run</title>
<style>body{font-family:monospace;margin:2em}table{border-collapse:collapse}
td,th{border:1px solid #999;padding:4px 10px}</style></head><body>
<h1>Subtasks</h1>
<form method="post" action="/cancel"><button type="submit">Cancel all</button></form>
<table><tr><th>id</th><th>tool</th><th>status</th><th>detail</th><th>action</th></tr>
{{range .}}<tr>
<td><a href="/tasks/{{.ID}}">{{.ID}}</a></td>
<td>{{.Tool}}</td><td>{{.Status}}</td>
<td>{{if .DedupedOf}}deduped of {{.DedupedOf}}{{end}}{{if .Error}}{{.Error}}{{end}}{{if .SkipReason}}{{.SkipReason}}{{end}}</td>
<td><form method="post" action="/tasks/{{.ID}}/cancel"><button type="submit">cancel</button></form></td>
</tr>{{end}}</table>
<p>Machine-readable: <a href="/api/tasks">/api/tasks</a></p>
</body></html>`))

var taskTpl = template.Must(template.New("task").Parse(`<!doctype html>
<html><head><meta charset="utf-8"><title>task {{.ID}}</title>
<style>body{font-family:monospace;margin:2em}table{border-collapse:collapse}
td,th{border:1px solid #999;padding:4px 10px}</style></head><body>
<h1>Subtask {{.ID}}</h1>
<p>tool: {{.Tool}} &middot; status: <b>{{.Status}}</b>
{{if .DedupedOf}} &middot; deduped of {{.DedupedOf}}{{end}}</p>
{{if .Error}}<p>error: {{.Error}}</p>{{end}}
{{if .SkipReason}}<p>skipped: {{.SkipReason}}</p>{{end}}
<h2>Transition history (verifiable)</h2>
<table><tr><th>at (UTC)</th><th>from</th><th>to</th><th>reason</th></tr>
{{range .History}}<tr><td>{{.At.UTC.Format "15:04:05.000000"}}</td>
<td>{{.From}}</td><td>{{.To}}</td><td>{{.Reason}}</td></tr>{{end}}</table>
<h2>Result</h2><pre>{{printf "%+v" .Result}}</pre>
<form method="post" action="/tasks/{{.ID}}/cancel"><button type="submit">Cancel this subtask</button></form>
<p><a href="/api/tasks/{{.ID}}">raw JSON</a> &middot; <a href="/">back</a></p>
</body></html>`))

func (e *Engine) serveIndex(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = indexTpl.Execute(w, e.Snapshot())
}

func (e *Engine) serveTask(w http.ResponseWriter, r *http.Request) {
	st, ok := e.Task(r.PathValue("id"))
	if !ok {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = taskTpl.Execute(w, st)
}

func (e *Engine) serveCancelTask(w http.ResponseWriter, r *http.Request) {
	e.CancelTask(r.PathValue("id"))
	http.Redirect(w, r, "/tasks/"+r.PathValue("id"), http.StatusSeeOther)
}

func (e *Engine) serveCancelAll(w http.ResponseWriter, r *http.Request) {
	e.CancelAll()
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

func (e *Engine) serveAPITasks(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, e.Snapshot())
}

func (e *Engine) serveAPITask(w http.ResponseWriter, r *http.Request) {
	st, ok := e.Task(r.PathValue("id"))
	if !ok {
		http.NotFound(w, r)
		return
	}
	writeJSON(w, st)
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	_ = enc.Encode(v)
}
