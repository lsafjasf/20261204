package service

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"slices"
	"sync"
	"time"

	"knowledgegate/internal/archive"
	"knowledgegate/internal/catalog"
	"knowledgegate/internal/recall"
	"knowledgegate/internal/router"
)

// Receipt 是结果页输出的处理回执，包含全部来源与对照依据。
type Receipt struct {
	QueryID       string                        `json:"queryID"`
	Question      string                        `json:"question"`
	Fuzzy         bool                          `json:"fuzzy"`
	Parallel      bool                          `json:"parallel"`
	Route         router.Record                 `json:"route"`
	RawRecall     map[string][]recall.Candidate `json:"rawRecall"`
	Compared      []recall.Compared             `json:"compared"`
	SelectionNote string                        `json:"selectionNote"`
	CreatedAt     time.Time                     `json:"createdAt"`
}

// SwitchResult 是索引切换的处理结果。
type SwitchResult struct {
	ArchiveID      string                     `json:"archiveID"`
	IndexID        string                     `json:"indexID"`
	FromStatus     catalog.Status             `json:"fromStatus"`
	ToStatus       catalog.Status             `json:"toStatus"`
	ArchivePath    string                     `json:"archivePath"`
	ArchivedRoutes int                        `json:"archivedRoutes"`
	Conflicts      []archive.ConflictEvidence `json:"conflicts"`
	Index          catalog.Index              `json:"index"`
	SwitchedAt     time.Time                  `json:"switchedAt"`
}

// Service 聚合目录、路由器、mock 召回与归档存储。
type Service struct {
	mu      sync.Mutex
	catalog *catalog.Catalog
	router  *router.Router
	store   *recall.MockStore
	archive *archive.Store
	routes  []router.Record
}

func New(c *catalog.Catalog, r *router.Router, store *recall.MockStore, archives *archive.Store) *Service {
	return &Service{catalog: c, router: r, store: store, archive: archives}
}

// Ask 执行一次完整查询并生成含来源的处理回执。
func (s *Service) Ask(ctx context.Context, question, version string) (Receipt, error) {
	queryID, err := newID("q")
	if err != nil {
		return Receipt{}, err
	}
	route := s.router.Route(queryID, question, version)

	s.mu.Lock()
	s.routes = append(s.routes, route)
	s.mu.Unlock()

	indexIDs := router.RoutableIndexes(route)
	raw := recall.Parallel(ctx, s.store, indexIDs, question)
	compared := recall.Compare(raw)

	return Receipt{
		QueryID:       queryID,
		Question:      question,
		Fuzzy:         route.Fuzzy,
		Parallel:      route.Parallel,
		Route:         route,
		RawRecall:     raw,
		Compared:      compared,
		SelectionNote: "candidates filtered by confidence floor, corroborated across indexes; highest single score is never the sole criterion",
		CreatedAt:     route.CreatedAt,
	}, nil
}

// Switch 切换索引状态，并把旧路由与冲突证据归档为 JSON。
func (s *Service) Switch(indexID string, to catalog.Status, operator string) (SwitchResult, error) {
	current, ok := s.catalog.Find(indexID)
	if !ok {
		return SwitchResult{}, fmt.Errorf("index %q not found", indexID)
	}
	if current.Status == to {
		return SwitchResult{}, fmt.Errorf("index %q already %s", indexID, to)
	}

	now := time.Now().UTC()
	s.mu.Lock()
	oldRoutes := slices.Clone(s.routes)
	s.routes = nil
	s.mu.Unlock()

	updated, ok := s.catalog.SetStatus(indexID, to)
	if !ok {
		return SwitchResult{}, fmt.Errorf("index %q vanished during switch", indexID)
	}

	archiveID, err := newID("arc")
	if err != nil {
		return SwitchResult{}, err
	}
	entry := archive.Entry{
		ArchiveID:        archiveID,
		SwitchAt:         now,
		IndexID:          indexID,
		FromStatus:       current.Status,
		ToStatus:         to,
		OldRoutes:        oldRoutes,
		ConflictEvidence: archive.BuildEvidence(oldRoutes, now),
		Operator:         operator,
	}
	path, err := s.archive.Save(entry)
	if err != nil {
		return SwitchResult{}, err
	}

	return SwitchResult{
		ArchiveID:      archiveID,
		IndexID:        indexID,
		FromStatus:     current.Status,
		ToStatus:       to,
		ArchivePath:    path,
		ArchivedRoutes: len(oldRoutes),
		Conflicts:      entry.ConflictEvidence,
		Index:          updated,
		SwitchedAt:     now,
	}, nil
}

// Archives 列出现有切换归档。
func (s *Service) Archives() ([]string, error) {
	return s.archive.List()
}

// ReadArchive 读回归档，用于核对原索引依据、运行编号与权限。
func (s *Service) ReadArchive(name string) (archive.Entry, error) {
	return s.archive.Read(name)
}

// Indexes 返回目录快照。
func (s *Service) Indexes() []catalog.Index {
	return s.catalog.All()
}

func newID(prefix string) (string, error) {
	buf := make([]byte, 6)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return fmt.Sprintf("%s-%d-%s", prefix, time.Now().UnixMilli(), hex.EncodeToString(buf)), nil
}
