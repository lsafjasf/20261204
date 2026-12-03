package knowledge

import (
	"errors"
	"testing"
)

func TestMerge_SingleVersionEvidenceSet(t *testing.T) {
	v := &Version{ID: "v2", DocumentID: "doc-a"}
	fragments := []*Fragment{
		{ID: "f1", VersionID: "v2", Title: "住宿", Content: "500 元"},
		{ID: "f2", VersionID: "v2", Title: "交通", Content: "实报实销"},
	}
	set, err := (&MockEvidenceMerger{}).Merge(v, fragments, testDate("2025-08-01"))
	if err != nil {
		t.Fatalf("Merge 失败: %v", err)
	}
	if set.VersionID != "v2" || len(set.Fragments) != 2 || set.Digest == "" {
		t.Fatalf("证据集异常: %+v", set)
	}

	// 摘要具备确定性：同样内容重新计算应一致。
	if digestEvidence(set) != set.Digest {
		t.Fatal("证据摘要不具备确定性")
	}
}

func TestMerge_RejectsMixedVersions(t *testing.T) {
	v2 := &Version{ID: "v2", DocumentID: "doc-a"}
	mixed := []*Fragment{
		{ID: "f1", VersionID: "v2"},
		{ID: "f2", VersionID: "v3"}, // 来自另一个版本
	}
	_, err := (&MockEvidenceMerger{}).Merge(v2, mixed, testDate("2026-01-01"))
	if !errors.Is(err, ErrMixedVersions) {
		t.Fatalf("want ErrMixedVersions, got %v", err)
	}
}
