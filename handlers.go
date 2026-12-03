package main

import (
	"encoding/json"
	"net/http"
	"strconv"
	"sync"
	"time"
)

var defaultWeights = Weights{Keyword: 0.4, Vector: 0.4, Metadata: 0.2}

type searchRequest struct {
	Tenant       string   `json:"tenant"`
	IndexVersion string   `json:"indexVersion"`
	Query        string   `json:"query"`
	Weights      *Weights `json:"weights,omitempty"`
	WeightSource string   `json:"weightSource,omitempty"`
}

type searchResponse struct {
	RankingID    string        `json:"rankingId"`
	Weights      Weights       `json:"weights"`
	WeightSource string        `json:"weightSource"`
	Results      []FusedResult `json:"results"`
}

// Server 聚合依赖。
type Server struct {
	store *Store
}

// handleSearch 同时执行关键词、向量、元数据三路召回，再按权重融合排序。
func (s *Server) handleSearch(w http.ResponseWriter, r *http.Request) {
	var req searchRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "请求体不是合法 JSON")
		return
	}
	if req.Tenant == "" || req.IndexVersion == "" || req.Query == "" {
		writeError(w, http.StatusBadRequest, "tenant、indexVersion、query 均不能为空")
		return
	}

	weights := defaultWeights
	source := WeightSourceDefault
	if req.Weights != nil {
		weights = *req.Weights
		source = WeightSourceManual
		if req.WeightSource != "" {
			source = req.WeightSource
		}
	}
	if err := weights.Validate(); err != nil {
		writeError(w, http.StatusBadRequest, "权重校验失败: "+err.Error())
		return
	}

	corpus := mockCorpus(req.Tenant, req.IndexVersion)

	// 三路召回并发执行。
	var kw, vec, meta []RecalledSnippet
	var wg sync.WaitGroup
	wg.Add(3)
	go func() { defer wg.Done(); kw = keywordRecall(req.Query, corpus) }()
	go func() { defer wg.Done(); vec = vectorRecall(req.Query, corpus) }()
	go func() { defer wg.Done(); meta = metadataRecall(req.Query, corpus) }()
	wg.Wait()

	results := fuse(kw, vec, meta, weights)

	now := time.Now().UTC()
	entry := RankingEntry{
		Tenant:       req.Tenant,
		IndexVersion: req.IndexVersion,
		Query:        req.Query,
		Weights:      weights,
		WeightSource: source,
		Results:      results,
		CreatedAt:    now,
	}
	if err := s.store.SaveRanking(entry); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if err := s.store.SaveWeights(WeightRecord{
		Tenant: req.Tenant, IndexVersion: req.IndexVersion,
		Weights: weights, Source: source, CreatedAt: now,
	}); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	saved := s.store.Rankings(req.Tenant, req.IndexVersion)
	rankingID := ""
	if len(saved) > 0 {
		rankingID = saved[0].ID
	}
	writeJSON(w, http.StatusOK, searchResponse{
		RankingID: rankingID, Weights: weights, WeightSource: source, Results: results,
	})
}

// handleRankings 排序页回读历史排名（含被取代的旧排名，便于比较）。
func (s *Server) handleRankings(w http.ResponseWriter, r *http.Request) {
	tenant := r.URL.Query().Get("tenant")
	version := r.URL.Query().Get("indexVersion")
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	all := s.store.Rankings(tenant, version)
	if limit > 0 && len(all) > limit {
		all = all[:limit]
	}
	writeJSON(w, http.StatusOK, map[string]any{"rankings": all})
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]string{"error": msg})
}
