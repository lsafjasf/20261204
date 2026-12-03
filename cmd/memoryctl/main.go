// Command memoryctl is the operator entry point for the long-term memory
// service: it runs the scripted export/migration/import/rollback demo and
// serves the API-driven console (memory library at / and migration page at
// /migrate). It uses only the Go 1.24 standard library.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"memorymigrate/internal/memory"
)

func main() {
	args := os.Args[1:]
	cmd := "serve"
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		cmd = args[0]
		args = args[1:]
	}

	fs := flag.NewFlagSet("memoryctl "+cmd, flag.ContinueOnError)
	fs.SetOutput(os.Stdout)
	dataDir := fs.String("data", "artifacts/memory", "记忆数据目录（state.json / legacy-snapshots / exports / archive）")
	addr := fs.String("addr", "127.0.0.1:18080", "HTTP 监听地址；demo 传 -addr \"\" 只执行流程")
	exporter := fs.String("exporter", "memoryctl-demo", "导出包 exporter 字段")
	reset := fs.Bool("reset", false, "demo 前清空数据目录中的受管产物（保留旧快照种子）")
	pkgFile := fs.String("file", "", "import/export 子命令使用的文件路径")
	runID := fs.String("run", "", "rollback 子命令的迁移运行 ID（mig_xxx）")

	if err := fs.Parse(args); err != nil {
		if err == flag.ErrHelp {
			fs.Usage()
			return
		}
		os.Exit(2)
	}

	switch cmd {
	case "serve":
		runServe(*dataDir, *addr, *exporter)
	case "demo":
		runDemo(*dataDir, *addr, *exporter, *reset)
	case "migrate":
		runMigrate(*dataDir, *exporter)
	case "export":
		runExport(*dataDir, *exporter, *pkgFile)
	case "import":
		runImport(*dataDir, *exporter, *pkgFile)
	case "rollback":
		runRollback(*dataDir, *runID)
	case "help", "-h", "--help":
		printUsage()
	default:
		fmt.Fprintf(os.Stderr, "未知子命令 %q\n\n", cmd)
		printUsage()
		os.Exit(2)
	}
}

func printUsage() {
	fmt.Println(`memoryctl — 长期记忆导出 / 迁移 / 重新导入（Go 1.24 标准库）

用法:
  memoryctl serve  [-data DIR] [-addr HOST:PORT] [-exporter NAME]
  memoryctl demo   [-data DIR] [-addr HOST:PORT] [-reset] [-exporter NAME]
  memoryctl migrate[-data DIR] [-exporter NAME]
  memoryctl export [-data DIR] [-file OUT.json] [-exporter NAME]
  memoryctl import [-data DIR] [-file PKG.json]
  memoryctl rollback [-data DIR] [-run mig_xxx]

默认数据目录: artifacts/memory（仓库内已带本地 mock 旧快照与参考归档）
默认控制台:   http://127.0.0.1:18080/        记忆库
             http://127.0.0.1:18080/migrate 迁移控制台（接口驱动）`)
}

func newServiceOrExit(dataDir, exporter string) *memory.Service {
	svc, err := memory.NewService(dataDir, exporter)
	if err != nil {
		fmt.Fprintf(os.Stderr, "初始化失败: %v\n", err)
		os.Exit(1)
	}
	return svc
}

func runServe(dataDir, addr, exporter string) {
	svc := newServiceOrExit(dataDir, exporter)
	srv := memory.NewServer(svc)
	fmt.Printf("数据目录: %s\n", absOr(dataDir))
	fmt.Printf("记忆库页面:   http://%s/\n", addr)
	fmt.Printf("迁移控制台:   http://%s/migrate\n", addr)
	if err := srv.ListenAndServe(addr); err != nil {
		fmt.Fprintf(os.Stderr, "HTTP 服务退出: %v\n", err)
		os.Exit(1)
	}
}

func runDemo(dataDir, addr, exporter string, reset bool) {
	if reset {
		for _, p := range []string{"state.json", "exports", "archive"} {
			_ = os.RemoveAll(filepath.Join(dataDir, p))
		}
		fmt.Printf("已重置数据目录受管产物: %s\n", dataDir)
	}
	result, err := memory.RunDemo(dataDir, os.Stdout)
	if err != nil {
		fmt.Fprintf(os.Stderr, "演示失败: %v\n", err)
		os.Exit(1)
	}
	if addr == "" {
		return
	}
	svc := newServiceOrExit(dataDir, exporter)
	srv := memory.NewServer(svc)
	fmt.Printf("\n演示数据已就绪（run1=%s run2=%s 导出=%s），启动接口服务…\n",
		result.Run1ID, result.Run2ID, result.ExportID)
	if err := srv.ListenAndServe(addr); err != nil {
		fmt.Fprintf(os.Stderr, "HTTP 服务退出: %v\n", err)
		os.Exit(1)
	}
}

func runMigrate(dataDir, exporter string) {
	svc := newServiceOrExit(dataDir, exporter)
	run, err := svc.RunMigration()
	if err != nil {
		fmt.Fprintf(os.Stderr, "迁移失败: %v\n", err)
		os.Exit(1)
	}
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	_ = enc.Encode(run)
}

func runExport(dataDir, exporter, outFile string) {
	svc := newServiceOrExit(dataDir, exporter)
	pkg, file, err := svc.Export()
	if err != nil {
		fmt.Fprintf(os.Stderr, "导出失败: %v\n", err)
		os.Exit(1)
	}
	fmt.Printf("导出包已写入: %s（记忆 %d 条，墓碑 %d 条，校验和 %s）\n",
		file, len(pkg.Memories), len(pkg.Tombstones), pkg.Checksum)
	if outFile != "" {
		raw, _ := json.MarshalIndent(pkg, "", "  ")
		if err := os.WriteFile(outFile, append(raw, '\n'), 0o644); err != nil {
			fmt.Fprintf(os.Stderr, "写出 %s 失败: %v\n", outFile, err)
			os.Exit(1)
		}
		fmt.Printf("副本已写出: %s\n", outFile)
	}
}

func runImport(dataDir, exporter, pkgFile string) {
	if pkgFile == "" {
		fmt.Fprintln(os.Stderr, "import 需要 -file 指定导出包 JSON")
		os.Exit(2)
	}
	raw, err := os.ReadFile(pkgFile)
	if err != nil {
		fmt.Fprintf(os.Stderr, "读取包失败: %v\n", err)
		os.Exit(1)
	}
	pkg, err := memory.ParseExportPackage(raw)
	if err != nil {
		fmt.Fprintf(os.Stderr, "%v\n", err)
		os.Exit(1)
	}
	svc := newServiceOrExit(dataDir, exporter)
	report, err := svc.ImportPackage(pkg)
	if err != nil {
		fmt.Fprintf(os.Stderr, "导入失败: %v\n", err)
		os.Exit(1)
	}
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	_ = enc.Encode(report)
}

func runRollback(dataDir, runID string) {
	if runID == "" {
		fmt.Fprintln(os.Stderr, "rollback 需要 -run 指定迁移运行 ID（mig_xxx）")
		os.Exit(2)
	}
	svc := newServiceOrExit(dataDir, "memoryctl")
	run, err := svc.RollbackRun(runID)
	if err != nil {
		fmt.Fprintf(os.Stderr, "回滚失败: %v\n", err)
		os.Exit(1)
	}
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	_ = enc.Encode(run)
}

func absOr(p string) string {
	if abs, err := filepath.Abs(p); err == nil {
		return abs
	}
	return p
}
