package httpapi

import (
	"net/http"
	"strconv"
)

// handleIndex 渲染检索表单与入口。
func (s *Server) handleIndex(w http.ResponseWriter, r *http.Request) {
	render(w, indexTpl, http.StatusOK, map[string]any{
		"Title": "知识检索 · 按日期回看",
		"Count": s.Audits.Count(),
	})
}

// handleHistory 渲染可核对的历史记录页（分页，每页 20 条）。
func (s *Server) handleHistory(w http.ResponseWriter, r *http.Request) {
	page, _ := strconv.Atoi(r.URL.Query().Get("page"))
	if page < 1 {
		page = 1
	}
	const pageSize = 20
	offset := (page - 1) * pageSize
	records := s.Audits.List(offset, pageSize)
	render(w, historyTpl, http.StatusOK, map[string]any{
		"Title":   "历史记录",
		"Records": records,
		"Page":    page,
		"HasPrev": page > 1,
		"HasNext": offset+pageSize < s.Audits.Count(),
	})
}

// handleRecord 渲染单条审计记录及关联快照核对结果。
func (s *Server) handleRecord(w http.ResponseWriter, r *http.Request) {
	rec := s.Audits.Get(r.PathValue("id"))
	if rec == nil {
		http.NotFound(w, r)
		return
	}
	data := map[string]any{"Record": rec}
	if rec.SnapshotPath != "" {
		if snap, err := s.Snapshots.Read(rec.SnapshotPath); err == nil {
			data["Snapshot"] = snap
			data["DigestOK"] = s.Snapshots.VerifyDigest(snap)
		} else {
			data["SnapshotError"] = err.Error()
		}
	}
	data["Title"] = "记录核对"
	render(w, recordTpl, http.StatusOK, data)
}

// handleAnswer 返回答案当前状态及其快照 JSON。
func (s *Server) handleAnswer(w http.ResponseWriter, r *http.Request) {
	answer, ok := s.Registry.Get(r.PathValue("id"))
	if !ok {
		http.NotFound(w, r)
		return
	}
	snap, err := s.Snapshots.Read(answer.SnapshotPath)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"answer":   answer,
		"snapshot": snap,
		"digestOK": s.Snapshots.VerifyDigest(snap),
	})
}

// handleSnapshot 直接下载/查看快照 JSON 文件内容，证明旧引用仍保留。
func (s *Server) handleSnapshot(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	path := s.Snapshots.PathOf(name)
	snap, err := s.Snapshots.Read(path)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	_ = snap
	http.ServeFile(w, r, path)
}
