package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"docparse/internal/idgen"
	"docparse/internal/model"
)

var (
	ErrNotFound           = errors.New("not found")
	ErrNoPreviousRevision = errors.New("no previous revision")
)

type Store struct {
	path      string
	sourceDir string
	mu        sync.RWMutex
	state     model.State
}

func Open(path string) (*Store, error) {
	if strings.TrimSpace(path) == "" {
		return nil, errors.New("state path is required")
	}
	s := &Store{
		path:      path,
		sourceDir: filepath.Join(filepath.Dir(path), "sources"),
		state:     emptyState(),
	}
	if err := os.MkdirAll(s.sourceDir, 0o755); err != nil {
		return nil, fmt.Errorf("create source directory: %w", err)
	}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		if err := s.persist(); err != nil {
			return nil, err
		}
		return s, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read state: %w", err)
	}
	if err := json.Unmarshal(data, &s.state); err != nil {
		return nil, fmt.Errorf("decode state: %w", err)
	}
	if s.state.Version != 1 {
		return nil, fmt.Errorf("unsupported state version %d", s.state.Version)
	}
	if s.state.Documents == nil {
		s.state.Documents = map[string]*model.Document{}
	}
	if s.state.Runs == nil {
		s.state.Runs = map[string]*model.Run{}
	}
	return s, nil
}

func emptyState() model.State {
	return model.State{
		Version:   1,
		Documents: map[string]*model.Document{},
		Runs:      map[string]*model.Run{},
	}
}

func (s *Store) Path() string {
	return s.path
}

func (s *Store) SaveSource(id string, data []byte) (string, error) {
	path := filepath.Join(s.sourceDir, id+".bin")
	tmp, err := os.CreateTemp(s.sourceDir, ".source-*")
	if err != nil {
		return "", fmt.Errorf("create source temp: %w", err)
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return "", fmt.Errorf("write source: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return "", fmt.Errorf("sync source: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return "", fmt.Errorf("close source: %w", err)
	}
	if err := os.Chmod(tmpName, 0o600); err != nil {
		return "", fmt.Errorf("chmod source: %w", err)
	}
	if err := os.Rename(tmpName, path); err != nil {
		return "", fmt.Errorf("rename source: %w", err)
	}
	return path, nil
}

func (s *Store) ReadSource(doc model.Document) ([]byte, error) {
	if doc.SourcePath == "" {
		return nil, errors.New("document source is unavailable")
	}
	data, err := os.ReadFile(doc.SourcePath)
	if err != nil {
		return nil, fmt.Errorf("read source: %w", err)
	}
	return data, nil
}

func (s *Store) persist() error {
	data, err := json.MarshalIndent(s.state, "", "  ")
	if err != nil {
		return fmt.Errorf("encode state: %w", err)
	}
	data = append(data, '\n')
	if err := os.MkdirAll(filepath.Dir(s.path), 0o755); err != nil {
		return fmt.Errorf("create state directory: %w", err)
	}
	tmp, err := os.CreateTemp(filepath.Dir(s.path), ".state-*")
	if err != nil {
		return fmt.Errorf("create state temp: %w", err)
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return fmt.Errorf("write state: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return fmt.Errorf("sync state: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close state: %w", err)
	}
	if err := os.Chmod(tmpName, 0o600); err != nil {
		return fmt.Errorf("chmod state: %w", err)
	}
	if err := os.Rename(tmpName, s.path); err != nil {
		return fmt.Errorf("replace state: %w", err)
	}
	return nil
}

func clone[T any](value *T) *T {
	data, err := json.Marshal(value)
	if err != nil {
		panic(err)
	}
	var out T
	if err := json.Unmarshal(data, &out); err != nil {
		panic(err)
	}
	return &out
}

func (s *Store) CreateDocument(doc model.Document, run model.Run) (model.Document, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if doc.ID == "" {
		doc.ID = idgen.New("doc")
	}
	if run.ID == "" {
		run.ID = idgen.New("run")
	}
	if _, exists := s.state.Documents[doc.ID]; exists {
		return model.Document{}, fmt.Errorf("document %s already exists", doc.ID)
	}
	run.DocumentID = doc.ID
	run.Revision = 1
	doc.RunIDs = []string{run.ID}
	doc.CurrentRunID = run.ID
	doc.CreatedAt = time.Now().UTC()
	doc.UpdatedAt = doc.CreatedAt
	s.state.Documents[doc.ID] = &doc
	s.state.Runs[run.ID] = &run
	if err := s.persist(); err != nil {
		delete(s.state.Documents, doc.ID)
		delete(s.state.Runs, run.ID)
		return model.Document{}, err
	}
	return doc, nil
}

func (s *Store) AppendRun(docID string, run model.Run, detected ...*model.Detection) (model.Document, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	doc, ok := s.state.Documents[docID]
	if !ok {
		return model.Document{}, ErrNotFound
	}
	if run.ID == "" {
		run.ID = idgen.New("run")
	}
	run.DocumentID = docID
	run.Revision = len(doc.RunIDs) + 1
	oldRunIDs := append([]string(nil), doc.RunIDs...)
	oldCurrent := doc.CurrentRunID
	oldUpdated := doc.UpdatedAt
	oldDetection := doc.Detection
	doc.RunIDs = append(doc.RunIDs, run.ID)
	doc.CurrentRunID = run.ID
	if len(detected) > 0 && detected[0] != nil {
		doc.Detection = *detected[0]
	}
	doc.UpdatedAt = time.Now().UTC()
	s.state.Runs[run.ID] = &run
	if err := s.persist(); err != nil {
		doc.RunIDs = oldRunIDs
		doc.CurrentRunID = oldCurrent
		doc.UpdatedAt = oldUpdated
		doc.Detection = oldDetection
		delete(s.state.Runs, run.ID)
		return model.Document{}, err
	}
	return *clone(doc), nil
}

func (s *Store) GetDocument(id string) (model.Document, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	doc, ok := s.state.Documents[id]
	if !ok {
		return model.Document{}, ErrNotFound
	}
	return *clone(doc), nil
}

func (s *Store) GetRun(id string) (*model.Run, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	run, ok := s.state.Runs[id]
	if !ok {
		return nil, ErrNotFound
	}
	return clone(run), nil
}

func (s *Store) GetView(id string) (*model.DocumentView, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	doc, ok := s.state.Documents[id]
	if !ok {
		return nil, ErrNotFound
	}
	view := &model.DocumentView{Document: *clone(doc)}
	for _, runID := range doc.RunIDs {
		if run, ok := s.state.Runs[runID]; ok {
			view.Runs = append(view.Runs, clone(run))
		}
	}
	if run, ok := s.state.Runs[doc.CurrentRunID]; ok {
		view.CurrentRun = clone(run)
	}
	for _, rb := range s.state.Rollbacks {
		if rb.DocumentID == id {
			view.Rollbacks = append(view.Rollbacks, rb)
		}
	}
	return view, nil
}

func (s *Store) ListDocuments() []model.Document {
	s.mu.RLock()
	defer s.mu.RUnlock()
	docs := make([]model.Document, 0, len(s.state.Documents))
	for _, doc := range s.state.Documents {
		docs = append(docs, *clone(doc))
	}
	sort.Slice(docs, func(i, j int) bool {
		return docs[i].CreatedAt.After(docs[j].CreatedAt)
	})
	return docs
}

func (s *Store) Rollback(docID, targetRunID, note string) (*model.DocumentView, model.Rollback, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	doc, ok := s.state.Documents[docID]
	if !ok {
		return nil, model.Rollback{}, ErrNotFound
	}
	currentRun := doc.CurrentRunID
	if targetRunID == "" {
		targetRunID = previousRun(doc.RunIDs, currentRun)
		if targetRunID == "" {
			return nil, model.Rollback{}, ErrNoPreviousRevision
		}
	}
	if targetRunID == currentRun {
		return nil, model.Rollback{}, errors.New("document is already at the requested revision")
	}
	if !contains(doc.RunIDs, targetRunID) {
		return nil, model.Rollback{}, fmt.Errorf("run %s does not belong to document %s", targetRunID, docID)
	}
	if _, ok := s.state.Runs[targetRunID]; !ok {
		return nil, model.Rollback{}, ErrNotFound
	}
	current, ok := s.state.Runs[currentRun]
	if !ok {
		return nil, model.Rollback{}, ErrNotFound
	}
	rb := model.Rollback{
		ID:              idgen.New("rollback"),
		DocumentID:      docID,
		FromRunID:       currentRun,
		ToRunID:         targetRunID,
		Note:            note,
		DifferenceCount: len(current.Differences),
		At:              time.Now().UTC(),
	}
	oldCurrent := doc.CurrentRunID
	oldUpdated := doc.UpdatedAt
	doc.CurrentRunID = targetRunID
	doc.UpdatedAt = rb.At
	s.state.Rollbacks = append(s.state.Rollbacks, rb)
	if err := s.persist(); err != nil {
		doc.CurrentRunID = oldCurrent
		doc.UpdatedAt = oldUpdated
		s.state.Rollbacks = s.state.Rollbacks[:len(s.state.Rollbacks)-1]
		return nil, model.Rollback{}, err
	}
	view, err := s.viewLocked(docID)
	if err != nil {
		return nil, model.Rollback{}, err
	}
	return view, rb, nil
}

func (s *Store) viewLocked(id string) (*model.DocumentView, error) {
	doc, ok := s.state.Documents[id]
	if !ok {
		return nil, ErrNotFound
	}
	view := &model.DocumentView{Document: *clone(doc)}
	for _, runID := range doc.RunIDs {
		if run, ok := s.state.Runs[runID]; ok {
			view.Runs = append(view.Runs, clone(run))
		}
	}
	if run, ok := s.state.Runs[doc.CurrentRunID]; ok {
		view.CurrentRun = clone(run)
	}
	for _, rb := range s.state.Rollbacks {
		if rb.DocumentID == id {
			view.Rollbacks = append(view.Rollbacks, rb)
		}
	}
	return view, nil
}

func previousRun(runIDs []string, current string) string {
	for i := len(runIDs) - 1; i >= 1; i-- {
		if runIDs[i] == current {
			return runIDs[i-1]
		}
	}
	return ""
}

func contains(items []string, target string) bool {
	for _, item := range items {
		if item == target {
			return true
		}
	}
	return false
}
