package main

import (
	"fmt"
	"os"

	"factcheck/internal/judge"
	"factcheck/internal/pipeline"
	"factcheck/internal/store"
)

func main() {
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}
	cmd := os.Args[1]
	args := os.Args[2:]
	var err error
	switch cmd {
	case "ingest":
		err = runIngest(args)
	case "update-citations":
		err = runUpdate(args)
	case "confirm":
		err = runConfirm(args)
	case "rejudge":
		err = runRejudge(args)
	case "render":
		err = runRender(args)
	case "replay":
		err = runReplay(args)
	case "serve":
		err = runServe(args)
	case "-h", "--help", "help":
		usage()
	default:
		err = fmt.Errorf("未知子命令 %q", cmd)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "错误:", err)
		os.Exit(1)
	}
}

func usage() {
	fmt.Fprint(os.Stderr, `factcheck — 基于 Go 1.24 标准库的事实核查工具

用法:
  factcheck ingest  -workspace DIR -answer ANSWER.md -citations SNIPPETS.json [-rules RULES.json]
  factcheck update-citations -workspace DIR -citations SNIPPETS_V2.json
  factcheck confirm -workspace DIR -claim C1 -verdict supported|partial|refuted|uncovered
  factcheck rejudge -workspace DIR
  factcheck render -workspace DIR [-o page.html]
  factcheck replay -workspace DIR
  factcheck serve -workspace DIR [-addr :8080]
`)
}

func newPipeline(ws string, rulesPath string) (*pipeline.Pipeline, *store.Store, error) {
	st, err := store.Open(ws)
	if err != nil {
		return nil, nil, err
	}
	j, err := judge.NewMock(rulesPath)
	if err != nil {
		st.Close()
		return nil, nil, err
	}
	return pipeline.New(st, j, pipeline.NewClock()), st, nil
}
