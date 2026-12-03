package pipeline

import (
	"encoding/json"
	"errors"

	"normgate/internal/business"
	"normgate/internal/normalize"
	"normgate/internal/store"
)

// Outcome describes one ingestion attempt.
type Outcome struct {
	Record      *store.Record      `json:"record"`
	Decision    *business.Decision `json:"decision,omitempty"`
	Blocked     bool               `json:"blocked"`
	BlockReason string             `json:"block_reason,omitempty"`
}

// Pipeline wires adapters, the audit store and the business guard together.
type Pipeline struct {
	store    *store.Store
	business *business.Service
}

// New constructs a pipeline backed by auditDir.
func New(auditDir string) (*Pipeline, error) {
	auditStore, err := store.New(auditDir)
	if err != nil {
		return nil, err
	}
	return &Pipeline{store: auditStore, business: business.NewService()}, nil
}

// Store exposes the audit store for read endpoints.
func (p *Pipeline) Store() *store.Store { return p.store }

// Ingest normalizes one raw provider payload, writes the audit record and only
// forwards clean payloads to the business layer.
func (p *Pipeline) Ingest(provider string, raw json.RawMessage) *Outcome {
	record := &store.Record{Provider: provider, Raw: json.RawMessage(cloneBytes(raw)), Blocked: true}

	adapter, err := normalize.Get(provider)
	if err != nil {
		record.Status = store.StatusFailed
		record.Error = err.Error()
		return p.finish(record, nil, err)
	}

	result, err := adapter.Normalize(raw)
	if err != nil {
		var fatalErr *normalize.FatalError
		if errors.As(err, &fatalErr) {
			record.Error = fatalErr.Error()
		} else {
			record.Error = err.Error()
		}
		record.Status = store.StatusFailed
		return p.finish(record, nil, err)
	}

	record.Normalized = result.Response
	if result.Response.HasAnomalies() {
		record.Anomalies = result.Anomalies
		record.Status = store.StatusAnomalous
		blockErr := errors.New("field normalization anomalies: " + joinSummaries(result.Response.Anomalies))
		return p.finish(record, nil, blockErr)
	}

	record.Blocked = false
	record.Status = store.StatusOK
	decision, handleErr := p.business.Handle(result.Response)
	saved, appendErr := p.store.Append(record)
	if appendErr != nil {
		return &Outcome{Record: record, Blocked: true, BlockReason: "audit write failed: " + appendErr.Error()}
	}
	outcome := &Outcome{Record: saved, Decision: decision, Blocked: handleErr != nil}
	if handleErr != nil {
		outcome.BlockReason = handleErr.Error()
	}
	return outcome
}

func (p *Pipeline) finish(record *store.Record, decision *business.Decision, cause error) *Outcome {
	saved, err := p.store.Append(record)
	if err != nil {
		return &Outcome{Record: record, Blocked: true, BlockReason: "audit write failed: " + err.Error()}
	}
	outcome := &Outcome{Record: saved, Decision: decision, Blocked: true}
	if cause != nil {
		outcome.BlockReason = cause.Error()
	}
	return outcome
}

func joinSummaries(items []string) string {
	joined := ""
	for index, item := range items {
		if index > 0 {
			joined += "; "
		}
		joined += item
	}
	return joined
}

func cloneBytes(raw json.RawMessage) []byte {
	copyRaw := make([]byte, len(raw))
	copy(copyRaw, raw)
	return copyRaw
}

// CanonicalProviders exposes registered adapters for status pages.
func CanonicalProviders() []string { return normalize.Providers() }
