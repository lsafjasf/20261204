package mock

import (
	"context"
	"errors"
	"sync"

	"knowledge-freshness/internal/model"
)

// Remote is the boundary to the (simulated) external knowledge system.
// A real deployment would replace this implementation with an HTTP client;
// everything else in the service only depends on this interface.
type Remote interface {
	List(ctx context.Context, sourceID string) ([]model.Document, error)
}

// Source simulates one external knowledge source held outside this
// service. It can be seeded, mutated and forced to fail for testing the
// stale/failure handling paths.
type Source struct {
	mu          sync.Mutex
	docs        map[string]model.Document
	failNext    int
	failMessage string
}

// Registry holds the simulated external sources.
type Registry struct {
	mu      sync.Mutex
	sources map[string]*Source
}

// NewRegistry creates an empty mock registry.
func NewRegistry() *Registry {
	return &Registry{sources: map[string]*Source{}}
}

// source returns the mock source, creating an empty one on first use.
func (r *Registry) source(id string) *Source {
	r.mu.Lock()
	defer r.mu.Unlock()
	src, ok := r.sources[id]
	if !ok {
		src = &Source{docs: map[string]model.Document{}}
		r.sources[id] = src
	}
	return src
}

// Seed replaces the remote document set for a source.
func (r *Registry) Seed(sourceID string, docs []model.Document) {
	src := r.source(sourceID)
	src.mu.Lock()
	defer src.mu.Unlock()
	src.docs = make(map[string]model.Document, len(docs))
	for _, doc := range docs {
		doc.SourceID = sourceID
		src.docs[doc.ID] = doc
	}
}

// UpsertDoc inserts or updates one remote document.
func (r *Registry) UpsertDoc(sourceID string, doc model.Document) {
	src := r.source(sourceID)
	src.mu.Lock()
	defer src.mu.Unlock()
	doc.SourceID = sourceID
	src.docs[doc.ID] = doc
}

// RemoveDoc deletes one remote document.
func (r *Registry) RemoveDoc(sourceID, docID string) {
	src := r.source(sourceID)
	src.mu.Lock()
	defer src.mu.Unlock()
	delete(src.docs, docID)
}

// FailNext makes the next n List calls fail with message.
func (r *Registry) FailNext(sourceID string, n int, message string) {
	src := r.source(sourceID)
	src.mu.Lock()
	defer src.mu.Unlock()
	src.failNext = n
	src.failMessage = message
}

// ClearFailure resets any injected failure state.
func (r *Registry) ClearFailure(sourceID string) {
	r.FailNext(sourceID, 0, "")
}

// List returns copies of the remote documents, honoring injected failures.
func (r *Registry) List(_ context.Context, sourceID string) ([]model.Document, error) {
	src := r.source(sourceID)
	src.mu.Lock()
	defer src.mu.Unlock()
	if src.failNext > 0 {
		src.failNext--
		msg := src.failMessage
		if msg == "" {
			msg = "simulated upstream failure"
		}
		return nil, errors.New(msg)
	}
	out := make([]model.Document, 0, len(src.docs))
	for _, doc := range src.docs {
		out = append(out, doc)
	}
	return out, nil
}

// Ensure Registry satisfies Remote.
var _ Remote = (*Registry)(nil)
