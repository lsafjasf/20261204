// Package index implements versioned vector indexes. Every index belongs to
// exactly one model version with its own dimension, normalization and
// metric. The Registry only ever returns a single VersionIndex for an
// explicit version id: new and old indexes can coexist and be queried
// separately, but there is deliberately no cross-version search path.
package index

import (
	"errors"
	"fmt"
	"sort"
	"sync"
	"time"

	"embedding-migration/internal/vec"
)

// Status of a version index in the migration lifecycle.
const (
	StatusActive    = "active"    // serving as the current production version
	StatusCandidate = "candidate" // built for recall comparison, not promoted
	StatusRetained  = "retained"  // superseded but kept queryable for rollback
)

// ErrVersionNotFound is returned when a requested version has no index.
var ErrVersionNotFound = errors.New("vector index version not found")

// ErrVersionExists is returned when registering a duplicate version.
var ErrVersionExists = errors.New("vector index version already registered")

// Meta is the immutable-ish description of a version index.
type Meta struct {
	VersionID     string     `json:"version_id"`
	ModelID       string     `json:"model_id"`
	ModelName     string     `json:"model_name"`
	Dim           int        `json:"dim"`
	Normalization string     `json:"normalization"`
	Metric        vec.Metric `json:"metric"`
	Status        string     `json:"status"`
	DocCount      int        `json:"doc_count"`
	CreatedAt     time.Time  `json:"created_at"`
	BuiltAt       time.Time  `json:"built_at"`
	Source        string     `json:"source"`
}

// Document is one indexed vector entry.
type Document struct {
	DocID  string    `json:"doc_id"`
	Title  string    `json:"title"`
	Vector []float64 `json:"vector"`
}

// Hit is one search result.
type Hit struct {
	Rank  int     `json:"rank"`
	DocID string  `json:"doc_id"`
	Title string  `json:"title"`
	Score float64 `json:"score"`
}

// VersionIndex is a single-version in-memory vector index with brute-force
// top-k search (the corpus is small and the task focuses on migration
// orchestration rather than ANN).
type VersionIndex struct {
	meta Meta
	mu   sync.RWMutex
	docs []Document
	byID map[string]int
}

// New creates an empty version index.
func New(meta Meta) *VersionIndex {
	if meta.CreatedAt.IsZero() {
		meta.CreatedAt = time.Now().UTC()
	}
	meta.BuiltAt = meta.CreatedAt
	return &VersionIndex{meta: meta, byID: make(map[string]int)}
}

// Meta returns a copy of the index metadata with current doc count.
func (idx *VersionIndex) Meta() Meta {
	idx.mu.RLock()
	defer idx.mu.RUnlock()
	m := idx.meta
	m.DocCount = len(idx.docs)
	return m
}

// SetStatus updates the lifecycle status.
func (idx *VersionIndex) SetStatus(status string) {
	idx.mu.Lock()
	defer idx.mu.Unlock()
	idx.meta.Status = status
}

// Add inserts one document vector, enforcing the index dimension.
func (idx *VersionIndex) Add(docID, title string, vector []float64) error {
	if len(vector) != idx.meta.Dim {
		return fmt.Errorf("%w: version %s expects dim %d, got %d",
			vec.ErrDimensionMismatch, idx.meta.VersionID, idx.meta.Dim, len(vector))
	}
	idx.mu.Lock()
	defer idx.mu.Unlock()
	if _, exists := idx.byID[docID]; exists {
		return fmt.Errorf("document %s already indexed in version %s", docID, idx.meta.VersionID)
	}
	idx.byID[docID] = len(idx.docs)
	idx.docs = append(idx.docs, Document{DocID: docID, Title: title, Vector: vector})
	idx.meta.DocCount = len(idx.docs)
	return nil
}

// Len returns the number of indexed documents.
func (idx *VersionIndex) Len() int {
	idx.mu.RLock()
	defer idx.mu.RUnlock()
	return len(idx.docs)
}

// Search returns the top-k hits for queryVector within THIS index only.
func (idx *VersionIndex) Search(queryVector []float64, k int) ([]Hit, error) {
	idx.mu.RLock()
	defer idx.mu.RUnlock()
	if len(queryVector) != idx.meta.Dim {
		return nil, fmt.Errorf("%w: version %s query dim %d, index dim %d",
			vec.ErrDimensionMismatch, idx.meta.VersionID, len(queryVector), idx.meta.Dim)
	}
	if k <= 0 {
		k = 5
	}
	if k > len(idx.docs) {
		k = len(idx.docs)
	}
	type scored struct {
		doc   Document
		score float64
	}
	candidates := make([]scored, 0, len(idx.docs))
	for _, d := range idx.docs {
		score, err := vec.Similarity(idx.meta.Metric, queryVector, d.Vector)
		if err != nil {
			return nil, err
		}
		candidates = append(candidates, scored{doc: d, score: score})
	}
	sort.SliceStable(candidates, func(i, j int) bool {
		if candidates[i].score != candidates[j].score {
			return candidates[i].score > candidates[j].score
		}
		return candidates[i].doc.DocID < candidates[j].doc.DocID
	})
	hits := make([]Hit, 0, k)
	for i := 0; i < k; i++ {
		hits = append(hits, Hit{
			Rank:  i + 1,
			DocID: candidates[i].doc.DocID,
			Title: candidates[i].doc.Title,
			Score: roundScore(candidates[i].score),
		})
	}
	return hits, nil
}

// Scores computes every query/document score for the distribution and
// recall machinery. It returns doc ids aligned with the documents.
func (idx *VersionIndex) Scores(queryVector []float64) ([]string, []float64, error) {
	idx.mu.RLock()
	defer idx.mu.RUnlock()
	if len(queryVector) != idx.meta.Dim {
		return nil, nil, fmt.Errorf("%w: version %s query dim %d, index dim %d",
			vec.ErrDimensionMismatch, idx.meta.VersionID, len(queryVector), idx.meta.Dim)
	}
	ids := make([]string, len(idx.docs))
	scores := make([]float64, len(idx.docs))
	for i, d := range idx.docs {
		s, err := vec.Similarity(idx.meta.Metric, queryVector, d.Vector)
		if err != nil {
			return nil, nil, err
		}
		ids[i] = d.DocID
		scores[i] = s
	}
	return ids, scores, nil
}

func roundScore(s float64) float64 {
	return float64(int(s*1e6+0.5)) / 1e6
}

// Registry holds all live version indexes. Indexes are never merged:
// callers must name exactly one version.
type Registry struct {
	mu      sync.RWMutex
	indexes map[string]*VersionIndex
	order   []string
}

// NewRegistry creates an empty registry.
func NewRegistry() *Registry {
	return &Registry{indexes: make(map[string]*VersionIndex)}
}

// Put registers an index. A duplicate version is rejected unless replace
// is true (used when rebuilding a candidate in place).
func (r *Registry) Put(idx *VersionIndex, replace bool) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	id := idx.Meta().VersionID
	_, exists := r.indexes[id]
	if exists && !replace {
		return fmt.Errorf("%w: %s", ErrVersionExists, id)
	}
	if !exists {
		r.order = append(r.order, id)
	}
	r.indexes[id] = idx
	return nil
}

// Get returns the index for one explicit version id.
func (r *Registry) Get(versionID string) (*VersionIndex, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	idx, ok := r.indexes[versionID]
	return idx, ok
}

// List returns metadata for every registered version in registration order.
func (r *Registry) List() []Meta {
	r.mu.RLock()
	defer r.mu.RUnlock()
	metas := make([]Meta, 0, len(r.order))
	for _, id := range r.order {
		metas = append(metas, r.indexes[id].Meta())
	}
	return metas
}

// IDs returns registered version ids in order.
func (r *Registry) IDs() []string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return append([]string(nil), r.order...)
}
