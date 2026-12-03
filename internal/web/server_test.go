package web_test

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/lsafjasf/20261204/indexhealth/internal/testenv"
	"github.com/lsafjasf/20261204/indexhealth/internal/web"
)

func startTestServer(t *testing.T) (*httptest.Server, *testenv.Env) {
	t.Helper()
	env := testenv.New(t)
	if _, err := env.Svc.Check(env.Ctx()); err != nil {
		t.Fatalf("check: %v", err)
	}
	srv := httptest.NewServer(web.New(env.Svc).Handler())
	t.Cleanup(srv.Close)
	return srv, env
}

func TestHealthPageListsEverything(t *testing.T) {
	srv, _ := startTestServer(t)
	resp, err := http.Get(srv.URL + "/")
	if err != nil {
		t.Fatalf("GET /: %v", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	html := string(body)
	for _, want := range []string{
		"索引健康检查页", "文档数", "分片数", "内容哈希", "权限标签", "孤儿片段",
		"差异清单", "重建计划", "D-001", "D-008", "seg-orphan-01", "local-content-mock",
	} {
		if !strings.Contains(html, want) {
			t.Errorf("health page missing %q", want)
		}
	}
}

func TestAPIsReturnLedgerAndPlan(t *testing.T) {
	srv, env := startTestServer(t)
	if _, err := env.Svc.Plan(env.Ctx()); err != nil {
		t.Fatalf("Plan: %v", err)
	}
	resp, err := http.Get(srv.URL + "/api/differences")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var ledger map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&ledger); err != nil {
		t.Fatal(err)
	}
	summary := ledger["summary"].(map[string]any)
	if summary["open"].(float64) != 8 {
		t.Fatalf("api ledger open = %v, want 8", summary["open"])
	}

	resp2, err := http.Get(srv.URL + "/api/plan")
	if err != nil {
		t.Fatal(err)
	}
	defer resp2.Body.Close()
	if resp2.StatusCode != http.StatusOK {
		t.Fatalf("/api/plan status = %d", resp2.StatusCode)
	}
}

func TestAPIRepairThroughWeb(t *testing.T) {
	srv, env := startTestServer(t)
	payload := bytes.NewBufferString(`{"diff_id":"D-004"}`)
	resp, err := http.Post(srv.URL+"/api/repair", "application/json", payload)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var out map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatal(err)
	}
	if out["resolved"] != true {
		t.Fatalf("D-004 repair not resolved: %+v", out)
	}
	ledger := env.Svc.LoadLedger()
	found := false
	for _, d := range ledger.Diffs {
		if d.ID == "D-004" && d.Status == "fixed" {
			found = true
		}
	}
	if !found {
		t.Fatal("D-004 not marked fixed in ledger")
	}
}

func TestFormSwitchRejectedWhenGateFails(t *testing.T) {
	srv, _ := startTestServer(t)
	client := &http.Client{CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
		return http.ErrUseLastResponse
	}}
	resp, err := client.Post(srv.URL+"/actions/switch", "application/x-www-form-urlencoded", strings.NewReader(""))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusSeeOther {
		t.Fatalf("switch form status = %d, want 303", resp.StatusCode)
	}
	loc := resp.Header.Get("Location")
	decoded, _ := url.QueryUnescape(loc)
	if !strings.Contains(decoded, "切换被拒绝") {
		t.Fatalf("redirect location %q should mention gate refusal", loc)
	}
}
