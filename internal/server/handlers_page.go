package server

import (
	"net/http"
	"sync/atomic"
	"time"

	"tool-discovery/internal/discovery"
	"tool-discovery/internal/plan"
)

var planSequence atomic.Uint64

func planEpoch() int64 {
	seq := planSequence.Add(1)
	return time.Now().UnixNano() + int64(seq)
}

type pageData struct {
	Report        discovery.Report
	Query         string
	Readback      *plan.Readback
	PlanID        string
	RegistryCount int
}

func (s *Server) handleDiscoverPage(w http.ResponseWriter, r *http.Request) {
	intent := parseIntent(r)
	report := discovery.Match(s.Registry, intent)
	data := pageData{
		Report:        report,
		Query:         r.URL.RawQuery,
		RegistryCount: len(s.Registry.Tools),
	}
	s.render(w, "discover.html", data)
}

func (s *Server) handlePlanPage(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	pending, err := plan.Read(s.PlanDir + "/" + id + ".json")
	if err != nil {
		http.NotFound(w, r)
		return
	}
	readback := plan.Verify(pending, s.Registry)
	data := pageData{
		Readback:      &readback,
		PlanID:        id,
		RegistryCount: len(s.Registry.Tools),
	}
	s.render(w, "plan.html", data)
}

func (s *Server) render(w http.ResponseWriter, name string, data pageData) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := s.Templates.ExecuteTemplate(w, name, data); err != nil {
		s.Logger.Error("render template", "template", name, "error", err)
	}
}
