package knowledge

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"time"
)

// Snapshot 是写入 JSON 文件的旧引用不可变快照。
type Snapshot struct {
	AnswerID  string       `json:"answerId"`
	Query     string       `json:"query"`
	QueryAt   time.Time    `json:"queryAt"`
	CreatedAt time.Time    `json:"createdAt"`
	Content   string       `json:"content"`
	Digest    string       `json:"digest"`
	Evidence  *EvidenceSet `json:"evidence"`
}

// SnapshotStore 把旧引用快照保存为 JSON 文件，答案过期后文件仍保留。
type SnapshotStore struct {
	dir string
}

func NewSnapshotStore(baseDir string) *SnapshotStore {
	return &SnapshotStore{dir: filepath.Join(baseDir, "snapshots")}
}

// PathOf 返回某个快照文件名对应的完整路径，供 HTTP 层直接提供文件。
func (s *SnapshotStore) PathOf(name string) string {
	return filepath.Join(s.dir, filepath.Clean(name))
}

// Save 将答案快照以缩进 JSON 写入磁盘，返回文件相对信息中使用的完整路径。
func (s *SnapshotStore) Save(answer *Answer) (string, error) {
	if err := os.MkdirAll(s.dir, 0o755); err != nil {
		return "", err
	}
	snap := &Snapshot{
		AnswerID:  answer.ID,
		Query:     answer.Query,
		QueryAt:   answer.QueryAt,
		CreatedAt: answer.CreatedAt,
		Content:   answer.Content,
		Evidence:  answer.Evidence,
	}
	if answer.Evidence != nil {
		snap.Digest = answer.Evidence.Digest
	}
	data, err := json.MarshalIndent(snap, "", "  ")
	if err != nil {
		return "", err
	}
	path := filepath.Join(s.dir, answer.ID+".json")
	if err := os.WriteFile(path, data, 0o644); err != nil {
		return "", err
	}
	return path, nil
}

// Read 从 JSON 文件读回快照；文件缺失时包装为 ErrSnapshotMissing。
func (s *SnapshotStore) Read(path string) (*Snapshot, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, fmt.Errorf("%w: %s", ErrSnapshotMissing, path)
		}
		return nil, err
	}
	var snap Snapshot
	if err := json.Unmarshal(data, &snap); err != nil {
		return nil, err
	}
	return &snap, nil
}

// VerifyDigest 重新计算证据摘要并与快照记录比对，用于历史页面核对。
func (s *SnapshotStore) VerifyDigest(snap *Snapshot) bool {
	if snap.Evidence == nil {
		return false
	}
	return digestEvidence(snap.Evidence) == snap.Digest
}
