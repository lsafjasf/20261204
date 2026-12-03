package mock

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"normgate/internal/samples"
)

func TestMockServesEmbeddedSample(t *testing.T) {
	manifest, err := samples.Load()
	if err != nil {
		t.Fatalf("load samples: %v", err)
	}
	handler := NewHandler(manifest)

	request := httptest.NewRequest(http.MethodGet, "/mock/openai/openai-happy", nil)
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)

	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d", recorder.Code)
	}
	if recorder.Header().Get("X-Mock-Sample-Id") != "openai-happy" {
		t.Fatalf("sample header = %q", recorder.Header().Get("X-Mock-Sample-Id"))
	}

	missing := httptest.NewRequest(http.MethodGet, "/mock/openai/does-not-exist", nil)
	missingRecorder := httptest.NewRecorder()
	handler.ServeHTTP(missingRecorder, missing)
	if missingRecorder.Code != http.StatusNotFound {
		t.Fatalf("missing sample status = %d", missingRecorder.Code)
	}
}
