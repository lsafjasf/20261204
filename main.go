package main

import (
	"embed"
	"io/fs"
	"log"
	"net/http"
	"os"
	"path/filepath"
)

//go:embed web
var webFS embed.FS

func main() {
	dataDir := "data"
	srv := &Server{
		store:   NewStore(dataDir),
		saved:   NewSavedQueryStore(filepath.Join(dataDir, "saved_queries.json")),
		planner: NewPlanner(),
	}
	if err := srv.store.reloadIfChanged(); err != nil {
		log.Printf("警告: 初始加载数据失败: %v", err)
	}

	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/plan", srv.handlePlan)
	mux.HandleFunc("POST /api/execute", srv.handleExecute)
	mux.HandleFunc("/api/queries", srv.handleSavedQueries)
	mux.HandleFunc("POST /api/queries/{id}/run", srv.handleRunSaved)

	static, err := fs.Sub(webFS, "web")
	if err != nil {
		log.Fatal(err)
	}
	mux.Handle("/", http.FileServer(http.FS(static)))

	addr := os.Getenv("ADDR")
	if addr == "" {
		addr = ":8080"
	}
	log.Printf("审计日志自然语言检索服务启动: http://localhost%s", addr)
	log.Printf("角色通过 X-Role 请求头指定: admin / auditor / viewer (默认 viewer)")
	log.Fatal(http.ListenAndServe(addr, mux))
}
