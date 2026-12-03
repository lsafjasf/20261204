// Package service 是知识库测试集生成器的控制逻辑层：
// 编排 mock 加载、范围化生成、隔离留痕、人工审核与回归集准入、新增资料导入。
// HTTP 服务与 CLI 都只调用本包，控制逻辑不依赖任何第三方库。
package service

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"kbtestgen/internal/generate"
	"kbtestgen/internal/mockdata"
	"kbtestgen/internal/model"
	"kbtestgen/internal/store"
)

// 控制面哨兵错误，供 Web/CLI 映射状态码。
var (
	ErrBatchNotFound  = errors.New("批次不存在")
	ErrSampleNotFound = errors.New("样本不存在")
	ErrQuarantined    = errors.New("已隔离样本不能审核，只能查看隔离原因")
	ErrBadDecision    = errors.New("审核决策必须是 approve 或 reject")
)

// Service 持有存储与 mock 目录，所有写操作串行化。
type Service struct {
	store    *store.Store
	mockDir  string
	now      func() time.Time
	mu       chan struct{} // 简单互斥槽
	loadBase func() (*mockdata.Catalog, error)
}

// New 创建控制服务；dataDir 为 JSON 留存根目录，mockDir 为本地 mock 目录。
func New(dataDir, mockDir string) (*Service, error) {
	st, err := store.Open(dataDir)
	if err != nil {
		return nil, err
	}
	return &Service{
		store:   st,
		mockDir: mockDir,
		now:     time.Now,
		mu:      make(chan struct{}, 1),
	}, nil
}

// WithBaseLoader 替换基础 mock 加载器（例如使用 go:embed 兜底）。
func (s *Service) WithBaseLoader(loader func() (*mockdata.Catalog, error)) *Service {
	s.loadBase = loader
	return s
}

// Store 暴露底层存储（主要给测试与诊断）。
func (s *Service) Store() *store.Store { return s.store }

// WithClock 注入时钟（测试用）。
func (s *Service) WithClock(now func() time.Time) *Service {
	s.now = now
	return s
}

func (s *Service) lock()   { s.mu <- struct{}{} }
func (s *Service) unlock() { <-s.mu }

func (s *Service) nowRFC() string { return s.now().UTC().Format(time.RFC3339) }

// Catalog 加载当前全部本地 mock（基础 mock + 已导入资料/种子覆盖）。
func (s *Service) Catalog() (*mockdata.Catalog, error) {
	if s.loadBase == nil {
		base, err := mockdata.LoadMockDir(s.mockDir)
		if err != nil {
			return nil, err
		}
		return mockdata.MergeOverlays(base, s.store.Root())
	}
	base, err := s.loadBase()
	if err != nil {
		return nil, err
	}
	return mockdata.MergeOverlays(base, s.store.Root())
}

// Generate 按 Scope 生成一个批次并落盘，隔离样本写入隔离 JSONL。
func (s *Service) Generate(scope model.Scope) (*model.Batch, error) {
	s.lock()
	defer s.unlock()

	cat, err := s.Catalog()
	if err != nil {
		return nil, fmt.Errorf("加载本地 mock 失败: %w", err)
	}
	now := s.now()
	batchID := newBatchID(now)
	output := generate.Build(scope, cat, s.existingIndex(), now, batchID)

	batch := &model.Batch{
		ID:        batchID,
		Name:      scope.Name,
		CreatedAt: now.UTC().Format(time.RFC3339),
		Scope:     scope,
		Samples:   output.Samples,
	}
	batch.Counts = generate.Summarize(output.Samples, output.SeedsSkippedMaterial)
	if batch.Name == "" {
		batch.Name = "批次 " + batchID
	}

	if err := s.store.SaveBatch(batch); err != nil {
		return nil, err
	}

	for _, sample := range batch.Samples {
		if sample.Status != model.StatusQuarantined || sample.Quarantine == nil {
			continue
		}
		rec := &model.QuarantineRecord{
			At:          sample.Quarantine.DetectedAt,
			BatchID:     batch.ID,
			SampleID:    sample.ID,
			Fingerprint: sample.Fingerprint,
			Kind:        sample.Kind,
			Topic:       sample.Topic,
			Question:    sample.Question,
			Reasons:     append([]string(nil), sample.Quarantine.Reasons...),
			Details:     append([]string(nil), sample.Quarantine.Details...),
			DuplicateOf: sample.Quarantine.DuplicateOf,
			Source:      sample.Source,
			Evidence:    sample.Evidence,
		}
		if err := s.store.AppendQuarantine(rec); err != nil {
			return nil, err
		}
	}

	_ = s.store.AppendEvent(&model.Event{
		At:      batch.CreatedAt,
		Type:    "batch_created",
		BatchID: batch.ID,
		Detail: fmt.Sprintf("生成批次：样本 %d 条，应答题 %d，拒答题 %d，隔离 %d，待审 %d",
			batch.Counts.Total, batch.Counts.Answerable, batch.Counts.Refuse,
			batch.Counts.Quarantined, batch.Counts.Pending),
	})
	return batch, nil
}

// GetBatch 读取批次完整结果。
func (s *Service) GetBatch(batchID string) (*model.Batch, error) {
	b, err := s.store.LoadBatch(batchID)
	if errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("%w: %s", ErrBatchNotFound, batchID)
	}
	return b, err
}

// ListBatches 返回批次摘要，最新在前。
func (s *Service) ListBatches() ([]model.BatchSummary, error) {
	ids, err := s.store.ListBatchIDs()
	if err != nil {
		return nil, err
	}
	out := make([]model.BatchSummary, 0, len(ids))
	for i := len(ids) - 1; i >= 0; i-- {
		b, err := s.store.LoadBatch(ids[i])
		if err != nil {
			continue
		}
		out = append(out, model.BatchSummary{
			ID: b.ID, Name: b.Name, CreatedAt: b.CreatedAt, Scope: b.Scope, Counts: b.Counts,
		})
	}
	return out, nil
}

// Review 对批次中的单条样本做人工审核；批准才写入回归集，驳回/改判则移出。
func (s *Service) Review(batchID, sampleID, decision, reviewer, note string) (*model.Sample, error) {
	s.lock()
	defer s.unlock()
	return s.reviewLocked(batchID, sampleID, decision, reviewer, note)
}

// ApproveAllPending 批准批次内全部待审（未隔离）样本，返回批准条数。
func (s *Service) ApproveAllPending(batchID, reviewer string) (*model.Batch, int, error) {
	s.lock()
	defer s.unlock()
	batch, err := s.store.LoadBatch(batchID)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, 0, fmt.Errorf("%w: %s", ErrBatchNotFound, batchID)
		}
		return nil, 0, err
	}
	approved := 0
	for _, sample := range batch.Samples {
		if sample.Status != model.StatusPending {
			continue
		}
		if _, err := s.reviewLocked(batchID, sample.ID, "approve", reviewer, "批次一键批准"); err != nil {
			return nil, approved, err
		}
		approved++
	}
	updated, err := s.store.LoadBatch(batchID)
	return updated, approved, err
}

func (s *Service) reviewLocked(batchID, sampleID, decision, reviewer, note string) (*model.Sample, error) {
	dec, err := normalizeDecision(decision)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(reviewer) == "" {
		reviewer = "人工审核员"
	}
	batch, err := s.store.LoadBatch(batchID)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, fmt.Errorf("%w: %s", ErrBatchNotFound, batchID)
		}
		return nil, err
	}
	var target *model.Sample
	for _, sample := range batch.Samples {
		if sample.ID == sampleID {
			target = sample
			break
		}
	}
	if target == nil {
		return nil, fmt.Errorf("%w: %s/%s", ErrSampleNotFound, batchID, sampleID)
	}
	if target.Status == model.StatusQuarantined {
		return nil, fmt.Errorf("%w: %s/%s", ErrQuarantined, batchID, sampleID)
	}

	reviewedAt := s.nowRFC()
	target.Status = dec
	target.Review = &model.ReviewInfo{
		Decision:   dec,
		Reviewer:   reviewer,
		Note:       note,
		ReviewedAt: reviewedAt,
	}

	if err := s.applyRegression(target, dec, reviewedAt); err != nil {
		return nil, err
	}
	batch.Counts = generate.Summarize(batch.Samples, batch.Counts.SeedsSkippedMaterial)
	if err := s.store.SaveBatch(batch); err != nil {
		return nil, err
	}
	_ = s.store.AppendEvent(&model.Event{
		At: reviewedAt, Type: "review_decision", BatchID: batchID, SampleID: sampleID,
		Fingerprint: target.Fingerprint, Decision: dec, Reviewer: reviewer,
		Detail: fmt.Sprintf("样本 %s（%s）人工%ss", sampleID, target.Kind, decisionWord(dec)),
	})
	return target, nil
}

// applyRegression 按题干指纹把样本 upsert 进回归集；驳回则移除。
func (s *Service) applyRegression(sample *model.Sample, decision, updatedAt string) error {
	reg, err := s.store.LoadRegression()
	if err != nil {
		return err
	}
	kept := reg.Samples[:0]
	for _, existing := range reg.Samples {
		if existing.Fingerprint != sample.Fingerprint {
			kept = append(kept, existing)
		}
	}
	reg.Samples = kept
	if decision == model.StatusApproved {
		reg.Samples = append(reg.Samples, sample)
	}
	reg.UpdatedAt = updatedAt
	return s.store.SaveRegression(reg)
}

// Regression 返回当前回归集。
func (s *Service) Regression() (*model.RegressionSet, error) {
	return s.store.LoadRegression()
}

// QuarantineRecords 返回全部隔离记录。
func (s *Service) QuarantineRecords() ([]model.QuarantineRecord, error) {
	return s.store.ListQuarantine()
}

// Events 返回审计事件。
func (s *Service) Events() ([]model.Event, error) {
	return s.store.ListEvents()
}

// ImportMaterialFile 从本地文件导入新增资料（文档或资料包）。
func (s *Service) ImportMaterialFile(path string) (*model.ImportResult, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("读取资料文件 %s: %w", path, err)
	}
	return s.ImportMaterialBytes(raw, path)
}

// ImportMaterialBytes 导入资料 JSON 字节并登记关联种子覆盖。
func (s *Service) ImportMaterialBytes(raw []byte, sourceName string) (*model.ImportResult, error) {
	s.lock()
	defer s.unlock()

	docs, seeds, err := mockdata.ParseMaterial(raw)
	if err != nil {
		return nil, err
	}
	primaryID := docs[0].ID
	savedPath, err := s.store.SaveMaterialRaw(primaryID+".json", raw)
	if err != nil {
		return nil, err
	}
	overlayPath := ""
	if len(seeds) > 0 {
		overlayPath, err = s.store.SaveSeedOverlay(primaryID, seeds)
		if err != nil {
			return nil, err
		}
	}
	// 立即用合并目录做一次完整性校验，坏资料不会静默进入。
	if _, err := s.Catalog(); err != nil {
		return nil, fmt.Errorf("导入后目录校验失败: %w", err)
	}

	docIDs := make([]string, 0, len(docs))
	for _, d := range docs {
		docIDs = append(docIDs, d.ID)
	}
	seedIDs := make([]string, 0, len(seeds))
	for _, seed := range seeds {
		seedIDs = append(seedIDs, seed.ID)
	}
	detail := fmt.Sprintf("导入资料 %s -> %s；文档 %v", sourceName, savedPath, docIDs)
	if overlayPath != "" {
		detail += fmt.Sprintf("；关联种子 %d 条 -> %s", len(seeds), overlayPath)
	}
	_ = s.store.AppendEvent(&model.Event{At: s.nowRFC(), Type: "material_imported", Detail: detail})

	return &model.ImportResult{
		Path: sourceName, SavedPath: savedPath, DocIDs: docIDs, SeedIDs: seedIDs,
		Documents: docs, Seeds: seeds,
	}, nil
}

// existingIndex 汇总历史干净批次样本与回归集的题干指纹，用于跨批次去重。
func (s *Service) existingIndex() generate.ExistingIndex {
	index := generate.ExistingIndex{Fingerprints: map[string]string{}}
	if ids, err := s.store.ListBatchIDs(); err == nil {
		for _, id := range ids {
			batch, err := s.store.LoadBatch(id)
			if err != nil {
				continue
			}
			for _, sample := range batch.Samples {
				if sample.Status == model.StatusQuarantined {
					continue
				}
				index.Fingerprints[sample.Fingerprint] = "batch:" + id + "/" + sample.ID
			}
		}
	}
	if reg, err := s.store.LoadRegression(); err == nil {
		for _, sample := range reg.Samples {
			index.Fingerprints[sample.Fingerprint] = "regression:" + sample.ID
		}
	}
	return index
}

func normalizeDecision(decision string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(decision)) {
	case "approve", "approved":
		return model.StatusApproved, nil
	case "reject", "rejected":
		return model.StatusRejected, nil
	default:
		return "", fmt.Errorf("%w: %q", ErrBadDecision, decision)
	}
}

func decisionWord(dec string) string {
	if dec == model.StatusApproved {
		return "批准"
	}
	return "驳回"
}

func newBatchID(now time.Time) string {
	var b [3]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "B-" + now.Format("20060102-150405") + "-000000"
	}
	return "B-" + now.Format("20060102-150405") + "-" + hex.EncodeToString(b[:])
}
