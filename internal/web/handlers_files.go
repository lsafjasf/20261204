package web

import (
	"net/http"
	"path/filepath"
	"strings"
)

// downloadFile 提供快照/影子结果 JSON 的下载，文件名白名单校验防目录穿越。
func (h *Handler) downloadFile(w http.ResponseWriter, r *http.Request) {
	kind := r.PathValue("kind")
	name := r.PathValue("name")
	if strings.Contains(name, "/") || strings.Contains(name, "..") || !strings.HasSuffix(name, ".json") {
		http.Error(w, "非法文件名", http.StatusBadRequest)
		return
	}
	var path string
	switch kind {
	case "snapshot":
		path = filepath.Join(h.dataDir, "snapshots", name)
	case "shadow":
		path = filepath.Join(h.dataDir, "shadow", name)
	default:
		http.Error(w, "未知文件类型", http.StatusNotFound)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	http.ServeFile(w, r, path)
}
