package web

import (
	"net/http"
)

func (h *Handler) simulate(w http.ResponseWriter, r *http.Request) {
	notes := ""
	if err := r.ParseForm(); err == nil {
		notes = r.FormValue("notes")
	}
	snapshot, err := h.svc.RunComparison(r.Context(), notes)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	render(w, "snapshot", map[string]any{
		"Title": "模拟快照", "Snapshot": snapshot,
		"Decisions": snapshot.Decisions,
	})
}

func (h *Handler) snapshotsPage(w http.ResponseWriter, r *http.Request) {
	files, _ := h.svc.Snapshots.List()
	render(w, "files", map[string]any{
		"Title": "模拟快照文件", "Files": files, "Kind": "snapshot",
	})
}

func (h *Handler) shadowsPage(w http.ResponseWriter, r *http.Request) {
	files, _ := h.svc.Shadows.List()
	render(w, "files", map[string]any{
		"Title": "影子结果文件", "Files": files, "Kind": "shadow",
	})
}

func (h *Handler) previewPage(w http.ResponseWriter, r *http.Request) {
	active, hasActive := h.svc.Strategies.Active()
	data := map[string]any{"Title": "阈值影响预览", "HasActive": hasActive, "Active": active}
	if !hasActive {
		render(w, "preview", data)
		return
	}
	if r.Method != http.MethodPost {
		data["Proposed"] = active.Thresholds
		render(w, "preview", data)
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	thresholds, err := parseThresholds(r)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	summary, err := h.svc.PreviewThreshold(r.Context(), thresholds)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	data["Proposed"] = thresholds
	data["Summary"] = summary
	render(w, "preview", data)
}

func (h *Handler) runShadow(w http.ResponseWriter, r *http.Request) {
	result, err := h.svc.RunShadow(r.Context(), r.PathValue("id"))
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	render(w, "shadow", map[string]any{"Title": "影子运行", "Result": result})
}

func (h *Handler) promote(w http.ResponseWriter, r *http.Request) {
	result, err := h.svc.Promote(r.Context(), r.PathValue("id"))
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	render(w, "shadow", map[string]any{"Title": "晋升结果", "Result": result, "Promoted": true})
}

func (h *Handler) modelsPage(w http.ResponseWriter, r *http.Request) {
	models := h.svc.Engine.ModelsForView()
	render(w, "models", map[string]any{
		"Title": "模型目录（本地 mock）", "Models": models,
		"MockSource": h.svc.Engine.ProviderSource(),
	})
}
