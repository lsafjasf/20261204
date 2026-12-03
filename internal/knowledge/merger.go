package knowledge

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
	"time"
)

// EvidenceMerger 由本地 mock 实现证据合并：把命片段固化为证据集，
// 并拒绝把多个版本的片段混进同一证据集。
type EvidenceMerger interface {
	Merge(version *Version, fragments []*Fragment, at time.Time) (*EvidenceSet, error)
}

// MockEvidenceMerger 是证据合并的本地 mock 实现。
type MockEvidenceMerger struct {
	idSeq int
}

// Merge 校验所有片段属于同一版本后生成不可变证据集与摘要。
func (m *MockEvidenceMerger) Merge(version *Version, fragments []*Fragment, at time.Time) (*EvidenceSet, error) {
	if len(fragments) == 0 {
		return nil, fmt.Errorf("knowledge: 版本 %s 没有命中任何片段", version.ID)
	}

	seen := make([]EvidenceFragment, 0, len(fragments))
	for _, f := range fragments {
		if f.VersionID != version.ID {
			return nil, fmt.Errorf("%w: 期望版本 %s，实际片段 %s 属于 %s",
				ErrMixedVersions, version.ID, f.ID, f.VersionID)
		}
		seen = append(seen, EvidenceFragment{ID: f.ID, Title: f.Title, Content: f.Content})
	}

	m.idSeq++
	set := &EvidenceSet{
		ID:         fmt.Sprintf("es-%d", m.idSeq),
		DocumentID: version.DocumentID,
		VersionID:  version.ID,
		Fragments:  seen,
		CreatedAt:  at,
	}
	set.Digest = digestEvidence(set)
	return set, nil
}

// digestEvidence 使用标准库 sha256 对证据集内容做指纹，便于核对快照是否被篡改。
func digestEvidence(set *EvidenceSet) string {
	var b strings.Builder
	fmt.Fprintf(&b, "document=%s\nversion=%s\n", set.DocumentID, set.VersionID)
	for _, f := range set.Fragments {
		fmt.Fprintf(&b, "fragment=%s\ntitle=%s\ncontent=%s\n", f.ID, f.Title, f.Content)
	}
	sum := sha256.Sum256([]byte(b.String()))
	return hex.EncodeToString(sum[:])
}
