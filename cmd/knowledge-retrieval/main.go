// 知识检索演示命令行，仅使用 Go 标准库。
package main

import (
	"errors"
	"flag"
	"fmt"
	"net/http"
	"os"
	"time"

	"github.com/example/knowledge-retrieval/internal/app"
	"github.com/example/knowledge-retrieval/internal/httpapi"
	"github.com/example/knowledge-retrieval/internal/knowledge"
)

func main() {
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}
	var err error
	switch os.Args[1] {
	case "demo":
		err = runDemo()
	case "serve":
		err = runServe(os.Args[2:])
	case "query":
		err = runQuery(os.Args[2:])
	case "ingest-v3":
		err = runIngest(os.Args[2:])
	case "history":
		err = runHistory(os.Args[2:])
	case "-h", "--help", "help":
		usage()
	default:
		usage()
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "错误: %v\n", err)
		os.Exit(1)
	}
}

func usage() {
	fmt.Fprint(os.Stderr, `用法: knowledge-retrieval <命令> [参数]
  demo                运行完整场景演示（版本过滤/回看/选择性过期/快照/审计）
  serve -addr :8080   启动历史检索页面与 JSON API
  query -q 文本 -date 2025-06-01 [-dir data]
  ingest-v3 [-dir data]
                      模拟报销制度 v3 新版本到达
  history [-dir data] 打印审计记录
`)
}

func buildContainer(dir string) (*app.Container, error) {
	return app.Build(dir, knowledge.SystemClock{})
}

func runServe(args []string) error {
	fs := flag.NewFlagSet("serve", flag.ContinueOnError)
	addr := fs.String("addr", ":8080", "监听地址")
	dir := fs.String("dir", "data", "数据目录（快照与审计）")
	if err := fs.Parse(args); err != nil {
		return err
	}
	c, err := buildContainer(*dir)
	if err != nil {
		return err
	}
	srv := &httpapi.Server{
		Retriever: c.Retriever,
		Audits:    c.Audits,
		Snapshots: c.Snapshots,
		Registry:  c.Answers,
	}
	fmt.Printf("历史检索页: http://localhost%s/history\n", *addr)
	return http.ListenAndServe(*addr, srv.NewMux())
}

func runQuery(args []string) error {
	fs := flag.NewFlagSet("query", flag.ContinueOnError)
	q := fs.String("q", "", "查询文本")
	date := fs.String("date", time.Now().UTC().Format("2006-01-02"), "查询日期 YYYY-MM-DD")
	dir := fs.String("dir", "data", "数据目录")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *q == "" {
		return errors.New("请通过 -q 提供查询文本")
	}
	at, err := knowledge.ParseDate(*date)
	if err != nil {
		return err
	}
	c, err := buildContainer(*dir)
	if err != nil {
		return err
	}
	answer, err := c.Retriever.RetrieveAt(*q, at)
	if err != nil {
		return err
	}
	printAnswer(answer)
	return nil
}

func runIngest(args []string) error {
	fs := flag.NewFlagSet("ingest-v3", flag.ContinueOnError)
	dir := fs.String("dir", "data", "数据目录")
	if err := fs.Parse(args); err != nil {
		return err
	}
	c, err := buildContainer(*dir)
	if err != nil {
		return err
	}
	return c.Retriever.Ingest(ingestV3Version())
}

func runHistory(args []string) error {
	fs := flag.NewFlagSet("history", flag.ContinueOnError)
	dir := fs.String("dir", "data", "数据目录")
	if err := fs.Parse(args); err != nil {
		return err
	}
	c, err := buildContainer(*dir)
	if err != nil {
		return err
	}
	for _, rec := range c.Audits.List(0, 0) {
		fmt.Printf("%s  %-8s  %-22s  %s\n", rec.At.Format("2006-01-02 15:04:05"),
			rec.Type, rec.VersionID, rec.Reason+rec.Detail)
	}
	return nil
}

func printAnswer(a *knowledge.Answer) {
	fmt.Printf("答案 %s 状态=%s 查询时点=%s\n", a.ID, a.Status, a.QueryAt.Format("2006-01-02"))
	fmt.Printf("引用版本: %s 证据集: %s\n", a.Evidence.VersionID, a.Evidence.ID)
	fmt.Printf("证据摘要: %s\n", a.Evidence.Digest)
	fmt.Printf("快照文件: %s\n", a.SnapshotPath)
	fmt.Println("内容:")
	for _, f := range a.Evidence.Fragments {
		fmt.Printf("  - %s: %s\n", f.Title, f.Content)
	}
}
