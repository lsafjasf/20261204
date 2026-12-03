package sessionmigrate

import (
	"bytes"
	"embed"
	"encoding/json"
	"errors"
	"html/template"
	"log"
	"net/http"
	"os"
	"time"
)

//go:embed templates/index.html
var templateFS embed.FS

// Server exposes the recovery console page and JSON recovery API.
type Server struct {
	svc  *Service
	tmpl *template.Template
}

type statusWriter struct {
	http.ResponseWriter
	status int
}

func (w *statusWriter) WriteHeader(code int) {
	w.status = code
	w.ResponseWriter.WriteHeader(code)
}

// VerdictRow flattens a verdict with its owning record for the console table.
type VerdictRow struct {
	MigrationID string
	SessionID   string
	Verdict     Verdict
}

// NewServer parses the embedded recovery page template.
func NewServer(svc *Service) (*Server, error) {
	funcs := template.FuncMap{
		"badgeClass":    badgeClass,
		"decisionClass": decisionClass,
		"statusLabel":   statusLabel,
		"rbStatusLabel": rbStatusLabel,
		"newestRecords": newestRecords,
		"verdictRows":   verdictRows,
		"graphRecords":  graphRecords,
		"short": func(s string) string {
			if len(s) >= 12 {
				return s[:12]
			}
			return s
		},
	}
	tmpl, err := template.New("index.html").Funcs(funcs).ParseFS(templateFS, "templates/index.html")
	if err != nil {
		return nil, err
	}
	return &Server{svc: svc, tmpl: tmpl}, nil
}

func badgeClass(status string) string {
	switch status {
	case StatusSucceeded, StageOK, RollbackRestored:
		return "ok"
	case StatusRolledBack:
		return "bad"
	case StatusAlreadyMigrated:
		return "warn"
	case StageError:
		return "bad"
	case RollbackRetained:
		return "info"
	default:
		return "muted"
	}
}

func statusLabel(status string) string {
	switch status {
	case StatusSucceeded:
		return "迁移成功"
	case StatusRolledBack:
		return "已回退"
	case StatusAlreadyMigrated:
		return "已是 v2"
	case StageOK:
		return "完成"
	case StageError:
		return "失败"
	case RollbackRestored:
		return "已恢复"
	case RollbackRetained:
		return "保留中"
	default:
		return status
	}
}

func rbStatusLabel(status string) string {
	switch status {
	case RollbackRetained:
		return "保留中"
	case RollbackRestored:
		return "已恢复"
	case RollbackRolledBack:
		return "已自动回退"
	default:
		return statusLabel(status)
	}
}

func decisionClass(decision string) string {
	switch decision {
	case DecisionMap:
		return "ok"
	case DecisionPreserve:
		return "info"
	case DecisionDropLegacy:
		return "warn"
	case DecisionDrop:
		return "muted"
	case DecisionBlock:
		return "bad"
	default:
		return "muted"
	}
}

func newestRecords(records []*Record) []*Record {
	out := make([]*Record, len(records))
	copy(out, records)
	for i := 0; i < len(out); i++ {
		for j := i + 1; j < len(out); j++ {
			if out[j].StartedAt > out[i].StartedAt {
				out[i], out[j] = out[j], out[i]
			}
		}
	}
	return out
}

func verdictRows(report *Report) []VerdictRow {
	var rows []VerdictRow
	for _, r := range newestRecords(report.State.Records) {
		for _, v := range r.Verdicts {
			rows = append(rows, VerdictRow{MigrationID: r.MigrationID, SessionID: r.SessionID, Verdict: v})
		}
	}
	return rows
}

func graphRecords(report *Report) []*Record {
	var out []*Record
	for _, r := range newestRecords(report.State.Records) {
		if r.Graph != nil {
			out = append(out, r)
		}
	}
	return out
}

// Handler builds the routed HTTP handler with request logging.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", s.handleHealth)
	mux.HandleFunc("GET /", s.handlePage)
	mux.HandleFunc("GET /api/", s.handleAPINotFound)
	mux.HandleFunc("GET /api/recovery", s.handleRecovery)
	mux.HandleFunc("GET /api/sessions", s.handleSessions)
	mux.HandleFunc("GET /api/sessions/{id}", s.handleSession)
	mux.HandleFunc("GET /api/sessions/{id}/legacy", s.handleSessionLegacy)
	mux.HandleFunc("GET /api/migrations", s.handleMigrations)
	mux.HandleFunc("GET /api/migrations/{id}", s.handleMigration)
	mux.HandleFunc("GET /api/snapshots", s.handleSnapshots)
	mux.HandleFunc("POST /api/migrate", s.handleMigrate)
	mux.HandleFunc("POST /api/rollback", s.handleRollback)
	return s.logging(mux)
}

func (s *Server) logging(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		sw := &statusWriter{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(sw, r)
		log.Printf("%s %s -> %d (%s)", r.Method, r.URL.RequestURI(), sw.status, time.Since(start).Round(time.Millisecond))
	})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	enc.SetEscapeHTML(false)
	_ = enc.Encode(v)
}

func writeAPIError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

func isNotFound(err error) bool {
	return errors.Is(err, os.ErrNotExist)
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"status": "ok", "service": "sessionmigrate", "judge": JudgeName,
		"toolchain": Toolchain(), "time": s.svc.now().UTC().Format(time.RFC3339Nano),
	})
}

func (s *Server) handleRecovery(w http.ResponseWriter, r *http.Request) {
	report, err := s.svc.BuildReport()
	if err != nil {
		writeAPIError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, report)
}

func (s *Server) handlePage(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		writeAPIError(w, http.StatusNotFound, "not found")
		return
	}
	report, err := s.svc.BuildReport()
	if err != nil {
		writeAPIError(w, http.StatusInternalServerError, err.Error())
		return
	}
	var buf bytes.Buffer
	if err := s.tmpl.ExecuteTemplate(&buf, "index.html", report); err != nil {
		log.Printf("render recovery page: %v", err)
		writeAPIError(w, http.StatusInternalServerError, "render page failed")
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(buf.Bytes())
}

func (s *Server) handleAPINotFound(w http.ResponseWriter, r *http.Request) {
	writeAPIError(w, http.StatusNotFound, "unknown api route: "+r.URL.Path)
}

func (s *Server) handleSessions(w http.ResponseWriter, r *http.Request) {
	report, err := s.svc.BuildReport()
	if err != nil {
		writeAPIError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, report.State.Sessions)
}

func (s *Server) handleSession(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	data, err := s.svc.Store.ReadBytes("sessions/" + id + ".json")
	if err != nil {
		if isNotFound(err) {
			writeAPIError(w, http.StatusNotFound, "session not found: "+id)
			return
		}
		writeAPIError(w, http.StatusInternalServerError, err.Error())
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_, _ = w.Write(data)
}

func (s *Server) handleSessionLegacy(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	data, err := s.svc.Store.ReadBytes("legacy/" + id + ".v1.json")
	if err != nil {
		if isNotFound(err) {
			writeAPIError(w, http.StatusNotFound, "no strict v1 legacy projection for session: "+id)
			return
		}
		writeAPIError(w, http.StatusInternalServerError, err.Error())
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_, _ = w.Write(data)
}

func (s *Server) handleMigrations(w http.ResponseWriter, r *http.Request) {
	records, err := s.svc.Store.LoadRecords()
	if err != nil {
		writeAPIError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, records)
}

func (s *Server) handleMigration(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var rec Record
	if err := s.svc.Store.ReadJSON("migrations/"+id+".json", &rec); err != nil {
		if isNotFound(err) {
			writeAPIError(w, http.StatusNotFound, "migration not found: "+id)
			return
		}
		writeAPIError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, &rec)
}

func (s *Server) handleSnapshots(w http.ResponseWriter, r *http.Request) {
	metas, err := s.svc.Store.SnapshotMetas()
	if err != nil {
		writeAPIError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, metas)
}

type migrateRequest struct {
	SessionID string `json:"session_id"`
	Trigger   string `json:"trigger"`
}

func (s *Server) handleMigrate(w http.ResponseWriter, r *http.Request) {
	var req migrateRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
		writeAPIError(w, http.StatusBadRequest, "invalid JSON body: "+err.Error())
		return
	}
	if req.SessionID == "" {
		writeAPIError(w, http.StatusBadRequest, "session_id is required")
		return
	}
	if req.Trigger == "" {
		req.Trigger = "api"
	}
	rec, err := s.svc.MigrateSession(req.SessionID, req.Trigger)
	if err != nil {
		if isNotFound(err) {
			writeAPIError(w, http.StatusNotFound, err.Error())
			return
		}
		writeAPIError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, rec)
}

type rollbackRequest struct {
	MigrationID string `json:"migration_id"`
	Reason      string `json:"reason"`
}

func (s *Server) handleRollback(w http.ResponseWriter, r *http.Request) {
	var req rollbackRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
		writeAPIError(w, http.StatusBadRequest, "invalid JSON body: "+err.Error())
		return
	}
	if req.MigrationID == "" {
		writeAPIError(w, http.StatusBadRequest, "migration_id is required")
		return
	}
	if req.Reason == "" {
		req.Reason = "恢复页手动回退"
	}
	rec, err := s.svc.Rollback(req.MigrationID, req.Reason)
	if err != nil {
		if isNotFound(err) {
			writeAPIError(w, http.StatusNotFound, err.Error())
			return
		}
		writeAPIError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, rec)
}

// ListenAndServe starts the recovery console HTTP server.
func (s *Server) ListenAndServe(addr string) error {
	httpServer := &http.Server{
		Addr:              addr,
		Handler:           s.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
	}
	log.Printf("sessionmigrate recovery console listening on http://%s (page: /)", addr)
	return httpServer.ListenAndServe()
}
