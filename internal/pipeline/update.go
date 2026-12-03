package pipeline

import (
	"fmt"
	"strings"

	"factcheck/internal/ingest"
	"factcheck/internal/model"
)

// UpdateCitations 写入新版引用片段，只重开真正受影响的主张：
//   - 人工确认过的主张不会被模型重跑覆盖，仅标记 stale；
//   - 未确认且指纹变化的主张重新对齐并重新判定；
//   - 指纹未变的主张保持不动。
func (p *Pipeline) UpdateCitations(snippets []model.Snippet) ([]model.Event, error) {
	st, err := p.store.LoadState()
	if err != nil {
		return nil, err
	}
	index := ingest.SnippetByID(snippets)
	events := []model.Event{}
	for _, claim := range st.Claims {
		newIDs := ingest.Align(claim.Text, snippets)
		aligned := pickSnippets(newIDs, index)
		newFP := ingest.Fingerprint(claim.Text, aligned)
		if newFP == claim.Fingerprint && !claim.Stale {
			continue
		}
		if claim.HumanConfirmed {
			claim.Stale = true
			claim.UpdatedAt = p.now()
			detail := fmt.Sprintf("引用已更新但人工确认锁定，仅标记待复核；建议对齐：%s", joinIDs(newIDs))
			ev := p.logEvent(st, "update", claim.ID, detail, claim)
			events = append(events, ev)
			continue
		}
		oldFP := claim.Fingerprint
		claim.AlignmentIDs = newIDs
		claim.Fingerprint = newFP
		claim.Stale = false
		dec := p.judge.Judge(claim.Text, aligned)
		claim.Verdict, claim.Reason, claim.Source = dec.Verdict, dec.Reason, dec.Source
		claim.UpdatedAt = p.now()
		detail := fmt.Sprintf("引用更新触发重开（指纹 %s -> %s），重新判定：%s",
			shortFP(oldFP), shortFP(newFP), model.VerdictLabel(dec.Verdict))
		ev := p.logEvent(st, "update", claim.ID, detail, claim)
		events = append(events, ev)
	}
	if err := p.store.SaveCitations(snippets); err != nil {
		return nil, err
	}
	for _, ev := range events {
		if err := p.store.AppendEvent(ev); err != nil {
			return nil, err
		}
	}
	return events, p.store.SaveState(st)
}

// Replay 用事件日志中的主张快照逐步重建状态，用于核查页可回放校验。
// 返回重建状态与最终事件序号，便于和当前 state.json 对照。
func (p *Pipeline) Replay() (*model.State, int, error) {
	events, err := p.store.ReadEvents()
	if err != nil {
		return nil, 0, err
	}
	current, err := p.store.LoadState()
	if err != nil {
		return nil, 0, err
	}
	replayed := &model.State{AnswerPath: current.AnswerPath, Claims: []*model.Claim{}}
	index := map[string]int{}
	lastSeq := 0
	for _, ev := range events {
		lastSeq = ev.Seq
		replayed.Seq = ev.Seq
		if ev.ClaimSnap == nil {
			continue
		}
		snap := cloneClaim(ev.ClaimSnap)
		if pos, ok := index[snap.ID]; ok {
			replayed.Claims[pos] = snap
		} else {
			index[snap.ID] = len(replayed.Claims)
			replayed.Claims = append(replayed.Claims, snap)
		}
	}
	return replayed, lastSeq, nil
}

func pickSnippets(ids []string, index map[string]model.Snippet) []model.Snippet {
	out := make([]model.Snippet, 0, len(ids))
	for _, id := range ids {
		if sn, ok := index[id]; ok {
			out = append(out, sn)
		}
	}
	return out
}

func findClaim(st *model.State, id string) *model.Claim {
	for _, c := range st.Claims {
		if c.ID == id {
			return c
		}
	}
	return nil
}

func joinIDs(ids []string) string {
	if len(ids) == 0 {
		return "（无对齐片段）"
	}
	return strings.Join(ids, ", ")
}

func shortFP(fp string) string {
	if len(fp) <= 10 {
		return fp
	}
	return fp[:10]
}
