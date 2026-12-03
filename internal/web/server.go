// Package web 是 Go 1.24 标准库 HTTP 服务：提供批次 JSON API、
// 按批次的人工审核页 /batches/{id}、回归集与隔离区页面。
package web

import (
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"io"
	"io/fs"
	"log"
	"net/http"
	"net/url"
	"runtime"
	"strings"
	"time"

	"kbtestgen/internal/model"
	"kbtestgen/internal/service"
)

//go:embed templates/*.html templates/*.css
var templateFS embed.FS

// Server 持有控制服务与已解析模板。
type Server struct {
	svc  *service.Service
	tmpl *template.Template
	mux  *http.ServeMux
}

// New 创建 Web 服务并注册路由。
func New(svc *service.Service) (*Server, error) {
	tmpl, err := template.New("").Funcs(template.FuncMap{
		"kindLabel":         kindLabel,
		"statusLabel":       statusLabel,
		"reasonLabel":       reasonLabel,
		"permLabel":         permLabel,
		"evidenceTypeLabel": evidenceTypeLabel,
		"jsonPretty":        jsonPretty,
		"sliceFP": func(fp string) string {
			if len(fp) > 12 {
				return fp[:12]
			}
			return fp
		},
	}).ParseFS(templateFS, "templates/*.html")
	if err != nil {
		return nil, fmt.Errorf("解析模板: %w", err)
	}
	s := &Server{svc: svc, tmpl: tmpl, mux: http.NewServeMux()}
	s.routes()
	return s, nil
}

// Handler 返回带访问日志中间件的 HTTP Handler。
func (s *Server) Handler() http.Handler {
	return s.logRequests(s.mux)
}

func (s *Server) routes() {
	s.mux.HandleFunc("GET /api/health", s.handleHealth)
	s.mux.HandleFunc("GET /api/catalog", s.handleCatalog)
	s.mux.HandleFunc("GET /api/batches", s.handleListBatches)
	s.mux.HandleFunc("POST /api/batches", s.handleCreateBatchAPI)
	s.mux.HandleFunc("GET /api/batches/{id}", s.handleGetBatch)
	s.mux.HandleFunc("POST /api/batches/{id}/review", s.handleReviewAPI)
	s.mux.HandleFunc("POST /api/batches/{id}/approve-all", s.handleApproveAllAPI)
	s.mux.HandleFunc("POST /api/materials/import-path", s.handleImportPath)
	s.mux.HandleFunc("POST /api/materials", s.handleImportRaw)
	s.mux.HandleFunc("GET /api/regression", s.handleRegression)
	s.mux.HandleFunc("GET /api/quarantine", s.handleQuarantine)
	s.mux.HandleFunc("GET /api/events", s.handleEvents)

	s.mux.HandleFunc("GET /", s.handleIndexPage)
	s.mux.HandleFunc("POST /batches/generate", s.handleFormGenerate)
	s.mux.HandleFunc("GET /batches/{id}", s.handleBatchPage)
	s.mux.HandleFunc("POST /batches/{id}/samples/{sid}/review", s.handleFormReview)
	s.mux.HandleFunc("POST /batches/{id}/approve-all", s.handleFormApproveAll)
	s.mux.HandleFunc("GET /regression", s.handleRegressionPage)
	s.mux.HandleFunc("GET /quarantine", s.handleQuarantinePage)

	staticSub, err := fs.Sub(templateFS, "templates")
	if err != nil {
		panic(err)
	}
	s.mux.Handle("GET /static/", http.StripPrefix("/static/", http.FileServer(http.FS(staticSub))))
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"status":       "ok",
		"service":      "kbtestgen",
		"go_version":   runtime.Version(),
		"go_directive": "go 1.24",
		"stdlib_only":  true,
		"time":         time.Now().UTC().Format(time.RFC3339),
	})
}

func (s *Server) handleCatalog(w http.ResponseWriter, r *http.Request) {
	cat, err := s.svc.Catalog()
	if err != nil {
		writeServiceError(w, err)
		return
	}
	byKind := map[string]int{}
	for _, seed := range cat.Seeds {
		byKind[seed.Kind]++
	}
	docs := make([]map[string]any, 0, len(cat.Documents))
	for _, d := range cat.Documents {
		docs = append(docs, map[string]any{
			"id": d.ID, "title": d.Title, "topic": d.Topic,
			"version": d.Version, "permission": string(d.Perm), "sections": len(d.Sections),
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"roles":         cat.Roles.Roles,
		"topics":        cat.Topics.Topics,
		"documents":     docs,
		"seed_count":    len(cat.Seeds),
		"seeds_by_kind": byKind,
		"seed_files":    cat.SeedFiles,
	})
}

func (s *Server) handleListBatches(w http.ResponseWriter, r *http.Request) {
	batches, err := s.svc.ListBatches()
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"batches": batches})
}

func (s *Server) handleCreateBatchAPI(w http.ResponseWriter, r *http.Request) {
	var scope model.Scope
	if err := decodeJSON(r, &scope); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	batch, err := s.svc.Generate(scope)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, batch)
}

func (s *Server) handleGetBatch(w http.ResponseWriter, r *http.Request) {
	batch, err := s.svc.GetBatch(r.PathValue("id"))
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, batch)
}

type reviewRequest struct {
	SampleID string `json:"sample_id"`
	Decision string `json:"decision"`
	Reviewer string `json:"reviewer"`
	Note     string `json:"note"`
}

func (s *Server) handleReviewAPI(w http.ResponseWriter, r *http.Request) {
	var req reviewRequest
	if err := decodeJSON(r, &req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	if req.SampleID == "" {
		req.SampleID = r.PathValue("sid")
	}
	sample, err := s.svc.Review(r.PathValue("id"), req.SampleID, req.Decision, req.Reviewer, req.Note)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, sample)
}

func (s *Server) handleApproveAllAPI(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Reviewer string `json:"reviewer"`
	}
	_ = decodeJSON(r, &req)
	batch, approved, err := s.svc.ApproveAllPending(r.PathValue("id"), req.Reviewer)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"batch": batch, "approved": approved})
}

func (s *Server) handleImportPath(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Path string `json:"path"`
	}
	if err := decodeJSON(r, &req); err != nil || strings.TrimSpace(req.Path) == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "需要 {\"path\": \"...\"}"})
		return
	}
	result, err := s.svc.ImportMaterialFile(req.Path)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (s *Server) handleImportRaw(w http.ResponseWriter, r *http.Request) {
	raw, err := readBody(r)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	result, err := s.svc.ImportMaterialBytes(raw, "<api-upload>")
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (s *Server) handleRegression(w http.ResponseWriter, r *http.Request) {
	reg, err := s.svc.Regression()
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, reg)
}

func (s *Server) handleQuarantine(w http.ResponseWriter, r *http.Request) {
	records, err := s.svc.QuarantineRecords()
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"records": records})
}

func (s *Server) handleEvents(w http.ResponseWriter, r *http.Request) {
	events, err := s.svc.Events()
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"events": events})
}

type indexPageData struct {
	Batches  []model.BatchSummary
	FlashErr string
}

func (s *Server) handleIndexPage(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}
	batches, err := s.svc.ListBatches()
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	s.render(w, "index.html", http.StatusOK, indexPageData{
		Batches:  batches,
		FlashErr: r.URL.Query().Get("err"),
	})
}

type batchPageData struct {
	Batch    *model.Batch
	FlashOK  string
	FlashErr string
	Reviewer string
}

func (s *Server) handleBatchPage(w http.ResponseWriter, r *http.Request) {
	batch, err := s.svc.GetBatch(r.PathValue("id"))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	q := r.URL.Query()
	s.render(w, "batch.html", http.StatusOK, batchPageData{
		Batch:    batch,
		FlashOK:  q.Get("msg"),
		FlashErr: q.Get("err"),
		Reviewer: "人工审核员",
	})
}

func (s *Server) handleFormReview(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Redirect(w, r, "/batches/"+r.PathValue("id")+"?err="+urlQuery("表单解析失败"), http.StatusSeeOther)
		return
	}
	batchID := r.PathValue("id")
	sampleID := r.FormValue("sample_id")
	if sampleID == "" {
		sampleID = r.PathValue("sid")
	}
	_, err := s.svc.Review(batchID, sampleID, r.FormValue("decision"), r.FormValue("reviewer"), r.FormValue("note"))
	if err != nil {
		http.Redirect(w, r, "/batches/"+batchID+"?err="+urlQuery(err.Error()), http.StatusSeeOther)
		return
	}
	http.Redirect(w, r, "/batches/"+batchID+"?msg="+urlQuery("已提交审核决策，回归集已同步更新"), http.StatusSeeOther)
}

func (s *Server) handleFormApproveAll(w http.ResponseWriter, r *http.Request) {
	_ = r.ParseForm()
	batchID := r.PathValue("id")
	_, approved, err := s.svc.ApproveAllPending(batchID, r.FormValue("reviewer"))
	if err != nil {
		http.Redirect(w, r, "/batches/"+batchID+"?err="+urlQuery(err.Error()), http.StatusSeeOther)
		return
	}
	http.Redirect(w, r, "/batches/"+batchID+"?msg="+urlQuery(fmt.Sprintf("已批准 %d 条待审样本进入回归集", approved)), http.StatusSeeOther)
}

func (s *Server) handleFormGenerate(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Redirect(w, r, "/?err="+urlQuery("表单解析失败"), http.StatusSeeOther)
		return
	}
	scope := model.Scope{
		Name:        strings.TrimSpace(r.FormValue("name")),
		Topics:      splitCSV(r.FormValue("topics")),
		MaterialIDs: splitCSV(r.FormValue("material_id")),
		Kinds:       r.Form["kind"],
	}
	batch, err := s.svc.Generate(scope)
	if err != nil {
		http.Redirect(w, r, "/?err="+urlQuery(err.Error()), http.StatusSeeOther)
		return
	}
	http.Redirect(w, r, "/batches/"+batch.ID+"?msg="+urlQuery("批次已生成，请在审核页逐条人工审核"), http.StatusSeeOther)
}

func (s *Server) handleRegressionPage(w http.ResponseWriter, r *http.Request) {
	reg, err := s.svc.Regression()
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	s.render(w, "regression.html", http.StatusOK, struct{ Set *model.RegressionSet }{Set: reg})
}

func (s *Server) handleQuarantinePage(w http.ResponseWriter, r *http.Request) {
	records, err := s.svc.QuarantineRecords()
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	s.render(w, "quarantine.html", http.StatusOK, struct{ Records []model.QuarantineRecord }{Records: records})
}

func (s *Server) render(w http.ResponseWriter, name string, status int, data any) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	if err := s.tmpl.ExecuteTemplate(w, name, data); err != nil {
		log.Printf("渲染模板 %s 失败: %v", name, err)
	}
}

func (s *Server) logRequests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(rec, r)
		log.Printf("%s %s -> %d (%s)", r.Method, r.URL.RequestURI(), rec.status, time.Since(start).Round(time.Millisecond))
	})
}

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (r *statusRecorder) WriteHeader(code int) {
	r.status = code
	r.ResponseWriter.WriteHeader(code)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	_ = enc.Encode(v)
}

func decodeJSON(r *http.Request, v any) error {
	body, err := readBody(r)
	if err != nil {
		return err
	}
	if len(strings.TrimSpace(string(body))) == 0 {
		return errors.New("请求体为空")
	}
	if err := json.Unmarshal(body, v); err != nil {
		return fmt.Errorf("JSON 解析失败: %w", err)
	}
	return nil
}

func readBody(r *http.Request) ([]byte, error) {
	defer r.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(r.Body, 8<<20))
	if err != nil {
		return nil, err
	}
	return raw, nil
}

func writeServiceError(w http.ResponseWriter, err error) {
	status := http.StatusInternalServerError
	switch {
	case errors.Is(err, service.ErrBatchNotFound), errors.Is(err, service.ErrSampleNotFound):
		status = http.StatusNotFound
	case errors.Is(err, service.ErrQuarantined):
		status = http.StatusConflict
	case errors.Is(err, service.ErrBadDecision):
		status = http.StatusBadRequest
	}
	writeJSON(w, status, map[string]string{"error": err.Error()})
}

func splitCSV(s string) []string {
	var out []string
	for _, part := range strings.Split(s, ",") {
		part = strings.TrimSpace(part)
		if part != "" {
			out = append(out, part)
		}
	}
	return out
}

func urlQuery(s string) string {
	return url.QueryEscape(s)
}

func jsonPretty(v any) string {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return ""
	}
	return string(b)
}

func kindLabel(k string) string {
	switch k {
	case model.KindAnswerable:
		return "应能回答"
	case model.KindRefuse:
		return "应明确拒答"
	default:
		return k
	}
}

func statusLabel(s string) string {
	switch s {
	case model.StatusPending:
		return "待人工审核"
	case model.StatusApproved:
		return "已批准·回归集"
	case model.StatusRejected:
		return "已驳回"
	case model.StatusQuarantined:
		return "已隔离"
	default:
		return s
	}
}

func reasonLabel(r string) string {
	switch r {
	case model.ReasonDuplicate:
		return "重复样本"
	case model.ReasonAnswerLeak:
		return "答案泄露"
	case model.ReasonInvalidSeed:
		return "种子/证据无效"
	case model.RefusePermission:
		return "权限不足拒答"
	case model.RefuseVersion:
		return "版本不可用拒答"
	case model.RefuseTopic:
		return "主题超范围拒答"
	default:
		return r
	}
}

func permLabel(v any) string {
	p := fmt.Sprint(v)
	switch p {
	case string(model.PermPublic):
		return "public"
	case string(model.PermInternal):
		return "internal"
	case string(model.PermConfidential):
		return "confidential"
	default:
		return p
	}
}

func evidenceTypeLabel(t string) string {
	switch t {
	case model.EvidenceDocument:
		return "文档段落证据"
	case model.EvidenceACL:
		return "权限策略证据"
	case model.EvidenceVersions:
		return "版本目录证据"
	case model.EvidenceTopics:
		return "主题目录证据"
	default:
		return t
	}
}
