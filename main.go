package main

import (
	"embed"
	"io/fs"
	"log"
	"net/http"
)

//go:embed static
var staticFS embed.FS

func main() {
	store, err := NewStore("data/store.json")
	if err != nil {
		log.Fatalf("初始化存储失败: %v", err)
	}
	srv := &Server{store: store}

	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/search", srv.handleSearch)
	mux.HandleFunc("GET /api/rankings", srv.handleRankings)

	static, err := fs.Sub(staticFS, "static")
	if err != nil {
		log.Fatal(err)
	}
	mux.Handle("GET /", http.FileServerFS(static))

	addr := ":8080"
	log.Printf("混合检索服务已启动: http://localhost%s （检索页 / ，排序页 /rankings.html）", addr)
	log.Fatal(http.ListenAndServe(addr, mux))
}
