package snapshot

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"contextaudit/internal/domain"
)

func TestSaveAndVerifyChain(t *testing.T) {
	store, err := NewStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}

	first := store.Build([]domain.Block{{
		ID: "b1", Source: domain.Source{Kind: "doc", Ref: "a.md"},
		Priority: 1, Version: 1, Content: "hello",
	}}, "extraction")
	if err := store.Save(first); err != nil {
		t.Fatal(err)
	}

	second := store.Build([]domain.Block{{
		ID: "b1", Source: domain.Source{Kind: "doc", Ref: "a.md"},
		Priority: 1, Version: 2, Content: "hello world",
	}}, "after-compression-or-replacement")
	if err := store.Save(second); err != nil {
		t.Fatal(err)
	}
	if err := store.VerifyChain(); err != nil {
		t.Fatalf("fresh chain should verify: %v", err)
	}

	reloaded, err := NewStore(store.Dir())
	if err != nil {
		t.Fatal(err)
	}
	if err := reloaded.VerifyChain(); err != nil {
		t.Fatalf("reloaded chain should verify: %v", err)
	}
}

func TestVerifyChainDetectsTamperedField(t *testing.T) {
	dir := t.TempDir()
	store, err := NewStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	snap := store.Build([]domain.Block{{
		ID: "b1", Source: domain.Source{Kind: "doc", Ref: "a.md"},
		Priority: 1, Version: 1, Content: "hello",
	}}, "extraction")
	if err := store.Save(snap); err != nil {
		t.Fatal(err)
	}

	archivePath := filepath.Join(dir, archiveName)
	raw, err := os.ReadFile(archivePath)
	if err != nil {
		t.Fatal(err)
	}
	tampered := bytes.Replace(raw, []byte(`"total_tokens":1`), []byte(`"total_tokens":9`), 1)
	if err := os.WriteFile(archivePath, tampered, 0o644); err != nil {
		t.Fatal(err)
	}

	reloaded, err := NewStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := reloaded.VerifyChain(); err == nil {
		t.Fatal("tampered total_tokens must fail chain verification")
	}
}

func TestSaveRejectsBrokenLink(t *testing.T) {
	store, err := NewStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	first := store.Build(nil, "extraction")
	if err := store.Save(first); err != nil {
		t.Fatal(err)
	}

	second := store.Build(nil, "next")
	second.PrevID = "not-the-real-prev-id"
	if err := store.Save(second); err == nil {
		t.Fatal("snapshot with broken prev link must be rejected")
	}
}
