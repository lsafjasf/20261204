package main

import (
	"log"
	"net/http"
	"os"
)

func envOr(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}

func main() {
	addr := envOr("PROMPT_GOVERNANCE_ADDR", ":8080")
	dataPath := envOr("PROMPT_GOVERNANCE_DATA", "data/prompt-governance.json")
	svc := NewService(NewStore(dataPath))
	if err := svc.Bootstrap(); err != nil {
		log.Fatalf("初始化提示词治理状态失败: %v", err)
	}
	server := NewServer(svc)
	log.Printf("提示词冲突裁决台已启动: http://localhost%s", addr)
	log.Printf("JSON 状态文件（裁决理由 + 历史版本）: %s", dataPath)
	if err := http.ListenAndServe(addr, server.Routes()); err != nil {
		log.Fatalf("服务退出: %v", err)
	}
}
