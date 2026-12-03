package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"knowledge-freshness/internal/mock"
	"knowledge-freshness/internal/model"
	"knowledge-freshness/internal/store"
	"knowledge-freshness/internal/sync"
)

func newTestServer(t *testing.T) (*httptest.Server, *store.Store, *mock.Registry) {
	t.Helper()
	st, err := store.New(filepath.Join(t.TempDir(), "data"))
	if err != nil {
		t.Fatal(err)
	}
	registry := mock.NewRegistry()
	manager := sync.NewManager(st, registry, nil)
	srv := New(st, manager, registry)
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)

	body := `{"id":"wiki","name":"百科","sync_interval":"30s","stale_threshold":"90s"}`
	res, err := http.Post(ts.URL+"/api/sources", "application/json", bytes.NewBufferString(body))
	if err != nil {
		t.Fatal(err)
	}
	if res.StatusCode != http.StatusCreated {
		t.Fatalf("create source status = %d", res.StatusCode)
	}
	res.Body.Close()

	doc := model.Document{ID: "d1", Title: "文档", Content: "v1", UpdatedAt: time.Now()}
	raw, _ := json.Marshal(doc)
	res, err = http.Post(ts.URL+"/api/mock/sources/wiki/docs", "application/json", bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	return ts, st, registry
}

func waitFor(t *testing.T, condition func() bool) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if condition() {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("condition not met before deadline")
}

func TestManualSyncAndFreshnessAPI(t *testing.T) {
	ts, st, _ := newTestServer(t)

	res, err := http.Post(ts.URL+"/api/sources/wiki/sync", "application/json", nil)
	if err != nil {
		t.Fatal(err)
	}
	if res.StatusCode != http.StatusAccepted {
		t.Fatalf("trigger status = %d", res.StatusCode)
	}
	var task model.SyncTask
	if err := json.NewDecoder(res.Body).Decode(&task); err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if task.ID == 0 || task.Trigger != "manual" {
		t.Fatalf("unexpected task payload: %+v", task)
	}

	waitFor(t, func() bool {
		return len(st.Snapshot().Documents) == 1
	})

	res, err = http.Post(ts.URL+"/api/freshness/evaluate", "application/json", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	var view model.FreshnessView
	if err := json.NewDecoder(res.Body).Decode(&view); err != nil {
		t.Fatal(err)
	}
	if len(view.Sources) != 1 || view.Sources[0].LastSuccessAt == nil {
		t.Fatalf("freshness API must expose last success time: %+v", view)
	}

	res, err = http.Get(ts.URL + "/api/affected")
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	var affected []*model.AffectedDoc
	if err := json.NewDecoder(res.Body).Decode(&affected); err != nil {
		t.Fatal(err)
	}
	if len(affected) != 1 || affected[0].DocID != "d1" {
		t.Fatalf("expected one affected document, got %+v", affected)
	}
}

func TestFailureThenRecoveryPersistsJSON(t *testing.T) {
	ts, st, _ := newTestServer(t)

	post := func(url string, body string) {
		t.Helper()
		res, err := http.Post(url, "application/json", bytes.NewBufferString(body))
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
	}

	post(ts.URL+"/api/sources/wiki/sync", "")
	waitFor(t, func() bool { return len(st.Snapshot().Documents) == 1 })

	post(ts.URL+"/api/mock/sources/wiki/fail", `{"times":1,"message":"timeout"}`)
	post(ts.URL+"/api/sources/wiki/sync", "")
	waitFor(t, func() bool {
		tasks := st.Snapshot().Tasks
		last := tasks[len(tasks)-1]
		return last.FinishedAt != nil && !last.Success
	})
	if len(st.Snapshot().Documents) != 1 {
		t.Fatal("failed sync must retain the existing index")
	}

	updated := model.Document{ID: "d1", Title: "文档", Content: "v2", UpdatedAt: time.Now()}
	raw, _ := json.Marshal(updated)
	res, err := http.Post(ts.URL+"/api/mock/sources/wiki/docs", "application/json", bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()

	post(ts.URL+"/api/sources/wiki/sync", "")
	waitFor(t, func() bool {
		for _, doc := range st.Snapshot().Documents {
			if doc.ID == "d1" && doc.Hash == model.HashContent("v2") {
				return true
			}
		}
		return false
	})

	reloaded, err := store.New(st.Dir())
	if err != nil {
		t.Fatal(err)
	}
	state := reloaded.Snapshot()
	if len(state.Documents) != 1 || state.Documents[0].Hash != model.HashContent("v2") {
		t.Fatal("JSON persistence did not survive store reopen")
	}
}
