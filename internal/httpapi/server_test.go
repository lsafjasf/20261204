package httpapi

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"

	"knowledgegate/internal/archive"
	"knowledgegate/internal/catalog"
	"knowledgegate/internal/recall"
	"knowledgegate/internal/router"
	"knowledgegate/internal/seed"
	"knowledgegate/internal/service"
)

func newTestServer(t *testing.T) *Server {
	t.Helper()
	cat := catalog.New(seed.Indexes())
	rtr := router.New(cat, seed.Keywords())
	store := recall.NewMockStore(seed.Docs())
	archives, err := archive.NewStore(filepath.Join(t.TempDir(), "archives"))
	if err != nil {
		t.Fatal(err)
	}
	return New(service.New(cat, rtr, store, archives))
}

func TestQueryAndReceiptEndpoints(t *testing.T) {
	server := newTestServer(t)

	body := bytes.NewBufferString(`{"question":"账单扣费和发票"}`)
	req := httptest.NewRequest(http.MethodPost, "/query", body)
	rec := httptest.NewRecorder()
	server.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("query status = %d, body=%s", rec.Code, rec.Body.String())
	}
	var receipt map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &receipt); err != nil {
		t.Fatal(err)
	}
	if receipt["fuzzy"] != false {
		t.Fatal("billing question should not be fuzzy")
	}

	pageReq := httptest.NewRequest(http.MethodGet, "/receipt?question="+
		url.QueryEscape("账单 网络 都异常"), nil)
	pageRec := httptest.NewRecorder()
	server.ServeHTTP(pageRec, pageReq)
	if pageRec.Code != http.StatusOK {
		t.Fatalf("receipt status = %d", pageRec.Code)
	}
	html := pageRec.Body.String()
	for _, want := range []string{"处理回执", "并行召回：是", "双索引冲突", "运行 run-1002"} {
		if !strings.Contains(html, want) {
			t.Fatalf("receipt page missing %q", want)
		}
	}
}

func TestSwitchAndArchiveReadback(t *testing.T) {
	server := newTestServer(t)

	queryBody := bytes.NewBufferString(`{"question":"账单扣费"}`)
	queryReq := httptest.NewRequest(http.MethodPost, "/query", queryBody)
	queryRec := httptest.NewRecorder()
	server.ServeHTTP(queryRec, queryReq)
	if queryRec.Code != http.StatusOK {
		t.Fatalf("query failed: %s", queryRec.Body.String())
	}

	switchBody := bytes.NewBufferString(`{"status":"offline","operator":"ops-a"}`)
	switchReq := httptest.NewRequest(http.MethodPost,
		"/indexes/idx-billing-v1/switch", switchBody)
	switchRec := httptest.NewRecorder()
	server.ServeHTTP(switchRec, switchReq)
	if switchRec.Code != http.StatusOK {
		t.Fatalf("switch failed: %s", switchRec.Body.String())
	}
	var result map[string]any
	if err := json.Unmarshal(switchRec.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if result["archivedRoutes"].(float64) != 1 {
		t.Fatalf("expected archived route, got %v", result["archivedRoutes"])
	}

	listReq := httptest.NewRequest(http.MethodGet, "/archives", nil)
	listRec := httptest.NewRecorder()
	server.ServeHTTP(listRec, listReq)
	if listRec.Code != http.StatusOK {
		t.Fatalf("archive list failed: %s", listRec.Body.String())
	}
	var listed struct {
		Archives []string `json:"archives"`
	}
	if err := json.Unmarshal(listRec.Body.Bytes(), &listed); err != nil || len(listed.Archives) != 1 {
		t.Fatalf("unexpected archive list: %s", listRec.Body.String())
	}

	readReq := httptest.NewRequest(http.MethodGet, "/archives/"+listed.Archives[0], nil)
	readRec := httptest.NewRecorder()
	server.ServeHTTP(readRec, readReq)
	if readRec.Code != http.StatusOK {
		t.Fatalf("archive readback failed: %s", readRec.Body.String())
	}
	content := readRec.Body.String()
	if !strings.Contains(content, "run-1001") || !strings.Contains(content, "role:support") {
		t.Fatal("readback must preserve run ID and permission for verification")
	}
}

func TestSwitchRejectsInvalidStatus(t *testing.T) {
	server := newTestServer(t)
	body := bytes.NewBufferString(`{"status":"paused"}`)
	req := httptest.NewRequest(http.MethodPost, "/indexes/idx-billing-v1/switch", body)
	rec := httptest.NewRecorder()
	server.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", rec.Code)
	}
}
