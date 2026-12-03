package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"docgroup/internal/docgroup"
)

const handlerDocs = `{
  "documents": [
    {"docId":"d1","lineageId":"L9","translationGroupId":"T9","contentHash":"h1","version":"1.0","lang":"zh","title":"标题","indexSource":"kb-cn","score":0.9},
    {"docId":"d1-copy","lineageId":"L9","translationGroupId":"T9","contentHash":"h1","version":"1.0","lang":"zh","title":"标题","indexSource":"kb-eu","score":0.8},
    {"docId":"d1-en","lineageId":"L9","translationGroupId":"T9","contentHash":"h2","version":"1.0","lang":"en","title":"Title","indexSource":"kb-eu","score":0.85}
  ]
}`

func newTestHandler(t *testing.T) (http.Handler, *docgroup.Service) {
	t.Helper()
	dir := t.TempDir()
	docsPath := filepath.Join(dir, "documents.json")
	evidencePath := filepath.Join(dir, "evidence.json")
	if err := os.WriteFile(docsPath, []byte(handlerDocs), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(evidencePath, []byte(`{"records":[],"fallback":{"evidenceId":"ef","snippet":"x","score":0}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	evidence, err := docgroup.NewMockEvidenceProvider(evidencePath)
	if err != nil {
		t.Fatal(err)
	}
	store := docgroup.NewStore(filepath.Join(dir, "runtime"))
	svc := docgroup.NewService(docgroup.FileDocumentSource{Path: docsPath}, evidence, store)
	return NewHandler(svc), svc
}

func TestGroupsAndSourcesEndpoints(t *testing.T) {
	handler, _ := newTestHandler(t)
	server := httptest.NewServer(handler)
	defer server.Close()

	resp, err := http.Get(server.URL + "/api/v1/groups")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var body struct {
		Total  int                       `json:"total"`
		Groups []*docgroup.DocumentGroup `json:"groups"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatal(err)
	}
	if body.Total != 1 || body.Groups[0].MemberCount != 3 {
		t.Fatalf("unexpected groups payload: %+v", body)
	}

	sourcesResp, err := http.Get(server.URL + "/api/v1/sources")
	if err != nil {
		t.Fatal(err)
	}
	defer sourcesResp.Body.Close()
	var sources struct {
		Total int `json:"total"`
	}
	if err := json.NewDecoder(sourcesResp.Body).Decode(&sources); err != nil {
		t.Fatal(err)
	}
	if sources.Total != 3 {
		t.Fatalf("all index sources must remain exposed, got %d", sources.Total)
	}
}

func TestSplitRestoreEndpoints(t *testing.T) {
	handler, svc := newTestHandler(t)
	server := httptest.NewServer(handler)
	defer server.Close()

	groups, err := svc.Groups(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	groupID := groups[0].GroupID
	keys := make([][]string, 0, 2)
	var first, rest []string
	for i, member := range groups[0].Members {
		if i == 0 {
			first = []string{member.Key}
			continue
		}
		rest = append(rest, member.Key)
	}
	keys = append(keys, first, rest)
	payload, _ := json.Marshal(map[string]any{"partitions": keys, "reason": "接口拆分"})

	resp, err := http.Post(server.URL+"/api/v1/groups/"+groupID+"/split", "application/json", strings.NewReader(string(payload)))
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("split status = %d", resp.StatusCode)
	}
	var split docgroup.SplitRecord
	if err := json.NewDecoder(resp.Body).Decode(&split); err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()

	afterResp, err := http.Get(server.URL + "/api/v1/groups")
	if err != nil {
		t.Fatal(err)
	}
	var after struct {
		Total int `json:"total"`
	}
	json.NewDecoder(afterResp.Body).Decode(&after)
	afterResp.Body.Close()
	if after.Total != 2 {
		t.Fatalf("expected 2 groups after split, got %d", after.Total)
	}

	restoreResp, err := http.Post(server.URL+"/api/v1/splits/"+split.SplitID+"/restore", "application/json", nil)
	if err != nil {
		t.Fatal(err)
	}
	if restoreResp.StatusCode != http.StatusOK {
		t.Fatalf("restore status = %d", restoreResp.StatusCode)
	}
	restoreResp.Body.Close()
}

func TestNotFoundGroup(t *testing.T) {
	handler, _ := newTestHandler(t)
	req := httptest.NewRequest(http.MethodGet, "/api/v1/groups/missing", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404, got %d", rec.Code)
	}
}
