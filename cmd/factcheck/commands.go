package main

import (
	"flag"
	"fmt"
	"time"

	"factcheck/internal/ingest"
	"factcheck/internal/model"
	"factcheck/internal/render"
)

func runIngest(args []string) error {
	fs := flag.NewFlagSet("ingest", flag.ContinueOnError)
	ws := fs.String("workspace", "", "核查工作目录")
	answer := fs.String("answer", "", "答案 Markdown（含 [[C1: ...]] 主张标记）")
	citations := fs.String("citations", "", "引用片段 JSON")
	rules := fs.String("rules", "", "本地 mock 判定规则 JSON（可选）")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *ws == "" || *answer == "" || *citations == "" {
		return fmt.Errorf("ingest 需要 -workspace、-answer、-citations")
	}
	snippets, err := ingest.LoadSnippetsFile(*citations)
	if err != nil {
		return err
	}
	p, st, err := newPipeline(*ws, *rules)
	if err != nil {
		return err
	}
	defer st.Close()
	state, events, err := p.Ingest(*answer, snippets)
	if err != nil {
		return err
	}
	fmt.Printf("已摄入 %d 条主张，写入 %d 条事件，状态保存在 %s/state.json\n",
		len(state.Claims), len(events), *ws)
	return nil
}

func runUpdate(args []string) error {
	fs := flag.NewFlagSet("update-citations", flag.ContinueOnError)
	ws := fs.String("workspace", "", "核查工作目录")
	citations := fs.String("citations", "", "新版引用片段 JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *ws == "" || *citations == "" {
		return fmt.Errorf("update-citations 需要 -workspace、-citations")
	}
	snippets, err := ingest.LoadSnippetsFile(*citations)
	if err != nil {
		return err
	}
	p, st, err := newPipeline(*ws, "")
	if err != nil {
		return err
	}
	defer st.Close()
	events, err := p.UpdateCitations(snippets)
	if err != nil {
		return err
	}
	fmt.Printf("引用更新完成，%d 条受影响主张被重开或标记待复核\n", len(events))
	for _, ev := range events {
		fmt.Printf("  - %s [%s] %s\n", ev.ClaimID, ev.Type, ev.Detail)
	}
	return nil
}

func runConfirm(args []string) error {
	fs := flag.NewFlagSet("confirm", flag.ContinueOnError)
	ws := fs.String("workspace", "", "核查工作目录")
	claimID := fs.String("claim", "", "主张 ID，例如 C1")
	verdict := fs.String("verdict", "", "supported|partial|refuted|uncovered")
	if err := fs.Parse(args); err != nil {
		return err
	}
	v := model.Verdict(*verdict)
	switch v {
	case model.VerdictSupported, model.VerdictPartial, model.VerdictRefuted, model.VerdictUncovered:
	default:
		return fmt.Errorf("不支持的 verdict %q", *verdict)
	}
	p, st, err := newPipeline(*ws, "")
	if err != nil {
		return err
	}
	defer st.Close()
	ev, err := p.Confirm(*claimID, v)
	if err != nil {
		return err
	}
	fmt.Printf("已人工确认 %s -> %s，确认时间 %s（后续模型重跑不会覆盖）\n",
		*claimID, model.VerdictLabel(v), ev.At)
	return nil
}

func runRejudge(args []string) error {
	fs := flag.NewFlagSet("rejudge", flag.ContinueOnError)
	ws := fs.String("workspace", "", "核查工作目录")
	if err := fs.Parse(args); err != nil {
		return err
	}
	p, st, err := newPipeline(*ws, "")
	if err != nil {
		return err
	}
	defer st.Close()
	events, err := p.RejudgeAll()
	if err != nil {
		return err
	}
	fmt.Printf("重新判定完成，处理 %d 条未锁定主张（人工确认的主张已跳过）\n", len(events))
	return nil
}

func runReplay(args []string) error {
	fs := flag.NewFlagSet("replay", flag.ContinueOnError)
	ws := fs.String("workspace", "", "核查工作目录")
	if err := fs.Parse(args); err != nil {
		return err
	}
	p, st, err := newPipeline(*ws, "")
	if err != nil {
		return err
	}
	defer st.Close()
	replayed, lastSeq, err := p.Replay()
	if err != nil {
		return err
	}
	current, err := st.LoadState()
	if err != nil {
		return err
	}
	ok := len(replayed.Claims) == len(current.Claims) && replayed.Seq == current.Seq && lastSeq == current.Seq
	for i := 0; ok && i < len(current.Claims); i++ {
		a, b := replayed.Claims[i], current.Claims[i]
		if a.ID != b.ID || a.Verdict != b.Verdict || a.ConfirmedAt != b.ConfirmedAt ||
			a.HumanConfirmed != b.HumanConfirmed || a.Stale != b.Stale {
			ok = false
		}
	}
	if ok {
		fmt.Printf("回放校验通过：%d 条事件重建出 %d 条主张，与 state.json 一致\n",
			lastSeq, len(replayed.Claims))
	} else {
		fmt.Printf("回放校验不一致：事件重建 %d 条主张（seq=%d），state.json 为 %d 条（seq=%d）\n",
			len(replayed.Claims), replayed.Seq, len(current.Claims), current.Seq)
	}
	return nil
}

func runRender(args []string) error {
	fs := flag.NewFlagSet("render", flag.ContinueOnError)
	ws := fs.String("workspace", "", "核查工作目录")
	out := fs.String("o", "", "输出 HTML 路径（默认 workspace/review.html）")
	if err := fs.Parse(args); err != nil {
		return err
	}
	p, st, err := newPipeline(*ws, "")
	if err != nil {
		return err
	}
	defer st.Close()
	state, err := st.LoadState()
	if err != nil {
		return err
	}
	snippets, err := st.LoadCitations()
	if err != nil {
		return err
	}
	events, err := st.ReadEvents()
	if err != nil {
		return err
	}
	body := ""
	if data, err := osReadFile(state.AnswerPath); err == nil {
		body = string(data)
	}
	replayed, _, err := p.Replay()
	if err != nil {
		return err
	}
	replayOK := len(replayed.Claims) == len(state.Claims) && replayed.Seq == state.Seq
	content, err := render.BuildPage(state, snippets, events, body,
		time.Now().UTC().Format(time.RFC3339), replayOK,
		fmt.Sprintf("事件 %d 条 / 主张 %d 条", len(events), len(state.Claims)))
	if err != nil {
		return err
	}
	target := *out
	if target == "" {
		target = *ws + "/review.html"
	}
	if err := render.WritePage(target, content); err != nil {
		return err
	}
	fmt.Printf("核查页已生成：%s（自包含，可离线打开并回放）\n", target)
	return nil
}

func runServe(args []string) error {
	fs := flag.NewFlagSet("serve", flag.ContinueOnError)
	ws := fs.String("workspace", "", "核查工作目录")
	addr := fs.String("addr", ":8080", "监听地址")
	if err := fs.Parse(args); err != nil {
		return err
	}
	p, st, err := newPipeline(*ws, "")
	if err != nil {
		return err
	}
	defer st.Close()
	state, err := st.LoadState()
	if err != nil {
		return err
	}
	snippets, err := st.LoadCitations()
	if err != nil {
		return err
	}
	events, err := st.ReadEvents()
	if err != nil {
		return err
	}
	body := ""
	if data, err := osReadFile(state.AnswerPath); err == nil {
		body = string(data)
	}
	replayed, _, err := p.Replay()
	if err != nil {
		return err
	}
	content, err := render.BuildPage(state, snippets, events, body,
		time.Now().UTC().Format(time.RFC3339),
		len(replayed.Claims) == len(state.Claims) && replayed.Seq == state.Seq,
		fmt.Sprintf("事件 %d 条 / 主张 %d 条", len(events), len(state.Claims)))
	if err != nil {
		return err
	}
	fmt.Printf("核查页预览: http://localhost%s/\n", *addr)
	return render.Serve(*addr, content)
}
