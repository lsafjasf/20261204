package migrate

import (
	"context"
	"fmt"
	"time"

	"embedding-migration/internal/corpus"
	"embedding-migration/internal/embedding"
	"embedding-migration/internal/index"
	"embedding-migration/internal/recall"
	"embedding-migration/internal/store"
	"embedding-migration/internal/vec"
)

// ProfileInfo is the API-facing model spec.
type ProfileInfo struct {
	Role          string  `json:"role"`
	VersionID     string  `json:"version_id"`
	ModelID       string  `json:"model_id"`
	Name          string  `json:"name"`
	Dim           int     `json:"dim"`
	Normalization string  `json:"normalization"`
	Metric        string  `json:"metric"`
	NoiseSigma    float64 `json:"noise_sigma"`
	DocCount      int     `json:"doc_count"`
}

// SpecDiff is one compared axis between old and new models.
type SpecDiff struct {
	Key     string `json:"key"`
	Label   string `json:"label"`
	Old     any    `json:"old"`
	New     any    `json:"new"`
	Changed bool   `json:"changed"`
	Note    string `json:"note"`
}

// Distribution summarizes one model's query/document score distribution.
type Distribution struct {
	VersionID       string    `json:"version_id"`
	ModelID         string    `json:"model_id"`
	Metric          string    `json:"metric"`
	Normalization   string    `json:"normalization"`
	Samples         int       `json:"samples"`
	Min             float64   `json:"min"`
	Max             float64   `json:"max"`
	Mean            float64   `json:"mean"`
	Std             float64   `json:"std"`
	P50             float64   `json:"p50"`
	P90             float64   `json:"p90"`
	P95             float64   `json:"p95"`
	P99             float64   `json:"p99"`
	RelevantMean    float64   `json:"relevant_mean"`
	NonRelevantMean float64   `json:"non_relevant_mean"`
	Separation      float64   `json:"separation"`
	Histogram       []vec.Bin `json:"histogram"`
}

// CompareResult is the full dimension/normalization/distribution comparison.
type CompareResult struct {
	GeneratedAt   time.Time      `json:"generated_at"`
	Old           ProfileInfo    `json:"old"`
	New           ProfileInfo    `json:"new"`
	Diffs         []SpecDiff     `json:"diffs"`
	Distributions []Distribution `json:"distributions"`
	Notes         []string       `json:"notes"`
}

// RebuildResult is returned after the gated index promotion.
type RebuildResult struct {
	RebuiltAt     time.Time          `json:"rebuilt_at"`
	Promoted      string             `json:"promoted_version"`
	ActiveVersion string             `json:"active_version"`
	Retained      []string           `json:"retained_versions"`
	RecallGate    recall.Gate        `json:"recall_gate"`
	Report        *recall.Report     `json:"report"`
	Mapping       *store.MappingFile `json:"mapping"`
	MappingPath   string             `json:"mapping_path"`
}

// Compare runs the dimension/normalization/metric comparison and simulates
// the old/new similarity distributions with the local mock.
func (s *Service) Compare(ctx context.Context) (*CompareResult, error) {
	s.opMu.Lock()
	defer s.opMu.Unlock()

	oldDocVecs, newDocVecs, oldQVecs, newQVecs, err := s.encodeCorpus(ctx)
	if err != nil {
		return nil, err
	}

	oldIdx, _ := s.reg.Get(s.oldProf.VersionID)
	if _, err := s.ensureV2Locked(ctx, index.StatusCandidate); err != nil {
		return nil, err
	}

	dists := []Distribution{
		buildDistribution(s.oldProf, s.oldProf.Metric, s.corpus.Documents, s.corpus.Queries, oldDocVecs, oldQVecs),
		buildDistribution(s.newProf, s.newProf.Metric, s.corpus.Documents, s.corpus.Queries, newDocVecs, newQVecs),
	}

	oldInfo := profileInfo("old", s.oldProf, oldIdx.Len())
	newInfo := profileInfo("new", s.newProf, len(s.corpus.Documents))
	res := &CompareResult{
		GeneratedAt:   time.Now().UTC(),
		Old:           oldInfo,
		New:           newInfo,
		Diffs:         buildDiffs(s.oldProf, s.newProf),
		Distributions: dists,
		Notes: []string{
			fmt.Sprintf("维度对照：旧版 %d 维 → 新版 %d 维；维度不同的向量空间不可共用索引。", s.oldProf.Dim, s.newProf.Dim),
			fmt.Sprintf("归一化对照：旧版 %s + %s 打分，新版 %s + %s 打分；分数口径不同，分布仅在各自模型内解读。",
				s.oldProf.Normalization, s.oldProf.Metric, s.newProf.Normalization, s.newProf.Metric),
			"新旧相似度分布由本地 mock 按主题/子主题/语义簇确定性模拟，包含直方图、分位数与正负样本分离度。",
			"召回对照在重建索引前执行：使用同一查询集与相关性标注，分别在 v1/v2 独立索引上计算 Recall@K。",
			"v1 与 v2 索引在注册表中同时保留，检索接口必须显式指定单一版本，禁止跨版本混查。",
			"文档与向量版本映射持久化到 data/mapping.json，重建后可通过版本切换回滚。",
		},
	}
	s.lastCompare = res
	now := res.GeneratedAt
	if _, err := s.store.Update(func(m *store.MappingFile) {
		if m.Migration == nil {
			m.Migration = &store.MigrationState{}
		}
		m.Migration.CompareAt = &now
	}); err != nil {
		return nil, fmt.Errorf("persist compare time: %w", err)
	}
	return res, nil
}

func (s *Service) encodeCorpus(ctx context.Context) (oldDocs, newDocs, oldQueries, newQueries [][]float64, err error) {
	docTexts := make([]string, len(s.corpus.Documents))
	for i, d := range s.corpus.Documents {
		docTexts[i] = d.Title
	}
	qTexts := make([]string, len(s.corpus.Queries))
	for i, q := range s.corpus.Queries {
		qTexts[i] = q.Text
	}
	if oldDocs, err = embedding.EmbedParallel(ctx, s.embedders[s.oldProf.ModelID], docTexts, s.cfg.Workers); err != nil {
		return nil, nil, nil, nil, err
	}
	if newDocs, err = embedding.EmbedParallel(ctx, s.embedders[s.newProf.ModelID], docTexts, s.cfg.Workers); err != nil {
		return nil, nil, nil, nil, err
	}
	if oldQueries, err = embedding.EmbedParallel(ctx, s.embedders[s.oldProf.ModelID], qTexts, s.cfg.Workers); err != nil {
		return nil, nil, nil, nil, err
	}
	if newQueries, err = embedding.EmbedParallel(ctx, s.embedders[s.newProf.ModelID], qTexts, s.cfg.Workers); err != nil {
		return nil, nil, nil, nil, err
	}
	return oldDocs, newDocs, oldQueries, newQueries, nil
}

func profileInfo(role string, p embedding.Profile, docCount int) ProfileInfo {
	return ProfileInfo{
		Role: role, VersionID: p.VersionID, ModelID: p.ModelID, Name: p.Name,
		Dim: p.Dim, Normalization: string(p.Normalization), Metric: string(p.Metric),
		NoiseSigma: p.NoiseSigma, DocCount: docCount,
	}
}

// ModelProfiles returns the static old/new model specs for the models API.
func (s *Service) ModelProfiles() []ProfileInfo {
	oldCount := 0
	if idx, ok := s.reg.Get(s.oldProf.VersionID); ok {
		oldCount = idx.Len()
	}
	return []ProfileInfo{
		profileInfo("old", s.oldProf, oldCount),
		profileInfo("new", s.newProf, len(s.corpus.Documents)),
	}
}

func buildDiffs(oldP, newP embedding.Profile) []SpecDiff {
	return []SpecDiff{
		{
			Key: "dimension", Label: "向量维度",
			Old: oldP.Dim, New: newP.Dim, Changed: oldP.Dim != newP.Dim,
			Note: "维度变化后向量空间与索引结构均不兼容，必须为新版本单独建索引。",
		},
		{
			Key: "normalization", Label: "归一化方式",
			Old: string(oldP.Normalization), New: string(newP.Normalization),
			Changed: oldP.Normalization != newP.Normalization,
			Note:    "旧版输出原始向量；新版输出 L2 单位向量。归一化改变分数尺度与模长语义。",
		},
		{
			Key: "metric", Label: "相似度度量",
			Old: string(oldP.Metric), New: string(newP.Metric),
			Changed: oldP.Metric != newP.Metric,
			Note:    "旧版以内积打分（保留模长），新版以余弦相似度打分（只看夹角）。",
		},
		{
			Key: "model", Label: "模型标识",
			Old: oldP.ModelID, New: newP.ModelID, Changed: oldP.ModelID != newP.ModelID,
			Note: "mock 本地模拟两代模型，参数固定种子，结果可复现。",
		},
		{
			Key: "noise", Label: "簇噪声强度（mock）",
			Old: oldP.NoiseSigma, New: newP.NoiseSigma, Changed: oldP.NoiseSigma != newP.NoiseSigma,
			Note: "噪声越大，语义簇越分散，召回对照中旧版指标相应更低。",
		},
	}
}

func buildDistribution(p embedding.Profile, metric vec.Metric, docs []corpus.Document, queries []corpus.Query,
	docVecs, queryVecs [][]float64) Distribution {
	docCol := make(map[string]int, len(docs))
	for i, d := range docs {
		docCol[d.ID] = i
	}
	all := make([]float64, 0, len(queries)*len(docs))
	relevant := make([]float64, 0, len(queries)*4)
	nonRelevant := make([]float64, 0, len(queries)*len(docs))
	for qi, q := range queries {
		rel := make(map[string]bool, len(q.Relevant))
		for _, id := range q.Relevant {
			rel[id] = true
		}
		for di, d := range docs {
			score, err := vec.Similarity(metric, queryVecs[qi], docVecs[di])
			if err != nil {
				panic(err) // dimensions come from the same profile, so this cannot fail
			}
			all = append(all, score)
			if rel[d.ID] {
				relevant = append(relevant, score)
			} else {
				nonRelevant = append(nonRelevant, score)
			}
		}
	}
	mean := vec.Mean(all)
	relMean := vec.Mean(relevant)
	nonMean := vec.Mean(nonRelevant)
	return Distribution{
		VersionID: p.VersionID, ModelID: p.ModelID, Metric: string(metric),
		Normalization: string(p.Normalization), Samples: len(all),
		Min: vec.Quantile(all, 0), Max: vec.Quantile(all, 1),
		Mean: round6(mean), Std: round6(vec.Std(all, mean)),
		P50: round6(vec.Quantile(all, 0.50)), P90: round6(vec.Quantile(all, 0.90)),
		P95: round6(vec.Quantile(all, 0.95)), P99: round6(vec.Quantile(all, 0.99)),
		RelevantMean: round6(relMean), NonRelevantMean: round6(nonMean),
		Separation: round6(relMean - nonMean),
		Histogram:  vec.Histogram(all, 24),
	}
}

// ensureV2Locked returns the v2 index, building a candidate if absent.
// Callers must hold s.opMu (or be in New before serving).
func (s *Service) ensureV2Locked(ctx context.Context, status string) (*index.VersionIndex, error) {
	if idx, ok := s.reg.Get(s.newProf.VersionID); ok {
		return idx, nil
	}
	idx, err := s.buildIndex(ctx, s.newProf, status)
	if err != nil {
		return nil, err
	}
	if err := s.reg.Put(idx, false); err != nil {
		return nil, err
	}
	return idx, nil
}

// RunRecall builds/uses the v2 candidate and evaluates recall against v1.
func (s *Service) RunRecall(ctx context.Context) (*recall.Report, error) {
	s.opMu.Lock()
	defer s.opMu.Unlock()
	return s.runRecallLocked(ctx)
}

func (s *Service) runRecallLocked(ctx context.Context) (*recall.Report, error) {
	idx1, ok := s.reg.Get(s.oldProf.VersionID)
	if !ok {
		return nil, fmt.Errorf("old v1 index missing")
	}
	idx2, err := s.ensureV2Locked(ctx, index.StatusCandidate)
	if err != nil {
		return nil, err
	}
	oldEmb := s.embedders[s.oldProf.ModelID]
	newEmb := s.embedders[s.newProf.ModelID]
	oldQ := func(text string) ([]float64, error) {
		v, err := oldEmb.Embed(ctx, []string{text})
		if err != nil {
			return nil, err
		}
		return v[0], nil
	}
	newQ := func(text string) ([]float64, error) {
		v, err := newEmb.Embed(ctx, []string{text})
		if err != nil {
			return nil, err
		}
		return v[0], nil
	}
	rep, err := recall.Evaluate(idx1, idx2, s.corpus.Queries, oldQ, newQ, s.cfg.Ks, s.cfg.GateTolerance)
	if err != nil {
		return nil, err
	}
	s.lastReport = rep
	now := time.Now().UTC()
	summary := &store.RecallSummary{
		GeneratedAt: now, OldVersion: rep.OldVersion, NewVersion: rep.NewVersion,
		PrimaryK: rep.Gate.PrimaryK, OldRecall: rep.Gate.OldRecall,
		NewRecall: rep.Gate.NewRecall, Delta: rep.Gate.Delta, GatePass: rep.Gate.Pass,
	}
	for _, k := range rep.PerK {
		summary.PerK = append(summary.PerK, store.KPoint{
			K: k.K, OldRecall: k.OldRecall, NewRecall: k.NewRecall, Delta: k.Delta,
		})
	}
	if _, err := s.store.Update(func(m *store.MappingFile) {
		if m.Migration == nil {
			m.Migration = &store.MigrationState{}
		}
		m.Migration.RecallAt = &now
		m.Migration.LastRecall = summary
		m.Migration.GatePassed = rep.Gate.Pass
	}); err != nil {
		return nil, fmt.Errorf("persist recall summary: %w", err)
	}
	return rep, nil
}

// Rebuild enforces the recall gate and then promotes v2 while retaining v1.
func (s *Service) Rebuild(ctx context.Context) (*RebuildResult, error) {
	s.opMu.Lock()
	defer s.opMu.Unlock()

	rep := s.lastReport
	if rep == nil {
		var err error
		rep, err = s.runRecallLocked(ctx)
		if err != nil {
			return nil, err
		}
	}
	if !rep.Gate.Pass {
		return nil, &GateFailedError{Report: rep}
	}
	idx1, _ := s.reg.Get(s.oldProf.VersionID)
	idx2, ok := s.reg.Get(s.newProf.VersionID)
	if !ok {
		return nil, fmt.Errorf("new v2 index missing")
	}
	idx2.SetStatus(index.StatusActive)
	idx1.SetStatus(index.StatusRetained)

	now := time.Now().UTC()
	rebuiltRef := now
	mapping, err := s.store.Update(func(m *store.MappingFile) {
		m.ActiveVersion = s.newProf.VersionID
		upsertDocumentMappings(m, s.corpus, s.newProf.VersionID, s.newProf.ModelID, s.newProf.Dim, rebuiltRef)
		m.Versions = s.reg.List()
		if m.Migration == nil {
			m.Migration = &store.MigrationState{}
		}
		m.Migration.RebuiltAt = &now
		m.Migration.GatePassed = true
	})
	if err != nil {
		return nil, fmt.Errorf("persist rebuild mapping: %w", err)
	}
	return &RebuildResult{
		RebuiltAt: now, Promoted: s.newProf.VersionID,
		ActiveVersion: mapping.ActiveVersion,
		Retained:      []string{s.oldProf.VersionID},
		RecallGate:    rep.Gate, Report: rep,
		Mapping: mapping, MappingPath: s.store.Path(),
	}, nil
}

func round6(x float64) float64 { return float64(int(x*1e6+0.5)) / 1e6 }
