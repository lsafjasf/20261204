package knowledge

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func newTestRetriever(t *testing.T) (*Retriever, *Catalog, string) {
	t.Helper()
	dir := t.TempDir()
	versions := []*Version{
		{
			ID: "doc-a-v1", DocumentID: "doc-a",
			EffectiveFrom: testDate("2025-01-01"), ExpiredAt: nil,
			Fragments: []*Fragment{{ID: "a1", VersionID: "doc-a-v1", Title: "住宿", Tags: []string{"报销"}}},
		},
		{
			ID: "doc-b-v1", DocumentID: "doc-b",
			EffectiveFrom: testDate("2025-01-01"),
			Fragments:     []*Fragment{{ID: "b1", VersionID: "doc-b-v1", Title: "密码", Tags: []string{"安全"}}},
		},
	}
	catalog := NewCatalog(versions, MockReplacementDecider{})
	snapshots := NewSnapshotStore(dir)
	audits, err := NewAuditStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	answers := NewAnswerRegistry()
	r := NewRetriever(catalog, &MockEvidenceMerger{}, TagMatcher{},
		FixedClock{T: testDate("2025-08-01")}, snapshots, audits, answers)
	return r, catalog, dir
}

func TestRetrieve_HistoricalPointAndSnapshot(t *testing.T) {
	r, _, dir := newTestRetriever(t)
	answer, err := r.RetrieveAt("住宿 报销", testDate("2025-08-01"))
	if err != nil {
		t.Fatal(err)
	}
	if answer.Evidence.VersionID != "doc-a-v1" {
		t.Fatalf("命中版本错误: %s", answer.Evidence.VersionID)
	}
	if _, err := os.Stat(filepath.Join(dir, "snapshots", answer.ID+".json")); err != nil {
		t.Fatalf("快照 JSON 未写入: %v", err)
	}
}

func TestIngest_OnlyAffectedAnswersExpire(t *testing.T) {
	r, _, _ := newTestRetriever(t)
	answerA, err := r.RetrieveAt("住宿 报销", testDate("2025-08-01"))
	if err != nil {
		t.Fatal(err)
	}
	answerB, err := r.RetrieveAt("密码 安全", testDate("2025-08-01"))
	if err != nil {
		t.Fatal(err)
	}

	newVersion := &Version{
		ID: "doc-a-v2", DocumentID: "doc-a", Replaces: "doc-a-v1",
		EffectiveFrom: testDate("2026-01-01"),
		Fragments:     []*Fragment{{ID: "a2", VersionID: "doc-a-v2", Title: "住宿", Tags: []string{"报销"}}},
	}
	if err := r.Ingest(newVersion); err != nil {
		t.Fatal(err)
	}

	if got, _ := r.answers.Get(answerA.ID); got.Status != AnswerExpired {
		t.Fatalf("受影响答案应过期，实际 %s", got.Status)
	}
	if got, _ := r.answers.Get(answerB.ID); got.Status != AnswerActive {
		t.Fatalf("未受影响答案应保持 active，实际 %s", got.Status)
	}

	// 旧引用快照文件仍然存在且可核对。
	snap, err := r.snapshots.Read(answerA.SnapshotPath)
	if err != nil {
		t.Fatalf("旧引用快照丢失: %v", err)
	}
	if !r.snapshots.VerifyDigest(snap) {
		t.Fatal("旧快照摘要核对失败")
	}

	// 新版本生效后重新检索命中 v2，且不会复用已过期答案。
	fresh, err := r.RetrieveAt("住宿 报销", testDate("2026-02-01"))
	if err != nil {
		t.Fatal(err)
	}
	if fresh.Evidence.VersionID != "doc-a-v2" {
		t.Fatalf("重新检索结果错误: %+v", fresh)
	}
}

func TestAuditStore_ReloadsFromJSONL(t *testing.T) {
	r, _, dir := newTestRetriever(t)
	if _, err := r.RetrieveAt("住宿 报销", testDate("2025-08-01")); err != nil {
		t.Fatal(err)
	}

	reloaded, err := NewAuditStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	if reloaded.Count() != 1 {
		t.Fatalf("重载后审计记录数 = %d, want 1", reloaded.Count())
	}
	rec := reloaded.List(0, 1)[0]
	if rec.Type != AuditRetrieve || rec.SnapshotPath == "" {
		t.Fatalf("审计记录内容异常: %+v", rec)
	}
}

func TestRetrieve_NoEffectiveVersion(t *testing.T) {
	r, _, _ := newTestRetriever(t)
	_, err := r.RetrieveAt("住宿 报销", testDate("2024-01-01"))
	if !errors.Is(err, ErrNoVersion) {
		t.Fatalf("want ErrNoVersion, got %v", err)
	}
}
