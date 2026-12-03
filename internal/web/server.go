package web

import (
	"embed"
	"encoding/json"
	"html/template"
	"log"
	"net/http"

	"compensation/internal/saga"
)

//go:embed templates/*.html
var templateFS embed.FS

type Server struct {
	Store *saga.Store
	tmpl  *template.Template
}

type irreversibleRow struct {
	PlanID string
	Item   saga.ManualItem
}

func NewServer(store *saga.Store) (*Server, error) {
	funcs := template.FuncMap{
		"json": func(v any) (string, error) {
			b, err := json.Marshal(v)
			return string(b), err
		},
		"addOne": func(n int) int { return n + 1 },
		"statusClass": func(s saga.StepStatus) string {
			switch s {
			case saga.StatusCompleted:
				return "ok"
			case saga.StatusFailed:
				return "bad"
			case saga.StatusSkipped:
				return "skip"
			default:
				return ""
			}
		},
	}
	tmpl, err := template.New("").Funcs(funcs).ParseFS(templateFS, "templates/*.html")
	if err != nil {
		return nil, err
	}
	return &Server{Store: store, tmpl: tmpl}, nil
}

func (s *Server) Routes() *http.ServeMux {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", s.listPlans)
	mux.HandleFunc("GET /irreversible", s.listIrreversible)
	mux.HandleFunc("GET /plans/{id}", s.planDetail)
	mux.HandleFunc("GET /plans/{id}/manual", s.manualPage)
	mux.HandleFunc("POST /plans/{id}/manual/{stepID}", s.updateManual)
	mux.HandleFunc("GET /plans/{id}/json", s.planJSON)
	return mux
}

func (s *Server) render(w http.ResponseWriter, name string, data any) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := s.tmpl.ExecuteTemplate(w, name, data); err != nil {
		log.Printf("template %s: %v", name, err)
	}
}

func (s *Server) listPlans(w http.ResponseWriter, r *http.Request) {
	plans, err := s.Store.List()
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	s.render(w, "list.html", map[string]any{"Plans": plans})
}

func (s *Server) planDetail(w http.ResponseWriter, r *http.Request) {
	plan, err := s.Store.Get(r.PathValue("id"))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	s.render(w, "detail.html", map[string]any{"Plan": plan})
}

func (s *Server) manualPage(w http.ResponseWriter, r *http.Request) {
	plan, err := s.Store.Get(r.PathValue("id"))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	s.render(w, "manual.html", map[string]any{"Plan": plan})
}

func (s *Server) updateManual(w http.ResponseWriter, r *http.Request) {
	planID := r.PathValue("id")
	stepID := r.PathValue("stepID")
	if err := r.ParseForm(); err != nil {
		http.Error(w, "invalid form", http.StatusBadRequest)
		return
	}
	status := r.FormValue("status")
	if status != "resolved" && status != "ignored" {
		http.Error(w, "status must be resolved or ignored", http.StatusBadRequest)
		return
	}
	if _, err := s.Store.UpdateManualItem(planID, stepID, status, r.FormValue("note")); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	http.Redirect(w, r, "/plans/"+planID+"/manual", http.StatusSeeOther)
}

func (s *Server) listIrreversible(w http.ResponseWriter, r *http.Request) {
	plans, err := s.Store.List()
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	var rows []irreversibleRow
	for _, plan := range plans {
		for _, item := range plan.ManualItems {
			rows = append(rows, irreversibleRow{PlanID: plan.ID, Item: item})
		}
	}
	s.render(w, "irreversible.html", map[string]any{"Rows": rows})
}

func (s *Server) planJSON(w http.ResponseWriter, r *http.Request) {
	plan, err := s.Store.Get(r.PathValue("id"))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	if err := enc.Encode(plan); err != nil {
		log.Printf("encode plan: %v", err)
	}
}
