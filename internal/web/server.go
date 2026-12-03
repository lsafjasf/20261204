// Package web 提供附件引用撤销的引用页与 JSON API，全部基于 Go 1.24 标准库
// （net/http 方法模式路由、html/template、embed、encoding/json）。
package web

import (
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"log"
	"net/http"
	"time"

	"attachrevoke/internal/revoke"
)

//go:embed templates/*.html
var templateFS embed.FS

// Server 是引用页与 JSON API 的 HTTP 层，只依赖 revoke.Service。
type Server struct {
	svc  *revoke.Service
	tmpl *template.Template
}

// New 创建 HTTP 服务并解析内嵌模板。
func New(svc *revoke.Service) (*Server, error) {
	tmpl, err := template.New("").Funcs(template.FuncMap{
		"timeFmt": func(t time.Time) string {
			if t.IsZero() {
				return "-"
			}
			return t.Format("2006-01-02 15:04:05")
		},
		"timePtrFmt": func(t *time.Time) string {
			if t == nil || t.IsZero() {
				return "-"
			}
			return t.Format("2006-01-02 15:04:05")
		},
		"layerLabel":  revoke.LayerLabel,
		"stateClass":  stateClass,
		"jsonCompact": jsonCompact,
		"truncate": func(s string, n int) string {
			r := []rune(s)
			if len(r) <= n {
				return s
			}
			return string(r[:n]) + "…"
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
	mux.HandleFunc("GET /references/{id}", s.referencePage)
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = w.Write([]byte("ok"))
	})

	mux.HandleFunc("GET /api/attachments", s.apiListAttachments)
	mux.HandleFunc("GET /api/attachments/{id}", s.apiAttachment)
	mux.HandleFunc("GET /api/attachments/{id}/content", s.apiContent)
	mux.HandleFunc("POST /api/attachments/{id}/revoke", s.apiRevoke)

	mux.HandleFunc("GET /api/references", s.apiReferences)
	mux.HandleFunc("POST /api/references/{id}/reauthorize", s.apiReauthorize)

	mux.HandleFunc("POST /api/tasks/{id}/finish", s.apiFinishTask)

	mux.HandleFunc("GET /api/audit", s.apiAudit)
	mux.HandleFunc("GET /api/pending-cleanups", s.apiPendingCleanups)
	mux.HandleFunc("GET /api/evidence", s.apiEvidence)
	mux.HandleFunc("GET /api/evidence/verify", s.apiEvidenceVerify)

	mux.HandleFunc("POST /attachments/{id}/revoke", s.formRevoke)
	mux.HandleFunc("POST /references/{id}/reauthorize", s.formReauthorize)
	mux.HandleFunc("POST /tasks/{id}/finish", s.formFinishTask)

	return requestLogger(mux)
}

// pageData 是引用页模板的渲染数据。
type pageData struct {
	Attachment  *revoke.Attachment
	Views       []revoke.ReferenceView
	Attachments []*revoke.Attachment
	Audit       revoke.AuditDocument
	Chain       []revoke.Event
	ChainOK     bool
	ChainErr    string
	Marker      *revoke.AuditMarker
	Flash       string
	FlashKind   string
	SelectedID  string
	Generated   time.Time
}

func (s *Server) index(w http.ResponseWriter, r *http.Request) {
	attID := r.URL.Query().Get("attachment")
	if attID == "" {
		if _, err := s.svc.GetAttachment(revoke.DemoAttachmentID); err == nil {
			attID = revoke.DemoAttachmentID
		} else if list := s.svc.ListAttachments(); len(list) > 0 {
			attID = list[0].ID
		}
	}
	s.renderReference(w, r, attID, http.StatusOK, "")
}

func (s *Server) referencePage(w http.ResponseWriter, r *http.Request) {
	attID := r.PathValue("id")
	s.renderReference(w, r, attID, http.StatusOK, "")
}

// renderReference 组装引用页数据并渲染；附件不存在时返回 404 但仍渲染页面框架。
func (s *Server) renderReference(w http.ResponseWriter, r *http.Request, attID string, status int, flash string) {
	data := pageData{
		Attachments: s.svc.ListAttachments(),
		Audit:       s.svc.AuditSnapshot(),
		Chain:       s.svc.EvidenceEvents(),
		Generated:   time.Now(),
		SelectedID:  attID,
		Flash:       flash,
		FlashKind:   "info",
	}
	if verifyErr := s.svc.VerifyEvidence(); verifyErr != nil {
		data.ChainOK = false
		data.ChainErr = verifyErr.Error()
	} else {
		data.ChainOK = true
	}
	if attID != "" {
		if att, err := s.svc.GetAttachment(attID); err == nil {
			data.Attachment = att
			data.Views = s.svc.ReferenceViews(attID)
			data.Marker = s.svc.LatestMarker(attID)
		} else {
			status = http.StatusNotFound
			if data.Flash == "" {
				data.Flash = "未找到附件 " + attID
				data.FlashKind = "error"
			}
		}
	}
	switch r.URL.Query().Get("done") {
	case "revoked":
		data.Flash = "撤销完成：该附件在回答、会话、任务中的全部引用已撤销，新访问被阻止；最小审计标识与延迟清理队列已同步 JSON。"
		data.FlashKind = "ok"
	case "reauth":
		data.Flash = "恢复授权完成：本地 mock 授权中心已生成恢复理由并记录，该条引用可凭授权只读访问。"
		data.FlashKind = "ok"
	case "cleaned":
		data.Flash = "任务已结束：延迟清理队列已推进，附件 mock 内容已删除，审计标识与证据链保留。"
		data.FlashKind = "ok"
	}
	if q := r.URL.Query().Get("error"); q != "" {
		data.Flash = q
		data.FlashKind = "error"
		status = http.StatusConflict
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	if err := s.tmpl.ExecuteTemplate(w, "index.html", data); err != nil {
		log.Printf("web: render index: %v", err)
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

// writeServiceError 把领域错误映射为 HTTP 状态码与结构化错误体。
func (s *Server) writeServiceError(w http.ResponseWriter, err error) {
	var denied *revoke.AccessDeniedError
	if errors.As(err, &denied) {
		body := map[string]any{
			"error":         err.Error(),
			"attachment_id": denied.AttachmentID,
			"audit_id":      denied.AuditID,
		}
		if denied.RefID != "" {
			body["ref_id"] = denied.RefID
		}
		switch {
		case errors.Is(err, revoke.ErrAttachmentCleaned):
			writeJSON(w, http.StatusGone, body)
		case errors.Is(err, revoke.ErrAccessRevoked):
			writeJSON(w, http.StatusForbidden, body)
		default:
			writeJSON(w, http.StatusForbidden, body)
		}
		return
	}
	switch {
	case errors.Is(err, revoke.ErrNotFound):
		writeJSON(w, http.StatusNotFound, map[string]string{"error": err.Error()})
	case errors.Is(err, revoke.ErrAlreadyRevoked), errors.Is(err, revoke.ErrNotRevoked):
		writeJSON(w, http.StatusConflict, map[string]string{"error": err.Error()})
	case errors.Is(err, revoke.ErrInvalidInput):
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
	default:
		log.Printf("web: service error: %v", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "internal error"})
	}
}

func stateClass(state revoke.RefState) string {
	switch state {
	case revoke.RefRestored:
		return "badge-ok"
	case revoke.RefRevoked:
		return "badge-bad"
	default:
		return "badge-active"
	}
}

func jsonCompact(v any) string {
	raw, err := json.Marshal(v)
	if err != nil {
		return fmt.Sprint(v)
	}
	return string(raw)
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
