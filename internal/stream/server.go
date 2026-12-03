package stream

import (
	"encoding/json"
	"html/template"
	"net/http"
)

// Server 暴露调用状态页与按批次的接口记录 API。
type Server struct {
	registry  *Registry
	assembler *Assembler
	isolate   *IsolationQueue
	mock      *MockSource
	mux       *http.ServeMux
}

func NewServer(registry *Registry, assembler *Assembler, isolate *IsolationQueue, mock *MockSource) *Server {
	s := &Server{registry: registry, assembler: assembler, isolate: isolate, mock: mock}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /status", s.handleStatus)
	mux.HandleFunc("GET /api/batches", s.handleBatches)
	mux.HandleFunc("GET /api/isolation", s.handleIsolation)
	mux.HandleFunc("POST /api/mock/{batch}", s.handleMock)
	mux.HandleFunc("POST /api/cancel/{call}", s.handleCancel)
	mux.HandleFunc("POST /api/cancel-batch/{batch}", s.handleCancelBatch)
	s.mux = mux
	return s
}

func (s *Server) Handler() http.Handler { return s.mux }

func (s *Server) handleStatus(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	data := struct {
		Batches  []Batch
		Isolated []IsolatedCall
	}{Batches: s.registry.Batches(), Isolated: s.isolate.List()}
	if err := statusTemplate.Execute(w, data); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}

func (s *Server) handleBatches(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, s.registry.Batches())
}

func (s *Server) handleIsolation(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, s.isolate.List())
}

func (s *Server) handleMock(w http.ResponseWriter, r *http.Request) {
	batchID := r.PathValue("batch")
	results, err := s.mock.RunBatch(batchID)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	writeJSON(w, map[string]string{"batch": batchID, "summary": Summary(results)})
}

func (s *Server) handleCancel(w http.ResponseWriter, r *http.Request) {
	callID := r.PathValue("call")
	if err := s.assembler.Interrupt(callID, "取消时仍有片段未到达，已隔离"); err == nil {
		writeJSON(w, map[string]string{"call": callID, "result": "isolated"})
		return
	}
	if !s.registry.Cancel(callID) {
		http.Error(w, "调用不存在", http.StatusNotFound)
		return
	}
	writeJSON(w, map[string]string{"call": callID, "result": "cancelled"})
}

func (s *Server) handleCancelBatch(w http.ResponseWriter, r *http.Request) {
	batchID := r.PathValue("batch")
	if err := s.assembler.InterruptBatch(batchID, "批次取消，未完结流已隔离"); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	released := s.registry.CancelBatch(batchID)
	writeJSON(w, map[string]any{"batch": batchID, "released": released})
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(v)
}

var statusTemplate = template.Must(template.New("status").Parse(statusHTML))
