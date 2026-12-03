package web

import (
	"embed"
	"encoding/json"
	"errors"
	"html/template"
	"log"
	"net/http"
	"time"

	"escalation/internal/escalation"
)

//go:embed templates/*.html
var templateFS embed.FS

// Server 是审批页与 JSON API 的 HTTP 层，只依赖 escalation.Service。
type Server struct {
	svc  *escalation.Service
	tmpl *template.Template
}

// pageData 是审批页模板的渲染数据。
type pageData struct {
	Requests  []*escalation.EscalationRequest
	Audit     escalation.AuditDocument
	Flash     string
	Counts    pageCounts
	Generated time.Time
}

type pageCounts struct {
	Pending         int
	Approved        int
	Rejected        int
	DuplicateReason int
	Revocations     int
}

// New 创建审批 HTTP 服务并解析内嵌模板。
func New(svc *escalation.Service) (*Server, error) {
	tmpl, err := template.New("").Funcs(template.FuncMap{
		"statusClass": statusClass,
		"timeFmt": func(t time.Time) string {
			if t.IsZero() {
				return "-"
			}
			return t.Format("2006-01-02 15:04:05")
		},
	}).ParseFS(templateFS, "templates/*.html")
	if err != nil {
		return nil, err
	}
	return &Server{svc: svc, tmpl: tmpl}, nil
}

// Routes 注册全部路由（Go 1.22+ 方法模式）。
func (s *Server) Routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", s.index)
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = w.Write([]byte("ok"))
	})
	mux.HandleFunc("GET /api/requests", s.apiListRequests)
	mux.HandleFunc("GET /api/audit", s.apiAudit)
	mux.HandleFunc("POST /api/requests/{id}/approve", s.apiApprove)
	mux.HandleFunc("POST /api/requests/{id}/reject", s.apiReject)
	mux.HandleFunc("POST /requests/{id}/approve", s.formApprove)
	mux.HandleFunc("POST /requests/{id}/reject", s.formReject)
	return requestLogger(mux)
}

func (s *Server) index(w http.ResponseWriter, r *http.Request) {
	requests := s.svc.List()
	data := pageData{
		Requests:  requests,
		Generated: time.Now(),
	}
	if s.svc.Audit() != nil {
		data.Audit = s.svc.Audit().Snapshot()
		data.Counts.DuplicateReason = len(data.Audit.DuplicateReasons)
		data.Counts.Revocations = len(data.Audit.Revocations)
	}
	for _, req := range requests {
		switch req.Status {
		case escalation.StatusPending:
			data.Counts.Pending++
		case escalation.StatusApproved:
			data.Counts.Approved++
		case escalation.StatusRejected:
			data.Counts.Rejected++
		}
	}
	switch r.URL.Query().Get("done") {
	case "approve":
		data.Flash = "已批准：任务级权限已由本地 mock 下发，仅对当前任务生效，任务结束自动回收。"
	case "reject":
		data.Flash = "已拒绝：该提权申请不会下发任何权限。"
	}
	s.render(w, "index.html", data)
}

func (s *Server) apiListRequests(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"requests": s.svc.List()})
}

func (s *Server) apiAudit(w http.ResponseWriter, _ *http.Request) {
	if s.svc.Audit() == nil {
		writeJSON(w, http.StatusOK, escalation.AuditDocument{})
		return
	}
	writeJSON(w, http.StatusOK, s.svc.Audit().Snapshot())
}

func (s *Server) apiApprove(w http.ResponseWriter, r *http.Request) {
	s.apiDecide(w, r, true)
}

func (s *Server) apiReject(w http.ResponseWriter, r *http.Request) {
	s.apiDecide(w, r, false)
}

func (s *Server) apiDecide(w http.ResponseWriter, r *http.Request, approved bool) {
	id := r.PathValue("id")
	var payload struct {
		DecidedBy string `json:"decided_by"`
		Note      string `json:"note"`
	}
	_ = json.NewDecoder(r.Body).Decode(&payload)
	input := escalation.DecisionInput{Approved: approved, DecidedBy: payload.DecidedBy, Note: payload.Note}
	req, err := s.decide(id, input, approved)
	if err != nil {
		s.writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, req)
}

func (s *Server) formApprove(w http.ResponseWriter, r *http.Request) {
	s.formDecide(w, r, true)
}

func (s *Server) formReject(w http.ResponseWriter, r *http.Request) {
	s.formDecide(w, r, false)
}

func (s *Server) formDecide(w http.ResponseWriter, r *http.Request, approved bool) {
	id := r.PathValue("id")
	if err := r.ParseForm(); err != nil {
		http.Error(w, "invalid form payload", http.StatusBadRequest)
		return
	}
	input := escalation.DecisionInput{
		Approved:  approved,
		DecidedBy: r.FormValue("decided_by"),
		Note:      r.FormValue("note"),
	}
	if _, err := s.decide(id, input, approved); err != nil {
		s.writeServiceError(w, err)
		return
	}
	done := "approve"
	if !approved {
		done = "reject"
	}
	http.Redirect(w, r, "/?done="+done, http.StatusSeeOther)
}

func (s *Server) decide(id string, input escalation.DecisionInput, approved bool) (*escalation.EscalationRequest, error) {
	if approved {
		return s.svc.Approve(id, input)
	}
	return s.svc.Reject(id, input)
}

func (s *Server) writeServiceError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, escalation.ErrNotFound):
		writeJSON(w, http.StatusNotFound, map[string]string{"error": err.Error()})
	case errors.Is(err, escalation.ErrNotPending):
		writeJSON(w, http.StatusConflict, map[string]string{"error": err.Error()})
	case errors.Is(err, escalation.ErrInvalidRequest):
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
	default:
		log.Printf("web: decision failed: %v", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "internal error"})
	}
}

func (s *Server) render(w http.ResponseWriter, name string, data any) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := s.tmpl.ExecuteTemplate(w, name, data); err != nil {
		log.Printf("web: render %s: %v", name, err)
	}
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	if err := enc.Encode(payload); err != nil {
		log.Printf("web: encode json: %v", err)
	}
}

func statusClass(status escalation.Status) string {
	switch status {
	case escalation.StatusApproved:
		return "badge-ok"
	case escalation.StatusRejected:
		return "badge-bad"
	case escalation.StatusPending:
		return "badge-pending"
	default:
		return "badge"
	}
}

func requestLogger(next http.Handler) http.Handler {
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
