package conv_test

import (
	"strings"
	"testing"
	"time"

	"github.com/lsafjasf/20261204/longconv/internal/conv"
)

func TestIncrementalUpdateOnlyProcessesNewMessages(t *testing.T) {
	record := runMockCompression(t, "m06")
	fx := loadMockFixtures(t)

	v2, err := conv.IncrementalUpdate(record.Summary, fx.NewMessages, fixedNow.Add(2*60*time.Minute))
	if err != nil {
		t.Fatalf("IncrementalUpdate: %v", err)
	}

	if v2.Version != 2 || v2.BaseVersion != 1 {
		t.Fatalf("version linkage wrong: v=%d base=%d", v2.Version, v2.BaseVersion)
	}
	if !v2.Incremental || v2.RecomputedScope != conv.ScopeDelta {
		t.Fatalf("v2 must be incremental delta: %+v", v2)
	}
	wantAdded := []string{"m24", "m25", "m26"}
	if strings.Join(v2.AddedMessageIDs, ",") != strings.Join(wantAdded, ",") {
		t.Fatalf("added ids = %v, want %v", v2.AddedMessageIDs, wantAdded)
	}
	wantTokens := conv.ConversationTokens(fx.NewMessages)
	if v2.ProcessedTokens != wantTokens {
		t.Fatalf("processed tokens = %d, want only new messages %d", v2.ProcessedTokens, wantTokens)
	}

	// The previous summary must survive verbatim inside the merged v2 text.
	if !strings.Contains(v2.Text, record.Summary.Text) {
		t.Error("v2 merged text must contain the full v1 summary verbatim")
	}
	if !strings.Contains(v2.Text, "增量补充 v2") {
		t.Error("v2 text should mark the incremental supplement")
	}
	if !strings.Contains(v2.Text, "m24") || !strings.Contains(v2.Text, "m26") {
		t.Error("delta should reference new message ids m24/m26")
	}
	if v2.CoveredThroughID != "m26" {
		t.Fatalf("covered cursor = %q, want m26", v2.CoveredThroughID)
	}
}

func TestIncrementalUpdateGuards(t *testing.T) {
	prev := conv.SummaryVersion{Version: 1, Text: "old"}
	if _, err := conv.IncrementalUpdate(conv.SummaryVersion{}, []conv.Message{{ID: "n1"}}, fixedNow); err == nil {
		t.Error("zero previous version must error")
	}
	out, err := conv.IncrementalUpdate(prev, nil, fixedNow)
	if err != nil {
		t.Fatalf("empty batch should be no-op: %v", err)
	}
	if out.Version != 1 || out.Text != "old" {
		t.Fatalf("empty batch must return previous version unchanged: %+v", out)
	}
}

func TestFirstSentence(t *testing.T) {
	got := conv.FirstSentence("这是第一句。这是第二句，很长的内容。", 100)
	if got != "这是第一句。" {
		t.Fatalf("FirstSentence = %q", got)
	}
	long := strings.Repeat("字", 200) + "。"
	got = conv.FirstSentence(long, 10)
	if len([]rune(got)) != 11 { // 10 runes + ellipsis marker
		t.Fatalf("truncated sentence rune length = %d", len([]rune(got)))
	}
}
