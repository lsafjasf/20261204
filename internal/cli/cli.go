// Package cli implements the longconv command-line interface: demo,
// compress, page and serve subcommands. It is built only on the Go 1.24
// standard library and the internal/conv pipeline.
package cli

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"time"

	"github.com/lsafjasf/20261204/longconv/internal/conv"
)

// Run executes the CLI with the given arguments and writers and returns the
// process exit code. It is separated from main so entrypoints and tests can
// invoke it in-process.
func Run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		args = []string{"demo"}
	}
	cmd, rest := args[0], args[1:]
	switch cmd {
	case "demo":
		return runDemo(rest, stdout, stderr)
	case "compress":
		return runCompress(rest, stdout, stderr)
	case "page":
		return runPage(rest, stdout, stderr)
	case "serve":
		return runServe(rest, stdout, stderr)
	case "help", "-h", "--help":
		PrintUsage(stdout)
		return 0
	default:
		fmt.Fprintf(stderr, "未知子命令: %s\n\n", cmd)
		PrintUsage(stderr)
		return 2
	}
}

// PrintUsage writes the Chinese usage text.
func PrintUsage(w io.Writer) {
	fmt.Fprint(w, `longconv — 长对话预算阈值摘要压缩（仅 Go 1.24 标准库）

用法:
  longconv [demo]      端到端演示：mock 加载 -> 锁定 -> 阈值压缩 -> JSON 落盘 -> 增量摘要 v2 -> 差异页
  longconv compress    仅执行一次 mock 压缩并写出全部产物
  longconv page        从 output 下的三个 JSON 重新生成 diff.html
  longconv serve       启动 net/http 静态服务预览差异页（默认 :8080，/ 跳转 /diff.html）
  longconv help        显示本帮助

通用参数:
  -mock DIR      本地 mock 目录（默认 ./mock）
  -out DIR       JSON 与 HTML 输出目录（默认 ./output）
  -addr ADDR     serve 监听地址（默认 :8080）
  -show-diff     demo/compress 时在终端打印统一 diff

产物（位于 -out 目录）:
  compression_diffs.json  压缩前后渲染、结构化 LCS 差异与统计
  locked_messages.json    用户锁定消息（压缩不得删除）
  summary_versions.json   全量 v1 与增量 v2 摘要版本
  diff.html               自包含前后差异页
`)
}

func newFlagSet(name string, stderr io.Writer) *flag.FlagSet {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(stderr)
	return fs
}

func runDemo(rest []string, stdout, stderr io.Writer) int {
	fs := newFlagSet("demo", stderr)
	mockDir := fs.String("mock", conv.DefaultMockDir(), "本地 mock 数据目录")
	outDir := fs.String("out", "output", "产物输出目录")
	showDiff := fs.Bool("show-diff", false, "在终端打印压缩前后统一 diff 文本")
	if err := fs.Parse(rest); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			PrintUsage(stdout)
			return 0
		}
		return 2
	}

	mgr := conv.NewManager(*mockDir, *outDir)
	result, err := mgr.RunDemo()
	if err != nil {
		fmt.Fprintf(stderr, "demo 运行失败: %v\n", err)
		return 1
	}
	r := result.Record
	fmt.Fprintln(stdout, "== 长对话压缩演示完成 ==")
	fmt.Fprintf(stdout, "触发原因: %s（used=%d >= threshold=%d, limit=%d, ratio=%.2f）\n",
		r.Reason, r.Budget.UsedTokens, r.Budget.Threshold, r.Budget.Limit, r.Budget.TriggerRatio)
	fmt.Fprintf(stdout, "token: 压缩前 %d -> 压缩后 %d（压缩率 %.1f%%）\n",
		r.BeforeTokens, r.AfterTokens, r.Diff.Stats.ReductionPercent)
	fmt.Fprintf(stdout, "消息: 保留 %d 条 %v；裁剪 %d 条 %v\n",
		len(r.KeptMessageIDs), r.KeptMessageIDs, len(r.RemovedMessageIDs), r.RemovedMessageIDs)
	fmt.Fprintf(stdout, "锁定消息全部保留: %v\n", r.LockedKeptIDs)
	fmt.Fprintf(stdout, "硬约束: 评估 %d 条，mock 判定保留 %d 条 %v\n",
		len(r.ConstraintsEvaluated), len(r.ConstraintsKept), constraintIDs(r.ConstraintsKept))
	fmt.Fprintf(stdout, "摘要 v%d: 候选 %s（score 最高），%s 全量生成\n",
		r.Summary.Version, r.Summary.CandidateID, r.Summary.RecomputedScope)
	fmt.Fprintf(stdout, "增量摘要 v%d: scope=%s，仅重算新消息 %v，处理 token=%d，基线 v%d\n",
		result.Incremental.Version, result.Incremental.RecomputedScope,
		result.Incremental.AddedMessageIDs, result.Incremental.ProcessedTokens,
		result.Incremental.BaseVersion)
	if *showDiff {
		fmt.Fprintln(stdout, "\n== 压缩前后统一 diff ==")
		fmt.Fprintln(stdout, r.Diff.Unified)
	}
	fmt.Fprintln(stdout, "-- 产物 --")
	fmt.Fprintf(stdout, "差异 JSON:   %s\n", result.DiffsPath)
	fmt.Fprintf(stdout, "锁定 JSON:   %s\n", result.LockedPath)
	fmt.Fprintf(stdout, "摘要 JSON:   %s\n", result.VersionsPath)
	fmt.Fprintf(stdout, "差异页面:     %s\n", result.PagePath)
	fmt.Fprintf(stdout, "浏览器打开差异页即可查看红绿行级 diff；可用 `longconv serve -out %s` 预览。\n", *outDir)
	return 0
}

func runCompress(rest []string, stdout, stderr io.Writer) int {
	fs := newFlagSet("compress", stderr)
	mockDir := fs.String("mock", conv.DefaultMockDir(), "本地 mock 数据目录")
	outDir := fs.String("out", "output", "产物输出目录")
	showDiff := fs.Bool("show-diff", false, "在终端打印压缩前后统一 diff 文本")
	if err := fs.Parse(rest); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			PrintUsage(stdout)
			return 0
		}
		return 2
	}
	mgr := conv.NewManager(*mockDir, *outDir)
	record, err := mgr.RunCompress()
	if err != nil {
		fmt.Fprintf(stderr, "压缩失败: %v\n", err)
		return 1
	}
	fmt.Fprintf(stdout, "压缩完成 %s: token %d -> %d（%.1f%%），锁定保留 %v，差异页 %s\n",
		record.ID, record.BeforeTokens, record.AfterTokens, record.Diff.Stats.ReductionPercent,
		record.LockedKeptIDs, mgr.Store.Path(conv.FileDiffPage))
	if *showDiff {
		fmt.Fprintln(stdout, "\n== 压缩前后统一 diff ==")
		fmt.Fprintln(stdout, record.Diff.Unified)
	}
	return 0
}

func runPage(rest []string, stdout, stderr io.Writer) int {
	fs := newFlagSet("page", stderr)
	outDir := fs.String("out", "output", "JSON/HTML 输出目录")
	if err := fs.Parse(rest); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			PrintUsage(stdout)
			return 0
		}
		return 2
	}
	mgr := conv.NewManager("", *outDir)
	path, err := mgr.RenderPageFromArtifacts(time.Now())
	if err != nil {
		fmt.Fprintf(stderr, "生成差异页失败: %v\n", err)
		return 1
	}
	fmt.Fprintf(stdout, "差异页已生成: %s\n", path)
	return 0
}

func runServe(rest []string, stdout, stderr io.Writer) int {
	fs := newFlagSet("serve", stderr)
	outDir := fs.String("out", "output", "静态文件目录")
	addr := fs.String("addr", ":8080", "监听地址")
	if err := fs.Parse(rest); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			PrintUsage(stdout)
			return 0
		}
		return 2
	}
	mgr := conv.NewManager("", *outDir)
	if err := mgr.Serve(*addr); err != nil {
		fmt.Fprintf(stderr, "服务退出: %v\n", err)
		return 1
	}
	return 0
}

func constraintIDs(cs []conv.HardConstraint) []string {
	ids := make([]string, 0, len(cs))
	for _, c := range cs {
		ids = append(ids, c.ID)
	}
	return ids
}
