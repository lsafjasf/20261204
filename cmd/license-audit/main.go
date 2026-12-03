// Command license-audit is the CLI for the knowledge citation license audit:
// seed a deterministic workspace, run the audit, resolve conflicts, export
// audit records, serve the JSON API + web console, or run the local mock
// license portal standalone.
package main

import (
	"context"
	"embed"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"text/tabwriter"
	"time"

	"github.com/lsafjasf/20261204/licenseaudit/internal/audit"
	"github.com/lsafjasf/20261204/licenseaudit/internal/httpapi"
	"github.com/lsafjasf/20261204/licenseaudit/internal/mock"
	"github.com/lsafjasf/20261204/licenseaudit/internal/model"
	"github.com/lsafjasf/20261204/licenseaudit/internal/seed"
	"github.com/lsafjasf/20261204/licenseaudit/internal/store"
)

//go:embed web
var embeddedWeb embed.FS

const defaultRoot = "data"

func main() {
	log.SetFlags(log.LstdFlags | log.Lmicroseconds)
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}
	command := os.Args[1]
	var err error
	switch command {
	case "seed":
		err = runSeed(os.Args[2:])
	case "audit":
		err = runAudit(os.Args[2:])
	case "resolve":
		err = runResolve(os.Args[2:])
	case "export":
		err = runExport(os.Args[2:])
	case "serve":
		err = runServe(os.Args[2:])
	case "mock":
		err = runMock(os.Args[2:])
	case "version":
		fmt.Println("license-audit 1.0 — Go 1.24 标准库 · 仅依赖标准库")
	case "help", "-h", "--help":
		usage()
	default:
		fmt.Fprintf(os.Stderr, "未知子命令 %q\n\n", command)
		usage()
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "错误: %v\n", err)
		os.Exit(1)
	}
}

func usage() {
	fmt.Print(`知识引用许可审计 license-audit

用法:
  license-audit seed   [--root data]                 生成种子数据（注册表 + mock 夹具）
  license-audit audit  [--root data] [--at RFC3339] [--mock-url URL]
      执行许可审计：读取许可证页、判定用途/地区/有效期、获取 mock 替换建议并写冲突台账
  license-audit resolve [--root data] --all          自动处理全部开放冲突
  license-audit resolve [--root data] --id CF-0001 --action replace --candidate ALT-xxx
  license-audit resolve [--root data] --id CF-0002 --action mark_unusable --reason "..."
  license-audit export  [--root data] [--format json|csv] [--at RFC3339]
      运行审计并导出报告，同时写导出台账（状态/处理状态/历史快照）
  license-audit serve  [--addr 127.0.0.1:8090] [--root data] [--mock-url URL]
      启动 HTTP API 与网页控制台（默认内置本地 mock）
  license-audit mock serve [--addr 127.0.0.1:8091] [--root data]
      单独启动本地 mock 许可门户（许可证页 + 替换建议）
  license-audit version

环境变量: LICENSE_AUDIT_ROOT 可设置默认 --root。
`)
}

func rootDefault() string {
	if v := os.Getenv("LICENSE_AUDIT_ROOT"); v != "" {
		return v
	}
	return defaultRoot
}

func parseAuditAt(s string) (time.Time, error) {
	if s == "" {
		return time.Time{}, nil
	}
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t, nil
	}
	if t, err := time.Parse("2006-01-02", s); err == nil {
		return t.UTC(), nil
	}
	return time.Time{}, fmt.Errorf("无法解析时间 %q（支持 RFC3339 或 YYYY-MM-DD）", s)
}

// workspace bundles the store and the optional in-process mock.
type workspace struct {
	st      *store.Store
	mockSrv *mock.Server
	client  *mock.Client
	mockURL string
}

func (w *workspace) close() {
	if w.mockSrv != nil {
		w.mockSrv.Close()
	}
}

// openWorkspace ensures seed data exists and connects (or starts) the mock.
func openWorkspace(root, mockURL string) (*workspace, error) {
	st := store.New(root)
	if _, _, err := seed.Ensure(root); err != nil {
		return nil, fmt.Errorf("初始化种子数据: %w", err)
	}
	ws := &workspace{st: st, mockURL: mockURL}
	if mockURL == "" {
		srv, err := mock.StartFile(st.MockFixturePath())
		if err != nil {
			return nil, err
		}
		ws.mockSrv = srv
		ws.mockURL = srv.URL()
	}
	ws.client = mock.NewClient(ws.mockURL)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := ws.client.Ping(ctx); err != nil {
		ws.close()
		return nil, fmt.Errorf("本地 mock 不可用（%s）: %w；可先运行 `license-audit mock serve`", ws.mockURL, err)
	}
	return ws, nil
}

func runSeed(args []string) error {
	fs := flag.NewFlagSet("seed", flag.ContinueOnError)
	root := fs.String("root", rootDefault(), "工作区根目录")
	if err := fs.Parse(args); err != nil {
		return err
	}
	sc, err := seed.Write(*root)
	if err != nil {
		return err
	}
	fmt.Printf("种子数据已写入 %s\n", *root)
	fmt.Printf("  注册表: %s（%d 个来源，%d 条引用）\n", store.New(*root).RegistryPath(), len(sc.Registry.Sources), len(sc.Registry.Citations))
	fmt.Printf("  mock 夹具: %s（%d 个许可证页，%d 个替换候选，%d 条规则）\n",
		store.New(*root).MockFixturePath(), len(sc.Fixture.Pages), len(sc.Fixture.Catalog), len(sc.Fixture.Rules))
	return nil
}

func runMock(args []string) error {
	if len(args) == 0 || args[0] != "serve" {
		return errors.New("用法: license-audit mock serve [--addr ADDR] [--root DIR]")
	}
	fs := flag.NewFlagSet("mock-serve", flag.ContinueOnError)
	addr := fs.String("addr", "127.0.0.1:8091", "mock 监听地址")
	root := fs.String("root", rootDefault(), "工作区根目录")
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}
	if _, _, err := seed.Ensure(*root); err != nil {
		return err
	}
	fx, err := mock.LoadFixture(store.New(*root).MockFixturePath())
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	fmt.Printf("本地 mock 许可门户监听 http://%s （夹具 %s）\n", *addr, store.New(*root).MockFixturePath())
	return mock.RunStandalone(ctx, *addr, fx)
}

func runAudit(args []string) error {
	fs := flag.NewFlagSet("audit", flag.ContinueOnError)
	root := fs.String("root", rootDefault(), "工作区根目录")
	atStr := fs.String("at", "", "审计时点 RFC3339（默认当前时间）")
	mockURL := fs.String("mock-url", os.Getenv("MOCK_URL"), "外部 mock 地址（默认进程内启动）")
	if err := fs.Parse(args); err != nil {
		return err
	}
	at, err := parseAuditAt(*atStr)
	if err != nil {
		return err
	}
	ws, err := openWorkspace(*root, *mockURL)
	if err != nil {
		return err
	}
	defer ws.close()

	svc := audit.New(ws.st, ws.client, ws.client)
	report, err := svc.Run(context.Background(), audit.RunOptions{At: at, Actor: "cli:audit", MockURL: ws.mockURL})
	if err != nil {
		return err
	}
	printReport(report, ws.st)
	return nil
}

func runResolve(args []string) error {
	fs := flag.NewFlagSet("resolve", flag.ContinueOnError)
	root := fs.String("root", rootDefault(), "工作区根目录")
	all := fs.Bool("all", false, "自动处理全部开放冲突")
	id := fs.String("id", "", "冲突记录 ID，如 CF-0001")
	action := fs.String("action", "", "replace | mark_unusable | close")
	candidate := fs.String("candidate", "", "替换候选来源 ID（replace 时必填）")
	reason := fs.String("reason", "", "处理原因（mark_unusable 时建议提供）")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if _, _, err := seed.Ensure(*root); err != nil {
		return err
	}
	svc := audit.New(store.New(*root), nil, nil)

	if *all {
		result, err := svc.ResolveAll("cli:resolve-all")
		if err != nil {
			return err
		}
		fmt.Printf("批量处理完成：共 %d 条；采用替换 %d 条 %v；判定不可用 %d 条 %v\n",
			len(result.Processed), len(result.Replaced), result.Replaced, len(result.Blocked), result.Blocked)
		return nil
	}
	if *id == "" || *action == "" {
		return errors.New("resolve 需要 --id 与 --action，或使用 --all")
	}
	rec, err := svc.Resolve(*id, *action, *candidate, *reason, "cli:resolve")
	if err != nil {
		return err
	}
	fmt.Printf("冲突 %s 已处理：状态=%s（%s），处理状态=%s（%s），历史快照 %d 条\n",
		rec.ID, rec.Status, model.ConflictStatusLabel(rec.Status),
		rec.ProcessingStatus, model.ProcessingLabel(rec.ProcessingStatus), len(rec.History))
	if rec.Decision != nil {
		fmt.Printf("  决策: %s%s — %s\n", rec.Decision.Action,
			optionalSource(rec.Decision.EffectiveSourceID), rec.Decision.Reason)
	}
	return nil
}

func optionalSource(id string) string {
	if id == "" {
		return ""
	}
	return " → " + id
}

func runExport(args []string) error {
	fs := flag.NewFlagSet("export", flag.ContinueOnError)
	root := fs.String("root", rootDefault(), "工作区根目录")
	format := fs.String("format", "json", "导出格式 json|csv")
	atStr := fs.String("at", "", "审计时点 RFC3339（默认当前时间）")
	mockURL := fs.String("mock-url", os.Getenv("MOCK_URL"), "外部 mock 地址")
	if err := fs.Parse(args); err != nil {
		return err
	}
	at, err := parseAuditAt(*atStr)
	if err != nil {
		return err
	}
	ws, err := openWorkspace(*root, *mockURL)
	if err != nil {
		return err
	}
	defer ws.close()

	svc := audit.New(ws.st, ws.client, ws.client)
	report, err := svc.Run(context.Background(), audit.RunOptions{At: at, Actor: "cli:audit-export", MockURL: ws.mockURL})
	if err != nil {
		return err
	}
	rec, err := svc.Export(report, *format, "cli:export")
	if err != nil {
		return err
	}
	fmt.Printf("导出完成：%s（格式 %s，状态=%s，处理状态=%s，%d 字节）\n",
		rec.ID, rec.Format, rec.Status, rec.ProcessingStatus, rec.Bytes)
	fmt.Printf("  文件: %s\n", rec.FilePath)
	fmt.Printf("  台账: %s（历史快照 %d 条）\n", ws.st.ExportsPath(), len(rec.History))
	return nil
}

func runServe(args []string) error {
	flagSet := flag.NewFlagSet("serve", flag.ContinueOnError)
	addr := flagSet.String("addr", envOrDefault("ADDR", "127.0.0.1:8090"), "HTTP 监听地址")
	root := flagSet.String("root", rootDefault(), "工作区根目录")
	mockURL := flagSet.String("mock-url", os.Getenv("MOCK_URL"), "外部 mock 地址（默认进程内启动）")
	if err := flagSet.Parse(args); err != nil {
		return err
	}
	ws, err := openWorkspace(*root, *mockURL)
	if err != nil {
		return err
	}
	defer ws.close()

	svc := audit.New(ws.st, ws.client, ws.client)
	webSub, err := fs.Sub(embeddedWeb, "web")
	if err != nil {
		return err
	}
	handler := httpapi.New(svc, ws.st, webSub, ws.mockURL)
	server := &http.Server{
		Addr:              *addr,
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = server.Shutdown(shutdownCtx)
	}()
	fmt.Printf("知识引用许可审计控制台: http://%s/\n", *addr)
	fmt.Printf("  API 健康检查: http://%s/api/healthz\n", *addr)
	fmt.Printf("  本地 mock: %s\n", ws.mockURL)
	fmt.Printf("  工作区: %s\n", *root)
	if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

func envOrDefault(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func printReport(report *model.AuditReport, st *store.Store) {
	fmt.Printf("\n审计运行 %s（审计时点 %s，mock=%s）\n", report.RunID, report.AuditAt.Format(time.RFC3339), report.MockURL)
	fmt.Printf("引用 %d 条：合规 %d，冲突 %d；台账状态 待处理 %d / 已解决 %d / 不可用 %d / 已关闭 %d（可替换就绪 %d）\n\n",
		report.Summary.Total, report.Summary.Compliant, report.Summary.Conflict,
		report.Summary.Open, report.Summary.Resolved, report.Summary.Blocked, report.Summary.Closed,
		report.Summary.ReplacementReady)

	w := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
	_, _ = fmt.Fprintln(w, "引用\t来源\t地区\t判定\t冲突维度\t冲突记录")
	for _, f := range report.Findings {
		kinds := make([]string, 0, len(f.Violations))
		for _, v := range f.Violations {
			kinds = append(kinds, string(v.Kind))
		}
		verdict := "合规"
		conflictID := "-"
		if f.Verdict == "conflict" {
			verdict = "冲突"
			conflictID = f.ConflictID
		}
		_, _ = fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\t%s\n",
			f.Citation.ID, f.Source.ID, f.Citation.Region, verdict, stringsJoin(kinds, ","), conflictID)
	}
	_ = w.Flush()

	fmt.Printf("\n冲突台账: %s\n", st.ConflictsPath())
	fmt.Printf("审计报告: %s\n", st.ReportPath(report.RunID))
	fmt.Println("下一步: `license-audit resolve --all` 自动应用替换或判定不可用，随后 `license-audit export --format json` 导出。")
}

func stringsJoin(items []string, sep string) string {
	out := ""
	for i, item := range items {
		if i > 0 {
			out += sep
		}
		out += item
	}
	return out
}
