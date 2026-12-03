package pipeline

import (
	"fmt"
	"time"

	"factcheck/internal/ingest"
	"factcheck/internal/judge"
	"factcheck/internal/model"
	"factcheck/internal/store"
)

// Clock 抽象时间来源，测试可注入固定时钟。
type Clock interface {
	Now() time.Time
}

type realClock struct{}

func (realClock) Now() time.Time { return time.Now() }

// NewClock 返回系统时钟。
func NewClock() Clock { return realClock{} }

// Pipeline 编排摄入、判定、引用更新、人工确认与回放。
type Pipeline struct {
	store *store.Store
	judge judge.Judge
	clock Clock
}

// New 创建流水线。
func New(st *store.Store, j judge.Judge, clock Clock) *Pipeline {
	if clock == nil {
		clock = NewClock()
	}
	return &Pipeline{store: st, judge: j, clock: clock}
}

func (p *Pipeline) now() string {
	return p.clock.Now().UTC().Format(time.RFC3339)
}

func (p *Pipeline) logEvent(st *model.State, evType, claimID, detail string, snap *model.Claim) model.Event {
	st.Seq++
	ev := model.Event{
		Seq:       st.Seq,
		Type:      evType,
		At:        p.now(),
		ClaimID:   claimID,
		Detail:    detail,
		ClaimSnap: cloneClaim(snap),
	}
	return ev
}

func cloneClaim(c *model.Claim) *model.Claim {
	if c == nil {
		return nil
	}
	cp := *c
	if c.AlignmentIDs != nil {
		cp.AlignmentIDs = append([]string(nil), c.AlignmentIDs...)
	}
	return &cp
}

// Ingest 解析答案主张、对齐引用并执行首轮判定。
func (p *Pipeline) Ingest(answerPath string, snippets []model.Snippet) (*model.State, []model.Event, error) {
	_, raw, err := ingest.ParseAnswer(answerPath)
	if err != nil {
		return nil, nil, err
	}
	st, err := p.store.LoadState()
	if err != nil {
		return nil, nil, err
	}
	st.AnswerPath = answerPath
	events := []model.Event{}
	index := ingest.SnippetByID(snippets)
	for _, rc := range raw {
		ids := ingest.Align(rc.Text, snippets)
		aligned := pickSnippets(ids, index)
		dec := p.judge.Judge(rc.Text, aligned)
		claim := &model.Claim{
			ID:           rc.ID,
			Text:         rc.Text,
			AlignmentIDs: ids,
			Verdict:      dec.Verdict,
			Reason:       dec.Reason,
			Source:       dec.Source,
			Fingerprint:  ingest.Fingerprint(rc.Text, aligned),
			UpdatedAt:    p.now(),
		}
		st.Claims = append(st.Claims, claim)
		detail := "首次摄入并对齐：" + joinIDs(ids)
		ev := p.logEvent(st, "ingest", claim.ID, detail, claim)
		events = append(events, ev)
	}
	if err := p.store.SaveCitations(snippets); err != nil {
		return nil, nil, err
	}
	for _, ev := range events {
		if err := p.store.AppendEvent(ev); err != nil {
			return nil, nil, err
		}
	}
	if err := p.store.SaveState(st); err != nil {
		return nil, nil, err
	}
	return st, events, nil
}

// RejudgeAll 对所有未人工确认的主张重新跑判定（人工确认的跳过）。
func (p *Pipeline) RejudgeAll() ([]model.Event, error) {
	st, err := p.store.LoadState()
	if err != nil {
		return nil, err
	}
	snippets, err := p.store.LoadCitations()
	if err != nil {
		return nil, err
	}
	index := ingest.SnippetByID(snippets)
	events := []model.Event{}
	for _, claim := range st.Claims {
		if claim.HumanConfirmed {
			continue
		}
		aligned := pickSnippets(claim.AlignmentIDs, index)
		dec := p.judge.Judge(claim.Text, aligned)
		claim.Verdict, claim.Reason, claim.Source = dec.Verdict, dec.Reason, dec.Source
		claim.UpdatedAt = p.now()
		ev := p.logEvent(st, "judge", claim.ID, "手动触发重新判定："+model.VerdictLabel(dec.Verdict), claim)
		events = append(events, ev)
	}
	for _, ev := range events {
		if err := p.store.AppendEvent(ev); err != nil {
			return nil, err
		}
	}
	return events, p.store.SaveState(st)
}

// Confirm 记录人工确认的支持等级与确认时间，之后模型重跑不能覆盖。
func (p *Pipeline) Confirm(claimID string, verdict model.Verdict) (model.Event, error) {
	st, err := p.store.LoadState()
	if err != nil {
		return model.Event{}, err
	}
	claim := findClaim(st, claimID)
	if claim == nil {
		return model.Event{}, fmt.Errorf("主张 %s 不存在", claimID)
	}
	claim.Verdict = verdict
	claim.Source = "human"
	claim.HumanConfirmed = true
	claim.ConfirmedAt = p.now()
	claim.Stale = false
	claim.UpdatedAt = p.now()
	ev := p.logEvent(st, "confirm", claimID, "人工确认等级："+model.VerdictLabel(verdict), claim)
	if err := p.store.AppendEvent(ev); err != nil {
		return model.Event{}, err
	}
	return ev, p.store.SaveState(st)
}
