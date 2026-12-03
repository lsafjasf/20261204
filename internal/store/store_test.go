package store

import (
	"path/filepath"
	"strings"
	"testing"

	"factcheck/internal/model"
)

func TestSaveAndLoadStateRoundTrip(t *testing.T) {
	st, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	want := &model.State{
		AnswerPath: "answer.md",
		Seq:        2,
		Claims: []*model.Claim{
			{
				ID:             "C1",
				Text:           "主张",
				Verdict:        model.VerdictPartial,
				Source:         "human",
				HumanConfirmed: true,
				ConfirmedAt:    "2026-12-04T08:00:00Z",
			},
		},
	}
	if err := st.SaveState(want); err != nil {
		t.Fatal(err)
	}
	got, err := st.LoadState()
	if err != nil {
		t.Fatal(err)
	}
	if got.Seq != 2 || len(got.Claims) != 1 {
		t.Fatalf("状态往返不一致：%+v", got)
	}
	c := got.Claims[0]
	if c.Verdict != model.VerdictPartial || !c.HumanConfirmed || c.ConfirmedAt == "" {
		t.Fatalf("支持等级/人工确认时间未保留：%+v", c)
	}
}

func TestRootRejectsPathEscape(t *testing.T) {
	st, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	// os.Root 会把逃逸根目录的路径拒之门外，不会读到工作目录之外的文件。
	f, err := st.root.Open(filepath.Join("..", "..", "etc", "passwd"))
	if err == nil {
		f.Close()
		t.Fatal("路径逃逸应当被 os.Root 拒绝")
	}
	if !strings.Contains(err.Error(), "escapes") {
		t.Fatalf("期望路径类错误，实际 %v", err)
	}
}

func TestAppendAndReadEvents(t *testing.T) {
	st, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	for i := 1; i <= 3; i++ {
		if err := st.AppendEvent(model.Event{Seq: i, Type: "ingest", ClaimID: "C1"}); err != nil {
			t.Fatal(err)
		}
	}
	events, err := st.ReadEvents()
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 3 || events[2].Seq != 3 {
		t.Fatalf("事件日志读写不一致：%+v", events)
	}
}
