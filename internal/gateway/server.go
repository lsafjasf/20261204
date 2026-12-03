package gateway

import (
	"encoding/json"
	"log"
	"net/http"
	"strings"

	"github.com/lsafjasf/20261204/contractgate/internal/compat"
	"github.com/lsafjasf/20261204/contractgate/internal/contract"
	"github.com/lsafjasf/20261204/contractgate/internal/report"
)

// Server is the stdlib net/http migration console and validation gateway.
type Server struct {
	Reg      *Registry
	Report   *compat.Report
	PageData func() report.PageData
	mux      *http.ServeMux
}

// NewServer wires all routes.
func NewServer(reg *Registry, rep *compat.Report) *Server {
	s := &Server{Reg: reg, Report: rep, mux: http.NewServeMux()}
	s.mux.HandleFunc("GET /healthz", s.handleHealth)
	s.mux.HandleFunc("GET /api/contracts", s.handleContracts)
	s.mux.HandleFunc("GET /api/report", s.handleReport)
	s.mux.HandleFunc("POST /api/validate", s.handleValidate)
	s.mux.HandleFunc("POST /api/cutover", s.handleCutover)
	s.mux.HandleFunc("POST /api/rollback", s.handleRollback)
	s.mux.HandleFunc("GET /migration", s.handlePage)
	s.mux.HandleFunc("GET /", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/migration", http.StatusSeeOther)
	})
	return s
}

// Handler returns the HTTP handler.
func (s *Server) Handler() http.Handler { return s.mux }

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "active_contract": s.Reg.Active()})
}

func (s *Server) handleContracts(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"active":    s.Reg.Active(),
		"versions":  []string{V1, V2},
		"old_coord": s.Report.OldContract,
		"new_coord": s.Report.NewContract,
	})
}

func (s *Server) handleReport(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.Report)
}

type validateRequest struct {
	Contract string          `json:"contract"`
	Document json.RawMessage `json:"document"`
}

func (s *Server) handleValidate(w http.ResponseWriter, r *http.Request) {
	var req validateRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	version := normalizeVersion(req.Contract)
	c, err := s.Reg.Binding(version)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	failures, err := contract.ValidateDocument(req.Document, c)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"contract": version, "valid": len(failures) == 0, "failures": failures,
	})
}

func (s *Server) handleCutover(w http.ResponseWriter, r *http.Request) {
	if err := s.Reg.SetActive(V2); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	log.Printf("cutover: active contract -> %s", V2)
	writeJSON(w, http.StatusOK, map[string]any{"active": s.Reg.Active(), "action": "cutover"})
}

func (s *Server) handleRollback(w http.ResponseWriter, r *http.Request) {
	if err := s.Reg.SetActive(V1); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	log.Printf("rollback: active contract -> %s", V1)
	writeJSON(w, http.StatusOK, map[string]any{"active": s.Reg.Active(), "action": "rollback"})
}

func (s *Server) handlePage(w http.ResponseWriter, r *http.Request) {
	data := report.PageData{
		Title: "契约迁移页（live）", Toolchain: s.Report.Toolchain,
		ActiveNow: s.Reg.Active(), Report: s.Report,
	}
	if s.PageData != nil {
		data = s.PageData()
	}
	html, err := report.RenderHTML(data)
	if err != nil {
		http.Error(w, "render page: "+err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(html)
}

func normalizeVersion(v string) string {
	v = strings.TrimSpace(v)
	switch strings.ToLower(v) {
	case "", "v1", "1", "1.0", "1.0.0":
		return V1
	case "v2", "2", "2.0", "2.0.0":
		return V2
	default:
		return v
	}
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	_ = enc.Encode(v)
}
