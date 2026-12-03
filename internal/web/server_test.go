package web

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"kbtestgen/internal/model"
	"kbtestgen/internal/service"
)

const mockDir = "../../mock"

func newTestServer(t *testing.T) (*Server, *httptest.Server, *service.Service) {
	t.Helper()
	svc, err := service.New(t.TempDir(), mockDir)
	if err != nil {
		t.Fatalf("service.New: %v", err)
	}
	srv, err := New(svc)
	if err != nil {
		t.Fatalf("web.New: %v", err)
	}
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)
	return srv, ts, svc
}

func doJSON(t *testing.T, ts *httptest.Server, method, path string, body any) (int, map[string]any) {
	t.Helper()
	var reader io.Reader
	if body != nil {
		raw, _ := json.Marshal(body)
		reader = bytes.NewReader(raw)
	}
	req, err := http.NewRequest(method, ts.URL+path, reader)
	if err != nil {
		t.Fatal(err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("请求 %s: %v", path, err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	var out map[string]any
	_ = json.Unmarshal(raw, &out)
	return resp.StatusCode, out
}

// noRedirectClient 用于断言表单的 303 跳转，不自动跟随到审核页。
var noRedirectClient = &http.Client{
	CheckRedirect: func(req *http.Request, via []*http.Request) error {
		return http.ErrUseLastResponse
	},
}

func TestHealthAndStatic(t *testing.T) {
	_, ts, _ := newTestServer(t)
	code, health := doJSON(t, ts, "GET", "/api/health", nil)
	if code != http.StatusOK || health["status"] != "ok" || health["stdlib_only"] != true {
		t.Fatalf("健康检查异常: %d %+v", code, health)
	}
	resp, err := http.Get(ts.URL + "/static/styles.css")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("静态资源状态 %d", resp.StatusCode)
	}
}

func TestAPIBatchReviewAndRegression(t *testing.T) {
	_, ts, _ := newTestServer(t)
	code, batch := doJSON(t, ts, "POST", "/api/batches", model.Scope{Topics: []string{"security"}})
	if code != http.StatusCreated {
		t.Fatalf("创建批次状态 = %d, body=%+v", code, batch)
	}
	batchID, _ := batch["id"].(string)
	if batchID == "" {
		t.Fatalf("未返回批次 id: %+v", batch)
	}
	counts := batch["counts"].(map[string]any)
	if counts["total"].(float64) != 4 {
		t.Fatalf("security 批次应 4 条: %+v", counts)
	}

	code, sample := doJSON(t, ts, "POST", "/api/batches/"+batchID+"/review",
		map[string]string{"sample_id": "S-001", "decision": "approve", "reviewer": "测试员"})
	if code != http.StatusOK || sample["status"] != model.StatusApproved {
		t.Fatalf("API 审核失败: %d %+v", code, sample)
	}
	code, reg := doJSON(t, ts, "GET", "/api/regression", nil)
	if code != 200 {
		t.Fatalf("回归集状态 %d", code)
	}
	samples := reg["samples"].([]any)
	if len(samples) != 1 {
		t.Fatalf("批准后回归集应 1 条: %d", len(samples))
	}

	code, _ = doJSON(t, ts, "GET", "/api/batches/unknown-id", nil)
	if code != http.StatusNotFound {
		t.Fatalf("未知批次应 404，得到 %d", code)
	}
}

func TestBatchReviewPageRendersEvidenceAndSource(t *testing.T) {
	_, ts, svc := newTestServer(t)
	batch, err := svc.Generate(model.Scope{Name: "页面测试"})
	if err != nil {
		t.Fatal(err)
	}
	resp, err := http.Get(ts.URL + "/batches/" + batch.ID)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("审核页状态 %d", resp.StatusCode)
	}
	raw, _ := io.ReadAll(resp.Body)
	html := string(raw)
	for _, want := range []string{"批次审核", "期望证据", "SEED-A-01", "付款后多久内可以申请无理由退款？", "批准 → 回归集", "data/batches/batch-" + batch.ID + ".json"} {
		if !strings.Contains(html, want) {
			t.Errorf("审核页缺少内容: %s", want)
		}
	}

	resp404, err := http.Get(ts.URL + "/batches/does-not-exist")
	if err != nil {
		t.Fatal(err)
	}
	defer resp404.Body.Close()
	if resp404.StatusCode != http.StatusNotFound {
		t.Fatalf("未知批次页面应 404，得到 %d", resp404.StatusCode)
	}
}

func TestFormReviewRedirectAndQuarantineConflict(t *testing.T) {
	_, ts, svc := newTestServer(t)
	batch, err := svc.Generate(model.Scope{})
	if err != nil {
		t.Fatal(err)
	}

	form := url.Values{}
	form.Set("sample_id", "S-001")
	form.Set("decision", "approve")
	form.Set("reviewer", "网页审核")
	resp, err := noRedirectClient.Post(ts.URL+"/batches/"+batch.ID+"/samples/S-001/review",
		"application/x-www-form-urlencoded", strings.NewReader(form.Encode()))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusSeeOther {
		t.Fatalf("表单审核应 303，得到 %d", resp.StatusCode)
	}
	reg, err := svc.Regression()
	if err != nil || len(reg.Samples) != 1 {
		t.Fatalf("表单批准后回归集应有 1 条: err=%v reg=%+v", err, reg)
	}

	// 隔离样本走 API 审核 → 409。
	code, body := doJSON(t, ts, "POST", "/api/batches/"+batch.ID+"/review",
		map[string]string{"sample_id": "S-009", "decision": "approve"})
	if code != http.StatusConflict {
		t.Fatalf("隔离样本审核应 409，得到 %d body=%+v", code, body)
	}
}

func TestIndexRegressionQuarantinePages(t *testing.T) {
	_, ts, svc := newTestServer(t)
	if _, err := svc.Generate(model.Scope{}); err != nil {
		t.Fatal(err)
	}
	pages := map[string][]string{
		"/":           {"批次列表", "生成新批次"},
		"/regression": {"回归集", "人工批准准入"},
		"/quarantine": {"样本隔离区", "重复样本"},
	}
	for path, wants := range pages {
		resp, err := http.Get(ts.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		raw, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Errorf("%s 状态 %d", path, resp.StatusCode)
		}
		for _, want := range wants {
			if !strings.Contains(string(raw), want) {
				t.Errorf("%s 页面缺少 %q", path, want)
			}
		}
	}
}

func TestFormGenerateCreatesBatchAndRedirects(t *testing.T) {
	_, ts, _ := newTestServer(t)
	form := url.Values{}
	form.Set("name", "网页表单批次")
	form.Set("topics", "billing")
	form.Add("kind", "answerable")
	form.Add("kind", "refuse")
	resp, err := noRedirectClient.Post(ts.URL+"/batches/generate",
		"application/x-www-form-urlencoded", strings.NewReader(form.Encode()))
	if err != nil {
		t.Fatal(err)
	}
	loc := resp.Header.Get("Location")
	resp.Body.Close()
	if resp.StatusCode != http.StatusSeeOther || !strings.HasPrefix(loc, "/batches/B-") {
		t.Fatalf("表单生成应 303 到批次页，status=%d location=%s", resp.StatusCode, loc)
	}
	batchID := strings.Split(strings.TrimPrefix(loc, "/batches/"), "?")[0]
	code, batch := doJSON(t, ts, "GET", "/api/batches/"+batchID, nil)
	if code != 200 {
		t.Fatalf("读取表单批次失败: %d", code)
	}
	counts := batch["counts"].(map[string]any)
	if counts["total"].(float64) != 7 || counts["quarantined"].(float64) != 2 {
		t.Fatalf("billing 范围应 7 条且隔离 2: %+v", counts)
	}
}

func TestImportPathAPIAndScopedGeneration(t *testing.T) {
	_, ts, _ := newTestServer(t)
	code, result := doJSON(t, ts, "POST", "/api/materials/import-path",
		map[string]string{"path": "../../mock/incoming/onboarding-v2.json"})
	if code != http.StatusOK {
		t.Fatalf("导入 API 失败: %d %+v", code, result)
	}
	if ids, ok := result["doc_ids"].([]any); !ok || len(ids) != 1 || ids[0] != "DOC-ONB-002" {
		t.Fatalf("导入结果异常: %+v", result)
	}
	code, batch := doJSON(t, ts, "POST", "/api/batches",
		model.Scope{MaterialIDs: []string{"DOC-ONB-002"}})
	if code != http.StatusCreated {
		t.Fatalf("增量生成失败: %d %+v", code, batch)
	}
	counts := batch["counts"].(map[string]any)
	if counts["total"].(float64) != 2 {
		t.Fatalf("资料相关批次应 2 条: %+v", counts)
	}
}
