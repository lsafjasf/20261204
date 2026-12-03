package render

import (
	"strings"
	"testing"

	"factcheck/internal/model"
)

func TestBuildPageIsSelfContained(t *testing.T) {
	st := &model.State{
		AnswerPath: "answer.md",
		Seq:        1,
		Claims: []*model.Claim{
			{
				ID: "C1", Text: "主张 <script>", Verdict: model.VerdictRefuted,
				Reason: "矛盾", Source: "mock", AlignmentIDs: []string{"S1"},
			},
		},
	}
	snippets := []model.Snippet{{ID: "S1", Source: "src", Text: "证据文本"}}
	events := []model.Event{{Seq: 1, Type: "ingest", ClaimID: "C1", ClaimSnap: st.Claims[0]}}

	content, err := BuildPage(st, snippets, events,
		"正文 [[C1: 主张 <script>]]", "2026-12-04T08:00:00Z", true, "事件 1 条")
	if err != nil {
		t.Fatal(err)
	}
	html := string(content)
	if !strings.Contains(html, "JSON.parse(") || !strings.Contains(html, "claimSnapshot") {
		t.Fatal("回放数据未内嵌到页面")
	}
	if strings.Contains(html, "<script>主张") {
		t.Fatal("主张文本未做 HTML 转义")
	}
	if !strings.Contains(html, "v-refuted") {
		t.Fatal("反驳等级徽标缺失")
	}
}
