package conv

import (
	"fmt"
	"strings"
	"time"
)

// RenderBefore renders the full, uncompressed conversation transcript. Every
// message contributes a stable header line followed by its verbatim content
// line, so kept messages line up with the after render in the LCS diff.
func RenderBefore(messages []Message, now time.Time) string {
	var b strings.Builder
	b.WriteString("# 压缩前完整对话快照（before compression）\n")
	fmt.Fprintf(&b, "# generated_at=%s\n", now.Format(time.RFC3339))
	fmt.Fprintf(&b, "# message_count=%d\n", len(messages))
	b.WriteString("# 说明：以下为压缩前全部消息原文，锁定消息与被裁剪消息都在此快照中。\n")
	for _, m := range messages {
		b.WriteString(formatMessageHeader(m) + "\n")
		b.WriteString(m.Content + "\n")
	}
	return strings.TrimRight(b.String(), "\n")
}

// AfterRenderInput groups the mandatory preserved sections and the selected
// recent tail messages for the compressed context.
type AfterRenderInput struct {
	Now           time.Time
	Seq           int
	Reason        string
	Budget        Budget
	ActiveGoals   []Goal
	KeptConstrain []HardConstraint
	AllConstrain  []HardConstraint
	Locked        []Message
	ToolResults   []Message
	Candidate     SummaryCandidate
	TailMessages  []Message
}

// RenderAfter renders the compressed context: unfinished goals, mock-retained
// hard constraints, locked messages verbatim, recent tool results, the
// mock-selected summary and the recent tail conversation.
func RenderAfter(in AfterRenderInput) string {
	var b strings.Builder
	b.WriteString("# 压缩后上下文（after compression）\n")
	fmt.Fprintf(&b, "# generated_at=%s\n", in.Now.Format(time.RFC3339))
	fmt.Fprintf(&b, "# compression_seq=%d reason=%s\n", in.Seq, in.Reason)
	fmt.Fprintf(&b, "# budget used=%d threshold=%d limit=%d ratio=%.2f\n",
		in.Budget.UsedTokens, in.Budget.Threshold, in.Budget.Limit, in.Budget.TriggerRatio)

	writeSection(&b, fmt.Sprintf("未完成目标（保留 %d 条，已完成目标不进入压缩上下文）", len(in.ActiveGoals)))
	if len(in.ActiveGoals) == 0 {
		b.WriteString("- （无未完成目标）\n")
	}
	for _, g := range in.ActiveGoals {
		fmt.Fprintf(&b, "- [%s] %s（status=%s）\n", g.ID, g.Description, g.Status)
	}

	writeSection(&b, fmt.Sprintf("硬约束（mock 保留 %d / 评估 %d；仅 retained=true 进入上下文）",
		len(in.KeptConstrain), len(in.AllConstrain)))
	for _, c := range in.KeptConstrain {
		fmt.Fprintf(&b, "- [%s] %s（保留原因：%s）\n", c.ID, c.Description, c.Reason)
	}

	writeSection(&b, fmt.Sprintf("用户锁定消息（%d 条，任何压缩路径不得删除，原样保留）", len(in.Locked)))
	for _, m := range in.Locked {
		b.WriteString(formatMessageHeader(m) + "\n")
		b.WriteString(m.Content + "\n")
	}

	writeSection(&b, fmt.Sprintf("近期工具结果（最近 %d 条）", len(in.ToolResults)))
	for _, m := range in.ToolResults {
		b.WriteString(formatMessageHeader(m) + "\n")
		b.WriteString(m.Content + "\n")
	}

	writeSection(&b, fmt.Sprintf("摘要（本地 mock 候选 %s，score=%.2f，source=%s，确定性选中）",
		in.Candidate.ID, in.Candidate.Score, in.Candidate.Source))
	b.WriteString(in.Candidate.Text + "\n")

	writeSection(&b, fmt.Sprintf("近期对话（最近 %d 条未锁定 user/assistant 消息）", len(in.TailMessages)))
	for _, m := range in.TailMessages {
		b.WriteString(formatMessageHeader(m) + "\n")
		b.WriteString(m.Content + "\n")
	}

	return strings.TrimRight(b.String(), "\n")
}

func writeSection(b *strings.Builder, title string) {
	b.WriteString("\n## " + title + "\n")
}

// formatMessageHeader renders the stable one-line header shared by before and
// after renders so verbatim-kept content lines align in the diff.
func formatMessageHeader(m Message) string {
	var b strings.Builder
	fmt.Fprintf(&b, "[%s] role=%s at=%s", m.ID, m.Role, m.CreatedAt.Format(time.RFC3339))
	if m.Locked {
		b.WriteString(" locked=true")
	}
	if m.Kind != "" {
		fmt.Fprintf(&b, " kind=%s", m.Kind)
	}
	if m.Tool != "" {
		fmt.Fprintf(&b, " tool=%s", m.Tool)
	}
	return b.String()
}
