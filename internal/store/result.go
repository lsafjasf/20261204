package store

import (
	"fmt"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"qcrouter/internal/domain"
)

// SnapshotStore 把每次模拟快照单独投递为 JSON 文件。
type SnapshotStore struct{ dir string }

func NewSnapshotStore(dataDir string) *SnapshotStore {
	return &SnapshotStore{dir: filepath.Join(dataDir, "snapshots")}
}

func (s *SnapshotStore) Save(snapshot *domain.Snapshot) (string, error) {
	name := fmt.Sprintf("snapshot-%s.json", snapshot.ID)
	path := filepath.Join(s.dir, name)
	if err := writeJSONAtomic(path, snapshot); err != nil {
		return "", err
	}
	return path, nil
}

type FileMeta struct {
	Name      string    `json:"name"`
	Path      string    `json:"path"`
	CreatedAt time.Time `json:"createdAt"`
	ID        string    `json:"id"`
}

func (s *SnapshotStore) List() ([]FileMeta, error) {
	return listJSON(s.dir, "snapshot-")
}

// ShadowStore 把影子运行结果连同来源投递为 JSON 文件。
type ShadowStore struct{ dir string }

func NewShadowStore(dataDir string) *ShadowStore {
	return &ShadowStore{dir: filepath.Join(dataDir, "shadow")}
}

func (s *ShadowStore) Save(result *domain.ShadowResult) (string, error) {
	name := fmt.Sprintf("shadow-%s.json", result.ID)
	path := filepath.Join(s.dir, name)
	if err := writeJSONAtomic(path, result); err != nil {
		return "", err
	}
	return path, nil
}

func (s *ShadowStore) List() ([]FileMeta, error) {
	return listJSON(s.dir, "shadow-")
}

func listJSON(dir, prefix string) ([]FileMeta, error) {
	entries, err := readDirNames(dir)
	if err != nil {
		return nil, err
	}
	metas := make([]FileMeta, 0, len(entries))
	for _, name := range entries {
		if !strings.HasPrefix(name, prefix) || !strings.HasSuffix(name, ".json") {
			continue
		}
		path := filepath.Join(dir, name)
		meta := FileMeta{Name: name, Path: path, ID: strings.TrimSuffix(strings.TrimPrefix(name, prefix), ".json")}
		if info, err := statTime(path); err == nil {
			meta.CreatedAt = info
		}
		metas = append(metas, meta)
	}
	sort.Slice(metas, func(i, j int) bool { return metas[i].CreatedAt.After(metas[j].CreatedAt) })
	return metas, nil
}
