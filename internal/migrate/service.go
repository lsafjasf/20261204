// Package migrate orchestrates the embedding model migration workflow with
// only the Go standard library: model spec comparison (dimension,
// normalization, metric), mock similarity-distribution statistics, pre-build
// recall comparison, gated index promotion, strict single-version search
// and JSON-persisted document/version mapping.
package migrate

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"embedding-migration/internal/corpus"
	"embedding-migration/internal/embedding"
	"embedding-migration/internal/index"
	"embedding-migration/internal/recall"
	"embedding-migration/internal/store"
)

// DefaultPrimaryK is the recall cutoff used by the rebuild gate.
const DefaultPrimaryK = 5

// DefaultKs are the reported recall cutoffs.
var DefaultKs = []int{1, 3, 5, 10}

// Sentinel validation errors mapped to HTTP 400/404 by the API layer.
var (
	ErrVersionRequired = errors.New("version is required: specify exactly one vector index version")
	ErrQueryRequired   = errors.New("query text is required")
)

// GateFailedError carries the failing recall report so the API can return
// the full comparison to the migration page.
type GateFailedError struct {
	Report *recall.Report
}

func (e *GateFailedError) Error() string { return e.Report.Gate.Message }

// Config configures the migration service.
type Config struct {
	DataDir       string
	Ks            []int
	GateTolerance float64
	Workers       int
}

// Service wires corpus, mock embedders, version registry and JSON store.
type Service struct {
	cfg       Config
	corpus    *corpus.Corpus
	oldProf   embedding.Profile
	newProf   embedding.Profile
	embedders map[string]embedding.Embedder
	reg       *index.Registry
	store     *store.Store

	opMu        sync.Mutex
	lastReport  *recall.Report
	lastCompare *CompareResult
	startedAt   time.Time
}

// New builds the service, opens the mapping JSON, bootstraps the v1 index
// and reconstructs any persisted v2 index so both version indexes are live.
func New(ctx context.Context, cfg Config) (*Service, error) {
	if cfg.DataDir == "" {
		cfg.DataDir = "data"
	}
	if len(cfg.Ks) == 0 {
		cfg.Ks = append([]int(nil), DefaultKs...)
	}
	if cfg.Workers <= 0 {
		cfg.Workers = 8
	}
	st, err := store.Open(cfg.DataDir)
	if err != nil {
		return nil, err
	}
	c := corpus.Build()
	oldProf := embedding.OldProfile()
	newProf := embedding.NewProfile()
	oldEmb := embedding.NewMock(oldProf, c.Topics)
	newEmb := embedding.NewMock(newProf, c.Topics)
	reg := index.NewRegistry()

	s := &Service{
		cfg:     cfg,
		corpus:  c,
		oldProf: oldProf,
		newProf: newProf,
		embedders: map[string]embedding.Embedder{
			oldProf.ModelID: oldEmb,
			newProf.ModelID: newEmb,
		},
		reg:       reg,
		store:     st,
		startedAt: time.Now().UTC(),
	}

	persisted := st.Get()
	activeID := persisted.ActiveVersion
	if activeID == "" {
		activeID = oldProf.VersionID
	}
	v1Status := index.StatusRetained
	if activeID == oldProf.VersionID {
		v1Status = index.StatusActive
	}
	idx1, err := s.buildIndex(ctx, oldProf, v1Status)
	if err != nil {
		return nil, fmt.Errorf("bootstrap v1 index: %w", err)
	}
	if err := reg.Put(idx1, false); err != nil {
		return nil, err
	}

	needV2 := activeID == newProf.VersionID || versionInMapping(persisted, newProf.VersionID)
	var idx2 *index.VersionIndex
	if needV2 {
		status := index.StatusRetained
		if activeID == newProf.VersionID {
			status = index.StatusActive
		}
		idx2, err = s.buildIndex(ctx, newProf, status)
		if err != nil {
			return nil, fmt.Errorf("reconstruct v2 index: %w", err)
		}
		if err := reg.Put(idx2, false); err != nil {
			return nil, err
		}
	}

	if _, err := st.Update(func(m *store.MappingFile) {
		if m.ActiveVersion == "" {
			m.ActiveVersion = oldProf.VersionID
		}
		upsertDocumentMappings(m, c, oldProf.VersionID, oldProf.ModelID, oldProf.Dim, idx1.Meta().CreatedAt)
		if idx2 != nil {
			upsertDocumentMappings(m, c, newProf.VersionID, newProf.ModelID, newProf.Dim, idx2.Meta().CreatedAt)
		}
		m.Versions = reg.List()
	}); err != nil {
		return nil, fmt.Errorf("persist initial mapping: %w", err)
	}
	return s, nil
}

func versionInMapping(m *store.MappingFile, versionID string) bool {
	for _, vm := range m.Versions {
		if vm.VersionID == versionID {
			return true
		}
	}
	for _, dm := range m.Documents {
		if _, ok := dm.Versions[versionID]; ok {
			return true
		}
	}
	return false
}

func upsertDocumentMappings(m *store.MappingFile, c *corpus.Corpus, versionID, modelID string, dim int, indexedAt time.Time) {
	for _, d := range c.Documents {
		dm, ok := m.Documents[d.ID]
		if !ok {
			dm = store.DocumentMapping{
				ID: d.ID, Title: d.Title, TopicID: d.TopicID, GroupID: d.GroupID,
				Versions: make(map[string]store.DocVersionRef),
			}
		}
		if dm.Versions == nil {
			dm.Versions = make(map[string]store.DocVersionRef)
		}
		if existing, exists := dm.Versions[versionID]; exists {
			indexedAt = existing.IndexedAt
		}
		dm.Versions[versionID] = store.DocVersionRef{
			VersionID: versionID, ModelID: modelID, Dim: dim, IndexedAt: indexedAt,
		}
		m.Documents[d.ID] = dm
	}
}

// buildIndex encodes the corpus with the given profile and fills a new index.
func (s *Service) buildIndex(ctx context.Context, p embedding.Profile, status string) (*index.VersionIndex, error) {
	emb := s.embedders[p.ModelID]
	texts := make([]string, len(s.corpus.Documents))
	for i, d := range s.corpus.Documents {
		texts[i] = d.Title
	}
	vectors, err := embedding.EmbedParallel(ctx, emb, texts, s.cfg.Workers)
	if err != nil {
		return nil, err
	}
	idx := index.New(index.Meta{
		VersionID:     p.VersionID,
		ModelID:       p.ModelID,
		ModelName:     p.Name,
		Dim:           p.Dim,
		Normalization: string(p.Normalization),
		Metric:        p.Metric,
		Status:        status,
		Source:        "mock-seed",
	})
	for i, d := range s.corpus.Documents {
		if err := idx.Add(d.ID, d.Title, vectors[i]); err != nil {
			return nil, err
		}
	}
	return idx, nil
}

// Corpus exposes the deterministic dataset.
func (s *Service) Corpus() *corpus.Corpus { return s.corpus }

// Registry exposes the version index registry.
func (s *Service) Registry() *index.Registry { return s.reg }

// Mapping returns a persisted snapshot of the JSON mapping.
func (s *Service) Mapping() *store.MappingFile { return s.store.Snapshot() }

// MappingPath returns the JSON file path.
func (s *Service) MappingPath() string { return s.store.Path() }

// StartedAt returns process start time.
func (s *Service) StartedAt() time.Time { return s.startedAt }

// State is the lightweight migration status shown by the page on load.
type State struct {
	ActiveVersion  string               `json:"active_version"`
	MappingPath    string               `json:"mapping_path"`
	MappingUpdated time.Time            `json:"mapping_updated_at"`
	Versions       []index.Meta         `json:"versions"`
	CompareAt      *time.Time           `json:"compare_at,omitempty"`
	RecallAt       *time.Time           `json:"recall_at,omitempty"`
	RebuiltAt      *time.Time           `json:"rebuilt_at,omitempty"`
	LastRecall     *store.RecallSummary `json:"last_recall,omitempty"`
	HasFullReport  bool                 `json:"has_full_report"`
}

// State returns current migration state.
func (s *Service) State() State {
	s.opMu.Lock()
	defer s.opMu.Unlock()
	return s.stateLocked()
}

func (s *Service) stateLocked() State {
	m := s.store.Snapshot()
	st := State{
		ActiveVersion:  m.ActiveVersion,
		MappingPath:    s.store.Path(),
		MappingUpdated: m.UpdatedAt,
		Versions:       s.reg.List(),
		HasFullReport:  s.lastReport != nil,
	}
	if m.Migration != nil {
		st.CompareAt = m.Migration.CompareAt
		st.RecallAt = m.Migration.RecallAt
		st.RebuiltAt = m.Migration.RebuiltAt
		st.LastRecall = m.Migration.LastRecall
	}
	return st
}

// LastReport returns the most recent in-memory recall report, if any.
func (s *Service) LastReport() *recall.Report {
	s.opMu.Lock()
	defer s.opMu.Unlock()
	return s.lastReport
}

// SearchResult is a single-version search response.
type SearchResult struct {
	Version    index.Meta  `json:"version"`
	Query      string      `json:"query"`
	K          int         `json:"k"`
	SearchedAt time.Time   `json:"searched_at"`
	Hits       []index.Hit `json:"hits"`
}

// Search queries exactly one version index. Empty/unknown versions are
// rejected; there is no code path that queries both indexes together.
func (s *Service) Search(ctx context.Context, versionID, queryText string, k int) (*SearchResult, error) {
	versionID = strings.TrimSpace(versionID)
	queryText = strings.TrimSpace(queryText)
	if versionID == "" {
		return nil, ErrVersionRequired
	}
	if queryText == "" {
		return nil, ErrQueryRequired
	}
	if k <= 0 {
		k = 5
	}
	if k > 50 {
		k = 50
	}
	idx, ok := s.reg.Get(versionID)
	if !ok {
		return nil, fmt.Errorf("%w: %s (available: %s)", index.ErrVersionNotFound, versionID, strings.Join(s.reg.IDs(), ", "))
	}
	meta := idx.Meta()
	emb, ok := s.embedders[meta.ModelID]
	if !ok {
		return nil, fmt.Errorf("no mock embedder registered for model %s", meta.ModelID)
	}
	vectors, err := emb.Embed(ctx, []string{queryText})
	if err != nil {
		return nil, fmt.Errorf("embed query: %w", err)
	}
	hits, err := idx.Search(vectors[0], k)
	if err != nil {
		return nil, err
	}
	return &SearchResult{
		Version: meta, Query: queryText, K: k,
		SearchedAt: time.Now().UTC(), Hits: hits,
	}, nil
}

// Activate switches the active version persisted in the mapping. Both
// indexes remain registered and queryable afterwards (supports rollback).
func (s *Service) Activate(_ context.Context, versionID string) (*State, error) {
	versionID = strings.TrimSpace(versionID)
	if versionID == "" {
		return nil, ErrVersionRequired
	}
	if _, ok := s.reg.Get(versionID); !ok {
		return nil, fmt.Errorf("%w: %s (available: %s)", index.ErrVersionNotFound, versionID, strings.Join(s.reg.IDs(), ", "))
	}
	s.opMu.Lock()
	defer s.opMu.Unlock()
	for _, meta := range s.reg.List() {
		idx, _ := s.reg.Get(meta.VersionID)
		if meta.VersionID == versionID {
			idx.SetStatus(index.StatusActive)
		} else {
			idx.SetStatus(index.StatusRetained)
		}
	}
	if _, err := s.store.Update(func(m *store.MappingFile) {
		m.ActiveVersion = versionID
		m.Versions = s.reg.List()
	}); err != nil {
		return nil, err
	}
	st := s.stateLocked()
	return &st, nil
}
