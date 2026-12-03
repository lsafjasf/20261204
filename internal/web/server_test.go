package web_test

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"searchfault/internal/engine"
	"searchfault/internal/faults"
	"searchfault/internal/mockdata"
	"searchfault/internal/store"
	"searchfault/internal/web"
)

func TestSearchRepairAndReloadFaultPage(t *testing.T) {
	root := t.TempDir()
	handler, config, storage := testHandler(t, root)
	body := `{"query":"退款","index":"handbook-shadow","tenant":"acme","rerank_mode":"auto"}`
	response := perform(t, handler, http.MethodPost, "/api/searches", body)
	if response.Code != http.StatusCreated {
		t.Fatalf("search status = %d, body=%s", response.Code, response.Body.String())
	}
	var searchResult struct {
		FaultID string         `json:"fault_id"`
		Attempt faults.Attempt `json:"attempt"`
	}
	decode(t, response, &searchResult)
	if searchResult.FaultID == "" {
		t.Fatal("search response has no fault id")
	}
	if searchResult.Attempt.Failure == nil || searchResult.Attempt.Failure.Kind != faults.FailureRerankError {
		t.Fatalf("failure = %+v", searchResult.Attempt.Failure)
	}
	if searchResult.Attempt.State != nil {
		t.Fatal("public search response leaked runtime state")
	}
	rawBody := response.Body.String()
	if strings.Contains(rawBody, "doc-") {
		t.Fatal("public search response leaked candidate documents")
	}

	page := perform(t, handler, http.MethodGet, "/faults/"+searchResult.FaultID, "")
	if page.Code != http.StatusOK {
		t.Fatalf("fault page status = %d", page.Code)
	}
	html := page.Body.String()
	for _, want := range []string{
		searchResult.FaultID,
		"重排异常",
		"可操作修复建议",
		"阶段耗时",
		"修复前后对照",
		"历史尝试",
		"重排 worker 返回 NaN 分数",
		config.Sources.Timings,
	} {
		if !strings.Contains(html, want) {
			t.Errorf("fault page missing %q", want)
		}
	}
	for _, action := range searchResult.Attempt.Failure.Diagnostic.SuggestedActions {
		if !strings.Contains(html, action) {
			t.Errorf("fault page missing action %q", action)
		}
	}

	repair := perform(t, handler, http.MethodPost, "/api/faults/"+searchResult.FaultID+"/repairs", `{}`)
	if repair.Code != http.StatusOK {
		t.Fatalf("repair status = %d, body=%s", repair.Code, repair.Body.String())
	}
	var repairResult struct {
		Status     faults.EvidenceStatus `json:"status"`
		Attempt    faults.Attempt        `json:"attempt"`
		Comparison faults.Comparison     `json:"comparison"`
	}
	decode(t, repair, &repairResult)
	if repairResult.Status != faults.EvidenceRepaired {
		t.Fatalf("status = %s", repairResult.Status)
	}
	if strings.Join(stageStrings(repairResult.Attempt.RerunStages), ",") != "rerank" {
		t.Fatalf("rerun stages = %v, want [rerank]", repairResult.Attempt.RerunStages)
	}
	if strings.Join(stageStrings(repairResult.Attempt.ReusedStages), ",") != "parse,index_lookup,authorize,retrieve" {
		t.Fatalf("reused stages = %v", repairResult.Attempt.ReusedStages)
	}
	if !repairResult.Comparison.Resolved {
		t.Fatal("repair comparison is not resolved")
	}
	if repairResult.Comparison.Before.FailureKind != faults.FailureRerankError {
		t.Fatalf("before failure = %s", repairResult.Comparison.Before.FailureKind)
	}
	if repairResult.Comparison.Before.TotalStageMS != 63 || repairResult.Comparison.After.TotalStageMS != 63 {
		t.Fatalf("comparison timings before=%d after=%d", repairResult.Comparison.Before.TotalStageMS, repairResult.Comparison.After.TotalStageMS)
	}

	faultFile, _ := storage.FaultPath(searchResult.FaultID)
	evidence := loadEvidence(t, faultFile)
	if len(evidence.Attempts) != 2 {
		t.Fatalf("evidence attempts = %d, want 2", len(evidence.Attempts))
	}
	if evidence.Attempts[0].Failure == nil || evidence.Attempts[0].Failure.Kind != faults.FailureRerankError {
		t.Fatal("historical failure evidence was not retained")
	}
	if evidence.Attempts[1].Outcome != faults.OutcomeSuccess {
		t.Fatal("repair attempt was not persisted")
	}
	comparisonFile, _ := storage.ComparisonPath(searchResult.FaultID)
	if _, err := os.Stat(comparisonFile); err != nil {
		t.Fatalf("comparison JSON file: %v", err)
	}

	comparisonResponse := perform(t, handler, http.MethodGet, "/api/faults/"+searchResult.FaultID+"/comparisons", "")
	if comparisonResponse.Code != http.StatusOK {
		t.Fatalf("comparison status = %d", comparisonResponse.Code)
	}
	var bundle faults.ComparisonBundle
	decode(t, comparisonResponse, &bundle)
	if len(bundle.Comparisons) != 1 {
		t.Fatalf("comparisons = %d", len(bundle.Comparisons))
	}

	repairedPage := perform(t, handler, http.MethodGet, "/faults/"+searchResult.FaultID, "")
	if repairedPage.Code != http.StatusOK || !strings.Contains(repairedPage.Body.String(), "已修复") {
		t.Fatalf("repaired page status=%d contains status=%v", repairedPage.Code, strings.Contains(repairedPage.Body.String(), "已修复"))
	}
	if !strings.Contains(repairedPage.Body.String(), "已复用") {
		t.Fatal("repaired page does not show reused stages")
	}

	restartedHandler, _, _ := testHandler(t, root)
	reloaded := perform(t, restartedHandler, http.MethodGet, "/faults/"+searchResult.FaultID, "")
	if reloaded.Code != http.StatusOK {
		t.Fatalf("reloaded page status = %d", reloaded.Code)
	}
	for _, want := range []string{searchResult.FaultID, "已修复", "修复前后对照", "历史尝试", "已复用"} {
		if !strings.Contains(reloaded.Body.String(), want) {
			t.Errorf("reloaded page missing %q", want)
		}
	}

	api := perform(t, restartedHandler, http.MethodGet, "/api/faults/"+searchResult.FaultID, "")
	if api.Code != http.StatusOK {
		t.Fatalf("reloaded API status = %d", api.Code)
	}
	var apiEvidence faults.Evidence
	decode(t, api, &apiEvidence)
	if len(apiEvidence.Attempts) != 2 {
		t.Fatalf("API attempts = %d", len(apiEvidence.Attempts))
	}
	for _, attempt := range apiEvidence.Attempts {
		if attempt.State != nil {
			t.Fatal("public fault API leaked runtime state")
		}
	}
	if strings.Contains(api.Body.String(), "doc-") {
		t.Fatal("public fault API leaked candidate documents")
	}
}

func TestFaultPageReadBackAndList(t *testing.T) {
	handler, _, _ := testHandler(t, t.TempDir())
	home := perform(t, handler, http.MethodGet, "/", "")
	if home.Code != http.StatusOK || !strings.Contains(home.Body.String(), "检索故障诊断台") {
		t.Fatalf("home status=%d", home.Code)
	}
	health := perform(t, handler, http.MethodGet, "/healthz", "")
	if health.Code != http.StatusOK {
		t.Fatalf("health status = %d", health.Code)
	}
	list := perform(t, handler, http.MethodGet, "/api/faults", "")
	if list.Code != http.StatusOK {
		t.Fatalf("fault list status = %d", list.Code)
	}
	var payload struct {
		Count int `json:"count"`
	}
	decode(t, list, &payload)
	if payload.Count != 0 {
		t.Fatalf("initial fault count = %d", payload.Count)
	}
}

func testHandler(t *testing.T, root string) (http.Handler, *mockdata.Config, *store.Store) {
	t.Helper()
	config, err := mockdata.Load(filepath.Join("..", "..", "mock"))
	if err != nil {
		t.Fatalf("load config: %v", err)
	}
	storage, err := store.New(root)
	if err != nil {
		t.Fatalf("new store: %v", err)
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	app, err := web.New(config, engine.New(config), storage, logger)
	if err != nil {
		t.Fatalf("new server: %v", err)
	}
	return app.Handler(), config, storage
}

func perform(t *testing.T, handler http.Handler, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	var reader io.Reader
	if body != "" {
		reader = strings.NewReader(body)
	}
	request := httptest.NewRequest(method, path, reader)
	if body != "" {
		request.Header.Set("Content-Type", "application/json")
	}
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	return response
}

func decode(t *testing.T, response *httptest.ResponseRecorder, into any) {
	t.Helper()
	if err := json.Unmarshal(response.Body.Bytes(), into); err != nil {
		t.Fatalf("decode response: %v; body=%s", err, response.Body.String())
	}
}

func loadEvidence(t *testing.T, path string) faults.Evidence {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read evidence: %v", err)
	}
	var evidence faults.Evidence
	if err := json.Unmarshal(raw, &evidence); err != nil {
		t.Fatalf("decode evidence: %v", err)
	}
	return evidence
}

func stageStrings(stages []faults.StageName) []string {
	out := make([]string, 0, len(stages))
	for _, stage := range stages {
		out = append(out, string(stage))
	}
	return out
}
