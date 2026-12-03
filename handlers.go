package main

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"strings"
	"time"
)

type Server struct {
	store  *Store
	saved  *SavedQueryStore
	planner *Planner
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]string{"error": msg})
}

func roleOf(r *http.Request) Role {
	return roleFor(r.Header.Get("X-Role"))
}

// handlePlan 第一步：只生成查询计划并返回，不执行。
func (s *Server) handlePlan(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Question string `json:"question"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || strings.TrimSpace(req.Question) == "" {
		writeErr(w, http.StatusBadRequest, "question 不能为空")
		return
	}
	plan := s.planner.Plan(req.Question)
	writeJSON(w, http.StatusOK, map[string]any{
		"plan":  plan,
		"note":  "本地 mock 计划器生成；确认后调用 /api/execute 执行",
		"role":  roleOf(r).Name,
	})
}

// handleExecute 第二步：执行查询计划，实时重算并套用字段权限。
func (s *Server) handleExecute(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Question string    `json:"question"`
		Plan     QueryPlan `json:"plan"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "请求体无效")
		return
	}
	plan := req.Plan
	if plan.Question == "" {
		plan = s.planner.Plan(req.Question)
	}
	result, err := s.runQuery(plan, roleOf(r))
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (s *Server) runQuery(plan QueryPlan, role Role) (QueryResult, error) {
	events, traces, digest, err := s.store.snapshot()
	if err != nil {
		return QueryResult{}, err
	}
	matched := Execute(plan, events, traces)
	return QueryResult{
		Plan:       plan,
		Total:      len(matched),
		Events:     ApplyFieldPermissions(role, matched, traces),
		ComputedAt: time.Now(),
		DataDigest: digest,
	}, nil
}

// handleSavedQueries GET 列表 / POST 保存（只存问题与计划）。
func (s *Server) handleSavedQueries(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		qs, err := s.saved.List()
		if err != nil {
			writeErr(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"queries": qs})
	case http.MethodPost:
		var req struct {
			Name     string `json:"name"`
			Question string `json:"question"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || strings.TrimSpace(req.Question) == "" {
			writeErr(w, http.StatusBadRequest, "name 与 question 不能为空")
			return
		}
		id := make([]byte, 4)
		rand.Read(id)
		sq := SavedQuery{
			ID:        hex.EncodeToString(id),
			Name:      req.Name,
			Question:  req.Question,
			Plan:      s.planner.Plan(req.Question),
			CreatedBy: r.Header.Get("X-User"),
			CreatedAt: time.Now(),
		}
		if err := s.saved.Add(sq); err != nil {
			writeErr(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeJSON(w, http.StatusCreated, sq)
	default:
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

// handleRunSaved 运行保存的查询：基于最新日志重算，并按当前请求者角色套用字段权限。
func (s *Server) handleRunSaved(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	sq, ok, err := s.saved.Get(id)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if !ok {
		writeErr(w, http.StatusNotFound, "查询不存在")
		return
	}
	result, err := s.runQuery(sq.Plan, roleOf(r))
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, result)
}
