package web_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"fieldnormalizer/internal/mockdata"
	"fieldnormalizer/internal/service"
	"fieldnormalizer/internal/web"
)

func newTestServer(t *testing.T) (*httptest.Server, *service.Service) {
	t.Helper()
	bundle, err := mockdata.Load(os.DirFS("../.."), "mock")
	if err != nil {
		t.Fatalf("加载 mock 失败: %v", err)
	}
	svc, err := service.New(bundle, t.TempDir())
	if err != nil {
		t.Fatalf("创建服务失败: %v", err)
	}
	if _, err := svc.Init(); err != nil {
		t.Fatalf("初始化失败: %v", err)
	}
	srv, err := web.New(svc)
	if err != nil {
		t.Fatalf("创建 Web 失败: %v", err)
	}
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)
	return ts, svc
}

func TestHealthAndAPIDocs(t *testing.T) {
	ts, _ := newTestServer(t)
	resp, err := http.Get(ts.URL + "/api/health")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("health status=%d", resp.StatusCode)
	}
	var health map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&health); err != nil {
		t.Fatal(err)
	}
	if health["stdlibOnly"] != true {
		t.Error("应声明仅使用标准库")
	}

	resp, err = http.Get(ts.URL + "/api/docs/DOC-002")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var doc map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&doc); err != nil {
		t.Fatal(err)
	}
	fields := doc["fields"].(map[string]any)
	perm := fields["permission"].(map[string]any)
	if perm["status"] != "conflict" {
		t.Errorf("DOC-002 权限应为 conflict, got %v", perm["status"])
	}
}

func TestDocPageRendersConflictSidesAndMappingSource(t *testing.T) {
	ts, _ := newTestServer(t)
	resp, err := http.Get(ts.URL + "/docs/DOC-002")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("文档页状态码=%d", resp.StatusCode)
	}
	buf := make([]byte, 0, 1<<20)
	tmp := make([]byte, 4096)
	for {
		n, err := resp.Body.Read(tmp)
		buf = append(buf, tmp[:n]...)
		if err != nil {
			break
		}
	}
	html := string(buf)
	for _, want := range []string{
		"信息安全等级保护制度", "冲突字段", "文档仓库 GitDocs", "企业 Wiki", "OA 制度系统",
		"mock/mappings.json#fieldAliases/alias.oa.permission", "字段归一候选", "内容指纹核对通过",
	} {
		if !strings.Contains(html, want) {
			t.Errorf("文档页缺少关键内容: %q", want)
		}
	}
}

func TestRecomputeAPIOverHTTP(t *testing.T) {
	ts, _ := newTestServer(t)
	resp, err := http.Post(ts.URL+"/api/recompute", "application/json",
		strings.NewReader(`{"spec":"v2"}`))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("重算状态码=%d", resp.StatusCode)
	}
	var result struct {
		Recomputed []string `json:"recomputed"`
		Skipped    []string `json:"skipped"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		t.Fatal(err)
	}
	if strings.Join(result.Recomputed, ",") != "DOC-002,DOC-005" {
		t.Errorf("重算集合异常: %v", result.Recomputed)
	}

	resp, err = http.Get(ts.URL + "/api/verify")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var verify struct {
		AllVerified bool `json:"allVerified"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&verify); err != nil {
		t.Fatal(err)
	}
	if !verify.AllVerified {
		t.Error("HTTP 核对应全部通过")
	}

	resp, err = http.Get(ts.URL + "/docs/NOPE")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 404 {
		t.Errorf("未知文档应 404, got %d", resp.StatusCode)
	}
}
