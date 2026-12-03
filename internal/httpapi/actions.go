package httpapi

import (
	"errors"
	"net/http"
	"time"

	"github.com/lsafjasf/20261204/licenseaudit/internal/audit"
	"github.com/lsafjasf/20261204/licenseaudit/internal/store"
)

type auditRunRequest struct {
	At string `json:"at"`
}

func (s *Server) runAudit(w http.ResponseWriter, r *http.Request) {
	var req auditRunRequest
	if r.ContentLength != 0 {
		if err := decodeBody(w, r, &req); err != nil {
			writeAPIError(w, http.StatusBadRequest, err.Error())
			return
		}
	}
	opts := audit.RunOptions{Actor: "http:audit", MockURL: s.mockURL}
	if req.At != "" {
		at, err := time.Parse(time.RFC3339, req.At)
		if err != nil {
			writeAPIError(w, http.StatusBadRequest, "at 需为 RFC3339 时间，例如 2026-12-04T02:00:00Z")
			return
		}
		opts.At = at
	}
	report, err := s.svc.Run(r.Context(), opts)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"report": report})
}

type resolveRequest struct {
	Action      string `json:"action"`
	CandidateID string `json:"candidate_id"`
	Reason      string `json:"reason"`
}

func (s *Server) resolveConflict(w http.ResponseWriter, r *http.Request) {
	var req resolveRequest
	if err := decodeBody(w, r, &req); err != nil {
		writeAPIError(w, http.StatusBadRequest, err.Error())
		return
	}
	if req.Action == "" {
		writeAPIError(w, http.StatusBadRequest, "action 不能为空：replace / mark_unusable / close")
		return
	}
	rec, err := s.svc.Resolve(r.PathValue("id"), req.Action, req.CandidateID, req.Reason, "http:resolve")
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"record": rec})
}

func (s *Server) resolveAll(w http.ResponseWriter, r *http.Request) {
	result, err := s.svc.ResolveAll("http:resolve-all")
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

type exportRequest struct {
	Format string `json:"format"`
	At     string `json:"at"`
}

func (s *Server) createExport(w http.ResponseWriter, r *http.Request) {
	var req exportRequest
	if r.ContentLength != 0 {
		if err := decodeBody(w, r, &req); err != nil {
			writeAPIError(w, http.StatusBadRequest, err.Error())
			return
		}
	}
	opts := audit.RunOptions{Actor: "http:audit-export", MockURL: s.mockURL}
	if req.At != "" {
		at, err := time.Parse(time.RFC3339, req.At)
		if err != nil {
			writeAPIError(w, http.StatusBadRequest, "at 需为 RFC3339 时间")
			return
		}
		opts.At = at
	}
	report, err := s.svc.Run(r.Context(), opts)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	record, err := s.svc.Export(report, req.Format, "http:export")
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"record": record, "summary": report.Summary})
}

func (s *Server) downloadExport(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	ledger, err := s.st.LoadExports()
	if err != nil {
		writeServiceError(w, err)
		return
	}
	var record *struct {
		FileName string
		Format   string
		Status   string
	}
	for i := range ledger.Exports {
		if ledger.Exports[i].ID == id {
			record = &struct {
				FileName string
				Format   string
				Status   string
			}{FileName: ledger.Exports[i].FileName, Format: ledger.Exports[i].Format, Status: ledger.Exports[i].Status}
			break
		}
	}
	if record == nil {
		writeAPIError(w, http.StatusNotFound, "导出记录不存在："+id)
		return
	}
	data, err := s.st.ReadExportArtifact(record.FileName)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeAPIError(w, http.StatusNotFound, "导出文件已丢失："+record.FileName)
			return
		}
		writeServiceError(w, err)
		return
	}
	contentType := "application/json; charset=utf-8"
	if record.Format == "csv" {
		contentType = "text/csv; charset=utf-8"
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Content-Disposition", `attachment; filename="`+record.FileName+`"`)
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}
