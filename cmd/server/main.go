// Command server 启动多智能体路由切换服务。
// 仅使用 Go 1.24 标准库；能力样本来自本地 mock/capabilities.json。
package main

import (
	"context"
	"errors"
	"flag"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/lsafjasf/20261204/internal/handoff"
	"github.com/lsafjasf/20261204/internal/lease"
	"github.com/lsafjasf/20261204/internal/router"
	"github.com/lsafjasf/20261204/internal/server"
	"github.com/lsafjasf/20261204/internal/store"
	"github.com/lsafjasf/20261204/mock"
)

func main() {
	addr := flag.String("addr", envOr("ADDR", ":8080"), "HTTP 监听地址")
	dataDir := flag.String("data", envOr("DATA_DIR", "data"), "JSON 记录目录")
	mockPath := flag.String("mock", envOr("MOCK_CAPABILITIES_PATH", ""), "本地 mock 能力样本路径（留空使用嵌入样本）")
	leaseTTL := flag.Duration("lease-ttl", 30*time.Minute, "副作用租约有效期")
	flag.Parse()

	logger := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	slog.SetDefault(logger)

	reg, err := mock.Load(*mockPath)
	if err != nil {
		logger.Error("加载本地 mock 能力样本失败", "error", err)
		os.Exit(1)
	}
	logger.Info("已加载本地 mock 能力样本", "source", reg.Snapshot().Source, "agents", len(reg.Agents()))

	storePath := *dataDir + "/switch_records.json"
	st, err := store.Open(storePath)
	if err != nil {
		logger.Error("打开 JSON 记录存储失败", "error", err)
		os.Exit(1)
	}
	logger.Info("切换记录 JSON 文件就绪", "path", st.Path(), "records", st.Count())

	lm := lease.NewManager()
	rt := router.New(reg)
	sw := handoff.New(reg, rt, lm, st, handoff.WithLeaseTTL(*leaseTTL))

	srv := server.New(server.Deps{
		Registry: reg, Router: rt, Leases: lm, Store: st, Switch: sw, Logger: logger,
	})

	httpServer := &http.Server{
		Addr:              *addr,
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)
	go func() {
		consoleURL := "http://" + *addr + "/"
		if len(*addr) > 0 && (*addr)[0] == ':' {
			consoleURL = "http://localhost" + *addr + "/"
		}
		logger.Info("HTTP 服务启动", "addr", *addr, "console", consoleURL)
		if err := httpServer.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			logger.Error("HTTP 服务异常", "error", err)
			os.Exit(1)
		}
	}()

	<-stop
	logger.Info("收到退出信号，开始优雅关闭")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := httpServer.Shutdown(ctx); err != nil {
		logger.Error("优雅关闭失败", "error", err)
		os.Exit(1)
	}
	logger.Info("服务已停止")
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
