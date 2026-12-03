package api

import (
	"errors"
	"fmt"
	"time"

	"privacygate/internal/cache"
	"privacygate/internal/llm"
	"privacygate/internal/mask"
	"privacygate/internal/model"
	"privacygate/internal/policy"
)

// Service wires strategy store, mask engine, cache, mock model and audit.
type Service struct {
	store *policy.Store
	llm   *llm.Client
	cache *cache.Cache
	audit AuditSink
	now   func() time.Time
	idSeq func() string
}

// AuditSink is the subset of audit.Logger used by the service.
type AuditSink interface {
	Write(rec model.AuditRecord) error
}

func NewService(store *policy.Store, client *llm.Client, c *cache.Cache, sink AuditSink) *Service {
	return &Service{
		store: store,
		llm:   client,
		cache: c,
		audit: sink,
		now:   time.Now,
		idSeq: newIDSeq(),
	}
}

// Preview sanitizes a request and returns the masked payload without calling
// the model. The send-preview page reads this through an HTTP endpoint.
func (s *Service) Preview(req model.ChatRequest) (map[string]any, mask.Report, error) {
	p, err := s.store.Match(req.Model, req.Purpose)
	if err != nil {
		return nil, mask.Report{}, err
	}
	engine, err := mask.NewEngine(p)
	if err != nil {
		return nil, mask.Report{}, err
	}
	payload := req.ToPayload()
	report := engine.SanitizeRequest(p, payload)
	return payload, report, nil
}

// Chat runs the full pipeline. Sanitization failure stops before any model call.
func (s *Service) Chat(req model.ChatRequest) (model.ChatResponse, error) {
	p, err := s.store.Match(req.Model, req.Purpose)
	if err != nil {
		return model.ChatResponse{}, err
	}
	engine, err := mask.NewEngine(p)
	if err != nil {
		return model.ChatResponse{}, err
	}

	payload := req.ToPayload()
	requestReport := engine.SanitizeRequest(p, payload)
	versionTag := versionTag(p.SnapshotOf())

	if !requestReport.OK {
		stopped := model.AuditRecord{
			ID: s.idSeq(), At: s.now().UTC().Format(time.RFC3339Nano),
			Model: req.Model, Purpose: req.Purpose, Stage: "request",
			Stopped: true, StopReason: joinErrors(requestReport.Errors),
			PolicySnapshot: p.SnapshotOf(), RequestReport: requestReport,
			CacheVersion: versionTag,
		}
		_ = s.audit.Write(stopped)
		return model.ChatResponse{}, fmt.Errorf("%w: %s", ErrSanitizationFailed, stopped.StopReason)
	}

	key, err := cache.Key(req.Model, req.Purpose, payload)
	if err != nil {
		return model.ChatResponse{}, err
	}

	if entry, err := s.cache.Get(key, versionTag); err == nil {
		resp := model.ChatResponse{
			Model: req.Model, Purpose: req.Purpose, Content: entry.Content,
			RequestReport: requestReport, ResponseReport: entry.ResponseReport,
			PolicySnapshot: p.SnapshotOf(), CacheKey: key, CacheHit: true,
		}
		_ = s.audit.Write(model.AuditRecord{
			ID: s.idSeq(), At: s.now().UTC().Format(time.RFC3339Nano),
			Model: req.Model, Purpose: req.Purpose, Stage: "cache-hit",
			PolicySnapshot: p.SnapshotOf(), RequestReport: requestReport,
			ResponseReport: &entry.ResponseReport,
			CacheVersion:   versionTag, CacheHit: true,
		})
		return resp, nil
	}

	raw, err := s.llm.Complete(req.Model, req.Purpose, payload)
	if err != nil {
		return model.ChatResponse{}, err
	}

	responseReport := engine.ScanResponse(p, &raw)
	if !responseReport.OK {
		_ = s.audit.Write(model.AuditRecord{
			ID: s.idSeq(), At: s.now().UTC().Format(time.RFC3339Nano),
			Model: req.Model, Purpose: req.Purpose, Stage: "response",
			Stopped: true, StopReason: joinErrors(responseReport.Errors),
			PolicySnapshot: p.SnapshotOf(), RequestReport: requestReport,
			CacheVersion: versionTag,
		})
		return model.ChatResponse{}, fmt.Errorf("%w: response %s", ErrSanitizationFailed, responseReport.Errors)
	}

	entry := model.CacheEntry{
		Key: key, PolicyID: p.ID, PolicyVersion: versionTag,
		Model: req.Model, Purpose: req.Purpose, Content: raw,
		ResponseReport: responseReport,
		CreatedAt:      s.now().UTC().Format(time.RFC3339Nano),
	}
	_ = s.cache.Set(entry)

	_ = s.audit.Write(model.AuditRecord{
		ID: s.idSeq(), At: s.now().UTC().Format(time.RFC3339Nano),
		Model: req.Model, Purpose: req.Purpose, Stage: "model-call",
		PolicySnapshot: p.SnapshotOf(), RequestReport: requestReport,
		ResponseReport: &responseReport, CacheVersion: versionTag,
	})

	return model.ChatResponse{
		Model: req.Model, Purpose: req.Purpose, Content: raw,
		RequestReport: requestReport, ResponseReport: responseReport,
		PolicySnapshot: p.SnapshotOf(), CacheKey: key,
	}, nil
}

// ErrSanitizationFailed signals that masking failed and the call must stop.
var ErrSanitizationFailed = errors.New("sanitization failed, invocation stopped")

func versionTag(snap policy.Snapshot) string {
	return fmt.Sprintf("%s#%d", snap.PolicyID, snap.Version)
}

func joinErrors(list []string) string {
	out := ""
	for i, msg := range list {
		if i > 0 {
			out += "; "
		}
		out += msg
	}
	return out
}
