package server

import (
	"encoding/json"
	"html/template"
	"math"
	"net/http"
	"net/url"

	"github.com/lsafjasf/20261204/internal/handoff"
	"github.com/lsafjasf/20261204/internal/model"
	webassets "github.com/lsafjasf/20261204/web"
)

var recordTmpl = template.Must(
	template.New("record.html").Funcs(template.FuncMap{
		"pct": func(v float64) int { return int(math.Round(v * 100)) },
	}).ParseFS(webassets.Files, "record.html"),
)

type recordPageData struct {
	Record   *model.SwitchRecord
	Valid    bool
	NotFound bool
}

// handleSwitchForm 支持无 JavaScript 的表单提交：
// 校验并执行切换后 303 跳转到带回执的记录页 /switches/{id}。
func (s *Server) handleSwitchForm(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		redirectWithError(w, r, "表单解析失败: "+err.Error())
		return
	}
	raw := r.PostFormValue("request_json")
	if raw == "" {
		redirectWithError(w, r, "缺少 request_json 表单字段")
		return
	}
	var req handoff.Request
	if err := json.Unmarshal([]byte(raw), &req); err != nil {
		redirectWithError(w, r, "request_json 不是合法 JSON: "+err.Error())
		return
	}
	result, err := s.sw.Switch(req)
	if err != nil {
		redirectWithError(w, r, err.Error())
		return
	}
	http.Redirect(w, r, "/switches/"+result.Record.ID, http.StatusSeeOther)
}

// handleRecordPage 渲染「切换页落地的带回执记录」。
func (s *Server) handleRecordPage(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	record, ok := s.st.Get(id)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if !ok {
		w.WriteHeader(http.StatusNotFound)
		_ = recordTmpl.Execute(w, recordPageData{NotFound: true})
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	_ = recordTmpl.Execute(w, recordPageData{Record: record, Valid: record.VerifyReceipt()})
}

func redirectWithError(w http.ResponseWriter, r *http.Request, msg string) {
	target := "/?error=" + url.QueryEscape(msg)
	http.Redirect(w, r, target, http.StatusSeeOther)
}
