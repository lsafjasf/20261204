package docgroup

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

const testDocs = `{
  "documents": [
    {"docId":"d1","lineageId":"L9","translationGroupId":"T9","contentHash":"h1","version":"1.0","lang":"zh","title":"标题","indexSource":"kb-cn","score":0.9},
    {"docId":"d1-copy","lineageId":"L9","translationGroupId":"T9","contentHash":"h1","version":"1.0","lang":"zh","title":"标题","indexSource":"kb-eu","score":0.8},
    {"docId":"d1-en","lineageId":"L9","translationGroupId":"T9","contentHash":"h2","version":"1.0","lang":"en","title":"Title","indexSource":"kb-eu","score":0.85},
    {"docId":"other","lineageId":"L8","contentHash":"hx","version":"2.0","lang":"zh","title":"其他","indexSource":"kb-cn","score":0.6}
  ]
}`

const testEvidence = `{
  "records": [
    {"evidenceId":"e1","docId":"d1","lineageId":"L9","snippet":"关键证据","score":0.95},
    {"evidenceId":"e2","docId":"d1-en","lineageId":"L9","snippet":"key evidence","score":0.7}
  ],
  "fallback": {"evidenceId":"ef","snippet":"兜底","score":0}
}`

func newTestService(t *testing.T) (*Service, string) {
	t.Helper()
	dir := t.TempDir()
	docsPath := filepath.Join(dir, "documents.json")
	evidencePath := filepath.Join(dir, "evidence.json")
	if err := os.WriteFile(docsPath, []byte(testDocs), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(evidencePath, []byte(testEvidence), 0o644); err != nil {
		t.Fatal(err)
	}
	evidence, err := NewMockEvidenceProvider(evidencePath)
	if err != nil {
		t.Fatal(err)
	}
	store := NewStore(filepath.Join(dir, "runtime"))
	return NewService(FileDocumentSource{Path: docsPath}, evidence, store), dir
}

func TestSearchGroupsAndEvidence(t *testing.T) {
	svc, _ := newTestService(t)
	groups, err := svc.Search(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(groups) != 2 {
		t.Fatalf("expected 2 groups, got %d", len(groups))
	}
	main := findGroupByLineage(groups, "L9")
	if main == nil || main.MemberCount != 3 {
		t.Fatalf("unexpected L9 group: %+v", main)
	}
	if main.KeyEvidence == nil || main.KeyEvidence.EvidenceID != "e1" {
		t.Fatalf("highest-score mock evidence expected, got %+v", main.KeyEvidence)
	}
	sources, err := svc.Sources()
	if err != nil || len(sources) != 4 {
		t.Fatalf("index sources must be persisted even after merging: %v %d", err, len(sources))
	}
}

func TestSplitAndUnsplitRestoresSources(t *testing.T) {
	svc, _ := newTestService(t)
	ctx := context.Background()
	groups, _ := svc.Search(ctx)
	main := findGroupByLineage(groups, "L9")

	keys := make([]string, 0, len(main.Members))
	for _, member := range main.Members {
		keys = append(keys, member.Key)
	}
	record, err := svc.Split(ctx, main.GroupID, [][]string{keys[:1], keys[1:]}, "测试拆分")
	if err != nil {
		t.Fatal(err)
	}

	splitGroups, _ := svc.Search(ctx)
	if len(splitGroups) != 3 {
		t.Fatalf("expected 3 groups after split, got %d", len(splitGroups))
	}
	for _, group := range splitGroups {
		if group.GroupID == main.GroupID {
			t.Fatal("original merged group must not appear while split is active")
		}
		if group.KeyEvidence == nil && group.LineageID == "L9" {
			t.Fatal("split subgroups must receive mock key evidence")
		}
	}

	if _, err := svc.Unsplit(record.SplitID); err != nil {
		t.Fatal(err)
	}
	restored, _ := svc.Search(ctx)
	if len(restored) != 2 {
		t.Fatalf("expected original 2 groups after restore, got %d", len(restored))
	}
	back := findGroupByLineage(restored, "L9")
	if back == nil || back.GroupID != main.GroupID || back.MemberCount != 3 {
		t.Fatalf("original group and sources not restored: %+v", back)
	}

	splits, _ := svc.Splits()
	if len(splits) != 1 || splits[0].RestoredAt == "" {
		t.Fatalf("split history must be retained with RestoredAt: %+v", splits)
	}
}

func TestSplitRejectsIncompletePartition(t *testing.T) {
	svc, _ := newTestService(t)
	ctx := context.Background()
	groups, _ := svc.Search(ctx)
	main := findGroupByLineage(groups, "L9")
	keys := []string{main.Members[0].Key}
	if _, err := svc.Split(ctx, main.GroupID, [][]string{keys, []string{"unknown/key/0/x"}}, "bad"); err == nil {
		t.Fatal("expected error for unknown member key")
	}
}

func TestEvidenceFallback(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "e.json")
	if err := os.WriteFile(path, []byte(`{"records":[],"fallback":{"evidenceId":"ef","snippet":"兜底","score":0}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	provider, err := NewMockEvidenceProvider(path)
	if err != nil {
		t.Fatal(err)
	}
	group := &DocumentGroup{GroupID: "g", Members: []GroupMember{{DocID: "x", Key: "k"}}}
	evidence, err := provider.EvidenceFor(context.Background(), group)
	if err != nil || evidence == nil || evidence.EvidenceID != "ef" {
		t.Fatalf("fallback evidence expected: %+v err=%v", evidence, err)
	}
}
