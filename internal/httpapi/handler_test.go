package httpapi_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"example.com/modelbudget/internal/access"
	"example.com/modelbudget/internal/budget"
	"example.com/modelbudget/internal/httpapi"
	"example.com/modelbudget/internal/mockprovider"
	"example.com/modelbudget/internal/model"
	"example.com/modelbudget/internal/state"
)

func newServer(t *testing.T) (*httptest.Server, *access.Service) {
	t.Helper()
	registry, err := model.DefaultRegistry()
	if err != nil {
		t.Fatal(err)
	}
	store, err := state.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	engine, err := budget.New(registry, store, budget.WithSafetyMargin(50))
	if err != nil {
		t.Fatal(err)
	}
	provider, err := mockprovider.New(registry)
	if err != nil {
		t.Fatal(err)
	}
	service, err := access.New(engine, store, provider)
	if err != nil {
		t.Fatal(err)
	}
	handler, err := httpapi.New(service)
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	return server, service
}

func postJSON(t *testing.T, server *httptest.Server, path, body string) *http.Response {
	t.Helper()
	resp, err := http.Post(server.URL+path, "application/json", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { resp.Body.Close() })
	return resp
}

func TestBudgetJSONReturnsSources(t *testing.T) {
	server, _ := newServer(t)
	body := `{
		"model":"openai/gpt-4o-mini",
		"system":"answer briefly",
		"messages":[{"role":"user","content":"hello"}],
		"max_output_tokens":64
	}`
	resp := postJSON(t, server, "/v1/budget", body)
	if resp.StatusCode != http.StatusOK {
		data, _ := io.ReadAll(resp.Body)
		t.Fatalf("status=%d body=%s", resp.StatusCode, data)
	}
	if resp.Header.Get("Cache-Control") != "no-store" {
		t.Fatalf("Cache-Control = %q", resp.Header.Get("Cache-Control"))
	}
	if resp.Header.Get("X-Budget-Tokenizer") != "openai-o200k-segment@v1" {
		t.Fatalf("budget tokenizer header = %q", resp.Header.Get("X-Budget-Tokenizer"))
	}
	var evaluation access.Evaluation
	if err := json.NewDecoder(resp.Body).Decode(&evaluation); err != nil {
		t.Fatal(err)
	}
	report := evaluation.Report
	if !report.Fits || report.Model.ID != "openai/gpt-4o-mini" {
		t.Fatalf("unexpected report: %+v", report)
	}
	if report.Tokenizer.ID != "openai-o200k-segment" || len(report.Sources) == 0 {
		t.Fatalf("missing provenance: %+v", report)
	}
}

func TestChatFitsAndCallsMock(t *testing.T) {
	server, _ := newServer(t)
	resp := postJSON(t, server, "/v1/chat",
		`{"model":"local/mock-tiny","messages":[{"role":"user","content":"hello"}]}`)
	if resp.StatusCode != http.StatusOK {
		data, _ := io.ReadAll(resp.Body)
		t.Fatalf("status=%d body=%s", resp.StatusCode, data)
	}
	var result access.SendResult
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		t.Fatal(err)
	}
	if result.Response.Usage.PromptTokens != result.Budget.Input.Total {
		t.Fatalf("usage/report mismatch: %+v", result)
	}
	if !strings.Contains(result.Response.Usage.Source, "mockprovider:local") {
		t.Fatalf("usage source = %q", result.Response.Usage.Source)
	}
}

func TestChatOverlimitReturns413AndPersists(t *testing.T) {
	server, service := newServer(t)
	body, _ := json.Marshal(model.ChatRequest{
		Model:    "local/mock-tiny",
		Messages: []model.Message{{Role: "user", Content: strings.Repeat("overflow ", 2000)}},
	})
	resp := postJSON(t, server, "/v1/chat", string(body))
	if resp.StatusCode != http.StatusRequestEntityTooLarge {
		data, _ := io.ReadAll(resp.Body)
		t.Fatalf("status=%d body=%s", resp.StatusCode, data)
	}
	var payload struct {
		Code    string `json:"code"`
		Details struct {
			Report          budget.Report `json:"report"`
			StoredFragments int           `json:"stored_fragments"`
		} `json:"details"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		t.Fatal(err)
	}
	if payload.Code != "context_window_exceeded" || payload.Details.StoredFragments == 0 {
		t.Fatalf("unexpected error payload: %+v", payload)
	}
	fragments := service.Store().FragmentsForRequest(payload.Details.Report.RequestID)
	if len(fragments) == 0 {
		t.Fatal("over-limit fragments were not persisted")
	}
}

func TestBudgetPageRendersSourcesAndFragments(t *testing.T) {
	server, _ := newServer(t)
	resp, err := http.Get(server.URL + "/budget")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { resp.Body.Close() })
	page, _ := io.ReadAll(resp.Body)
	if !strings.Contains(string(page), "上下文预算") ||
		!strings.Contains(string(page), "openai/gpt-4o-mini") {
		t.Fatalf("unexpected page: %s", page)
	}

	form := url.Values{
		"model":             {"local/mock-tiny"},
		"system":            {"budget only"},
		"prompt":            {strings.Repeat("overflow ", 2000)},
		"max_output_tokens": {"256"},
	}
	resp, err = http.PostForm(server.URL+"/budget", form)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { resp.Body.Close() })
	page, _ = io.ReadAll(resp.Body)
	for _, want := range []string{"超出上下文窗口", "来源", "超限片段", "messages[0].content"} {
		if !strings.Contains(string(page), want) {
			t.Fatalf("page missing %q: %s", want, page)
		}
	}
}

func TestModelCacheAndSampleEndpoints(t *testing.T) {
	server, service := newServer(t)
	resp, err := http.Get(server.URL + "/v1/models")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { resp.Body.Close() })
	var modelsPayload struct {
		Models     []model.Info `json:"models"`
		Tokenizers []struct {
			ID      string `json:"id"`
			Version string `json:"version"`
		} `json:"tokenizers"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&modelsPayload); err != nil {
		t.Fatal(err)
	}
	if len(modelsPayload.Models) < 4 || len(modelsPayload.Tokenizers) < 4 {
		t.Fatalf("catalog response = %+v", modelsPayload)
	}

	_, err = service.Samples()
	if err != nil {
		t.Fatal(err)
	}
	resp, err = http.Get(server.URL + "/mock/token-samples")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { resp.Body.Close() })
	var samples struct {
		Source  string                     `json:"source"`
		Samples []mockprovider.TokenSample `json:"samples"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&samples); err != nil {
		t.Fatal(err)
	}
	if samples.Source != "mockprovider:local" || len(samples.Samples) == 0 {
		t.Fatalf("samples response = %+v", samples)
	}
}

func TestUnknownModelIs400(t *testing.T) {
	server, _ := newServer(t)
	resp := postJSON(t, server, "/v1/budget",
		`{"model":"missing/model","messages":[{"role":"user","content":"hi"}]}`)
	if resp.StatusCode != http.StatusBadRequest {
		data, _ := io.ReadAll(resp.Body)
		t.Fatalf("status=%d body=%s", resp.StatusCode, data)
	}
	var payload struct {
		Code string `json:"code"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		t.Fatal(err)
	}
	if payload.Code != "unknown_model" {
		t.Fatalf("code = %q", payload.Code)
	}
}
