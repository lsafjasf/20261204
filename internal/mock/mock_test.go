package mock_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/lsafjasf/20261204/licenseaudit/internal/mock"
	"github.com/lsafjasf/20261204/licenseaudit/internal/model"
	"github.com/lsafjasf/20261204/licenseaudit/internal/seed"
)

func newTestClient(t *testing.T) (*mock.Client, *mock.Server) {
	t.Helper()
	sc := seed.BuildScenario()
	srv := mock.NewServer(sc.Fixture)
	t.Cleanup(srv.Close)
	return mock.NewClient(srv.URL()), srv
}

func TestMockHealthAndLicensePage(t *testing.T) {
	client, _ := newTestClient(t)
	ctx := context.Background()
	if err := client.Ping(ctx); err != nil {
		t.Fatalf("ping: %v", err)
	}
	page, err := client.FetchLicensePage(ctx, "src-paid-report")
	if err != nil {
		t.Fatalf("fetch page: %v", err)
	}
	if page.SHA256 == "" || len(page.SHA256) != 64 {
		t.Fatalf("expected sha256 digest, got %q", page.SHA256)
	}
	if page.Via == "" || page.Excerpt == "" {
		t.Fatalf("page via/excerpt missing: %+v", page)
	}
	for _, want := range []string{"允许用途", "地区限制", "有效期", "华衡"} {
		if !strings.Contains(page.Body, want) {
			t.Errorf("license page body missing %q", want)
		}
	}
	if _, err := client.FetchLicensePage(ctx, "does-not-exist"); err == nil {
		t.Fatal("expected 404 error for unknown page")
	}
}

func TestMockSuggestionsRules(t *testing.T) {
	client, _ := newTestClient(t)
	ctx := context.Background()

	resp, err := client.SuggestReplacements(ctx, model.SuggestRequest{
		CitationID: "CIT-08", SourceID: "src-embargoed-db",
		Uses: []model.Use{model.UseResearch}, Region: "CN", AuditAt: time.Now(),
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(resp.Suggestions) != 0 {
		t.Fatalf("embargo rule should return no suggestions, got %d", len(resp.Suggestions))
	}
	if resp.NoReplacementReason == "" {
		t.Fatal("embargo rule must provide explicit no-replacement reason")
	}

	resp, err = client.SuggestReplacements(ctx, model.SuggestRequest{
		CitationID: "CIT-05", SourceID: "src-paper-ncnd",
		Uses: []model.Use{model.UseCommercial, model.UseModification}, Region: "US",
		AuditAt: seed.ReferenceAt(),
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(resp.Suggestions) != 2 {
		t.Fatalf("expected 2 candidates, got %d", len(resp.Suggestions))
	}
	if resp.Suggestions[0].SourceID != "alt-paper-ccby" {
		t.Fatalf("rule order should put CC BY open version first, got %s", resp.Suggestions[0].SourceID)
	}
	if resp.MockVersion == "" {
		t.Fatal("mock version should be reported")
	}
}
