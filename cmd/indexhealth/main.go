// Command indexhealth runs the index health check, difference ledger,
// rebuild plan, item-by-item repair, validated switch and health page.
//
// All counting/hashing/orphan logic uses the Go 1.24 standard library;
// content comparison results are served by a local mock.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/lsafjasf/20261204/indexhealth/internal/mock"
	"github.com/lsafjasf/20261204/indexhealth/internal/seed"
	"github.com/lsafjasf/20261204/indexhealth/internal/service"
	"github.com/lsafjasf/20261204/indexhealth/internal/web"
)

func main() {
	os.Exit(run(os.Args[1:]))
}

func run(args []string) int {
	if len(args) == 0 {
		usage(os.Stdout)
		return 0
	}
	cmd := args[0]
	rest := args[1:]
	switch cmd {
	case "seed":
		return cmdSeed(rest)
	case "check":
		return cmdCheck(rest)
	case "plan":
		return cmdPlan(rest)
	case "repair":
		return cmdRepair(rest)
	case "validate":
		return cmdValidate(rest)
	case "switch":
		return cmdSwitch(rest)
	case "serve":
		return cmdServe(rest)
	case "-h", "--help", "help":
		usage(os.Stdout)
		return 0
	default:
		fmt.Fprintf(os.Stderr, "未知子命令: %s\n\n", cmd)
		usage(os.Stderr)
		return 2
	}
}

func usage(w *os.File) {
	fmt.Fprint(w, `indexhealth — 索引健康检查 / 重建计划 / 逐项修复 / 切换闸门 / 健康页

用法:
  indexhealth seed    [--root data]                 生成确定性本地夹具场景（含各类差异）
  indexhealth check   [--root data] [--reports reports] [--mock-url URL] [--strict]
                      核对文档数/分片数/内容哈希/权限标签/孤儿片段，写 differences.json
  indexhealth plan    [--root data] [--reports reports] [--mock-url URL]
                      检查并生成 rebuild-plan.json
  indexhealth repair  --diff D-001 | --all | --plan [--root data] [--reports reports]
                      逐项修复差异 / 修复全部 / 按重建计划执行
  indexhealth validate [--root data] [--reports reports] [--mock-url URL]
                      仅运行 文档数+片段数+内容哈希 切换闸门
  indexhealth switch  [--root data] [--reports reports] [--mock-url URL]
                      闸门通过后原子切换 state/active.json
  indexhealth serve   [--addr 127.0.0.1:8080] [--root data] [--reports reports]
                      启动健康页与 JSON API

默认在当前目录的 data/ 工作区与 reports/ 报告目录下运行；check 默认不因差异返回非零，
加 --strict 时存在未修复差异则退出码为 3。
`)
}

type commonFlags struct {
	root    string
	reports string
	mockURL string
}

func registerCommon(fs *flag.FlagSet, c *commonFlags) {
	fs.StringVar(&c.root, "root", "data", "本地索引工作区根目录（corpus/index/mock/state）")
	fs.StringVar(&c.reports, "reports", "reports", "JSON 报告输出目录")
	fs.StringVar(&c.mockURL, "mock-url", "", "本地内容比对 mock 地址；留空则自动启动进程内 mock")
}

// setupService starts the in-process mock when no external URL is given.
func setupService(c commonFlags) (*service.Service, func(), error) {
	mockURL := c.mockURL
	var closeMock func()
	if mockURL == "" {
		srv, err := mock.StartFile(mock.DefaultFixturePath(c.root))
		if err != nil {
			return nil, nil, fmt.Errorf("启动本地内容 mock: %w（可先运行 `indexhealth seed --root %s`）", err, c.root)
		}
		mockURL = srv.URL()
		closeMock = srv.Close
		log.Printf("本地内容比对 mock 已启动: %s", mockURL)
	}
	svc := service.New(c.root, c.reports, mockURL)
	if err := svc.Mock.Ping(context.Background()); err != nil {
		if closeMock != nil {
			closeMock()
		}
		return nil, nil, fmt.Errorf("连接内容 mock 失败: %w", err)
	}
	return svc, closeMock, nil
}

func cmdSeed(args []string) int {
	fs := flag.NewFlagSet("seed", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	root := fs.String("root", "data", "本地工作区根目录")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if err := seed.Write(*root); err != nil {
		log.Fatalf("seed 失败: %v", err)
	}
	log.Printf("夹具场景已写入 %s（corpus 8 篇文档 / topology 3 分片 4 片段 / 含 8 项 planted 差异）", *root)
	return 0
}

func cmdCheck(args []string) int {
	c := commonFlags{}
	fs := flag.NewFlagSet("check", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	registerCommon(fs, &c)
	strict := fs.Bool("strict", false, "存在未修复差异时以退出码 3 结束")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	svc, closeMock, err := setupService(c)
	if err != nil {
		log.Fatal(err)
	}
	if closeMock != nil {
		defer closeMock()
	}
	report, err := svc.Check(context.Background())
	if err != nil {
		log.Fatalf("健康检查失败: %v", err)
	}
	printCheckReport(os.Stdout, report)
	fmt.Fprintf(os.Stdout, "\n差异清单: %s\n健康报告: %s\n", svc.DifferencesPath(), svc.HealthPath())
	if *strict && report.Summary.Open > 0 {
		return 3
	}
	return 0
}

func cmdPlan(args []string) int {
	c := commonFlags{}
	fs := flag.NewFlagSet("plan", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	registerCommon(fs, &c)
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	svc, closeMock, err := setupService(c)
	if err != nil {
		log.Fatal(err)
	}
	if closeMock != nil {
		defer closeMock()
	}
	p, err := svc.Plan(context.Background())
	if err != nil {
		log.Fatalf("生成重建计划失败: %v", err)
	}
	printPlan(os.Stdout, p)
	fmt.Fprintf(os.Stdout, "\n重建计划: %s\n差异清单: %s\n", svc.PlanPath(), svc.DifferencesPath())
	return 0
}

func cmdRepair(args []string) int {
	c := commonFlags{}
	fs := flag.NewFlagSet("repair", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	registerCommon(fs, &c)
	diffID := fs.String("diff", "", "修复指定差异 ID，例如 D-003")
	all := fs.Bool("all", false, "按计划顺序修复全部未解决差异")
	applyPlan := fs.Bool("plan", false, "执行 rebuild-plan.json 中所有待处理修复步骤")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if *diffID == "" && !*all && !*applyPlan {
		fmt.Fprintln(os.Stderr, "repair 需要指定 --diff D-xxx、--all 或 --plan")
		return 2
	}
	svc, closeMock, err := setupService(c)
	if err != nil {
		log.Fatal(err)
	}
	if closeMock != nil {
		defer closeMock()
	}
	ctx := context.Background()
	switch {
	case *diffID != "":
		out, err := svc.RepairDiff(ctx, *diffID)
		if err != nil {
			log.Fatalf("逐项修复失败: %v", err)
		}
		printRepairOutcome(os.Stdout, out)
	case *all:
		out, err := svc.RepairAll(ctx)
		if err != nil {
			log.Fatalf("批量修复失败: %v", err)
		}
		for _, rec := range out.Records {
			mark := "OK"
			if !rec.OK {
				mark = "ERR"
			}
			fmt.Fprintf(os.Stdout, "[%s] %s %s -> %s\n", mark, rec.DiffID, rec.Action, rec.Note)
		}
		fmt.Fprintf(os.Stdout, "完成：执行 %d 项修复，复核消除 %d 项差异。\n", out.Executed, out.Resolved)
		printPlan(os.Stdout, out.Plan)
	case *applyPlan:
		out, err := svc.ApplyPlan(ctx)
		if err != nil {
			log.Fatalf("执行计划失败: %v", err)
		}
		for _, rec := range out.Records {
			fmt.Fprintf(os.Stdout, "%s %s -> %s\n", rec.DiffID, rec.Action, rec.Note)
		}
		fmt.Fprintf(os.Stdout, "计划执行完成：%d 项动作，台账累计已修复 %d 项。\n", out.Executed, out.Resolved)
		printPlan(os.Stdout, out.Plan)
	}
	fmt.Fprintf(os.Stdout, "\n差异清单: %s\n重建计划: %s\n修复审计: %s\n", svc.DifferencesPath(), svc.PlanPath(), filepath.Join(c.reports, "repair-log.jsonl"))
	return 0
}

func cmdValidate(args []string) int {
	c := commonFlags{}
	fs := flag.NewFlagSet("validate", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	registerCommon(fs, &c)
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	svc, closeMock, err := setupService(c)
	if err != nil {
		log.Fatal(err)
	}
	if closeMock != nil {
		defer closeMock()
	}
	gate, err := svc.Validate(context.Background())
	if err != nil {
		log.Fatalf("闸门校验失败: %v", err)
	}
	printGate(os.Stdout, gate)
	fmt.Fprintf(os.Stdout, "\n闸门报告: %s\n", svc.GatePath())
	if !gate.OK {
		return 3
	}
	return 0
}

func cmdSwitch(args []string) int {
	c := commonFlags{}
	fs := flag.NewFlagSet("switch", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	registerCommon(fs, &c)
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	svc, closeMock, err := setupService(c)
	if err != nil {
		log.Fatal(err)
	}
	if closeMock != nil {
		defer closeMock()
	}
	receipt, err := svc.Switch(context.Background())
	if errors.Is(err, service.ErrGateFailed) {
		fmt.Fprintln(os.Stderr, "切换被拒绝，闸门未通过：")
		if receipt != nil && receipt.Gate != nil {
			printGate(os.Stderr, receipt.Gate)
		}
		fmt.Fprintf(os.Stderr, "回执: %s\n", svc.ReceiptPath())
		return 3
	}
	if err != nil {
		log.Fatalf("切换失败: %v", err)
	}
	fmt.Fprintf(os.Stdout, "切换成功: %s\n回执: %s\n", receipt.Message, svc.ReceiptPath())
	return 0
}

func cmdServe(args []string) int {
	c := commonFlags{}
	addr := "127.0.0.1:8080"
	fs := flag.NewFlagSet("serve", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	registerCommon(fs, &c)
	fs.StringVar(&addr, "addr", addr, "HTTP 监听地址")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	svc, closeMock, err := setupService(c)
	if err != nil {
		log.Fatal(err)
	}
	if closeMock != nil {
		defer closeMock()
	}
	handler := web.New(svc).Handler()
	srv := &http.Server{Addr: addr, Handler: handler, ReadHeaderTimeout: 10 * time.Second}
	log.Printf("索引健康页: http://%s/ （API: /api/health /api/differences /api/plan）", addr)
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Fatalf("HTTP 服务失败: %v", err)
	}
	return 0
}
