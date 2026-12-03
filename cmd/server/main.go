package main

import (
	"flag"
	"log"
	"net/http"
	"time"

	"escsearch/internal/api"
	"escsearch/internal/store"
	"escsearch/internal/strategy"
)

func main() {
	addr := flag.String("addr", ":8080", "HTTP 监听地址")
	dataDir := flag.String("data", "data/sessions", "会话 JSON 存储目录")
	budget := flag.Int("budget", strategy.DefaultBudget, "默认检索预算")
	stepDelay := flag.Duration("step-delay", 300*time.Millisecond, "每级执行前的模拟延迟，便于观察暂停")
	flag.Parse()

	fileStore, err := store.NewFileStore(*dataDir)
	if err != nil {
		log.Fatalf("初始化存储失败: %v", err)
	}
	engine := strategy.NewEngine(fileStore, strategy.DefaultLevels, strategy.DefaultConfidenceGate)
	engine.SetStepDelay(*stepDelay)

	handler := api.NewHandler(engine, fileStore, *budget)
	server := &http.Server{
		Addr:              *addr,
		Handler:           handler.Routes(),
		ReadHeaderTimeout: 5 * time.Second,
	}
	log.Printf("检索升级服务已启动：http://localhost%s （策略页 /api/strategy，看板 /）", *addr)
	log.Printf("会话 JSON 落盘目录：%s", *dataDir)
	if err := server.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		log.Fatalf("服务退出: %v", err)
	}
}
