// Package web serves the index health page and JSON APIs with the standard
// library net/http. The page lists check results, the difference ledger,
// the rebuild plan and provides item-by-item repair / switch actions.
package web

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"strings"

	"github.com/lsafjasf/20261204/indexhealth/internal/service"
)

// Server is the health-page HTTP server.
type Server struct {
	svc *service.Service
}

// New creates a web Server.
func New(svc *service.Service) *Server { return &Server{svc: svc} }

// Handler builds the routed http.Handler.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /", s.handleIndex)
	mux.HandleFunc("GET /api/health", s.handleAPIHealth)
	mux.HandleFunc("GET /api/differences", s.handleAPIDifferences)
	mux.HandleFunc("GET /api/plan", s.handleAPIPlan)
	mux.HandleFunc("GET /api/active", s.handleAPIActive)
	mux.HandleFunc("POST /actions/repair", s.handleFormRepair)
	mux.HandleFunc("POST /actions/repair-all", s.handleFormRepairAll)
	mux.HandleFunc("POST /actions/plan", s.handleFormPlan)
	mux.HandleFunc("POST /actions/switch", s.handleFormSwitch)
	mux.HandleFunc("POST /api/repair", s.handleAPIRepair)
	return requestLogger(mux)
}

func (s *Server) handleIndex(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}
	data, err := s.buildPageData(r.Context(), r.URL.Query().Get("msg"))
	if err != nil {
		http.Error(w, "load health data: "+err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := renderPage(w, data); err != nil {
		// Headers already sent; nothing safe to do beyond logging via caller.
		_ = err
	}
}

func (s *Server) buildPageData(ctx context.Context, msg string) (*PageData, error) {
	// Always re-run the check so the page reflects the current workspace
	// and the live mock of the serving process.
	report, err := s.svc.Check(ctx)
	if err != nil {
		return nil, err
	}
	ledger := s.svc.LoadLedger()
	planDoc := s.svc.LoadPlan()
	if planDoc == nil {
		p, perr := s.svc.Plan(ctx)
		if perr != nil {
			return nil, perr
		}
		planDoc = p
	}
	active, _ := s.svc.Store.LoadActive()
	return &PageData{
		Report:    report,
		Ledger:    ledger,
		Plan:      planDoc,
		Receipt:   s.svc.LoadReceipt(),
		Active:    active,
		Message:   msg,
		OpenCount: ledger.Summary.Open,
	}, nil
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func (s *Server) handleAPIHealth(w http.ResponseWriter, r *http.Request) {
	report, err := s.svc.Check(r.Context())
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, report)
}

func (s *Server) handleAPIDifferences(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, s.svc.LoadLedger())
}

func (s *Server) handleAPIPlan(w http.ResponseWriter, _ *http.Request) {
	p := s.svc.LoadPlan()
	if p == nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "rebuild-plan.json not generated yet; run `indexhealth plan`"})
		return
	}
	writeJSON(w, http.StatusOK, p)
}

func (s *Server) handleAPIActive(w http.ResponseWriter, r *http.Request) {
	active, err := s.svc.Store.LoadActive()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, active)
}

func (s *Server) handleFormRepair(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Redirect(w, r, "/?msg="+queryEscape("表单解析失败: "+err.Error()), http.StatusSeeOther)
		return
	}
	id := strings.TrimSpace(r.FormValue("diff_id"))
	out, err := s.svc.RepairDiff(r.Context(), id)
	if err != nil {
		http.Redirect(w, r, "/?msg="+queryEscape("修复 "+id+" 失败: "+err.Error()), http.StatusSeeOther)
		return
	}
	state := "已消除"
	if !out.Resolved {
		state = "动作已执行但复核仍有差异，请重新检查"
	}
	http.Redirect(w, r, "/?msg="+queryEscape(fmt.Sprintf("差异 %s（%s）已修复：%s；复核：%s", out.DiffID, out.Action, out.Note, state)), http.StatusSeeOther)
}

func (s *Server) handleFormRepairAll(w http.ResponseWriter, r *http.Request) {
	out, err := s.svc.RepairAll(r.Context())
	if err != nil {
		http.Redirect(w, r, "/?msg="+queryEscape("批量修复失败: "+err.Error()), http.StatusSeeOther)
		return
	}
	http.Redirect(w, r, "/?msg="+queryEscape(fmt.Sprintf("逐项修复完成：执行 %d 项动作，复核消除 %d 项差异", out.Executed, out.Resolved)), http.StatusSeeOther)
}

func (s *Server) handleFormPlan(w http.ResponseWriter, r *http.Request) {
	out, err := s.svc.ApplyPlan(r.Context())
	if err != nil {
		http.Redirect(w, r, "/?msg="+queryEscape("执行重建计划失败: "+err.Error()), http.StatusSeeOther)
		return
	}
	http.Redirect(w, r, "/?msg="+queryEscape(fmt.Sprintf("重建计划已执行：%d 项修复动作，当前累计已修复 %d 项差异", out.Executed, out.Resolved)), http.StatusSeeOther)
}

func (s *Server) handleFormSwitch(w http.ResponseWriter, r *http.Request) {
	receipt, err := s.svc.Switch(r.Context())
	if errors.Is(err, service.ErrGateFailed) {
		failed := []string{}
		if receipt != nil && receipt.Gate != nil {
			for _, item := range receipt.Gate.Items {
				if !item.OK {
					failed = append(failed, item.Title+": "+item.Message)
				}
			}
		}
		http.Redirect(w, r, "/?msg="+queryEscape("切换被拒绝（闸门未通过）："+strings.Join(failed, "；")), http.StatusSeeOther)
		return
	}
	if err != nil {
		http.Redirect(w, r, "/?msg="+queryEscape("切换失败: "+err.Error()), http.StatusSeeOther)
		return
	}
	http.Redirect(w, r, "/?msg="+queryEscape(receipt.Message), http.StatusSeeOther)
}

type apiRepairRequest struct {
	DiffID string `json:"diff_id"`
	All    bool   `json:"all"`
	Plan   bool   `json:"plan"`
}

func (s *Server) handleAPIRepair(w http.ResponseWriter, r *http.Request) {
	var req apiRepairRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid JSON: " + err.Error()})
		return
	}
	ctx := r.Context()
	switch {
	case req.DiffID != "":
		out, err := s.svc.RepairDiff(ctx, req.DiffID)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, out)
	case req.Plan:
		out, err := s.svc.ApplyPlan(ctx)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, out)
	case req.All:
		out, err := s.svc.RepairAll(ctx)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, out)
	default:
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "provide diff_id, all=true or plan=true"})
	}
}

func queryEscape(s string) string { return url.QueryEscape(s) }

func requestLogger(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		log.Printf("http %s %s", r.Method, r.URL.RequestURI())
		next.ServeHTTP(w, r)
	})
}
