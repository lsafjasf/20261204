// Package web 提供 Go 标准库 net/http 服务：可核对的文档页面与 JSON API。
package web

import (
	"embed"
	"encoding/json"
	"fmt"
	"html/template"
	"log/slog"
	"net/http"
	"net/url"
	"runtime"
	"sort"
	"time"

	"fieldnormalizer/internal/model"
	"fieldnormalizer/internal/service"
)

//go:embed templates/*.html
var templateFS embed.FS

// Server 持有应用服务与页面模板。
type Server struct {
	svc  *service.Service
	tmpl *template.Template
}

// New 创建 Web 服务并解析内嵌模板。
func New(svc *service.Service) (*Server, error) {
	tmpl, err := template.New("").Funcs(template.FuncMap{
		"jsonPretty": func(v any) template.JS {
			b, err := json.MarshalIndent(v, "", "  ")
			if err != nil {
				return template.JS(`"template error"`)
			}
			return template.JS(b)
		},
		"statusClass": statusClass,
		"statusText":  statusText,
		"dictGet":     dictGet,
		"trunc":       truncString,
		"joinIDs":     joinIDs,
	}).ParseFS(templateFS, "templates/*.html")
	if err != nil {
		return nil, fmt.Errorf("解析页面模板失败: %w", err)
	}
	return &Server{svc: svc, tmpl: tmpl}, nil
}

// Handler 注册全部路由并返回带访问日志的 http.Handler。
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()

	mux.HandleFunc("GET /{$}", s.handleIndex)
	mux.HandleFunc("GET /docs/{id}", s.handleDocPage)
	mux.HandleFunc("GET /reports/{kind}", s.handleReportPage)
	mux.HandleFunc("GET /history", s.handleHistoryPage)
	mux.HandleFunc("POST /recompute", s.handleFormRecompute)

	mux.HandleFunc("GET /api/health", s.handleHealth)
	mux.HandleFunc("GET /api/state", s.handleState)
	mux.HandleFunc("GET /api/specs", s.handleSpecs)
	mux.HandleFunc("GET /api/docs", s.handleDocsAPI)
	mux.HandleFunc("GET /api/docs/{id}", s.handleDocAPI)
	mux.HandleFunc("GET /api/docs/{id}/verify", s.handleDocVerifyAPI)
	mux.HandleFunc("GET /api/verify", s.handleVerifyAllAPI)
	mux.HandleFunc("GET /api/reports/missing", s.handleMissingAPI)
	mux.HandleFunc("GET /api/reports/conflicts", s.handleConflictsAPI)
	mux.HandleFunc("GET /api/history/runs", s.handleRunsAPI)
	mux.HandleFunc("GET /api/history/events", s.handleEventsAPI)
	mux.HandleFunc("POST /api/recompute", s.handleRecomputeAPI)

	mux.HandleFunc("GET /favicon.ico", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})

	return logging(mux)
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":         true,
		"service":    "fieldnormalizer",
		"goVersion":  runtime.Version(),
		"time":       time.Now().UTC().Format(time.RFC3339),
		"stdlibOnly": true,
	})
}

func (s *Server) handleState(w http.ResponseWriter, r *http.Request) {
	st := s.svc.State()
	writeJSON(w, http.StatusOK, map[string]any{
		"dataDir":            s.svc.Store().Dir(),
		"activeSpecVersion":  st.ActiveSpecVersion,
		"activeSpecName":     st.ActiveSpecName,
		"documentCount":      len(st.Documents),
		"specSnapshots":      sortedSpecVersions(st.Specs),
		"resultFile":         s.svc.Store().Path("state/results.json"),
		"missingReportFile":  s.svc.Store().Path("reports/missing.json"),
		"conflictReportFile": s.svc.Store().Path("reports/conflicts.json"),
		"eventLogFile":       s.svc.Store().Path("history/mapping_events.jsonl"),
		"runLogFile":         s.svc.Store().Path("history/runs.jsonl"),
		"updatedAt":          st.UpdatedAt,
	})
}

func (s *Server) handleSpecs(w http.ResponseWriter, r *http.Request) {
	type specInfo struct {
		Name         string `json:"name"`
		Version      string `json:"version"`
		Source       string `json:"source"`
		PublishedAt  string `json:"publishedAt"`
		Description  string `json:"description"`
		AliasCount   int    `json:"aliasCount"`
		RuleCount    int    `json:"ruleCount"`
		CandidateNum int    `json:"candidateCount"`
	}
	infos := []specInfo{}
	for name, spec := range s.svc.Bundle().Specs {
		cand := 0
		for _, rule := range spec.Rules {
			cand += len(rule.Candidates)
		}
		infos = append(infos, specInfo{
			Name: name, Version: spec.Spec.Version, Source: spec.Spec.Source,
			PublishedAt: spec.Spec.PublishedAt, Description: spec.Spec.Description,
			AliasCount: len(spec.FieldAliases), RuleCount: len(spec.Rules), CandidateNum: cand,
		})
	}
	sort.Slice(infos, func(i, j int) bool { return infos[i].Name < infos[j].Name })
	writeJSON(w, http.StatusOK, map[string]any{"activeSpecVersion": s.svc.State().ActiveSpecVersion, "specs": infos})
}

func (s *Server) handleIndex(w http.ResponseWriter, r *http.Request) {
	runs, _ := s.svc.Store().ReadRuns()
	if len(runs) > 8 {
		runs = runs[len(runs)-8:]
	}
	view := struct {
		Nav     string
		Notice  string
		Active  *model.Spec
		Docs    []*model.UnifiedDocument
		Runs    []model.RunSummary
		DataDir string
	}{
		Nav:     "index",
		Notice:  r.URL.Query().Get("notice"),
		Active:  s.svc.State().Specs[s.svc.State().ActiveSpecVersion],
		Docs:    s.svc.Documents(),
		Runs:    runs,
		DataDir: s.svc.Store().Dir(),
	}
	render(w, s.tmpl, "index", view)
}

func (s *Server) handleDocPage(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	doc, ok := s.svc.Document(id)
	if !ok {
		http.NotFound(w, r)
		return
	}
	verify, _ := s.svc.VerifyDoc(id)
	missing := countMissing(doc)
	conflicts := countConflicts(doc)
	view := struct {
		Nav           string
		Doc           *model.UnifiedDocument
		Verify        *service.VerifyItem
		MissingCount  int
		ConflictCount int
	}{
		Nav: "docs", Doc: doc, Verify: verify,
		MissingCount: missing, ConflictCount: conflicts,
	}
	render(w, s.tmpl, "doc", view)
}

func (s *Server) handleReportPage(w http.ResponseWriter, r *http.Request) {
	kind := r.PathValue("kind")
	if kind != "missing" && kind != "conflicts" {
		http.NotFound(w, r)
		return
	}
	view := struct {
		Nav       string
		Kind      string
		Missing   *model.MissingReport
		Conflicts *model.ConflictReport
	}{Nav: "reports", Kind: kind}
	if kind == "missing" {
		view.Missing = s.svc.MissingReport()
	} else {
		view.Conflicts = s.svc.ConflictReport()
	}
	render(w, s.tmpl, "report", view)
}

func (s *Server) handleHistoryPage(w http.ResponseWriter, r *http.Request) {
	runs, _ := s.svc.Store().ReadRuns()
	events, _ := s.svc.Store().ReadEvents("")
	sort.Slice(runs, func(i, j int) bool { return runs[i].StartedAt.After(runs[j].StartedAt) })
	view := struct {
		Nav    string
		Runs   []model.RunSummary
		Events []model.MappingEvent
	}{Nav: "history", Runs: runs, Events: events}
	render(w, s.tmpl, "history", view)
}

func (s *Server) handleFormRecompute(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		writeError(w, http.StatusBadRequest, "表单解析失败: "+err.Error())
		return
	}
	result, err := s.svc.Recompute(service.RecomputeRequest{Spec: r.PostFormValue("spec")})
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	notice := fmt.Sprintf("规范 %s 重算完成：受影响 %d 篇 [%s]；未重算 %d 篇 [%s]。缺失 %d 条，冲突 %d 条。",
		result.Run.SpecVersion, len(result.Recomputed), joinIDs(result.Recomputed),
		len(result.Skipped), joinIDs(result.Skipped),
		result.Run.MissingCount, result.Run.ConflictCount)
	http.Redirect(w, r, "/?notice="+url.QueryEscape(notice), http.StatusSeeOther)
}

func (s *Server) handleDocsAPI(w http.ResponseWriter, r *http.Request) {
	docs := s.svc.Documents()
	type summary struct {
		DocID         string            `json:"docId"`
		LogicalTitle  string            `json:"logicalTitle,omitempty"`
		SpecVersion   string            `json:"specVersion"`
		RunID         string            `json:"runId"`
		Checksum      string            `json:"checksum"`
		FieldStatus   map[string]string `json:"fieldStatus"`
		MissingCount  int               `json:"missingCount"`
		ConflictCount int               `json:"conflictCount"`
	}
	out := make([]summary, 0, len(docs))
	for _, d := range docs {
		fs := map[string]string{}
		mc, cc := 0, 0
		for _, fk := range d.FieldOrder {
			f := d.Fields[fk]
			fs[fk] = f.Status
			for _, src := range f.Sources {
				if !src.Present || src.Status == model.SourceUnmapped {
					mc++
				}
			}
			if f.Status == model.StatusConflict {
				cc++
			}
		}
		out = append(out, summary{
			DocID: d.DocID, LogicalTitle: d.LogicalTitle, SpecVersion: d.SpecVersion,
			RunID: d.RunID, Checksum: d.Checksum, FieldStatus: fs, MissingCount: mc, ConflictCount: cc,
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"count": len(out), "documents": out})
}

func (s *Server) handleDocAPI(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	doc, ok := s.svc.Document(id)
	if !ok {
		writeError(w, http.StatusNotFound, "文档不存在: "+id)
		return
	}
	writeJSON(w, http.StatusOK, doc)
}

func (s *Server) handleDocVerifyAPI(w http.ResponseWriter, r *http.Request) {
	item, err := s.svc.VerifyDoc(r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, item)
}

func (s *Server) handleVerifyAllAPI(w http.ResponseWriter, r *http.Request) {
	items := s.svc.VerifyAll()
	ok := 0
	for _, it := range items {
		if it.Verified {
			ok++
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"total": len(items), "verified": ok, "allVerified": ok == len(items), "items": items})
}

func (s *Server) handleMissingAPI(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.svc.MissingReport())
}

func (s *Server) handleConflictsAPI(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.svc.ConflictReport())
}

func (s *Server) handleRunsAPI(w http.ResponseWriter, r *http.Request) {
	runs, err := s.svc.Store().ReadRuns()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"count": len(runs), "runs": runs})
}

func (s *Server) handleEventsAPI(w http.ResponseWriter, r *http.Request) {
	events, err := s.svc.Store().ReadEvents(r.URL.Query().Get("doc"))
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"count": len(events), "events": events})
}

func (s *Server) handleRecomputeAPI(w http.ResponseWriter, r *http.Request) {
	var req service.RecomputeRequest
	if r.Body != nil {
		dec := json.NewDecoder(r.Body)
		if err := dec.Decode(&req); err != nil {
			writeError(w, http.StatusBadRequest, "请求体不是合法 JSON: "+err.Error())
			return
		}
	}
	result, err := s.svc.Recompute(req)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	slog.Info("增量重算完成", "spec", result.Run.SpecVersion,
		"recomputed", result.Recomputed, "skipped", result.Skipped)
	writeJSON(w, http.StatusOK, result)
}

// ---- 渲染与辅助 ----

func render(w http.ResponseWriter, tmpl *template.Template, name string, data any) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := tmpl.ExecuteTemplate(w, name, data); err != nil {
		slog.Error("渲染页面失败", "template", name, "err", err)
	}
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	_ = enc.Encode(v)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

type statusWriter struct {
	http.ResponseWriter
	status int
}

func (w *statusWriter) WriteHeader(code int) {
	w.status = code
	w.ResponseWriter.WriteHeader(code)
}

func logging(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		sw := &statusWriter{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(sw, r)
		slog.Info("http", "method", r.Method, "path", r.URL.Path,
			"status", sw.status, "ms", time.Since(start).Milliseconds())
	})
}

func statusClass(status string) string {
	switch status {
	case model.StatusAligned, model.SourceOK: // 二者取值均为 aligned/ok
		return "badge ok"
	case model.StatusConflict:
		return "badge conflict"
	case model.StatusMissing: // "missing"（字段级与来源级同值）
		return "badge missing"
	case model.StatusUnmapped: // "unmapped"（字段级与来源级同值）
		return "badge unmapped"
	default:
		return "badge"
	}
}

func statusText(status string) string {
	switch status {
	case model.StatusAligned:
		return "一致"
	case model.StatusConflict:
		return "冲突"
	case model.StatusMissing:
		return "缺失"
	case model.StatusUnmapped:
		return "未映射·保留原值"
	case model.SourceOK:
		return "已归一"
	default:
		return status
	}
}

func dictGet(m map[string]string, key string) string {
	return m[key]
}

func countMissing(d *model.UnifiedDocument) int {
	n := 0
	for _, fk := range d.FieldOrder {
		for _, s := range d.Fields[fk].Sources {
			if !s.Present || s.Status == model.SourceUnmapped {
				n++
			}
		}
	}
	return n
}

func countConflicts(d *model.UnifiedDocument) int {
	n := 0
	for _, fk := range d.FieldOrder {
		if d.Fields[fk].Status == model.StatusConflict {
			n++
		}
	}
	return n
}

func joinIDs(ids []string) string {
	if len(ids) == 0 {
		return "无"
	}
	out := ""
	for i, id := range ids {
		if i > 0 {
			out += ", "
		}
		out += id
	}
	return out
}

func truncString(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}

func sortedSpecVersions(m map[string]*model.Spec) []string {
	out := make([]string, 0, len(m))
	for v := range m {
		out = append(out, v)
	}
	sort.Strings(out)
	return out
}
