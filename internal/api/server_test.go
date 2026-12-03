package api

import (
	"bytes"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"docparse/internal/detection"
	"docparse/internal/mock"
	"docparse/internal/model"
	"docparse/internal/parser"
	"docparse/internal/service"
	"docparse/internal/store"
)

func TestReviewReparseRollbackFlow(t *testing.T) {
	server, stateStore := newAPI(t)
	defer server.Close()

	upload := multipartDocument(t, "broken.txt", []byte("alpha\nbeta\n\xffgamma\ndelta\n"))
	response, err := http.Post(server.URL+"/api/documents", upload.contentType, upload.body)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusCreated {
		body, _ := io.ReadAll(response.Body)
		t.Fatalf("upload status = %s body = %s", response.Status, body)
	}
	var view model.DocumentView
	if err := json.NewDecoder(response.Body).Decode(&view); err != nil {
		t.Fatal(err)
	}
	if view.CurrentRun.Status != model.RunCompatibilitySuccess || view.CurrentRun.DiffSummary.Total == 0 {
		t.Fatalf("view = %+v", view.CurrentRun)
	}

	var review service.Review
	getJSON(t, server.URL+"/api/documents/"+view.ID+"/review", &review)
	if review.Selection.Compatibility.ID != "text-compat" {
		t.Fatalf("review selection = %+v", review.Selection)
	}
	if review.Primary.Failure == nil || review.Primary.Failure.Location.Line != 3 {
		t.Fatalf("review primary failure = %+v", review.Primary.Failure)
	}
	if len(review.Differences) == 0 {
		t.Fatal("review has no differences")
	}

	postJSON(t, server.URL+"/api/documents/"+view.ID+"/reparse", `{}`, http.StatusOK, &view)
	if len(view.RunIDs) != 2 || view.CurrentRun.Revision != 2 {
		t.Fatalf("reparsed view = %+v", view)
	}
	var rollbackResponse struct {
		Document model.DocumentView `json:"document"`
		Rollback model.Rollback     `json:"rollback"`
	}
	postJSON(t, server.URL+"/api/documents/"+view.ID+"/rollback", `{"note":"restore first parse"}`, http.StatusOK, &rollbackResponse)
	if rollbackResponse.Document.CurrentRun.ID != view.RunIDs[0] {
		t.Fatalf("rolled back current = %s", rollbackResponse.Document.CurrentRun.ID)
	}
	if rollbackResponse.Rollback.Note != "restore first parse" {
		t.Fatalf("rollback = %+v", rollbackResponse.Rollback)
	}

	stateBytes, err := readFile(stateStore.Path())
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(stateBytes, []byte(`"version": "1.3.0"`)) || !bytes.Contains(stateBytes, []byte(`"rollbacks"`)) {
		t.Fatal("state JSON is missing parser version or rollback history")
	}
}

type uploadPayload struct {
	contentType string
	body        *bytes.Reader
}

func multipartDocument(t *testing.T, filename string, data []byte) uploadPayload {
	t.Helper()
	var buffer bytes.Buffer
	writer := multipart.NewWriter(&buffer)
	part, err := writer.CreateFormFile("file", filename)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := part.Write(data); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	return uploadPayload{contentType: writer.FormDataContentType(), body: bytes.NewReader(buffer.Bytes())}
}

func getJSON(t *testing.T, url string, target any) {
	t.Helper()
	response, err := http.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(response.Body)
		t.Fatalf("GET %s = %s %s", url, response.Status, body)
	}
	if err := json.NewDecoder(response.Body).Decode(target); err != nil {
		t.Fatal(err)
	}
}

func postJSON(t *testing.T, url, body string, wantStatus int, target any) {
	t.Helper()
	request, err := http.NewRequest(http.MethodPost, url, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Content-Type", "application/json")
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != wantStatus {
		payload, _ := io.ReadAll(response.Body)
		t.Fatalf("POST %s = %s %s", url, response.Status, payload)
	}
	if target != nil {
		if err := json.NewDecoder(response.Body).Decode(target); err != nil {
			t.Fatal(err)
		}
	}
}

func newAPI(t *testing.T) (*httptest.Server, *store.Store) {
	t.Helper()
	mockServer := httptest.NewServer(mock.Handler())
	t.Cleanup(mockServer.Close)
	stateStore, err := store.Open(filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	client := mock.NewClient(mockServer.URL)
	svc := service.New(
		stateStore,
		&detection.Detector{Recognizer: client, MockSource: mock.Source},
		parser.NewRegistry(),
		client,
	)
	return httptest.NewServer(NewServer(svc).Handler()), stateStore
}

func readFile(path string) ([]byte, error) {
	return os.ReadFile(path)
}
