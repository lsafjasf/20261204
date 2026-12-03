// Command fieldnormalizer 是多来源资料字段归一服务（Go 1.24 标准库，无第三方依赖）。
//
// 用法：
//
//	fieldnormalizer serve   [--addr=:8080] [--data-dir=data] [--mock-dir=mock]
//	fieldnormalizer init    [--data-dir=data] [--mock-dir=mock] [--force]
//	fieldnormalizer recompute [--spec=v2] [--data-dir=data] [--mock-dir=mock] [--spec-path=...]
//	fieldnormalizer verify  [--data-dir=data] [--mock-dir=mock]
//	fieldnormalizer help
//
// 不带子命令时等价于 serve。
package main

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"fieldnormalizer/internal/mockdata"
	"fieldnormalizer/internal/service"
	"fieldnormalizer/internal/web"
)

//go:embed mock
var embeddedMockFS embed.FS

func main() {
	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelInfo}))
	slog.SetDefault(logger)

	if err := run(os.Args[1:]); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return
		}
		fmt.Fprintln(os.Stderr, "错误:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) == 0 {
		return serve(nil)
	}
	cmd, rest := args[0], args[1:]
	switch cmd {
	case "serve", "server":
		return serve(rest)
	case "init":
		return initCmd(rest)
	case "recompute":
		return recomputeCmd(rest)
	case "verify":
		return verifyCmd(rest)
	case "help", "-h", "--help":
		printUsage(os.Stdout)
		return nil
	default:
		printUsage(os.Stderr)
		return fmt.Errorf("未知子命令 %q", cmd)
	}
}

type commonFlags struct {
	dataDir string
	mockDir string
}

func (c *commonFlags) register(fs *flag.FlagSet) {
	c.dataDir = envOr("NORMALIZER_DATA_DIR", "data")
	c.mockDir = ""
	fs.StringVar(&c.dataDir, "data-dir", c.dataDir, "结果/报告/历史 JSON 输出目录")
	fs.StringVar(&c.mockDir, "mock-dir", "", "本地 mock 目录（默认自动使用仓库 mock/ 或内嵌副本）")
}

func loadBundle(c *commonFlags) (*mockdata.Bundle, error) {
	if c.mockDir != "" {
		return mockdata.Load(os.DirFS(c.mockDir), ".")
	}
	if _, err := os.Stat("mock/sources.json"); err == nil {
		// 仓库根目录下存在 mock/：直接读磁盘，方便修改 mock 后重跑。
		return mockdata.Load(os.DirFS("."), "mock")
	}
	return mockdata.Load(embeddedMockFS, "mock")
}

func serve(args []string) error {
	fs := flag.NewFlagSet("serve", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	cf := &commonFlags{}
	cf.register(fs)
	addr := envOr("ADDR", ":8080")
	fs.StringVar(&addr, "addr", addr, "HTTP 监听地址")
	if err := fs.Parse(args); err != nil {
		return err
	}

	bundle, err := loadBundle(cf)
	if err != nil {
		return err
	}
	svc, err := service.New(bundle, cf.dataDir)
	if err != nil {
		return err
	}
	if _, err := svc.Init(); err != nil && !errors.Is(err, service.ErrAlreadyInitialized) {
		return err
	}

	server, err := web.New(svc)
	if err != nil {
		return err
	}
	httpSrv := &http.Server{
		Addr:              addr,
		Handler:           server.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	errCh := make(chan error, 1)
	go func() {
		slog.Info("字段归一服务已启动", "addr", "http://"+addr, "dataDir", cf.dataDir,
			"docs", len(svc.State().Documents), "spec", svc.State().ActiveSpecVersion)
		if err := httpSrv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
	}()

	select {
	case <-ctx.Done():
		slog.Info("收到退出信号，正在关闭服务…")
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		return httpSrv.Shutdown(shutdownCtx)
	case err := <-errCh:
		return err
	}
}

func initCmd(args []string) error {
	fs := flag.NewFlagSet("init", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	cf := &commonFlags{}
	cf.register(fs)
	force := fs.Bool("force", false, "删除已有数据目录后重新全量初始化")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *force {
		if err := os.RemoveAll(cf.dataDir); err != nil {
			return fmt.Errorf("清理数据目录失败: %w", err)
		}
	}
	bundle, err := loadBundle(cf)
	if err != nil {
		return err
	}
	svc, err := service.New(bundle, cf.dataDir)
	if err != nil {
		return err
	}
	result, err := svc.Init()
	if err != nil {
		if errors.Is(err, service.ErrAlreadyInitialized) {
			slog.Info("数据目录已初始化，跳过；如需重建请使用 init --force")
			return nil
		}
		return err
	}
	printJSON(result)
	slog.Info("全量初始化完成", "docs", result.Run.Recomputed,
		"missing", result.Run.MissingCount, "conflicts", result.Run.ConflictCount)
	return nil
}

func recomputeCmd(args []string) error {
	fs := flag.NewFlagSet("recompute", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	cf := &commonFlags{}
	cf.register(fs)
	specName := fs.String("spec", "v2", "目标规范逻辑名（v1/v2）或配合 --spec-version 使用")
	specVersion := fs.String("spec-version", "", "目标规范版本号（如 2026.12.04-r2）")
	specPath := fs.String("spec-path", "", "外部规范 JSON 文件路径")
	if err := fs.Parse(args); err != nil {
		return err
	}
	bundle, err := loadBundle(cf)
	if err != nil {
		return err
	}
	svc, err := service.New(bundle, cf.dataDir)
	if err != nil {
		return err
	}
	result, err := svc.Recompute(service.RecomputeRequest{
		Spec: *specName, SpecVersion: *specVersion, SpecPath: *specPath,
	})
	if err != nil {
		return err
	}
	printJSON(result)
	slog.Info("增量重算完成", "spec", result.Run.SpecVersion,
		"recomputed", result.Recomputed, "skipped", result.Skipped)
	return nil
}

func verifyCmd(args []string) error {
	fs := flag.NewFlagSet("verify", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	cf := &commonFlags{}
	cf.register(fs)
	if err := fs.Parse(args); err != nil {
		return err
	}
	bundle, err := loadBundle(cf)
	if err != nil {
		return err
	}
	svc, err := service.New(bundle, cf.dataDir)
	if err != nil {
		return err
	}
	items := svc.VerifyAll()
	printJSON(items)
	failed := 0
	for _, it := range items {
		if !it.Verified {
			failed++
		}
	}
	if failed > 0 {
		return fmt.Errorf("%d/%d 篇文档指纹核对失败", failed, len(items))
	}
	slog.Info("全部文档核对通过", "docs", len(items))
	return nil
}

func printJSON(v any) {
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	_ = enc.Encode(v)
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func printUsage(w io.Writer) {
	fmt.Fprintln(w, `fieldnormalizer — 多来源资料字段归一 Go 1.24 标准库服务

用法:
  fieldnormalizer [serve] [flags]   启动 HTTP 服务（无子命令时默认）
  fieldnormalizer init [flags]      用默认 mock 规范全量初始化 data/
  fieldnormalizer recompute [flags] 按规范变化增量重算受影响文档
  fieldnormalizer verify [flags]    重算并核对全部文档 SHA-256 指纹
  fieldnormalizer help              显示本帮助

通用 flags:
  --data-dir string   JSON 输出目录（默认 data，环境变量 NORMALIZER_DATA_DIR）
  --mock-dir string   本地 mock 目录（默认自动探测仓库 mock/ 或内嵌副本）

serve flags:
  --addr string       监听地址（默认 :8080，环境变量 ADDR）

recompute flags:
  --spec string       规范逻辑名 v1|v2（默认 v2）
  --spec-version str  按规范版本号选择
  --spec-path string  外部规范 JSON 路径

示例:
  go run . init
  go run . recompute --spec v2
  go run . serve --addr 127.0.0.1:8080
  bash scripts/demo.sh`)
}
