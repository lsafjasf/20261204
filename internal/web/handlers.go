package web

import (
	"net/http"
	"strconv"

	"qcrouter/internal/domain"
	"qcrouter/internal/service"
)

type Handler struct {
	svc     *service.Service
	dataDir string
}

func NewHandler(svc *service.Service, dataDir string) *Handler {
	return &Handler{svc: svc, dataDir: dataDir}
}

func (h *Handler) dashboard(w http.ResponseWriter, r *http.Request) {
	strategies := h.svc.Strategies.List()
	active, hasActive := h.svc.Strategies.Active()
	snapshots, _ := h.svc.Snapshots.List()
	shadows, _ := h.svc.Shadows.List()
	render(w, "dashboard", map[string]any{
		"Title": "总览", "Strategies": strategies, "Active": active, "HasActive": hasActive,
		"SampleCount": len(h.svc.Samples()), "MockSource": h.svc.Engine.ProviderSource(),
		"Snapshots": snapshots, "Shadows": shadows,
	})
}

func (h *Handler) strategiesPage(w http.ResponseWriter, r *http.Request) {
	render(w, "strategies", map[string]any{
		"Title": "策略维护", "Strategies": h.svc.Strategies.List(),
	})
}

func (h *Handler) createStrategy(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	thresholds, err := parseThresholds(r)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	kind := domain.StrategyKind(r.FormValue("kind"))
	if kind != domain.KindQuality && kind != domain.KindCost && kind != domain.KindLatency {
		http.Error(w, "未知策略类型", http.StatusBadRequest)
		return
	}
	if _, err := h.svc.Strategies.Create(r.FormValue("name"), r.FormValue("note"), kind, thresholds); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	http.Redirect(w, r, "/strategies", http.StatusSeeOther)
}

func (h *Handler) updateStrategy(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	thresholds, err := parseThresholds(r)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if _, err := h.svc.Strategies.UpdateThresholds(r.PathValue("id"), thresholds, r.FormValue("note")); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	http.Redirect(w, r, "/strategies", http.StatusSeeOther)
}

func (h *Handler) archiveStrategy(w http.ResponseWriter, r *http.Request) {
	if _, err := h.svc.Strategies.Archive(r.PathValue("id")); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	http.Redirect(w, r, "/strategies", http.StatusSeeOther)
}

func parseThresholds(r *http.Request) (domain.Thresholds, error) {
	passRate, err := strconv.ParseFloat(r.FormValue("minPassRate"), 64)
	if err != nil || passRate < 0 || passRate > 1 {
		return domain.Thresholds{}, errBad("minPassRate 必须是 0~1 的小数")
	}
	maxLatency, err := strconv.ParseInt(r.FormValue("maxLatencyMs"), 10, 64)
	if err != nil || maxLatency <= 0 {
		return domain.Thresholds{}, errBad("maxLatencyMs 必须是正整数")
	}
	maxCost, err := strconv.ParseFloat(r.FormValue("maxCostUsd"), 64)
	if err != nil || maxCost <= 0 {
		return domain.Thresholds{}, errBad("maxCostUsd 必须是正数")
	}
	return domain.Thresholds{MinPassRate: passRate, MaxLatency: maxLatency, MaxCost: maxCost}, nil
}

type badInput string

func (e badInput) Error() string { return string(e) }
func errBad(msg string) error    { return badInput(msg) }
