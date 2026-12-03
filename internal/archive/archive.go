package archive

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"knowledgegate/internal/catalog"
	"knowledgegate/internal/router"
)

// Entry 是一次索引切换留下的归档，包含旧路由与冲突证据。
type Entry struct {
	ArchiveID        string             `json:"archiveID"`
	SwitchAt         time.Time          `json:"switchAt"`
	IndexID          string             `json:"indexID"`
	FromStatus       catalog.Status     `json:"fromStatus"`
	ToStatus         catalog.Status     `json:"toStatus"`
	OldRoutes        []router.Record    `json:"oldRoutes"`
	ConflictEvidence []ConflictEvidence `json:"conflictEvidence"`
	Operator         string             `json:"operator"`
}

// ConflictEvidence 保留双索引冲突的双方来源、运行编号与权限。
type ConflictEvidence struct {
	Topic         string         `json:"topic"`
	PrimarySource IndexEvidence  `json:"primarySource"`
	RivalSource   *IndexEvidence `json:"rivalSource,omitempty"`
	Reason        string         `json:"reason"`
}

// IndexEvidence 是归档中用于回看核对的索引依据。
type IndexEvidence struct {
	IndexID    string    `json:"indexID"`
	Version    string    `json:"version"`
	RunID      string    `json:"runID"`
	Permission string    `json:"permission"`
	Basis      string    `json:"basis"`
	SnapshotAt time.Time `json:"snapshotAt"`
}

// Store 把切换归档以 JSON 文件持久化到本地目录。
type Store struct {
	mu  sync.Mutex
	dir string
}

func NewStore(dir string) (*Store, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, fmt.Errorf("create archive dir: %w", err)
	}
	return &Store{dir: dir}, nil
}

// Save 写入一次切换归档，文件名包含时间戳与索引 ID 以保证可回看、可排序。
func (s *Store) Save(entry Entry) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	name := fmt.Sprintf("%s_%s.json",
		entry.SwitchAt.UTC().Format("20060102T150405.000000000Z"),
		safeName(entry.IndexID),
	)
	path := filepath.Join(s.dir, name)

	data, err := json.MarshalIndent(entry, "", "  ")
	if err != nil {
		return "", fmt.Errorf("marshal archive: %w", err)
	}
	data = append(data, '\n')
	if err := os.WriteFile(path, data, 0o640); err != nil {
		return "", fmt.Errorf("write archive: %w", err)
	}
	return path, nil
}

// List 按文件名（即时间）倒序列出全部归档。
func (s *Store) List() ([]string, error) {
	entries, err := os.ReadDir(s.dir)
	if err != nil {
		return nil, fmt.Errorf("read archive dir: %w", err)
	}
	var names []string
	for _, entry := range entries {
		if entry.IsDir() || filepath.Ext(entry.Name()) != ".json" {
			continue
		}
		names = append(names, entry.Name())
	}
	slices.Sort(names)
	slices.Reverse(names)
	return names, nil
}

// Read 读回指定归档，供切换后核对原索引依据。
func (s *Store) Read(name string) (Entry, error) {
	if filepath.Base(name) != name || strings.Contains(name, "..") {
		return Entry{}, fmt.Errorf("invalid archive name")
	}
	data, err := os.ReadFile(filepath.Join(s.dir, name))
	if err != nil {
		return Entry{}, fmt.Errorf("read archive: %w", err)
	}
	var entry Entry
	if err := json.Unmarshal(data, &entry); err != nil {
		return Entry{}, fmt.Errorf("parse archive: %w", err)
	}
	return entry, nil
}

// BuildEvidence 从路由记录中抽取双索引冲突证据。
func BuildEvidence(routes []router.Record, now time.Time) []ConflictEvidence {
	var evidence []ConflictEvidence
	for _, route := range routes {
		for _, sel := range route.Selections {
			if !sel.Conflicted {
				continue
			}
			item := ConflictEvidence{
				Topic: sel.Topic,
				PrimarySource: IndexEvidence{
					IndexID:    sel.Primary.ID,
					Version:    sel.Primary.Version,
					RunID:      sel.Primary.RunID,
					Permission: sel.Primary.Permission,
					Basis:      sel.Primary.Basis,
					SnapshotAt: now,
				},
				Reason: sel.Reason,
			}
			if sel.Rival != nil {
				item.RivalSource = &IndexEvidence{
					IndexID:    sel.Rival.ID,
					Version:    sel.Rival.Version,
					RunID:      sel.Rival.RunID,
					Permission: sel.Rival.Permission,
					Basis:      sel.Rival.Basis,
					SnapshotAt: now,
				}
			}
			evidence = append(evidence, item)
		}
	}
	return evidence
}

func safeName(name string) string {
	replacer := strings.NewReplacer("/", "_", "\\", "_", " ", "_", ":", "_")
	return replacer.Replace(name)
}
