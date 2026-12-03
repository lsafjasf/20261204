package server

import (
	"embed"
	"encoding/json"
	"io"
	"io/fs"
	"net/http"

	"normgate/internal/mock"
	"normgate/internal/pipeline"
	"normgate/internal/replay"
	"normgate/internal/samples"
)

//go:embed web
var webFS embed.FS

// IngestRequest is the body of POST /api/ingest.
type IngestRequest struct {
	Provider string          `json:"provider"`
	Payload  json.RawMessage `json:"payload"`
}

// Server holds the HTTP routing state.
type Server struct {
	pipeline *pipeline.Pipeline
	manifest *samples.Manifest
	mux      *http.ServeMux
}

// New wires all endpoints.
func New(pipe *pipeline.Pipeline, manifest *samples.Manifest) *Server {
	server := &Server{pipeline: pipe, manifest: manifest, mux: http.NewServeMux()}
	server.routes()
	return server
}

func (s *Server) routes() {
	s.mux.HandleFunc("GET /api/adapters", s.handleAdapters)
	s.mux.HandleFunc("GET /api/samples", s.handleSamples)
	s.mux.HandleFunc("POST /api/ingest", s.handleIngest)
	s.mux.HandleFunc("GET /api/audit", s.handleAudit)
	s.mux.HandleFunc("GET /api/anomalies", s.handleAnomalies)
	s.mux.HandleFunc("POST /api/replay/run", s.handleReplay)
	s.mux.HandleFunc("GET /api/replay/last", s.handleLastReplay)
	s.mux.Handle("GET /mock/", mock.NewHandler(s.manifest))
	s.mux.Handle("GET /", http.FileServerFS(mustWebFS()))
}

// ServeHTTP implements http.Handler.
func (s *Server) ServeHTTP(writer http.ResponseWriter, request *http.Request) {
	s.mux.ServeHTTP(writer, request)
}

func (s *Server) handleAdapters(writer http.ResponseWriter, _ *http.Request) {
	type adapterInfo struct {
		Provider          string `json:"provider"`
		MinAdapterVersion string `json:"min_adapter_version"`
		SampleCount       int    `json:"sample_count"`
	}
	infos := []adapterInfo{}
	for _, provider := range pipeline.CanonicalProviders() {
		info := adapterInfo{Provider: provider, MinAdapterVersion: "1.0.0"}
		for _, sample := range s.manifest.Samples {
			if sample.Provider == provider {
				info.SampleCount++
				if sample.AdapterMin > info.MinAdapterVersion {
					info.MinAdapterVersion = sample.AdapterMin
				}
			}
		}
		infos = append(infos, info)
	}
	writeJSON(writer, http.StatusOK, infos)
}

func (s *Server) handleSamples(writer http.ResponseWriter, _ *http.Request) {
	writeJSON(writer, http.StatusOK, s.manifest)
}

func (s *Server) handleIngest(writer http.ResponseWriter, request *http.Request) {
	body, err := io.ReadAll(io.LimitReader(request.Body, 4*1024*1024))
	if err != nil {
		writeError(writer, http.StatusBadRequest, "cannot read body: "+err.Error())
		return
	}
	var ingest IngestRequest
	if err := json.Unmarshal(body, &ingest); err != nil {
		writeError(writer, http.StatusBadRequest, "invalid request JSON: "+err.Error())
		return
	}
	if len(ingest.Payload) == 0 {
		writeError(writer, http.StatusBadRequest, "payload is required")
		return
	}
	outcome := s.pipeline.Ingest(ingest.Provider, ingest.Payload)
	status := http.StatusOK
	if outcome.Blocked {
		status = http.StatusUnprocessableEntity
	}
	writeJSON(writer, status, outcome)
}

func (s *Server) handleAudit(writer http.ResponseWriter, _ *http.Request) {
	records, err := s.pipeline.Store().All()
	if err != nil {
		writeError(writer, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(writer, http.StatusOK, records)
}

func (s *Server) handleAnomalies(writer http.ResponseWriter, _ *http.Request) {
	records, err := s.pipeline.Store().All()
	if err != nil {
		writeError(writer, http.StatusInternalServerError, err.Error())
		return
	}
	filtered := make([]any, 0)
	for _, record := range records {
		if record.Status != "anomalous" && record.Status != "failed" {
			continue
		}
		filtered = append(filtered, map[string]any{
			"id":        record.ID,
			"at":        record.At,
			"provider":  record.Provider,
			"status":    record.Status,
			"anomalies": record.Anomalies,
			"error":     record.Error,
		})
	}
	writeJSON(writer, http.StatusOK, filtered)
}

var lastReplay *replay.Report

func (s *Server) handleReplay(writer http.ResponseWriter, _ *http.Request) {
	lastReplay = replay.Run(s.manifest)
	writeJSON(writer, http.StatusOK, lastReplay)
}

func (s *Server) handleLastReplay(writer http.ResponseWriter, _ *http.Request) {
	if lastReplay == nil {
		writeJSON(writer, http.StatusNotFound, map[string]string{"error": "no replay has run yet"})
		return
	}
	writeJSON(writer, http.StatusOK, lastReplay)
}

func mustWebFS() fs.FS {
	sub, err := fs.Sub(webFS, "web")
	if err != nil {
		panic(err)
	}
	return sub
}

func writeJSON(writer http.ResponseWriter, status int, payload any) {
	writer.Header().Set("Content-Type", "application/json")
	writer.WriteHeader(status)
	encoded, err := json.MarshalIndent(payload, "", "  ")
	if err != nil {
		return
	}
	_, _ = writer.Write(encoded)
}

func writeError(writer http.ResponseWriter, status int, message string) {
	writeJSON(writer, status, map[string]string{"error": message})
}
