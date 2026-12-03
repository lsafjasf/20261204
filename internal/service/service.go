// Package service 编排 mock 规范、归一引擎与持久化：初始化、增量重算、核对与报告。
package service

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"sort"
	"sync"
	"time"

	"fieldnormalizer/internal/mockdata"
	"fieldnormalizer/internal/model"
	"fieldnormalizer/internal/normalize"
	"fieldnormalizer/internal/store"
)

// ErrAlreadyInitialized 表示数据目录已有服务结果。
var ErrAlreadyInitialized = errors.New("数据目录已存在归一结果，无需初始化")

// RecomputeRequest 描述一次规范切换/重算请求。
type RecomputeRequest struct {
	Spec        string `json:"spec"`        // v1 / v2 等本地 mock 规范名
	SpecVersion string `json:"specVersion"` // 按规范版本号选择
	SpecPath    string `json:"specPath"`    // 外部规范 JSON 路径
}

// RecomputeResult 是重算结果，包含运行摘要、受影响/跳过文档与最新报告。
type RecomputeResult struct {
	Run        model.RunSummary      `json:"run"`
	Recomputed []string              `json:"recomputed"`
	Skipped    []string              `json:"skipped"`
	Missing    *model.MissingReport  `json:"missingReport"`
	Conflicts  *model.ConflictReport `json:"conflictReport"`
}

// VerifyItem 是单文档的可核对结果。
type VerifyItem struct {
	DocID              string `json:"docId"`
	SpecVersion        string `json:"specVersion"`
	StoredChecksum     string `json:"storedChecksum"`
	RecomputedChecksum string `json:"recomputedChecksum"`
	Verified           bool   `json:"verified"`
}

// Service 是 HTTP 与 CLI 共用的应用服务。
type Service struct {
	bundle *mockdata.Bundle
	store  *store.Store
	mu     sync.Mutex
}

// New 创建服务并打开数据目录。
func New(bundle *mockdata.Bundle, dataDir string) (*Service, error) {
	st, err := store.New(dataDir)
	if err != nil {
		return nil, err
	}
	return &Service{bundle: bundle, store: st}, nil
}

// Store 暴露持久化层（Web 读取历史/报告文件等）。
func (s *Service) Store() *store.Store { return s.store }

// Bundle 暴露本地 mock 聚合。
func (s *Service) Bundle() *mockdata.Bundle { return s.bundle }

// State 返回当前状态。
func (s *Service) State() *model.State { return s.store.State() }

// Init 在空数据目录上用默认规范执行全量归一并落盘。
func (s *Service) Init() (*RecomputeResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.store.State().Documents) > 0 {
		return nil, ErrAlreadyInitialized
	}
	return s.fullRunLocked(s.bundle.DefaultSpec(), "init", "首次全量归一（默认规范）")
}

// Recompute 按目标规范做增量重算：仅重算引用了变化映射或源数据变化的文档。
func (s *Service) Recompute(req RecomputeRequest) (*RecomputeResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	spec, err := s.bundle.ResolveSpec(req.Spec, req.SpecVersion, req.SpecPath)
	if err != nil {
		return nil, err
	}
	st := s.store.State()
	if len(st.Documents) == 0 {
		return s.fullRunLocked(spec, "init", "数据目录为空，按请求规范全量初始化")
	}

	oldSpec := st.Specs[st.ActiveSpecVersion]
	if oldSpec == nil {
		oldSpec = s.bundle.DefaultSpec()
	}
	impact := normalize.DiffSpecs(oldSpec, spec)
	affected := impact.AffectedDocIDs(s.bundle.Sources.Documents, spec)
	for id := range normalize.HashChangedDocs(s.bundle.Sources.Documents, st.Documents) {
		affected[id] = true
	}

	allIDs := normalize.SortedIDs(s.bundle.Sources.Documents)
	recomputed := make([]string, 0, len(affected))
	skipped := make([]string, 0, len(allIDs))
	for _, id := range allIDs {
		if affected[id] {
			recomputed = append(recomputed, id)
		} else {
			skipped = append(skipped, id)
		}
	}

	now := time.Now()
	runID := newRunID()
	run := model.RunSummary{
		RunID: runID, StartedAt: now, Mode: "incremental",
		SpecVersion: spec.Spec.Version, SpecSource: spec.Spec.Source,
		Recomputed: recomputed, Skipped: skipped,
		ChangedAliasIDs: impact.ChangedAliasIDs,
		ChangedRuleIDs:  impact.ChangedRuleIDs,
		TokenChanges:    impact.TokenChanges,
	}
	if len(recomputed) == 0 {
		run.Note = "规范变化未影响任何文档，全部保持历史结果"
	}

	var events []model.MappingEvent
	for _, id := range recomputed {
		raw := rawDocByID(s.bundle.Sources.Documents, id)
		doc := normalize.New(spec, s.bundle.Sources.Sources).NormalizeDoc(raw)
		doc.RunID = runID
		doc.ComputedAt = now
		st.Documents[id] = doc
		events = append(events, EventsFromDoc(doc, runID, now, "recomputed")...)
	}

	st.Specs[spec.Spec.Version] = spec
	st.ActiveSpecVersion = spec.Spec.Version
	st.ActiveSpecName = spec.Spec.Name
	st.UpdatedAt = now

	if err := s.store.SaveState(); err != nil {
		return nil, err
	}
	if err := s.store.AppendEvents(events); err != nil {
		return nil, err
	}
	reports, err := s.writeReportsLocked(now)
	if err != nil {
		return nil, err
	}
	run.MissingCount = reports.Missing.Count
	run.ConflictCount = reports.Conflicts.Count
	run.FinishedAt = time.Now()
	if err := s.store.AppendRun(run); err != nil {
		return nil, err
	}
	return &RecomputeResult{
		Run: run, Recomputed: recomputed, Skipped: skipped,
		Missing: reports.Missing, Conflicts: reports.Conflicts,
	}, nil
}

// VerifyAll 用每份文档产出时的规范快照重新计算指纹并与服务结果比对。
func (s *Service) VerifyAll() []VerifyItem {
	s.mu.Lock()
	defer s.mu.Unlock()
	items := make([]VerifyItem, 0, len(s.store.State().Documents))
	for _, id := range s.SortedDocIDs() {
		items = append(items, s.verifyDocLocked(id))
	}
	return items
}

// VerifyDoc 核对单个文档。
func (s *Service) VerifyDoc(id string) (*VerifyItem, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.store.State().Documents[id]; !ok {
		return nil, fmt.Errorf("文档 %s 不存在", id)
	}
	item := s.verifyDocLocked(id)
	return &item, nil
}

func (s *Service) verifyDocLocked(id string) VerifyItem {
	st := s.store.State()
	stored := st.Documents[id]
	item := VerifyItem{
		DocID: id, SpecVersion: stored.SpecVersion,
		StoredChecksum: stored.Checksum,
	}
	spec := st.Specs[stored.SpecVersion]
	if spec == nil {
		spec, _ = s.bundle.ResolveSpec("", stored.SpecVersion, "")
	}
	raw := rawDocByID(s.bundle.Sources.Documents, id)
	fresh := normalize.New(spec, s.bundle.Sources.Sources).NormalizeDoc(raw)
	item.RecomputedChecksum = fresh.Checksum
	item.Verified = fresh.Checksum == stored.Checksum
	return item
}

// SortedDocIDs 返回当前结果中的有序文档 ID。
func (s *Service) SortedDocIDs() []string {
	ids := make([]string, 0, len(s.store.State().Documents))
	for id := range s.store.State().Documents {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids
}

// Documents 返回有序的全部归一文档。
func (s *Service) Documents() []*model.UnifiedDocument {
	ids := s.SortedDocIDs()
	out := make([]*model.UnifiedDocument, 0, len(ids))
	for _, id := range ids {
		out = append(out, s.store.State().Documents[id])
	}
	return out
}

// Document 返回单个归一文档。
func (s *Service) Document(id string) (*model.UnifiedDocument, bool) {
	d, ok := s.store.State().Documents[id]
	return d, ok
}

// MissingReport 从当前结果构建缺失报告。
func (s *Service) MissingReport() *model.MissingReport {
	s.mu.Lock()
	defer s.mu.Unlock()
	mr, _ := BuildReports(s.store.State().Documents, s.store.State().ActiveSpecVersion, time.Now())
	return mr
}

// ConflictReport 从当前结果构建冲突报告。
func (s *Service) ConflictReport() *model.ConflictReport {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, cr := BuildReports(s.store.State().Documents, s.store.State().ActiveSpecVersion, time.Now())
	return cr
}

func (s *Service) fullRunLocked(spec *model.Spec, mode, note string) (*RecomputeResult, error) {
	now := time.Now()
	runID := newRunID()
	allIDs := normalize.SortedIDs(s.bundle.Sources.Documents)
	run := model.RunSummary{
		RunID: runID, StartedAt: now, Mode: mode,
		SpecVersion: spec.Spec.Version, SpecSource: spec.Spec.Source,
		Recomputed: allIDs, Skipped: []string{}, Note: note,
	}
	st := s.store.State()
	var events []model.MappingEvent
	for _, id := range allIDs {
		raw := rawDocByID(s.bundle.Sources.Documents, id)
		doc := normalize.New(spec, s.bundle.Sources.Sources).NormalizeDoc(raw)
		doc.RunID = runID
		doc.ComputedAt = now
		st.Documents[id] = doc
		events = append(events, EventsFromDoc(doc, runID, now, "init")...)
	}
	st.Specs[spec.Spec.Version] = spec
	st.ActiveSpecVersion = spec.Spec.Version
	st.ActiveSpecName = spec.Spec.Name
	st.UpdatedAt = now

	if err := s.store.SaveState(); err != nil {
		return nil, err
	}
	if err := s.store.AppendEvents(events); err != nil {
		return nil, err
	}
	reports, err := s.writeReportsLocked(now)
	if err != nil {
		return nil, err
	}
	run.MissingCount = reports.Missing.Count
	run.ConflictCount = reports.Conflicts.Count
	run.FinishedAt = time.Now()
	if err := s.store.AppendRun(run); err != nil {
		return nil, err
	}
	return &RecomputeResult{
		Run: run, Recomputed: allIDs, Skipped: []string{},
		Missing: reports.Missing, Conflicts: reports.Conflicts,
	}, nil
}

func (s *Service) writeReportsLocked(now time.Time) (*Reports, error) {
	missing, conflicts := BuildReports(s.store.State().Documents, s.store.State().ActiveSpecVersion, now)
	if err := s.store.WriteReports(missing, conflicts); err != nil {
		return nil, err
	}
	return &Reports{Missing: missing, Conflicts: conflicts}, nil
}

// Reports 聚合两份报告。
type Reports struct {
	Missing   *model.MissingReport
	Conflicts *model.ConflictReport
}

// BuildReports 从全部文档结果提取缺失与冲突来源条目。
func BuildReports(docs map[string]*model.UnifiedDocument, activeSpecVersion string, now time.Time) (*model.MissingReport, *model.ConflictReport) {
	ids := make([]string, 0, len(docs))
	for id := range docs {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	mr := &model.MissingReport{GeneratedAt: now, ActiveSpecVersion: activeSpecVersion, Entries: []model.MissingEntry{}}
	cr := &model.ConflictReport{GeneratedAt: now, ActiveSpecVersion: activeSpecVersion, Entries: []model.ConflictEntry{}}

	for _, id := range ids {
		d := docs[id]
		for _, field := range d.FieldOrder {
			f := d.Fields[field]
			for _, src := range f.Sources {
				switch {
				case !src.Present:
					mr.Entries = append(mr.Entries, model.MissingEntry{
						ID:    fmt.Sprintf("MISS-%s-%s-%s-absent", d.DocID, field, src.SourceID),
						RunID: d.RunID, SpecVersion: d.SpecVersion,
						DocID: d.DocID, LogicalTitle: d.LogicalTitle,
						Field: field, FieldLabel: f.Label,
						SourceID: src.SourceID, SourceName: src.SourceName, RawField: src.RawField,
						Kind:    model.MissingKindAbsent,
						Detail:  fmt.Sprintf("来源「%s」未提供原生字段 %q（应归一到 %s）", src.SourceName, src.RawField, f.Label),
						FoundAt: d.ComputedAt,
					})
				case src.Status == model.SourceUnmapped:
					mr.Entries = append(mr.Entries, model.MissingEntry{
						ID:    fmt.Sprintf("MISS-%s-%s-%s-unmapped", d.DocID, field, src.SourceID),
						RunID: d.RunID, SpecVersion: d.SpecVersion,
						DocID: d.DocID, LogicalTitle: d.LogicalTitle,
						Field: field, FieldLabel: f.Label,
						SourceID: src.SourceID, SourceName: src.SourceName, RawField: src.RawField,
						Kind: model.MissingKindUnmapped, Raw: src.Raw,
						Detail:  "归一候选未命中，按要求保留原始值并标记 unmapped",
						FoundAt: d.ComputedAt,
					})
				}
			}
			if f.Status == model.StatusConflict && f.Conflict != nil {
				cr.Entries = append(cr.Entries, model.ConflictEntry{
					ID:    fmt.Sprintf("CONF-%s-%s", d.DocID, field),
					RunID: d.RunID, SpecVersion: d.SpecVersion,
					DocID: d.DocID, LogicalTitle: d.LogicalTitle,
					Field: field, FieldLabel: f.Label,
					Reason: f.Conflict.Reason, Sides: f.Conflict.Sides,
					FoundAt: d.ComputedAt,
				})
			}
		}
	}
	mr.Count = len(mr.Entries)
	cr.Count = len(cr.Entries)
	return mr, cr
}

// EventsFromDoc 把文档的逐来源字段决策展开为历史事件。
func EventsFromDoc(d *model.UnifiedDocument, runID string, now time.Time, action string) []model.MappingEvent {
	var events []model.MappingEvent
	for _, field := range d.FieldOrder {
		f := d.Fields[field]
		for _, src := range f.Sources {
			events = append(events, model.MappingEvent{
				RunID: runID, Ts: now, Action: action, SpecVersion: d.SpecVersion,
				DocID: d.DocID, Field: field, FieldLabel: f.Label,
				SourceID: src.SourceID, SourceName: src.SourceName, RawField: src.RawField,
				Present: src.Present, Raw: src.Raw, Normalized: src.Value,
				Status: src.Status, Mapping: src.Mapping,
			})
		}
	}
	return events
}

func rawDocByID(docs []model.RawDocument, id string) model.RawDocument {
	for _, d := range docs {
		if d.DocID == id {
			return d
		}
	}
	return model.RawDocument{DocID: id}
}

func newRunID() string {
	var b [4]byte
	_, _ = rand.Read(b[:])
	return "run-" + time.Now().UTC().Format("20060102T150405.000") + "-" + hex.EncodeToString(b[:])
}
