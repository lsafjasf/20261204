// Package service orchestrates the evidence store, the local mock source and
// the incremental matrix build.
package service

import (
	"encoding/json"
	"os"
	"path/filepath"
	"time"

	"evmat/internal/evidence"
	"evmat/internal/mocksource"
)

// MatrixCacheName is the read-back JSON snapshot of the matrix page.
const MatrixCacheName = "matrix.json"

// Service ties persistence, mock ingestion and matrix builds together.
type Service struct {
	Store  *evidence.Store
	Mock   *mocksource.Source
	Matrix *evidence.Matrix
	now    func() time.Time
}

// New opens the store in dataDir and rebuilds the matrix.
func New(dataDir string) (*Service, error) {
	store, err := evidence.Open(dataDir)
	if err != nil {
		return nil, err
	}
	now := time.Now
	mock := mocksource.New()
	svc := &Service{Store: store, Mock: mock, now: now}
	svc.Rebuild()
	return svc, nil
}

// SetNow overrides the clock of store, mock and matrix; intended for tests.
func (s *Service) SetNow(fn func() time.Time) {
	s.now = fn
	s.Store.SetNow(fn)
	s.Mock.SetNow(fn)
}

// Rebuild reconstructs the whole matrix from all stored evidence.
func (s *Service) Rebuild() {
	s.Matrix = evidence.BuildMatrix(s.Store.All(), s.now())
}

// IngestResult reports what a mock ingestion changed.
type IngestResult struct {
	Evidence    evidence.Evidence `json:"evidence"`
	Refreshed   []string          `json:"refreshed_cells"`
	LockedBlock string            `json:"locked_block,omitempty"`
}

// IngestMock fetches one supporting or opposing item from the local mock and
// adds it. Only matrix cells touched by the new evidence are refreshed.
func (s *Service) IngestMock(conclusion string, stance evidence.Stance) (IngestResult, error) {
	record, err := s.Mock.Fetch(conclusion, stance)
	if err != nil {
		return IngestResult{}, err
	}
	created, err := s.Store.Add(s.Mock.ToAddInput(conclusion, record))
	if err != nil {
		return IngestResult{}, err
	}
	refreshed := evidence.RefreshCell(s.Matrix, s.Store.All(), s.now(), nil, created.ID)
	if err := s.WriteMatrixCache(); err != nil {
		return IngestResult{}, err
	}
	return IngestResult{Evidence: created, Refreshed: refreshed}, nil
}

// MarkConfidence updates credibility and refreshes only the affected cell.
func (s *Service) MarkConfidence(id string, c evidence.Confidence) (IngestResult, error) {
	before, err := s.Store.Get(id)
	if err != nil {
		return IngestResult{}, err
	}
	stale := evidence.CellKey(before.Conclusion, before.Group(s.now()))
	updated, err := s.Store.SetConfidence(id, c)
	if err != nil {
		return IngestResult{}, err
	}
	refreshed := s.refreshAcrossMove(before, updated, stale)
	return IngestResult{Evidence: updated, Refreshed: refreshed}, s.WriteMatrixCache()
}

// MarkScope updates the applicability range and refreshes only the affected cell.
func (s *Service) MarkScope(id, scope string) (IngestResult, error) {
	before, err := s.Store.Get(id)
	if err != nil {
		return IngestResult{}, err
	}
	stale := evidence.CellKey(before.Conclusion, before.Group(s.now()))
	updated, err := s.Store.SetScope(id, scope)
	if err != nil {
		return IngestResult{}, err
	}
	refreshed := s.refreshAcrossMove(before, updated, stale)
	return IngestResult{Evidence: updated, Refreshed: refreshed}, s.WriteMatrixCache()
}

// SetLocked locks or unlocks key evidence. Locking does not move the evidence
// between groups, so only its own cell needs a refresh.
func (s *Service) SetLocked(id string, locked bool) (IngestResult, error) {
	updated, err := s.Store.SetLocked(id, locked)
	if err != nil {
		return IngestResult{}, err
	}
	refreshed := evidence.RefreshCell(s.Matrix, s.Store.All(), s.now(), nil, id)
	return IngestResult{Evidence: updated, Refreshed: refreshed}, s.WriteMatrixCache()
}

func (s *Service) refreshAcrossMove(before, after evidence.Evidence, staleKey string) []string {
	now := s.now()
	newKey := evidence.CellKey(after.Conclusion, after.Group(now))
	stale := []string{}
	if staleKey != newKey {
		stale = append(stale, staleKey)
	}
	return evidence.RefreshCell(s.Matrix, s.Store.All(), now, stale, after.ID)
}

// WriteMatrixCache persists the current matrix as a JSON snapshot the page can
// read back even without the process running.
func (s *Service) WriteMatrixCache() error {
	data, err := json.MarshalIndent(s.Matrix, "", "  ")
	if err != nil {
		return err
	}
	path := filepath.Join(s.Store.Dir(), MatrixCacheName)
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// ReadMatrixCache loads the persisted matrix snapshot.
func ReadMatrixCache(dataDir string) (*evidence.Matrix, error) {
	data, err := os.ReadFile(filepath.Join(dataDir, MatrixCacheName))
	if err != nil {
		return nil, err
	}
	var m evidence.Matrix
	if err := json.Unmarshal(data, &m); err != nil {
		return nil, err
	}
	return &m, nil
}
