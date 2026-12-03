package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"escsearch/internal/store"
	"escsearch/internal/strategy"
)

func newTestHandler(t *testing.T) (*Handler, http.Handler) {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "sessions")
	fileStore, err := store.NewFileStore(dir)
	if err != nil {
		t.Fatalf("存储初始化失败: %v", err)
	}
	engine := strategy.NewEngine(fileStore, strategy.DefaultLevels, strategy.DefaultConfidenceGate)
	handler := NewHandler(engine, fileStore, strategy.DefaultBudget)
	return handler, handler.Routes()
}

func doRequest(t *testing.T, router http.Handler, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	return rec
}

func TestHealthAndStrategyEndpoints(t *testing.T) {
	_, router := newTestHandler(t)
	if rec := doRequest(t, router, http.MethodGet, "/healthz", ""); rec.Code != http.StatusOK {
		t.Fatalf("healthz 状态码 %d", rec.Code)
	}
	rec := doRequest(t, router, http.MethodGet, "/api/strategy", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("策略页状态码 %d", rec.Code)
	}
	var payload map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatalf("策略页不是合法 JSON: %v", err)
	}
	levels, ok := payload["levels"].([]any)
	if !ok || len(levels) != len(strategy.DefaultLevels) {
		t.Fatalf("策略页级别数量异常: %v", payload["levels"])
	}
}

func TestSessionLifecycleEndpoints(t *testing.T) {
	_, router := newTestHandler(t)
	rec := doRequest(t, router, http.MethodPost, "/api/sessions",
		`{"query":"容器 OOMKilled 内存排查"}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("创建会话状态码 %d body=%s", rec.Code, rec.Body.String())
	}
	var session strategy.Session
	if err := json.Unmarshal(rec.Body.Bytes(), &session); err != nil {
		t.Fatalf("创建响应解析失败: %v", err)
	}

	// 高置信查询应很快收敛为 succeeded。
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		got := doRequest(t, router, http.MethodGet, "/api/sessions/"+session.ID, "")
		_ = json.Unmarshal(got.Body.Bytes(), &session)
		if session.Status == strategy.StatusSucceeded {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if session.Status != strategy.StatusSucceeded {
		t.Fatalf("会话未按预期收敛，状态=%s", session.Status)
	}

	decRec := doRequest(t, router, http.MethodGet, "/api/sessions/"+session.ID+"/decisions", "")
	if decRec.Code != http.StatusOK {
		t.Fatalf("决策接口状态码 %d", decRec.Code)
	}

	listRec := doRequest(t, router, http.MethodGet, "/api/sessions", "")
	if listRec.Code != http.StatusOK {
		t.Fatalf("列表接口状态码 %d", listRec.Code)
	}
}

func TestCreateSessionRejectsEmptyQuery(t *testing.T) {
	_, router := newTestHandler(t)
	rec := doRequest(t, router, http.MethodPost, "/api/sessions", `{"query":""}`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("空查询应返回 400，实际 %d", rec.Code)
	}
}

func TestPauseResumeAndBudgetCap(t *testing.T) {
	handler, router := newTestHandler(t)
	handler.engine.SetStepDelay(30 * time.Millisecond)

	rec := doRequest(t, router, http.MethodPost, "/api/sessions",
		`{"query":"性能","budget":3}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("创建会话失败: %s", rec.Body.String())
	}
	var session strategy.Session
	_ = json.Unmarshal(rec.Body.Bytes(), &session)

	pauseRec := doRequest(t, router, http.MethodPost, "/api/sessions/"+session.ID+"/pause", "")
	if pauseRec.Code != http.StatusOK {
		t.Fatalf("暂停接口状态码 %d", pauseRec.Code)
	}
	if !handler.engine.IsPaused(session.ID) {
		t.Fatal("引擎应处于暂停状态")
	}

	resumeRec := doRequest(t, router, http.MethodPost, "/api/sessions/"+session.ID+"/resume", "")
	if resumeRec.Code != http.StatusOK {
		t.Fatalf("恢复接口状态码 %d", resumeRec.Code)
	}

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		got := doRequest(t, router, http.MethodGet, "/api/sessions/"+session.ID, "")
		_ = json.Unmarshal(got.Body.Bytes(), &session)
		if session.Status == strategy.StatusBudgetCap {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if session.Status != strategy.StatusBudgetCap || session.Clarification == nil {
		t.Fatalf("小预算应收敛到预算上限并附带澄清问题，状态=%s", session.Status)
	}

	// 磁盘上的 JSON 也应包含完整决策链。
	persisted, err := handler.store.Load(session.ID)
	if err != nil {
		t.Fatalf("读取落盘会话失败: %v", err)
	}
	if len(persisted.Decisions) == 0 {
		t.Fatal("落盘 JSON 中应至少包含一条决策")
	}
}

func TestDashboardServed(t *testing.T) {
	_, router := newTestHandler(t)
	rec := doRequest(t, router, http.MethodGet, "/", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("看板状态码 %d", rec.Code)
	}
	if !bytes.Contains(rec.Body.Bytes(), []byte("检索升级策略看板")) {
		t.Fatal("看板 HTML 内容异常")
	}
}
