package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/example/knowledge-retrieval/internal/app"
	"github.com/example/knowledge-retrieval/internal/knowledge"
	"github.com/example/knowledge-retrieval/internal/mockdata"
)

func newTestServer(t *testing.T) *Server {
	t.Helper()
	c, err := app.Build(t.TempDir(), knowledge.FixedClock{T: mustDate("2025-08-01")})
	if err != nil {
		t.Fatal(err)
	}
	return &Server{
		Retriever: c.Retriever,
		Audits:    c.Audits,
		Snapshots: c.Snapshots,
		Registry:  c.Answers,
	}
}

func mustDate(s string) time.Time {
	d, err := knowledge.ParseDate(s)
	if err != nil {
		panic(err)
	}
	return d
}

func mustDate2(s string) time.Time { return mustDate(s) }

func urlQuery(s string) string { return url.QueryEscape(s) }

func TestQueryAPI_HistoricalVersion(t *testing.T) {
	srv := newTestServer(t)
	handler := srv.NewMux()

	req := httptest.NewRequest(http.MethodGet, "/api/query?q="+urlQuery("住宿 报销")+"&date=2025-08-01", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("状态码 = %d, body=%s", rec.Code, rec.Body.String())
	}
	var answer knowledge.Answer
	if err := json.Unmarshal(rec.Body.Bytes(), &answer); err != nil {
		t.Fatal(err)
	}
	if answer.Evidence.VersionID != "policy-reimburse-v2" {
		t.Fatalf("应命中 v2，实际 %s", answer.Evidence.VersionID)
	}
}

func TestHistoryPage_ShowsAuditRecords(t *testing.T) {
	srv := newTestServer(t)
	handler := srv.NewMux()

	if _, err := srv.Retriever.RetrieveAt("住宿 报销", mustDate2("2025-08-01")); err != nil {
		t.Fatal(err)
	}
	if err := srv.Retriever.Ingest(mockdata.ReimburseV3()); err != nil {
		t.Fatal(err)
	}

	req := httptest.NewRequest(http.MethodGet, "/history", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("状态码 = %d", rec.Code)
	}
	body := rec.Body.String()
	for _, want := range []string{"历史检索与变更记录", "retrieve", "ingest", "核对"} {
		if !strings.Contains(body, want) {
			t.Fatalf("历史页缺少 %q", want)
		}
	}
}

func TestRecordPage_VerifiesSnapshot(t *testing.T) {
	srv := newTestServer(t)
	handler := srv.NewMux()
	answer, err := srv.Retriever.RetrieveAt("密码 安全", mustDate2("2025-08-01"))
	if err != nil {
		t.Fatal(err)
	}
	audit := srv.Audits.Get(answer.AuditID)
	req := httptest.NewRequest(http.MethodGet, "/records/"+audit.ID, nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("状态码 = %d", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "一致（sha256 重新计算匹配）") {
		t.Fatal("记录页未展示摘要核对一致结果")
	}
}
