package server

import (
	"embed"
	"encoding/json"
	"io/fs"
	"net/http"

	"multilingual-review/internal/review"
)

//go:embed static
var staticFS embed.FS

type Server struct {
	Engine *review.Engine
	Store  *review.Store
	Mux    *http.ServeMux
}

func New(engine *review.Engine, store *review.Store) *Server {
	s := &Server{Engine: engine, Store: store, Mux: http.NewServeMux()}
	s.routes()
	return s
}

func (s *Server) routes() {
	s.Mux.HandleFunc("GET /api/samples", s.getSamples)
	s.Mux.HandleFunc("GET /api/glossary", s.getGlossary)
	s.Mux.HandleFunc("GET /api/candidate", s.getCandidate)
	s.Mux.HandleFunc("POST /api/reviews", s.runReview)
	s.Mux.HandleFunc("GET /api/reviews", s.listReviews)
	s.Mux.HandleFunc("GET /api/reviews/{id}", s.getReview)
	s.Mux.HandleFunc("POST /api/reviews/{id}/manifest", s.buildManifest)
	s.Mux.HandleFunc("GET /api/manifests", s.listManifests)
	s.Mux.HandleFunc("GET /api/manifests/{id}", s.getManifest)
	s.Mux.HandleFunc("POST /api/manifests/{id}/rollback", s.rollback)

	sub, err := fs.Sub(staticFS, "static")
	if err != nil {
		panic(err)
	}
	s.Mux.Handle("GET /", http.FileServer(http.FS(sub)))
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func writeError(w http.ResponseWriter, status int, err error) {
	writeJSON(w, status, map[string]string{"error": err.Error()})
}

func decode(r *http.Request, dst any) error {
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	return dec.Decode(dst)
}

func (s *Server) getSamples(w http.ResponseWriter, r *http.Request) {
	samples, err := s.Store.LoadSamples()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, samples)
}

func (s *Server) getGlossary(w http.ResponseWriter, r *http.Request) {
	entries, err := s.Store.LoadGlossary()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, entries)
}

func (s *Server) getCandidate(w http.ResponseWriter, r *http.Request) {
	c, err := s.Store.LoadCandidate()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, c)
}

func (s *Server) listReviews(w http.ResponseWriter, r *http.Request) {
	reports, err := s.Store.ListReports()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, reports)
}

func (s *Server) getReview(w http.ResponseWriter, r *http.Request) {
	report, err := s.Store.LoadReport(r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusNotFound, err)
		return
	}
	writeJSON(w, http.StatusOK, report)
}

func (s *Server) runReview(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Candidate  *review.Candidate  `json:"candidate"`
		Thresholds *review.Thresholds `json:"thresholds"`
	}
	if err := decode(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	candidate, err := s.resolveCandidate(req.Candidate)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	thr := s.Engine.DefaultThr
	if req.Thresholds != nil {
		thr = *req.Thresholds
	}
	report, err := s.Engine.Run(candidate, thr)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusCreated, report)
}

func (s *Server) resolveCandidate(override *review.Candidate) (review.Candidate, error) {
	if override != nil {
		if override.Version == "" || len(override.Configs) == 0 {
			return review.Candidate{}, errInvalidCandidate
		}
		return *override, nil
	}
	return s.Store.LoadCandidate()
}

func (s *Server) buildManifest(w http.ResponseWriter, r *http.Request) {
	manifest, err := s.Engine.BuildManifest(r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, err)
		return
	}
	writeJSON(w, http.StatusCreated, manifest)
}

func (s *Server) listManifests(w http.ResponseWriter, r *http.Request) {
	manifests, err := s.Store.ListManifests()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, manifests)
}

func (s *Server) getManifest(w http.ResponseWriter, r *http.Request) {
	manifest, err := s.Store.LoadManifest(r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusNotFound, err)
		return
	}
	writeJSON(w, http.StatusOK, manifest)
}

func (s *Server) rollback(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Locale string `json:"locale"`
	}
	if err := decode(r, &req); err != nil || req.Locale == "" {
		writeError(w, http.StatusBadRequest, errInvalidLocale)
		return
	}
	manifest, err := s.Engine.RollbackLanguage(r.PathValue("id"), req.Locale)
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, err)
		return
	}
	writeJSON(w, http.StatusCreated, manifest)
}
