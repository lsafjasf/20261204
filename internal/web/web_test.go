package web

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"impacttrace/internal/app"
	"impacttrace/internal/model"
)

func testHandler(t *testing.T) http.Handler {
	t.Helper()
	svc, err := app.New(t.TempDir(), app.Options{SeedDemo: true})
	if err != nil {
		t.Fatalf("app.New: %v", err)
	}
	server, err := New(svc)
	if err != nil {
		t.Fatalf("web.New: %v", err)
	}
	return server.Handler()
}

func TestPagesRenderAnswerRetentionAndCleanup(t *testing.T) {
	handler := testHandler(t)

	index := httptest.NewRecorder()
	handler.ServeHTTP(index, httptest.NewRequest(http.MethodGet, "/", nil))
	if index.Code != http.StatusOK || !strings.Contains(index.Body.String(), "answer-pricing") {
		t.Fatalf("index status=%d body=%s", index.Code, index.Body.String())
	}

	cleanup := httptest.NewRecorder()
	handler.ServeHTTP(cleanup, httptest.NewRequest(http.MethodGet, "/cleanup", nil))
	if cleanup.Code != http.StatusOK ||
		!strings.Contains(cleanup.Body.String(), "运行中的查询") ||
		!strings.Contains(cleanup.Body.String(), "受保护") {
		t.Fatalf("cleanup page missing expected content: %s", cleanup.Body.String())
	}
}

func TestDeleteAPIKeepsAndMarksPublishedAnswer(t *testing.T) {
	handler := testHandler(t)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodPost, "/api/documents/doc-pricing/delete", nil))
	if response.Code != http.StatusOK {
		t.Fatalf("delete status=%d body=%s", response.Code, response.Body.String())
	}
	var payload struct {
		Impact app.ImpactReport `json:"impact"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil {
		t.Fatalf("decode delete response: %v", err)
	}
	if payload.Impact.Operation != "delete" || len(payload.Impact.ClaimVerdicts) != 2 {
		t.Fatalf("unexpected impact: %+v", payload.Impact)
	}

	answerPage := httptest.NewRecorder()
	handler.ServeHTTP(answerPage, httptest.NewRequest(http.MethodGet, "/answers/answer-pricing", nil))
	body := answerPage.Body.String()
	if answerPage.Code != http.StatusOK ||
		!strings.Contains(body, "来源已失效") ||
		!strings.Contains(body, "该已发布答案仍被保留") ||
		!strings.Contains(body, "重生成入口") {
		t.Fatalf("answer page did not retain and mark answer: %s", body)
	}

	stateResponse := httptest.NewRecorder()
	handler.ServeHTTP(stateResponse, httptest.NewRequest(http.MethodGet, "/api/state", nil))
	var state model.State
	if err := json.Unmarshal(stateResponse.Body.Bytes(), &state); err != nil {
		t.Fatalf("decode state: %v", err)
	}
	if len(state.Answers) != 3 {
		t.Fatalf("published answers should remain in state, got %d", len(state.Answers))
	}
	found := false
	for _, answer := range state.Answers {
		if answer.ID == "answer-pricing" {
			found = true
			if !answer.Published || !answer.SourceInvalid {
				t.Fatalf("answer retention flags wrong: %+v", answer)
			}
		}
	}
	if !found {
		t.Fatal("published answer disappeared")
	}
}

func TestCleanupAPISkipsRunningQueryDependency(t *testing.T) {
	handler := testHandler(t)
	request := httptest.NewRequest(http.MethodPost, "/api/cleanup",
		strings.NewReader(`{"batch_size":1}`))
	request.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusCreated {
		t.Fatalf("cleanup status=%d body=%s", response.Code, response.Body.String())
	}
	var outcome app.CleanupOutcome
	if err := json.Unmarshal(response.Body.Bytes(), &outcome); err != nil {
		t.Fatalf("decode cleanup response: %v", err)
	}
	if outcome.Protected == 0 || !strings.Contains(strings.Join(outcome.Job.ProtectedKeys, ","), "answer:pricing:v1:seat") {
		t.Fatalf("running query dependency was not protected: %+v", outcome)
	}

	page := httptest.NewRecorder()
	handler.ServeHTTP(page, httptest.NewRequest(http.MethodGet, "/cleanup", nil))
	body := page.Body.String()
	if page.Code != http.StatusOK ||
		!strings.Contains(body, "清理任务与快照") ||
		!strings.Contains(body, outcome.Job.ID) ||
		!strings.Contains(body, "续跑下一批") {
		t.Fatalf("cleanup page did not render job snapshot: status=%d body=%s", page.Code, body)
	}
}
