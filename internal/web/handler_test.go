package web

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"

	"evmat/internal/evidence"
	"evmat/internal/service"
)

func newTestServer(t *testing.T) (*service.Service, http.Handler) {
	t.Helper()
	svc, err := service.New(filepath.Join(t.TempDir(), "data"))
	if err != nil {
		t.Fatalf("service: %v", err)
	}
	handler, err := NewHandler(svc)
	if err != nil {
		t.Fatalf("handler: %v", err)
	}
	mux := http.NewServeMux()
	handler.Routes(mux)
	return svc, mux
}

func TestIngestAndReadBack(t *testing.T) {
	_, mux := newTestServer(t)

	form := url.Values{"conclusion": {"结论 Z"}, "stance": {"support"}}
	req := httptest.NewRequest(http.MethodPost, "/api/ingest", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("ingest status = %d body=%s", rec.Code, rec.Body.String())
	}
	var result service.IngestResult
	if err := json.Unmarshal(rec.Body.Bytes(), &result); err != nil {
		t.Fatalf("decode ingest: %v", err)
	}

	req = httptest.NewRequest(http.MethodGet, "/api/matrix", nil)
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("matrix status = %d", rec.Code)
	}
	var matrix evidence.Matrix
	if err := json.Unmarshal(rec.Body.Bytes(), &matrix); err != nil {
		t.Fatalf("decode matrix: %v", err)
	}
	cell := matrix.Cells[evidence.CellKey("结论 Z", evidence.StanceSupport)]
	if cell == nil || cell.Count != 1 {
		t.Fatalf("read-back cell mismatch: %+v", cell)
	}

	req = httptest.NewRequest(http.MethodGet, "/matrix", nil)
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "多来源证据矩阵") {
		t.Fatalf("page render failed, status=%d", rec.Code)
	}
}

func TestLockAndAuditEndpoints(t *testing.T) {
	svc, mux := newTestServer(t)
	ingested, err := svc.IngestMock("结论 L", evidence.StanceAgainst)
	if err != nil {
		t.Fatalf("ingest: %v", err)
	}
	id := ingested.Evidence.ID

	form := url.Values{"locked": {"true"}}
	req := httptest.NewRequest(http.MethodPost, "/api/evidence/"+id+"/lock", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("lock status = %d body=%s", rec.Code, rec.Body.String())
	}

	req = httptest.NewRequest(http.MethodGet, "/api/audit", nil)
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if !strings.Contains(rec.Body.String(), "lock") {
		t.Fatalf("audit log missing lock entry: %s", rec.Body.String())
	}

	bad := url.Values{"confidence": {"high"}}
	req = httptest.NewRequest(http.MethodPost, "/api/evidence/"+id+"/confidence", strings.NewReader(bad.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("locked mutation status = %d, want 400", rec.Code)
	}
}
