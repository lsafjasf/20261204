package main

import (
	"encoding/json"
	"flag"
	"log"
	"net/http"
	"strconv"
	"sync/atomic"
	"time"
)

type generateRequest struct {
	Prompt        string `json:"prompt"`
	Permissions   string `json:"permissions"`
	ModelVersion  string `json:"model_version"`
	ParticipantID string `json:"participant_id,omitempty"`
}

type generateResponse struct {
	Result      string   `json:"result"`
	MergeSource string   `json:"merge_source"`
	Merged      bool     `json:"merged"`
	Waiters     []string `json:"waiters"`
}

type server struct {
	coal   *Coalescer
	store  *Store
	nextID atomic.Int64
}

func main() {
	addr := flag.String("addr", ":8080", "listen address")
	flag.Parse()

	store, err := NewStore("data/state.json")
	if err != nil {
		log.Fatalf("open store: %v", err)
	}
	mock := MockModel{Path: "mock/response.json", Latency: 800 * time.Millisecond}
	srv := &server{coal: NewCoalescer(mock.Generate, store), store: store}

	mux := http.NewServeMux()
	mux.HandleFunc("POST /generate", srv.handleGenerate)
	mux.HandleFunc("GET /status", srv.handleStatus)
	mux.HandleFunc("GET /history", srv.handleHistory)
	mux.HandleFunc("GET /", srv.handleStatusPage)

	log.Printf("listening on %s", *addr)
	log.Fatal(http.ListenAndServe(*addr, mux))
}

func (s *server) handleGenerate(w http.ResponseWriter, r *http.Request) {
	var req generateRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "invalid JSON body", http.StatusBadRequest)
		return
	}
	if req.ParticipantID == "" {
		req.ParticipantID = "p" + strconv.FormatInt(s.nextID.Add(1), 10)
	}
	key := Key{Prompt: req.Prompt, Permissions: req.Permissions, ModelVersion: req.ModelVersion}

	source, ch := s.coal.Join(key, req.ParticipantID)
	merged := source != req.ParticipantID

	select {
	case out := <-ch:
		if out.err != nil {
			http.Error(w, out.err.Error(), http.StatusInternalServerError)
			return
		}
		waiters := []string{}
		for _, grp := range s.store.History() {
			if grp.Key == key && grp.MergeSource == source && grp.FinishedAt != nil {
				for _, p := range grp.Participants {
					waiters = append(waiters, p.ID+":"+p.State)
				}
			}
		}
		writeJSON(w, generateResponse{
			Result:      out.res.Text,
			MergeSource: source,
			Merged:      merged,
			Waiters:     waiters,
		})
	case <-r.Context().Done():
		// 参与者取消：只移除自己，不影响组内其他等待者。
		s.coal.Leave(key, req.ParticipantID, true)
	}
}

func (s *server) handleStatus(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, map[string]any{"in_flight": s.coal.Snapshot()})
}

func (s *server) handleHistory(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, map[string]any{"requests": s.store.History()})
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(v)
}
