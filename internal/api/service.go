package api

import (
	"context"

	"embedding-migration/internal/corpus"
	"embedding-migration/internal/index"
	"embedding-migration/internal/migrate"
	"embedding-migration/internal/recall"
	"embedding-migration/internal/store"
)

// Service is the migration orchestration surface used by HTTP handlers.
// *migrate.Service implements it; tests may supply a fake.
type Service interface {
	MappingPath() string
	Registry() *index.Registry
	ModelProfiles() []migrate.ProfileInfo
	Corpus() *corpus.Corpus
	Mapping() *store.MappingFile
	State() migrate.State
	Compare(ctx context.Context) (*migrate.CompareResult, error)
	RunRecall(ctx context.Context) (*recall.Report, error)
	LastReport() *recall.Report
	Rebuild(ctx context.Context) (*migrate.RebuildResult, error)
	Activate(ctx context.Context, version string) (*migrate.State, error)
	Search(ctx context.Context, versionID, queryText string, k int) (*migrate.SearchResult, error)
}
