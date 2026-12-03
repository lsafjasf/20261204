package mock

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"

	"github.com/lsafjasf/20261204/retrieval/internal/model"
)

// NewHTTPServer exposes the local mock over HTTP. It is served on
// 127.0.0.1 only, matching the "retrieved from a local mock" requirement.
func NewHTTPServer(service *Service) *httptest.Server {
	mux := http.NewServeMux()

	mux.HandleFunc("POST /split", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Question string `json:"question"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		writeJSON(w, service.Split(body.Question))
	})

	mux.HandleFunc("POST /recall", func(w http.ResponseWriter, r *http.Request) {
		var req RecallRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		writeJSON(w, service.Recall(req))
	})

	server := httptest.NewServer(mux)
	return server
}

// HTTPClient calls the local mock service over HTTP.
type HTTPClient struct {
	baseURL string
	client  *http.Client
}

func NewHTTPClient(baseURL string) *HTTPClient {
	return &HTTPClient{baseURL: baseURL, client: http.DefaultClient}
}

func (c *HTTPClient) Recall(req RecallRequest) RecallResponse {
	resp, err := c.client.Post(c.baseURL+"/recall", "application/json", jsonReader(req))
	if err != nil {
		return RecallResponse{Items: []model.EvidenceItem{}}
	}
	defer resp.Body.Close()
	var out RecallResponse
	_ = json.NewDecoder(resp.Body).Decode(&out)
	if out.Items == nil {
		out.Items = []model.EvidenceItem{}
	}
	return out
}

func writeJSON(w http.ResponseWriter, value any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(value)
}

func jsonReader(value any) *bytes.Reader {
	data, _ := json.Marshal(value)
	return bytes.NewReader(data)
}
