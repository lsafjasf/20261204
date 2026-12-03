// Command contractgate runs the structured-output contract compatibility
// detection, pre-release report generation, migration with in-flight binding
// and rollback drills, and serves the result-driven migration page.
package main

import (
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"

	"github.com/lsafjasf/20261204/contractgate/internal/compat"
	"github.com/lsafjasf/20261204/contractgate/internal/gateway"
	"github.com/lsafjasf/20261204/contractgate/internal/migration"
)

const defaultAddr = "127.0.0.1:18096"

func main() {
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}
	switch os.Args[1] {
	case "check":
		runCheck(os.Args[2:])
	case "demo":
		runDemo(os.Args[2:])
	case "migrate":
		runMigrate(os.Args[2:])
	case "serve":
		runServe(os.Args[2:])
	case "-h", "--help", "help":
		usage()
	default:
		fmt.Fprintf(os.Stderr, "unknown command %q\n\n", os.Args[1])
		usage()
		os.Exit(2)
	}
}

func usage() {
	fmt.Println(`contractgate — 结构化输出契约发布兼容性工具（Go 1.24 标准库）

用法:
  contractgate check   [--root .] [--out report] [--artifacts artifacts]
                       检测旧提示词/调用方/解析器兼容性，产出报告与迁移页
  contractgate demo    [--root .] [--out report] [--artifacts artifacts]
                       完整流程：检测 + 成功发布（含在途绑定）+ 失败回滚演练
  contractgate migrate [--root .] [--out report] [--artifacts artifacts]
                       [--scenario success|rollback]  执行单次迁移/回滚
  contractgate serve   [--root .] [--addr 127.0.0.1:18096]
                       启动 HTTP 网关与实时迁移页 /migration

产物:
  report/compat-report.json    字段映射/必填/枚举差异 + 失败字段全量结果
  report/compat-report.md      人类可读报告
  report/compat-versions.json  旧提示词/调用方/解析器版本清单
  artifacts/compat-versions.json  同上（artifacts 目录副本）
  report/migration.html        由结果渲染的迁移页（含兼容性失败字段表）
  report/migration-state.json / migration-state-rollback.json / demo-result.json`)
}

type commonFlags struct {
	root      string
	out       string
	artifacts string
}

func registerCommon(fs *flag.FlagSet) *commonFlags {
	c := &commonFlags{root: ".", out: "report", artifacts: "artifacts"}
	fs.StringVar(&c.root, "root", c.root, "workspace root containing contracts/ and mock/")
	fs.StringVar(&c.out, "out", c.out, "output report directory")
	fs.StringVar(&c.artifacts, "artifacts", c.artifacts, "artifacts directory for versions JSON copy")
	return c
}

func newFlagSet(name string) *flag.FlagSet {
	return flag.NewFlagSet(name, flag.ExitOnError)
}

func runCheck(args []string) {
	fs := newFlagSet("check")
	c := registerCommon(fs)
	fs.Parse(args)

	in, paths, err := migration.RunCheck(migration.Config{
		Root: c.root, OutDir: c.out, ArtifactsDir: c.artifacts,
	})
	if err != nil {
		log.Fatalf("check failed: %v", err)
	}
	printSummary("CHECK", in.Report)
	fmt.Printf("报告 JSON  : %s\n", paths.ReportJSON)
	fmt.Printf("报告 Markdown: %s\n", paths.ReportMarkdown)
	fmt.Printf("版本 JSON  : %s\n", paths.VersionsJSON)
	fmt.Printf("Artifacts  : %s\n", paths.ArtifactsJSON)
	fmt.Printf("迁移页     : %s\n", paths.PageHTML)
}

func runDemo(args []string) {
	fs := newFlagSet("demo")
	c := registerCommon(fs)
	fs.Parse(args)

	out, err := migration.RunDemo(migration.Config{
		Root: c.root, OutDir: c.out, ArtifactsDir: c.artifacts,
	})
	if err != nil {
		log.Fatalf("demo failed: %v", err)
	}
	printSummary("DEMO", out.Inputs.Report)
	fmt.Printf("成功发布状态: %s（active=%s）\n", out.Success.View.Status, out.Success.View.ActiveContract)
	fmt.Printf("回滚演练状态: %s（active=%s）\n", out.Rollback.View.Status, out.Rollback.View.ActiveContract)
	fmt.Printf("回滚原因: %s\n", out.Rollback.View.Rollback.Reason)
	fmt.Printf("在途绑定: v1 飞行 %d 个全部按原契约完成；v2 新请求 %d 个\n",
		len(out.Success.Flight.InFlightBoundV1), len(out.Success.Flight.NewRequestsBoundV2))
	fmt.Printf("\n产物:\n  %s\n  %s\n  %s\n  %s\n  %s\n  %s\n  %s\n  %s\n",
		out.Paths.ReportJSON, out.Paths.ReportMarkdown, out.Paths.VersionsJSON,
		out.Paths.ArtifactsJSON, out.Paths.PageHTML, out.Paths.StateJSON,
		out.Paths.RollbackState, out.Paths.DemoResult)
}

func runMigrate(args []string) {
	fs := newFlagSet("migrate")
	c := registerCommon(fs)
	scenario := fs.String("scenario", "success", "migration scenario: success|rollback")
	fs.Parse(args)

	out, err := migration.RunMigrate(migration.Config{
		Root: c.root, OutDir: c.out, ArtifactsDir: c.artifacts, Scenario: *scenario,
	})
	if err != nil {
		log.Fatalf("migrate failed: %v", err)
	}
	printSummary("MIGRATE "+*scenario, out.Inputs.Report)
	fmt.Printf("迁移状态: %s；active=%s\n", out.View.Status, out.View.ActiveContract)
	if out.View.Rollback != nil {
		fmt.Printf("已回滚至: %s；原因: %s\n", out.View.Rollback.RestoredActive, out.View.Rollback.Reason)
	}
	fmt.Printf("状态文件: %s\n迁移页  : %s\n", out.Paths.StateJSON, out.Paths.PageHTML)
}

func runServe(args []string) {
	fs := newFlagSet("serve")
	c := registerCommon(fs)
	addr := fs.String("addr", defaultAddr, "HTTP listen address")
	fs.Parse(args)

	in, err := migration.LoadInputs(c.root)
	if err != nil {
		log.Fatalf("load inputs: %v", err)
	}
	reg := gateway.NewRegistry(in.V1, in.V2)
	srv := gateway.NewServer(reg, in.Report)
	log.Printf("contractgate serve on http://%s (migration page: /migration)", *addr)
	log.Printf("contracts: %s -> %s (active=%s)", in.Report.OldContract, in.Report.NewContract, reg.Active())
	if err := http.ListenAndServe(*addr, srv.Handler()); err != nil {
		log.Fatal(err)
	}
}

func printSummary(label string, r *compat.Report) {
	s := r.Summary
	fmt.Printf("\n[%s] 契约 %s → %s（%s）\n", label, r.OldContract, r.NewContract, r.Toolchain)
	fmt.Printf("检测对象 %d（提示词 %d / 调用方 %d / 解析器 %d）：原生兼容 %d，映射后兼容 %d，必须升级 %d\n",
		s.ActorsTotal, s.Prompts, s.Callers, s.Parsers, s.NativeCompatible, s.MapViaAdapter, s.MustUpgrade)
	fmt.Printf("兼容性失败字段记录 %d 条（阻断 %d，不同字段路径 %d）；Schema 破坏性差异 %d 项\n",
		s.FindingsTotal, s.BlockingFields, s.FailureFields, r.Diff.BreakingCount)
}
