// Package web serves the read-only deployment page with the Go standard
// library only. It renders manifests, validation status, history and
// receipts; all publishing actions happen through the CLI/API instead.
package web

import (
	"encoding/json"
	"fmt"
	"html/template"
	"net/http"
	"os"
	"path/filepath"
	"sort"

	"promptdeploy/internal/manifest"
	"promptdeploy/internal/store"
)

// Server exposes read-only deployment information over HTTP.
type Server struct {
	ManifestDir string
	Store       *store.Store
	Registry    *manifest.Registry
	BaseDir     string
	mux         *http.ServeMux
}

// NewServer wires the routes and returns an HTTP handler.
func NewServer(manifestDir, baseDir string, historyStore *store.Store, registry *manifest.Registry) *Server {
	s := &Server{
		ManifestDir: manifestDir,
		Store:       historyStore,
		Registry:    registry,
		BaseDir:     baseDir,
		mux:         http.NewServeMux(),
	}
	s.mux.HandleFunc("/", s.handleIndex)
	s.mux.HandleFunc("/manifests/", s.handleManifest)
	s.mux.HandleFunc("/history", s.handleHistory)
	s.mux.HandleFunc("/receipts/", s.handleReceipt)
	s.mux.HandleFunc("/api/health", s.handleHealth)
	return s
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mux.ServeHTTP(w, r)
}

type manifestRow struct {
	Path       string
	Name       string
	Version    string
	ManifestID string
	Owners     []string
	Valid      bool
	Issues     []manifest.Issue
}

func (s *Server) handleIndex(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}
	rows, err := s.listManifests()
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	history, err := s.Store.LoadHistory()
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	records := history.Records
	sort.SliceStable(records, func(i, j int) bool {
		return records[i].CreatedAt.After(records[j].CreatedAt)
	})
	limit := len(records)
	if limit > 10 {
		limit = 10
	}
	data := struct {
		Rows   []manifestRow
		Recent []store.Record
	}{Rows: rows, Recent: records[:limit]}
	render(w, indexPage, data)
}

func (s *Server) listManifests() ([]manifestRow, error) {
	entries, err := os.ReadDir(s.ManifestDir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	var rows []manifestRow
	for _, entry := range entries {
		if entry.IsDir() || filepath.Ext(entry.Name()) != ".json" {
			continue
		}
		path := filepath.Join(s.ManifestDir, entry.Name())
		m, err := manifest.LoadManifest(path)
		if err != nil {
			rows = append(rows, manifestRow{Path: entry.Name(), Valid: false,
				Issues: []manifest.Issue{{Field: "file", Message: err.Error()}}})
			continue
		}
		id, _ := m.ComputeID()
		row := manifestRow{
			Path:       entry.Name(),
			Name:       m.Metadata.Name,
			Version:    m.Metadata.Version,
			ManifestID: id,
			Owners:     m.Metadata.Owners,
			Valid:      true,
		}
		if err := m.Validate(s.Registry, s.BaseDir); err != nil {
			row.Valid = false
			if validationErr, ok := err.(*manifest.ValidationError); ok {
				row.Issues = validationErr.Issues
			} else {
				row.Issues = []manifest.Issue{{Message: err.Error()}}
			}
		}
		rows = append(rows, row)
	}
	sort.SliceStable(rows, func(i, j int) bool { return rows[i].Path < rows[j].Path })
	return rows, nil
}

func (s *Server) handleManifest(w http.ResponseWriter, r *http.Request) {
	name := filepath.Base(r.URL.Path[len("/manifests/"):])
	if name == "" || filepath.Ext(name) != ".json" {
		http.NotFound(w, r)
		return
	}
	path := filepath.Join(s.ManifestDir, name)
	m, err := manifest.LoadManifest(path)
	if err != nil {
		http.Error(w, "manifest not found: "+err.Error(), http.StatusNotFound)
		return
	}
	id, _ := m.ComputeID()
	var issues []manifest.Issue
	valid := true
	if err := m.Validate(s.Registry, s.BaseDir); err != nil {
		valid = false
		if validationErr, ok := err.(*manifest.ValidationError); ok {
			issues = validationErr.Issues
		} else {
			issues = []manifest.Issue{{Message: err.Error()}}
		}
	}
	raw, _ := json.MarshalIndent(m, "", "  ")
	records, _ := s.Store.RecordsByManifest(id)
	render(w, manifestPage, struct {
		Name    string
		ID      string
		Valid   bool
		Issues  []manifest.Issue
		JSON    template.JS
		Records []store.Record
	}{Name: name, ID: id, Valid: valid, Issues: issues, JSON: template.JS(raw), Records: records})
}

func (s *Server) handleHistory(w http.ResponseWriter, r *http.Request) {
	history, err := s.Store.LoadHistory()
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	records := history.Records
	sort.SliceStable(records, func(i, j int) bool {
		return records[i].CreatedAt.After(records[j].CreatedAt)
	})
	render(w, historyPage, records)
}

func (s *Server) handleReceipt(w http.ResponseWriter, r *http.Request) {
	id := filepath.Base(r.URL.Path[len("/receipts/"):])
	if id == "" {
		http.NotFound(w, r)
		return
	}
	path := s.Store.ReceiptPath(id)
	data, err := os.ReadFile(path)
	if err != nil {
		http.Error(w, "receipt not found", http.StatusNotFound)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_, _ = w.Write(data)
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	_, _ = fmt.Fprint(w, `{"status":"ok"}`)
}

func render(w http.ResponseWriter, page *template.Template, data any) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := page.Execute(w, data); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}
