package recovery

import (
	"encoding/json"
	"errors"
	"net/http"
)

// Handler 暴露诊断与恢复流程的 HTTP API。
type Handler struct {
	svc *Service
}

// NewHandler 创建 API 处理器。
func NewHandler(svc *Service) *Handler { return &Handler{svc: svc} }

// Routes 注册路由（Go 1.22+ 方法模式）。
func (h *Handler) Routes(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/diagnose", h.diagnose)
	mux.HandleFunc("GET /api/diagnose/{id}", h.getDiagnosis)
	mux.HandleFunc("POST /api/confirm", h.confirm)
	mux.HandleFunc("POST /api/effect", h.effect)
	mux.HandleFunc("GET /api/records", h.records)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

type diagnoseRequest struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	Model   string `json:"model"`
}

// diagnose 只读诊断：不执行任何恢复动作。
func (h *Handler) diagnose(w http.ResponseWriter, r *http.Request) {
	var req diagnoseRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	if req.Code == "" || req.Model == "" {
		writeErr(w, http.StatusBadRequest, "code and model are required")
		return
	}
	d := h.svc.Diagnose(ErrorEvent{Code: req.Code, Message: req.Message, Model: req.Model})
	writeJSON(w, http.StatusOK, d)
}

func (h *Handler) getDiagnosis(w http.ResponseWriter, r *http.Request) {
	d, ok := h.svc.GetDiagnosis(r.PathValue("id"))
	if !ok {
		writeErr(w, http.StatusNotFound, "diagnosis not found")
		return
	}
	writeJSON(w, http.StatusOK, d)
}

type confirmRequest struct {
	DiagnosisID string `json:"diagnosisId"`
	StepID      string `json:"stepId"`
	Operator    string `json:"operator"`
}

// confirm 人工确认后执行重试/降级/回滚，并留档确认与执行结果。
func (h *Handler) confirm(w http.ResponseWriter, r *http.Request) {
	var req confirmRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	if req.Operator == "" {
		writeErr(w, http.StatusBadRequest, "operator is required for manual confirmation")
		return
	}
	conf, exec, err := h.svc.ConfirmAndExecute(req.DiagnosisID, req.StepID, req.Operator)
	if errors.Is(err, ErrStepNotFound) {
		writeErr(w, http.StatusNotFound, err.Error())
		return
	}
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"confirmation": conf, "execution": exec})
}

type effectRequest struct {
	ExecutionID string `json:"executionId"`
	Effect      string `json:"effect"` // resolved / partial / failed
	Note        string `json:"note"`
}

// effect 步骤完成后记录实际效果。
func (h *Handler) effect(w http.ResponseWriter, r *http.Request) {
	var req effectRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	rec, err := h.svc.RecordEffect(req.ExecutionID, req.Effect, req.Note)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, rec)
}

// records 读取留档（人工确认、执行结果、效果记录）。
func (h *Handler) records(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, h.svc.store.Archive())
}
