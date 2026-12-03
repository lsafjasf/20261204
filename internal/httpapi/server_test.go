package httpapi_test

import (
	"bytes"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"knowledge-retrieval-experiment/internal/experiment"
	"knowledge-retrieval-experiment/internal/httpapi"
)

func TestExperimentAPISessionReadbackAndVersionSwitch(t *testing.T) {
	store, err := experiment.Open(filepath.Join(t.TempDir(), "experiments.json"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	server := httptest.NewServer(httpapi.New(store, logger))
	defer server.Close()

	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatalf("create cookie jar: %v", err)
	}
	client := server.Client()
	client.Jar = jar

	var sessionPayload struct {
		Session        experiment.Session           `json:"session"`
		CurrentVersion experiment.ExperimentVersion `json:"current_version"`
	}
	postJSON(t, client, server.URL+"/api/session", map[string]string{"user_id": "api-user-001"}, &sessionPayload)
	if sessionPayload.Session.ID == "" {
		t.Fatal("session was not created")
	}
	if sessionPayload.Session.Variant != experiment.VariantA && sessionPayload.Session.Variant != experiment.VariantB {
		t.Fatalf("unexpected variant %s", sessionPayload.Session.Variant)
	}

	var askPayload struct {
		Result  experiment.Result            `json:"result"`
		Report  experiment.VersionReport     `json:"report"`
		Version experiment.ExperimentVersion `json:"version"`
	}
	postJSON(t, client, server.URL+"/api/ask", map[string]string{
		"question": "如何让实验分组在会话内保持稳定？",
	}, &askPayload)
	if askPayload.Report.Decision != "insufficient_samples" {
		t.Fatalf("expected insufficient_samples, got %s", askPayload.Report.Decision)
	}
	if askPayload.Result.Evidence.Coverage <= 0 || askPayload.Result.Quality.Score <= 0 {
		t.Fatal("mock evidence or quality sample missing")
	}

	var readback struct {
		Version experiment.ExperimentVersion `json:"version"`
		Results []experiment.Result          `json:"results"`
	}
	getJSON(t, client, server.URL+"/api/experiment?version=v1", &readback)
	if len(readback.Results) != 1 {
		t.Fatalf("expected one v1 result, got %d", len(readback.Results))
	}

	var switchPayload struct {
		Version experiment.ExperimentVersion `json:"version"`
	}
	postJSON(t, client, server.URL+"/api/versions", map[string]any{
		"note":              "API 测试切换",
		"traffic_percent_a": 50,
		"config_a":          map[string]any{"strategy": "hybrid", "top_k": 8},
		"config_b":          map[string]any{"strategy": "lexical", "top_k": 4},
	}, &switchPayload)
	if switchPayload.Version.ID != "v2" {
		t.Fatalf("expected v2, got %s", switchPayload.Version.ID)
	}

	getJSON(t, client, server.URL+"/api/experiment?version=v1", &readback)
	if len(readback.Results) != 1 {
		t.Fatal("v1 results disappeared after switching versions")
	}

	response, err := client.Get(server.URL + "/api/export")
	if err != nil {
		t.Fatalf("download export: %v", err)
	}
	defer response.Body.Close()
	content, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatalf("read export: %v", err)
	}
	if !bytes.Contains(content, []byte(`"evidence"`)) || !bytes.Contains(content, []byte(`"v1"`)) {
		t.Fatal("export does not contain evidence and old version data")
	}
}

func TestExperimentPageIsServed(t *testing.T) {
	store, err := experiment.Open(filepath.Join(t.TempDir(), "experiments.json"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	server := httptest.NewServer(httpapi.New(store, slog.New(slog.NewTextHandler(io.Discard, nil))))
	defer server.Close()

	response, err := http.Get(server.URL + "/")
	if err != nil {
		t.Fatalf("get page: %v", err)
	}
	defer response.Body.Close()
	content, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatalf("read page: %v", err)
	}
	if !strings.Contains(string(content), "检索配置实验台") {
		t.Fatal("experiment page was not served")
	}
}

func postJSON(t *testing.T, client *http.Client, url string, body any, dst any) {
	t.Helper()
	content, err := json.Marshal(body)
	if err != nil {
		t.Fatalf("encode request: %v", err)
	}
	response, err := client.Post(url, "application/json", bytes.NewReader(content))
	if err != nil {
		t.Fatalf("post %s: %v", url, err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK && response.StatusCode != http.StatusCreated {
		payload, _ := io.ReadAll(response.Body)
		t.Fatalf("post %s returned %d: %s", url, response.StatusCode, payload)
	}
	if err := json.NewDecoder(response.Body).Decode(dst); err != nil {
		t.Fatalf("decode response: %v", err)
	}
}

func getJSON(t *testing.T, client *http.Client, url string, dst any) {
	t.Helper()
	response, err := client.Get(url)
	if err != nil {
		t.Fatalf("get %s: %v", url, err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		payload, _ := io.ReadAll(response.Body)
		t.Fatalf("get %s returned %d: %s", url, response.StatusCode, payload)
	}
	if err := json.NewDecoder(response.Body).Decode(dst); err != nil {
		t.Fatalf("decode response: %v", err)
	}
}
