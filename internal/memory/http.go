package memory

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"strings"
	"time"

	"memorymigrate/internal/memory/web"
)

// Server is the HTTP front door for the memory service. Every page action
// goes through these JSON endpoints ("迁移页由接口完成").
type Server struct {
	svc *Service
	mux *http.ServeMux
}

// NewServer registers all routes on a Go 1.22+ method-pattern mux.
func NewServer(svc *Service) *Server {
	s := &Server{svc: svc, mux: http.NewServeMux()}
	m := s.mux

	m.HandleFunc("GET /", s.handleIndex)
	m.HandleFunc("GET /migrate", s.handleMigratePage)
	m.HandleFunc("GET /api/health", s.handleHealth)

	m.HandleFunc("GET /api/legacy/sessions", s.handleLegacySessions)
	m.HandleFunc("GET /api/legacy/sessions/{id}/memories", s.handleLegacySessionMemories)

	m.HandleFunc("POST /api/migrations/preview", s.handlePreview)
	m.HandleFunc("POST /api/migrations", s.handleRunMigration)
	m.HandleFunc("GET /api/migrations", s.handleListRuns)
	m.HandleFunc("GET /api/migrations/{id}", s.handleGetRun)
	m.HandleFunc("POST /api/migrations/{id}/conflicts/{cid}/resolve", s.handleResolveConflict)
	m.HandleFunc("POST /api/migrations/{id}/rollback", s.handleRollback)

	m.HandleFunc("GET /api/archive-files", s.handleArchiveFiles)

	m.HandleFunc("GET /api/memories", s.handleListMemories)
	m.HandleFunc("GET /api/memories/export", s.handleExport)
	m.HandleFunc("POST /api/memories/import", s.handleImport)
	m.HandleFunc("GET /api/memories/{id}", s.handleGetMemory)
	m.HandleFunc("DELETE /api/memories/{id}", s.handleDeleteMemory)

	m.HandleFunc("GET /api/tombstones", s.handleTombstones)
	return s
}

// Handler returns the routed http.Handler (with logging middleware).
func (s *Server) Handler() http.Handler { return s.logging(s.mux) }

// ListenAndServe starts the HTTP server on addr.
func (s *Server) ListenAndServe(addr string) error {
	srv := &http.Server{
		Addr:              addr,
		Handler:           s.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
	}
	log.Printf("memory service listening on http://%s", addr)
	return srv.ListenAndServe()
}

func (s *Server) logging(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rw := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(rw, r)
		log.Printf("%s %s -> %d (%s)", r.Method, r.URL.RequestURI(), rw.status, time.Since(start).Round(time.Millisecond))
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
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, err error) {
	status := http.StatusInternalServerError
	switch {
	case errors.Is(err, ErrNotFound):
		status = http.StatusNotFound
	case errors.Is(err, ErrBadPackage), errors.Is(err, ErrValidation):
		status = http.StatusBadRequest
	case errors.Is(err, ErrRunRolledBack), errors.Is(err, ErrConflictResolved):
		status = http.StatusConflict
	}
	writeJSON(w, status, map[string]string{"error": err.Error()})
}

func decodeBody(r *http.Request, dst any) error {
	body := http.MaxBytesReader(nil, r.Body, 64<<20)
	defer body.Close()
	dec := json.NewDecoder(body)
	if err := dec.Decode(dst); err != nil {
		return errors.Join(ErrBadPackage, err)
	}
	return nil
}

func (s *Server) page(name string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		raw, err := web.ReadFile(name)
		if err != nil {
			http.Error(w, "page not embedded", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write(raw)
	}
}

func (s *Server) handleIndex(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}
	s.page("index.html")(w, r)
}

func (s *Server) handleMigratePage(w http.ResponseWriter, r *http.Request) {
	s.page("migrate.html")(w, r)
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.svc.Health())
}

func (s *Server) handleLegacySessions(w http.ResponseWriter, r *http.Request) {
	snap, err := s.svc.Legacy().Load()
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"snapshot_id": snap.SnapshotID,
		"source":      snap.Source,
		"version":     snap.Version,
		"taken_at":    snap.TakenAt,
		"sessions":    s.svc.Legacy().SessionViews(snap),
	})
}

func (s *Server) handleLegacySessionMemories(w http.ResponseWriter, r *http.Request) {
	sessionID := r.PathValue("id")
	snap, err := s.svc.Legacy().Load()
	if err != nil {
		writeError(w, err)
		return
	}
	records := s.svc.Legacy().RecordsForSession(snap, sessionID)
	if records == nil {
		records = []LegacyMemory{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"session_id": sessionID, "records": records})
}

func (s *Server) handlePreview(w http.ResponseWriter, r *http.Request) {
	preview, err := s.svc.PlanMigration()
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, preview)
}

func (s *Server) handleRunMigration(w http.ResponseWriter, r *http.Request) {
	run, err := s.svc.RunMigration()
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, run)
}

func (s *Server) handleListRuns(w http.ResponseWriter, r *http.Request) {
	runs, err := s.svc.ListRuns()
	if err != nil {
		writeError(w, err)
		return
	}
	if runs == nil {
		runs = []MigrationRun{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"runs": runs})
}

func (s *Server) handleGetRun(w http.ResponseWriter, r *http.Request) {
	run, err := s.svc.GetRun(r.PathValue("id"))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, run)
}

type resolveRequest struct {
	Decision string `json:"decision"`
	Value    any    `json:"value"`
	Note     string `json:"note"`
}

func (s *Server) handleResolveConflict(w http.ResponseWriter, r *http.Request) {
	var req resolveRequest
	if err := decodeBody(r, &req); err != nil {
		writeError(w, err)
		return
	}
	run, err := s.svc.ResolveConflict(r.PathValue("id"), r.PathValue("cid"), req.Decision, req.Value, req.Note)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, run)
}

func (s *Server) handleRollback(w http.ResponseWriter, r *http.Request) {
	run, err := s.svc.RollbackRun(r.PathValue("id"))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, run)
}

func (s *Server) handleArchiveFiles(w http.ResponseWriter, r *http.Request) {
	files, err := s.svc.ArchiveFiles()
	if err != nil {
		writeError(w, err)
		return
	}
	if files == nil {
		files = []ArchiveFile{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"files": files})
}

func (s *Server) handleListMemories(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	memories := s.svc.ListMemories(q.Get("scope_type"), q.Get("scope_id"))
	writeJSON(w, http.StatusOK, map[string]any{"memories": memories, "total": len(memories)})
}

func (s *Server) handleGetMemory(w http.ResponseWriter, r *http.Request) {
	mem, err := s.svc.GetMemory(r.PathValue("id"))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, mem)
}

func (s *Server) handleDeleteMemory(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Reason string `json:"reason"`
		Source string `json:"source"`
	}
	// Body is optional for DELETE.
	if r.ContentLength != 0 {
		if err := decodeBody(r, &body); err != nil && !errors.Is(err, io.EOF) {
			writeError(w, err)
			return
		}
	}
	tomb, err := s.svc.DeleteMemory(r.PathValue("id"), body.Reason, body.Source)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"deleted": true, "tombstone": tomb})
}

func (s *Server) handleTombstones(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"tombstones": s.svc.Tombstones()})
}

func (s *Server) handleExport(w http.ResponseWriter, r *http.Request) {
	pkg, file, err := s.svc.Export()
	if err != nil {
		writeError(w, err)
		return
	}
	w.Header().Set("Content-Disposition", `attachment; filename="`+pkg.ExportID+`.json"`)
	w.Header().Set("X-Archive-File", file)
	// The response body is the package itself so the console can
	// download/import it directly.
	writeJSON(w, http.StatusOK, pkg)
}

func (s *Server) handleImport(w http.ResponseWriter, r *http.Request) {
	raw, err := readImportBody(r)
	if err != nil {
		writeError(w, err)
		return
	}
	pkg, err := ParseExportPackage(raw)
	if err != nil {
		writeError(w, err)
		return
	}
	report, err := s.svc.ImportPackage(pkg)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, report)
}

// readImportBody accepts a raw JSON body or a multipart upload with field
// "file".
func readImportBody(r *http.Request) ([]byte, error) {
	ct := r.Header.Get("Content-Type")
	if strings.HasPrefix(ct, "multipart/form-data") {
		if err := r.ParseMultipartForm(32 << 20); err != nil {
			return nil, fmtBadPackage("multipart parse: %v", err)
		}
		file, _, err := r.FormFile("file")
		if err != nil {
			return nil, fmtBadPackage("missing multipart field file: %v", err)
		}
		defer file.Close()
		raw, err := io.ReadAll(io.LimitReader(file, 64<<20))
		if err != nil {
			return nil, err
		}
		return raw, nil
	}
	body := http.MaxBytesReader(nil, r.Body, 64<<20)
	defer body.Close()
	raw, err := io.ReadAll(body)
	if err != nil {
		return nil, err
	}
	return raw, nil
}

func fmtBadPackage(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrBadPackage, fmt.Sprintf(format, args...))
}
