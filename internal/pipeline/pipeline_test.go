package pipeline

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"factcheck/internal/judge"
	"factcheck/internal/model"
	"factcheck/internal/store"
)

type fixedClock struct{ t time.Time }

func (c fixedClock) Now() time.Time { return c.t }

func newTestPipeline(t *testing.T) (*Pipeline, *store.Store, string) {
	t.Helper()
	dir := t.TempDir()
	answer := filepath.Join(dir, "answer.md")
	err := os.WriteFile(answer, []byte("A [[C1: 主张一内容]] B [[C2: 主张二内容]]\n"), 0o600)
	if err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(filepath.Join(dir, "ws"))
	if err != nil {
		t.Fatal(err)
	}
	j := &judge.MockJudge{Rules: judge.DefaultRules()}
	clock := fixedClock{t: time.Date(2026, 12, 4, 8, 0, 0, 0, time.UTC)}
	return New(st, j, clock), st, answer
}

func snippetSet(versionSuffix string) []model.Snippet {
	return []model.Snippet{
		{ID: "S1", Source: "src", Text: "主张一内容的直接证据 " + versionSuffix},
		{ID: "S2", Source: "src", Text: "主张二内容的直接证据 " + versionSuffix},
	}
}

func TestIngestAndVerdicts(t *testing.T) {
	p, st, answer := newTestPipeline(t)
	defer st.Close()

	state, events, err := p.Ingest(answer, snippetSet("v1"))
	if err != nil {
		t.Fatal(err)
	}
	if len(state.Claims) != 2 || len(events) != 2 {
		t.Fatalf("期望 2 条主张与 2 条事件，实际 %d/%d", len(state.Claims), len(events))
	}
	if state.Claims[0].Verdict != model.VerdictSupported {
		t.Fatalf("期望支持，实际 %s", state.Claims[0].Verdict)
	}
	if state.Claims[0].UpdatedAt != "2026-12-04T08:00:00Z" {
		t.Fatalf("固定时钟未生效：%s", state.Claims[0].UpdatedAt)
	}
}

func TestHumanConfirmLockedAgainstRerun(t *testing.T) {
	p, st, answer := newTestPipeline(t)
	defer st.Close()
	if _, _, err := p.Ingest(answer, snippetSet("v1")); err != nil {
		t.Fatal(err)
	}
	if _, err := p.Confirm("C1", model.VerdictRefuted); err != nil {
		t.Fatal(err)
	}
	events, err := p.RejudgeAll()
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 1 || events[0].ClaimID != "C2" {
		t.Fatalf("重判应只处理未锁定的 C2，实际 %+v", events)
	}
	state, _ := st.LoadState()
	c1 := state.Claims[0]
	if !c1.HumanConfirmed || c1.Source != "human" || c1.ConfirmedAt == "" {
		t.Fatalf("人工确认状态未保留：%+v", c1)
	}
	if c1.Verdict != model.VerdictRefuted {
		t.Fatalf("人工判断被重跑覆盖：%s", c1.Verdict)
	}
}

func TestUpdateOnlyReopensAffectedClaims(t *testing.T) {
	p, st, answer := newTestPipeline(t)
	defer st.Close()
	if _, _, err := p.Ingest(answer, snippetSet("v1")); err != nil {
		t.Fatal(err)
	}
	if _, err := p.Confirm("C1", model.VerdictSupported); err != nil {
		t.Fatal(err)
	}

	v2 := []model.Snippet{
		{ID: "S1", Source: "src", Text: "主张一内容的直接证据 v2 已修订"},
		{ID: "S2", Source: "src", Text: "主张二内容的直接证据 v1"},
	}
	events, err := p.UpdateCitations(v2)
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 1 || events[0].ClaimID != "C1" {
		t.Fatalf("只有 C1 的片段发生变化，实际事件 %+v", events)
	}
	state, _ := st.LoadState()
	c1, c2 := state.Claims[0], state.Claims[1]
	if !c1.HumanConfirmed || !c1.Stale || c1.Verdict != model.VerdictSupported {
		t.Fatalf("人工确认主张应锁定判断并标记 stale：%+v", c1)
	}
	if c2.Stale {
		t.Fatal("未受影响的 C2 不应被重开")
	}
}

func TestReplayRebuildsState(t *testing.T) {
	p, st, answer := newTestPipeline(t)
	defer st.Close()
	if _, _, err := p.Ingest(answer, snippetSet("v1")); err != nil {
		t.Fatal(err)
	}
	if _, err := p.Confirm("C2", model.VerdictPartial); err != nil {
		t.Fatal(err)
	}
	if _, err := p.UpdateCitations(snippetSet("v2")); err != nil {
		t.Fatal(err)
	}
	replayed, lastSeq, err := p.Replay()
	if err != nil {
		t.Fatal(err)
	}
	current, _ := st.LoadState()
	if lastSeq != current.Seq || replayed.Seq != current.Seq {
		t.Fatalf("回放序号不一致：%d vs %d", lastSeq, current.Seq)
	}
	if len(replayed.Claims) != len(current.Claims) {
		t.Fatalf("回放主张数不一致：%d vs %d", len(replayed.Claims), len(current.Claims))
	}
	for i := range current.Claims {
		a, b := replayed.Claims[i], current.Claims[i]
		if a.ID != b.ID || a.Verdict != b.Verdict || a.ConfirmedAt != b.ConfirmedAt {
			t.Fatalf("第 %d 条主张回放不一致：%+v vs %+v", i, a, b)
		}
	}
}
