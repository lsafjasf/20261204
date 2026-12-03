package web

import (
	"embed"
	"fmt"
	"html/template"
	"net/http"
	"time"

	"impacttrace/internal/app"
)

//go:embed templates/*.html
var templateFiles embed.FS

type Server struct {
	svc       *app.Service
	templates *template.Template
}

func New(svc *app.Service) (*Server, error) {
	tpl, err := template.New("").Funcs(template.FuncMap{
		"fmtTime": fmtTime,
	}).ParseFS(templateFiles, "templates/*.html")
	if err != nil {
		return nil, fmt.Errorf("parse templates: %w", err)
	}
	return &Server{svc: svc, templates: tpl}, nil
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", s.indexPage)
	mux.HandleFunc("GET /answers/{id}", s.answerPage)
	mux.HandleFunc("GET /answers/{id}/regenerate", s.regeneratePage)
	mux.HandleFunc("POST /answers/{id}/regenerate", s.regenerateAnswer)
	mux.HandleFunc("GET /cleanup", s.cleanupPage)
	mux.HandleFunc("POST /cleanup/start", s.cleanupStartPage)
	mux.HandleFunc("POST /cleanup/jobs/{id}/resume", s.cleanupResumePage)
	mux.HandleFunc("POST /cleanup/jobs/{id}/restore", s.cleanupRestorePage)
	mux.HandleFunc("POST /cleanup/queries/start", s.startQueryPage)
	mux.HandleFunc("POST /cleanup/queries/{id}/finish", s.finishQueryPage)

	mux.HandleFunc("GET /api/state", s.apiState)
	mux.HandleFunc("GET /api/answers/{id}", s.apiAnswer)
	mux.HandleFunc("POST /api/documents/{id}/delete", s.apiDeleteDocument)
	mux.HandleFunc("DELETE /api/documents/{id}", s.apiDeleteDocument)
	mux.HandleFunc("POST /api/documents/{id}/replace", s.apiReplaceDocument)
	mux.HandleFunc("PUT /api/documents/{id}", s.apiReplaceDocument)
	mux.HandleFunc("POST /api/answers/{id}/regenerate", s.apiRegenerateAnswer)
	mux.HandleFunc("POST /api/queries", s.apiStartQuery)
	mux.HandleFunc("POST /api/queries/{id}/finish", s.apiFinishQuery)
	mux.HandleFunc("POST /api/cleanup", s.apiStartCleanup)
	mux.HandleFunc("POST /api/cleanup/{id}/resume", s.apiResumeCleanup)
	mux.HandleFunc("POST /api/cleanup/{id}/restore", s.apiRestoreCleanup)
	return mux
}

func fmtTime(value any) string {
	switch v := value.(type) {
	case time.Time:
		if v.IsZero() {
			return "-"
		}
		return v.Local().Format("2006-01-02 15:04:05")
	case *time.Time:
		if v == nil {
			return "-"
		}
		return v.Local().Format("2006-01-02 15:04:05")
	default:
		return "-"
	}
}
