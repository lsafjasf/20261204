package main

import (
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"os"
	"strings"
)

type server struct {
	store *Store
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]string{"error": msg})
}

// GET /api/mock/traffic?model= 本地 mock 流量历史
func (s *server) handleMockTraffic(w http.ResponseWriter, r *http.Request) {
	model := r.URL.Query().Get("model")
	if model == "" {
		model = "chat-lite"
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"model":   model,
		"history": mockTrafficHistory(model),
	})
}

// GET /api/mock/suggestions 本地 mock 模型建议
func (s *server) handleMockSuggestions(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"suggestions": mockModelSuggestions()})
}

// GET /api/state 规划页回读：配额、未锁定容量、人工承诺、已批方案
func (s *server) handleState(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, s.store.Snapshot())
}

// GET /api/forecast?model=&level= 预测下周缺口并刷新未锁定容量
func (s *server) handleForecast(w http.ResponseWriter, r *http.Request) {
	model := r.URL.Query().Get("model")
	if model == "" {
		writeErr(w, http.StatusBadRequest, "缺少 model 参数")
		return
	}
	levelName := r.URL.Query().Get("level")
	level, ok := serviceLevels[levelName]
	if !ok {
		level = serviceLevels["silver"]
	}
	st := s.store.Snapshot()
	forecast := ForecastNextWeek(model, mockTrafficHistory(model), level, effectiveCapacity(st, model))

	// 预测变化只更新未锁定容量：重建全部 forecast 记录，承诺保持不变。
	entries := make([]CapacityEntry, 0, len(mockModels()))
	for _, m := range mockModels() {
		f := forecast
		if m != model {
			f = ForecastNextWeek(m, mockTrafficHistory(m), level, effectiveCapacity(st, m))
		}
		entries = append(entries, forecastEntry(m, f))
	}
	if _, err := s.store.ApplyForecast(entries); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	plans := BuildPlans(model, forecast.Gap, st.Quota, level)
	writeJSON(w, http.StatusOK, map[string]any{
		"forecast": forecast,
		"plans":    plans,
	})
}

// POST /api/commitments 登记人工承诺（锁定，重算不覆盖）
func (s *server) handleCommitment(w http.ResponseWriter, r *http.Request) {
	var e CapacityEntry
	if err := json.NewDecoder(r.Body).Decode(&e); err != nil {
		writeErr(w, http.StatusBadRequest, "请求体不是合法 JSON")
		return
	}
	if e.Model == "" || e.Capacity <= 0 {
		writeErr(w, http.StatusBadRequest, "model 必填且 capacity 必须为正数")
		return
	}
	st, err := s.store.AddCommitment(e)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, st)
}

// POST /api/plans/approve 方案获批后才改变配额
func (s *server) handleApprove(w http.ResponseWriter, r *http.Request) {
	var req ApprovedPlan
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "请求体不是合法 JSON")
		return
	}
	req.PlanID = strings.TrimSpace(req.PlanID)
	if req.PlanID == "" || req.QuotaAfter <= 0 {
		writeErr(w, http.StatusBadRequest, "planId 必填且 quotaAfter 必须为正数")
		return
	}
	switch req.Kind {
	case "reserve", "queue", "batch":
	default:
		writeErr(w, http.StatusBadRequest, "未知方案类型: "+req.Kind)
		return
	}
	st, err := s.store.ApprovePlan(req)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, st)
}

func main() {
	store, err := OpenStore("data/state.json")
	if err != nil {
		log.Fatal(err)
	}
	s := &server{store: store}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/mock/traffic", s.handleMockTraffic)
	mux.HandleFunc("GET /api/mock/suggestions", s.handleMockSuggestions)
	mux.HandleFunc("GET /api/state", s.handleState)
	mux.HandleFunc("GET /api/forecast", s.handleForecast)
	mux.HandleFunc("POST /api/commitments", s.handleCommitment)
	mux.HandleFunc("POST /api/plans/approve", s.handleApprove)
	mux.Handle("/", http.FileServer(http.Dir("static")))

	addr := ":8080"
	if v := os.Getenv("ADDR"); v != "" {
		addr = v
	}
	log.Printf("容量规划服务已启动: http://localhost%s", addr)
	if err := http.ListenAndServe(addr, mux); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Fatal(err)
	}
}
