package mock

import (
	"context"
	"testing"

	"github.com/lsafjasf/20261204/indexhealth/internal/model"
)

func TestCompareVerdictDerivedFromHashes(t *testing.T) {
	fx := &Fixture{
		Service: "local-content-mock",
		Results: []model.MockComparison{
			{DocID: "doc-ok", Verdict: "equal", ExpectedHash: "expected-hash", Source: "test-fixture"},
			{DocID: "doc-stale", Verdict: "modified", ExpectedHash: "expected-hash", ObservedHash: "old-hash", Source: "test-fixture"},
		},
	}
	srv := NewServer(fx)
	defer srv.Close()

	client := NewClient(srv.URL())
	if err := client.Ping(context.Background()); err != nil {
		t.Fatalf("ping: %v", err)
	}

	results, err := client.Compare(context.Background(), []CompareDoc{
		{ID: "doc-ok", Hash: "expected-hash"},
		{ID: "doc-stale", Hash: "old-hash"},
		{ID: "doc-missing", Hash: ""},
	})
	if err != nil {
		t.Fatalf("compare: %v", err)
	}
	byID := map[string]string{}
	for _, r := range results {
		byID[r.DocID] = r.Verdict
	}
	if byID["doc-ok"] != "equal" {
		t.Errorf("doc-ok verdict = %q, want equal", byID["doc-ok"])
	}
	if byID["doc-stale"] != "modified" {
		t.Errorf("doc-stale verdict = %q, want modified", byID["doc-stale"])
	}
	if byID["doc-missing"] != "missing" {
		t.Errorf("doc-missing verdict = %q, want missing", byID["doc-missing"])
	}
}
