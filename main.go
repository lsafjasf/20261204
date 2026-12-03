// Command kbtestgen 是知识库测试集生成器的控制面入口：
// 既提供 CLI（generate/import-material/review/...），也启动 Go 1.24
// 标准库 HTTP 服务与按批次审核页。全部逻辑位于 internal 包，无第三方依赖。
package main

import (
	"context"
	"embed"
	"encoding/json"
	"flag"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"kbtestgen/internal/mockdata"
	"kbtestgen/internal/model"
	"kbtestgen/internal/service"
	"kbtestgen/internal/web"
)

//go:embed mock
var mockFS embed.FS

func main() {
	if len(os.Args) < 2 {
		// 无子命令时默认启动 HTTP 服务，方便直接 `go run .`。
		if err := runServe(nil); err != nil {
			fmt.Fprintf(os.Stderr, "错误: %v\n", err)
			os.Exit(1)
		}
		return
	}
	cmd := os.Args[1]
	args := os.Args[2:]
	var err error
	switch cmd {
	case "serve":
		err = runServe(args)
	case "generate":
		err = runGenerate(args)
	case "import-material":
		err = runImport(args)
	case "batches":
		err = runBatches(args)
	case "batch":
		err = runBatch(args)
	case "review":
		err = runReview(args)
	case "regression":
		err = runRegression(args)
	case "quarantine":
		err = runQuarantine(args)
	case "catalog":
		err = runCatalog(args)
	case "help", "-h", "--help":
		printUsage()
	default:
		fmt.Fprintf(os.Stderr, "未知子命令: %s\n\n", cmd)
		printUsage()
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "错误: %v\n", err)
		os.Exit(1)
	}
}

func printUsage() {
	fmt.Print(`kbtestgen — 知识库测试集生成器（Go 1.24 标准库）

用法:
  kbtestgen serve [--addr 127.0.0.1:8080] [--data data] [--mock mock]
      启动 HTTP 服务与按批次审核页 /batches/{id}
  kbtestgen generate [--name 名称] [--topics a,b] [--versions v]
      [--roles r] [--kinds answerable,refuse] [--material DOC-ID]
      [--data data] [--mock mock] [--json]
      按主题/版本/权限/资料生成一个批次（本地 mock 种子）
  kbtestgen import-material <资料.json> [--data data] [--mock mock]
      新增资料（文档或含关联种子的资料包），随后用 --material 只补相关测试
  kbtestgen batches [--data data]
  kbtestgen batch <batch-id> [--data data]
  kbtestgen review <batch-id> <sample-id> --decision approve|reject
      [--reviewer 姓名] [--note 备注] [--data data]
  kbtestgen regression [--data data]
  kbtestgen quarantine [--data data]
  kbtestgen catalog [--mock mock]

留存: data/batches/*.json（批次结果，含证据与来源）
      data/regression/regression.json（人工批准回归集）
      data/quarantine/quarantine.jsonl（隔离记录）
      data/history/events.jsonl（审计事件）
`)
}

// newService 构造控制服务；磁盘 mock 目录缺失时回退到 go:embed 内嵌 mock。
func newService(dataDir, mockDir string) (*service.Service, error) {
	svc, err := service.New(dataDir, mockDir)
	if err != nil {
		return nil, err
	}
	if _, statErr := os.Stat(filepath.Join(mockDir, "roles.json")); statErr != nil {
		svc.WithBaseLoader(func() (*mockdata.Catalog, error) {
			return mockdata.LoadFS(mockFS, "mock")
		})
		fmt.Fprintf(os.Stderr, "提示: 未找到磁盘 mock 目录 %s，使用内嵌 mock\n", mockDir)
	}
	return svc, nil
}

func runServe(args []string) error {
	fs := flag.NewFlagSet("serve", flag.ContinueOnError)
	addr := fs.String("addr", "127.0.0.1:8080", "监听地址")
	dataDir := fs.String("data", "data", "JSON 留存目录")
	mockDir := fs.String("mock", "mock", "本地 mock 目录")
	if err := parseFlagsInterspersed(fs, args); err != nil {
		return err
	}
	svc, err := newService(*dataDir, *mockDir)
	if err != nil {
		return err
	}
	srv, err := web.New(svc)
	if err != nil {
		return err
	}
	httpServer := &http.Server{
		Addr:              *addr,
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	errCh := make(chan error, 1)
	go func() {
		fmt.Printf("kbtestgen 服务已启动: http://%s/\n", *addr)
		fmt.Printf("  批次列表/新建: http://%s/\n", *addr)
		fmt.Printf("  审核页示例:   http://%s/batches/<batch-id>\n", *addr)
		fmt.Printf("  健康检查:     http://%s/api/health\n", *addr)
		if err := httpServer.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			errCh <- err
		}
	}()
	select {
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		return httpServer.Shutdown(shutdownCtx)
	case err := <-errCh:
		return err
	}
}

func runGenerate(args []string) error {
	fs := flag.NewFlagSet("generate", flag.ContinueOnError)
	name := fs.String("name", "", "批次名称")
	topics := fs.String("topics", "", "主题逗号分隔")
	versions := fs.String("versions", "", "版本逗号分隔")
	roles := fs.String("roles", "", "角色逗号分隔")
	kinds := fs.String("kinds", "answerable,refuse", "样本类型逗号分隔")
	material := fs.String("material", "", "只补指定资料 ID 的相关测试（逗号分隔）")
	dataDir := fs.String("data", "data", "JSON 留存目录")
	mockDir := fs.String("mock", "mock", "本地 mock 目录")
	asJSON := fs.Bool("json", false, "向 stdout 输出批次完整 JSON")
	if err := parseFlagsInterspersed(fs, args); err != nil {
		return err
	}
	svc, err := newService(*dataDir, *mockDir)
	if err != nil {
		return err
	}
	scope := model.Scope{
		Name:        *name,
		Topics:      splitComma(*topics),
		Versions:    splitComma(*versions),
		Roles:       splitComma(*roles),
		Kinds:       splitComma(*kinds),
		MaterialIDs: splitComma(*material),
	}
	batch, err := svc.Generate(scope)
	if err != nil {
		return err
	}
	if *asJSON {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(batch)
	}
	fmt.Printf("批次已生成: %s（%s）\n", batch.ID, batch.Name)
	fmt.Printf("计数: 总 %d | 应答题 %d | 拒答题 %d | 待审 %d | 隔离 %d\n",
		batch.Counts.Total, batch.Counts.Answerable, batch.Counts.Refuse,
		batch.Counts.Pending, batch.Counts.Quarantined)
	for _, s := range batch.Samples {
		if s.Status == model.StatusQuarantined {
			fmt.Printf("  [隔离] %s %s -> %v\n", s.ID, s.Question, s.Quarantine.Reasons)
		}
	}
	fmt.Printf("批次 JSON: %s\n", filepath.Join(*dataDir, "batches", "batch-"+batch.ID+".json"))
	fmt.Printf("审核页:   kbtestgen serve 后访问 /batches/%s\n", batch.ID)
	return nil
}

func runImport(args []string) error {
	fs := flag.NewFlagSet("import-material", flag.ContinueOnError)
	dataDir := fs.String("data", "data", "JSON 留存目录")
	mockDir := fs.String("mock", "mock", "本地 mock 目录")
	if err := parseFlagsInterspersed(fs, args); err != nil {
		return err
	}
	if fs.NArg() < 1 {
		return fmt.Errorf("用法: kbtestgen import-material <资料.json>")
	}
	path := fs.Arg(0)
	svc, err := newService(*dataDir, *mockDir)
	if err != nil {
		return err
	}
	result, err := svc.ImportMaterialFile(path)
	if err != nil {
		return err
	}
	fmt.Printf("资料已导入: %s\n", result.SavedPath)
	fmt.Printf("文档 ID: %s\n", joinStrings(result.DocIDs, ", "))
	if len(result.SeedIDs) > 0 {
		fmt.Printf("关联 mock 种子 %d 条: %s\n", len(result.SeedIDs), joinStrings(result.SeedIDs, ", "))
		fmt.Printf("下一步只补相关测试: kbtestgen generate --material %s\n", result.DocIDs[0])
	} else {
		fmt.Println("该资料包未附带问题种子；可用既有种子按 --topics 生成，或在 mock 中补充种子。")
	}
	return nil
}

func runBatches(args []string) error {
	fs := flag.NewFlagSet("batches", flag.ContinueOnError)
	dataDir := fs.String("data", "data", "JSON 留存目录")
	if err := parseFlagsInterspersed(fs, args); err != nil {
		return err
	}
	svc, err := service.New(*dataDir, "mock")
	if err != nil {
		return err
	}
	batches, err := svc.ListBatches()
	if err != nil {
		return err
	}
	if len(batches) == 0 {
		fmt.Println("暂无批次，运行: kbtestgen generate")
		return nil
	}
	for _, b := range batches {
		fmt.Printf("%s  %s  总%d 待审%d 批准%d 驳回%d 隔离%d  %s\n",
			b.ID, b.Name, b.Counts.Total, b.Counts.Pending,
			b.Counts.Approved, b.Counts.Rejected, b.Counts.Quarantined, b.CreatedAt)
	}
	return nil
}

func runBatch(args []string) error {
	fs := flag.NewFlagSet("batch", flag.ContinueOnError)
	dataDir := fs.String("data", "data", "JSON 留存目录")
	if err := parseFlagsInterspersed(fs, args); err != nil {
		return err
	}
	if fs.NArg() < 1 {
		return fmt.Errorf("用法: kbtestgen batch <batch-id>")
	}
	svc, err := service.New(*dataDir, "mock")
	if err != nil {
		return err
	}
	batch, err := svc.GetBatch(fs.Arg(0))
	if err != nil {
		return err
	}
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	return enc.Encode(batch)
}

func runReview(args []string) error {
	fs := flag.NewFlagSet("review", flag.ContinueOnError)
	decision := fs.String("decision", "", "approve | reject")
	reviewer := fs.String("reviewer", "人工审核员", "审核人")
	note := fs.String("note", "", "审核备注")
	dataDir := fs.String("data", "data", "JSON 留存目录")
	mockDir := fs.String("mock", "mock", "本地 mock 目录")
	if err := parseFlagsInterspersed(fs, args); err != nil {
		return err
	}
	if fs.NArg() < 2 || *decision == "" {
		return fmt.Errorf("用法: kbtestgen review <batch-id> <sample-id> --decision approve|reject")
	}
	svc, err := newService(*dataDir, *mockDir)
	if err != nil {
		return err
	}
	sample, err := svc.Review(fs.Arg(0), fs.Arg(1), *decision, *reviewer, *note)
	if err != nil {
		return err
	}
	fmt.Printf("样本 %s 已标记为 %s（审核人 %s）；回归集已同步\n", sample.ID, sample.Status, *reviewer)
	return nil
}

func runRegression(args []string) error {
	fs := flag.NewFlagSet("regression", flag.ContinueOnError)
	dataDir := fs.String("data", "data", "JSON 留存目录")
	if err := parseFlagsInterspersed(fs, args); err != nil {
		return err
	}
	svc, err := service.New(*dataDir, "mock")
	if err != nil {
		return err
	}
	reg, err := svc.Regression()
	if err != nil {
		return err
	}
	fmt.Printf("回归集 %s：已批准样本 %d 条（更新于 %s）\n", svc.Store().RegressionPath(), len(reg.Samples), reg.UpdatedAt)
	for _, s := range reg.Samples {
		fmt.Printf("  [%s] %s %s\n", s.ID, s.Kind, s.Question)
	}
	return nil
}

func runQuarantine(args []string) error {
	fs := flag.NewFlagSet("quarantine", flag.ContinueOnError)
	dataDir := fs.String("data", "data", "JSON 留存目录")
	if err := parseFlagsInterspersed(fs, args); err != nil {
		return err
	}
	svc, err := service.New(*dataDir, "mock")
	if err != nil {
		return err
	}
	records, err := svc.QuarantineRecords()
	if err != nil {
		return err
	}
	fmt.Printf("隔离记录 %s：%d 条\n", svc.Store().QuarantineLogPath(), len(records))
	for _, rec := range records {
		fmt.Printf("  %s/%s %v -> %s\n", rec.BatchID, rec.SampleID, rec.Reasons, rec.Question)
	}
	return nil
}

func runCatalog(args []string) error {
	fs := flag.NewFlagSet("catalog", flag.ContinueOnError)
	mockDir := fs.String("mock", "mock", "本地 mock 目录")
	if err := parseFlagsInterspersed(fs, args); err != nil {
		return err
	}
	cat, err := mockdata.LoadMockDir(*mockDir)
	if err != nil {
		return err
	}
	fmt.Printf("角色 %d 个：", len(cat.Roles.Roles))
	for i, r := range cat.Roles.Roles {
		if i > 0 {
			fmt.Print(", ")
		}
		fmt.Print(r.ID)
	}
	fmt.Printf("\n主题 %d 个，文档 %d 篇，种子 %d 条\n", len(cat.Topics.Topics), len(cat.Documents), len(cat.Seeds))
	for _, d := range cat.Documents {
		fmt.Printf("  %s %s@%s [%s] sections=%d\n", d.ID, d.Title, d.Version, d.Perm, len(d.Sections))
	}
	return nil
}

func splitComma(s string) []string {
	var out []string
	for _, part := range splitAny(s) {
		if part != "" {
			out = append(out, part)
		}
	}
	return out
}

func splitAny(s string) []string {
	var out []string
	cur := ""
	for _, r := range s {
		if r == ',' || r == '，' {
			out = append(out, cur)
			cur = ""
		} else {
			cur += string(r)
		}
	}
	out = append(out, cur)
	for i := range out {
		out[i] = trimSpace(out[i])
	}
	return out
}

func trimSpace(s string) string {
	for len(s) > 0 && (s[0] == ' ' || s[0] == '\t') {
		s = s[1:]
	}
	for len(s) > 0 && (s[len(s)-1] == ' ' || s[len(s)-1] == '\t') {
		s = s[:len(s)-1]
	}
	return s
}

func joinStrings(items []string, sep string) string {
	out := ""
	for i, it := range items {
		if i > 0 {
			out += sep
		}
		out += it
	}
	return out
}

// parseFlagsInterspersed 允许 flag 与位置参数穿插（例如
// `kbtestgen import-material a.json --data /tmp/x`）：先把 flag 及其值
// 前移，位置参数保持原顺序留在末尾，再交给标准库 flag 解析。
func parseFlagsInterspersed(fs *flag.FlagSet, args []string) error {
	reordered := reorderFlags(fs, args)
	return fs.Parse(reordered)
}

func reorderFlags(fs *flag.FlagSet, args []string) []string {
	var flagTokens, positionals []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		if !strings.HasPrefix(a, "-") || a == "-" {
			positionals = append(positionals, a)
			continue
		}
		flagTokens = append(flagTokens, a)
		body := strings.TrimLeft(a, "-")
		name := body
		hasValue := strings.Contains(body, "=")
		if !hasValue {
			if f := fs.Lookup(name); f != nil {
				if boolFlag, ok := f.Value.(interface{ IsBoolFlag() bool }); ok && boolFlag.IsBoolFlag() {
					continue
				}
				if i+1 < len(args) {
					flagTokens = append(flagTokens, args[i+1])
					i++
				}
			}
		}
	}
	return append(flagTokens, positionals...)
}
