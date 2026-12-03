package web

import (
	"net/http"
)

// NewRouter 注册全部页面与操作路由，仅依赖 net/http 标准库。
func NewRouter(h *Handler) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", h.dashboard)
	mux.HandleFunc("GET /strategies", h.strategiesPage)
	mux.HandleFunc("POST /strategies", h.createStrategy)
	mux.HandleFunc("POST /strategies/{id}/thresholds", h.updateStrategy)
	mux.HandleFunc("POST /strategies/{id}/archive", h.archiveStrategy)
	mux.HandleFunc("POST /strategies/{id}/shadow", h.runShadow)
	mux.HandleFunc("POST /strategies/{id}/promote", h.promote)
	mux.HandleFunc("GET /simulate", h.simulate)
	mux.HandleFunc("POST /simulate", h.simulate)
	mux.HandleFunc("GET /preview", h.previewPage)
	mux.HandleFunc("POST /preview", h.previewPage)
	mux.HandleFunc("GET /snapshots", h.snapshotsPage)
	mux.HandleFunc("GET /shadow-results", h.shadowsPage)
	mux.HandleFunc("GET /models", h.modelsPage)
	mux.HandleFunc("GET /files/{kind}/{name}", h.downloadFile)
	mux.Handle("GET /static/", StaticHandler())
	return logging(mux)
}
